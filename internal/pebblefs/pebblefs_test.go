package pebblefs_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"gonn/internal/admissionstate"
	"gonn/internal/pebblefs"
)

// A disk that fills up during a write has taken a part of it. The write goes
// on with the rest, and the file has every byte once.
func TestWriteGoesOnWhereTheDiskWasFull(t *testing.T) {
	t.Parallel()
	data := func() []byte { return []byte("The quick brown fox jumps over the lazy dog") }
	for name, write := range map[string]func(vfs.File) (int, error){
		"Write":   func(f vfs.File) (int, error) { return f.Write(data()) },
		"WriteAt": func(f vfs.File) (int, error) { return f.WriteAt(data(), 5) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := &faultyFS{FS: newSite(t)}
			disk := pebblefs.New(base)
			f, err := disk.FS().Create("site/file", "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte("start")); err != nil {
				t.Fatal(err)
			}
			base.failOn("write", syscall.ENOSPC, 7)
			done := make(chan error, 1)
			go func() {
				n, err := write(f)
				if err == nil && n != len(data()) {
					err = fmt.Errorf("wrote %d bytes, want %d", n, len(data()))
				}
				done <- err
			}()
			// Several attempts, each of which writes 7 bytes.
			waitFor(t, "three partial writes", func() bool {
				return len(file(t, base.FS, "site/file")) >= len("start")+21
			})
			if disk.Held() != 1 {
				t.Errorf("Held() = %d, want 1", disk.Held())
			}
			if state, err := disk.State(); state != pebblefs.Full || !errors.Is(err, pebblefs.ErrFull) {
				t.Errorf("State() = %v, %v", state, err)
			}
			base.heal()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got, want := file(t, base.FS, "site/file"), append([]byte("start"), data()...); !bytes.Equal(got, want) {
				t.Errorf("the file is %q, want %q", got, want)
			}
			if state, err := disk.State(); state != pebblefs.Running || err != nil || disk.Held() != 0 {
				t.Errorf("afterwards: State() = %v, %v, Held() = %d", state, err, disk.Held())
			}
		})
	}
}

// ErrFull counts as temporary where gonn sorts its errors.
func TestErrFullIsTemporary(t *testing.T) {
	t.Parallel()
	if got := admissionstate.Classify(pebblefs.ErrFull); got != admissionstate.Temporary {
		t.Errorf("ErrFull counts as %v", got)
	}
}

// answersReads fails the test if a reader waits while writes are held.
// Reading means lookups and iterators: DB.Metrics and Snapshot.Close do wait
// while a write of the manifest is held.
func answersReads(t *testing.T, db *pebble.DB, atLeast uint64) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		last, err := check(db)
		if err == nil && last < atLeast {
			err = fmt.Errorf("the last record is %d, want at least %d", last, atLeast)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading waits for a held write")
	}
}

// operations are the writes and syncs that Pebble makes while it runs.
var operations = []string{
	"create .log", "create .sst", "create MANIFEST", "create marker",
	"rename .log", "open .log", // a log that is used again
	"write .log", "write .sst", "write MANIFEST",
}

// before returns how many records to store before op is made to fail: enough
// for tables on every level, but Pebble creates a log only at first. Later
// it uses the old ones again.
func before(op string) uint64 {
	if op == "create .log" {
		return 10
	}
	return 2000
}

// The disk is full for one kind of operation at a time, so that the store is
// held in each place where it can be. Reading goes on, and so does writing
// as soon as there is space.
func TestFullDiskDuringEveryOperation(t *testing.T) {
	t.Parallel()
	for _, op := range operations {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			base := &faultyFS{FS: newSite(t)}
			disk, db := open(t, base)
			start := before(op)
			mustCommit(t, db, 1, start)
			base.failOn(op, syscall.ENOSPC, 100)
			var acknowledged atomic.Uint64
			acknowledged.Store(start)
			stop, stopped := make(chan struct{}), make(chan error, 1)
			go func() {
				for {
					select {
					case <-stop:
						stopped <- nil
						return
					default:
					}
					if err := commit(db, acknowledged.Load()+1, pebble.Sync); err != nil {
						stopped <- err
						return
					}
					acknowledged.Add(1)
				}
			}()
			waitFor(t, "a held write", func() bool { return disk.Held() > 0 })
			for range 20 {
				// The state must not change while the disk is full, though
				// Pebble still succeeds with other operations.
				if state, _ := disk.State(); state != pebblefs.Full {
					t.Fatalf("the state is %v while a write is held", state)
				}
				answersReads(t, db, start)
				time.Sleep(5 * time.Millisecond)
			}
			held := acknowledged.Load()
			base.heal()
			waitFor(t, "the end of the full state", inState(disk, pebblefs.Running))
			waitFor(t, "writing again", func() bool { return acknowledged.Load() > held+1000 })
			close(stop)
			if err := <-stopped; err != nil {
				t.Fatal(err)
			}
			if err := disk.Sync(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			want := acknowledged.Load()
			if err := disk.Close(context.Background(), db); err != nil {
				t.Fatal(err)
			}
			_, again := open(t, base)
			if got := mustHave(t, again, want); got != want {
				t.Errorf("%d records after a restart, %d were acknowledged", got, want)
			}
		})
	}
}

// Opening writes too. It waits for space, and can be given up.
func TestFullDiskDuringOpen(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"mkdir", "lock", "create MANIFEST", "create marker", "create .log", "write", "rename OPTIONS"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			base := &faultyFS{FS: newSite(t)}
			base.failOn(op, syscall.ENOSPC, 1)
			disk := pebblefs.New(base)
			done := make(chan error, 1)
			go func() {
				db, err := disk.Open(t.Context(), dbPath, options())
				if err == nil {
					err = errors.Join(commit(db, 1, pebble.Sync), disk.Close(context.Background(), db))
				}
				done <- err
			}()
			waitFor(t, "a held write", inState(disk, pebblefs.Full))
			base.heal()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("given up", func(t *testing.T) {
		t.Parallel()
		base := &faultyFS{FS: newSite(t)}
		base.failOn("write", syscall.ENOSPC, 0)
		disk := pebblefs.New(base)
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			for disk.Held() == 0 {
				time.Sleep(time.Millisecond)
			}
			cancel()
		}()
		if _, err := disk.Open(ctx, dbPath, options()); !errors.Is(err, context.Canceled) {
			t.Fatalf("Open: %v", err)
		}
		base.heal()
		writes := base.count("write")
		time.Sleep(150 * time.Millisecond) // three times the pause between attempts
		if got := base.count("write"); got != writes {
			t.Errorf("%d writes after Open was given up", got-writes)
		}
	})
}

// Deletions make room and Pebble does not wait for them, so a deletion that
// fails for lack of space is not held.
func TestFullDiskDoesNotHoldDeletions(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	disk, db := open(t, base)
	base.failOn("remove", syscall.ENOSPC, 0)
	mustCommit(t, db, 1, 5000)
	if state, err := disk.State(); state != pebblefs.Running || disk.Held() != 0 {
		t.Errorf("State() = %v, %v, Held() = %d", state, err, disk.Held())
	}
	base.heal()
	if err := disk.Close(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	// The next start deletes what is left.
	_, again := open(t, base)
	mustHave(t, again, 5000)
}

// Any other error ends writing for good. The callers do not get it from
// Pebble, whose calls never return, but from the Disk.
func TestFailureDuringEveryOperation(t *testing.T) {
	t.Parallel()
	failures := []string{"sync .log", "sync .sst", "sync MANIFEST", "sync db", "close .log", "close .sst", "remove"}
	for _, op := range append(failures, operations...) {
		cause := syscall.EIO
		if strings.HasPrefix(op, "sync") && op != "sync .sst" {
			// A failed sync is final whatever the error, except that a table
			// without space is written again: TestFlushWithoutSpaceForTheSync.
			cause = syscall.ENOSPC
		}
		if strings.HasPrefix(op, "create") {
			// Pebble would end the process if the directory has gone.
			cause = syscall.ENOENT
		}
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			mem := newSite(t)
			base := &faultyFS{FS: mem}
			disk, db := open(t, base)
			start := before(op)
			mustCommit(t, db, 1, start)
			if err := disk.Sync(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			base.failOn(op, cause, 100)
			go func() {
				for n := start + 1; ; n++ {
					if commit(db, n, pebble.Sync) != nil {
						return
					}
				}
			}()
			// Only a round syncs the log that is in use.
			var synced error
			waitFor(t, "a failed round", func() bool {
				synced = disk.Sync(t.Context(), db)
				return synced != nil
			})
			if !errors.Is(synced, cause) {
				t.Errorf("Sync: %v, want %v", synced, cause)
			}
			select {
			case <-disk.Failed():
			default:
				t.Error("Failed() is open")
			}
			time.Sleep(60 * time.Millisecond) // operations that were under way
			base.heal()
			seen := base.trace()
			answersReads(t, db, start)
			state, err := disk.State()
			if state != pebblefs.Failed || !errors.Is(err, cause) {
				t.Errorf("State() = %v, %v", state, err)
			}
			if op, _, _ := strings.Cut(op, " "); !strings.Contains(err.Error(), op) {
				t.Errorf("the error does not name the operation %s: %v", op, err)
			}
			if err := disk.Sync(t.Context(), db); !errors.Is(err, cause) {
				t.Errorf("Sync after the failure: %v", err)
			}
			if err := disk.Close(context.Background(), db); !errors.Is(err, cause) {
				t.Errorf("Close: %v", err)
			}
			time.Sleep(60 * time.Millisecond)
			for _, c := range base.trace()[len(seen):] {
				if c.op != "close" && c.op != "preallocate" {
					t.Errorf("after the failure: %v", c)
				}
			}
			// A restart finds what was synced, even after a power loss.
			_, again := open(t, mem.CrashClone(vfs.CrashCloneCfg{}))
			mustHave(t, again, start)
		})
	}
}

func TestOpenFails(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"mkdir", "lock", "opendir", "create", "write", "sync", "rename"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			base := &faultyFS{FS: newSite(t)}
			base.failOn(op, syscall.EROFS, 0)
			if _, err := pebblefs.New(base).Open(t.Context(), dbPath, options()); !errors.Is(err, syscall.EROFS) {
				t.Fatalf("Open: %v", err)
			}
		})
	}
}

// That the database is in use is an answer, not a fault of the disk.
func TestOpenADatabaseInUse(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	open(t, mem)
	second := pebblefs.New(mem)
	if _, err := second.Open(t.Context(), dbPath, options()); !errors.Is(err, syscall.EAGAIN) {
		t.Errorf("Open: %v", err)
	}
	if state, err := second.State(); state != pebblefs.Running {
		t.Errorf("State() = %v, %v", state, err)
	}
}

// Tables that cannot be read stop the compactions. Level 0 then fills up and
// Pebble stalls the writers, without an error for anybody but its listener.
func TestUnreadableTables(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(p []byte) error{
		"read error": func([]byte) error { return &fs.PathError{Op: "read", Path: "table", Err: syscall.EIO} },
		"corruption": func(p []byte) error { p[len(p)/2] ^= 1; return nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := &faultyFS{FS: newSite(t)}
			disk := pebblefs.New(base)
			var heard atomic.Int64
			opts := options()
			opts.EventListener = &pebble.EventListener{
				BackgroundError: func(error) { heard.Add(1) },
				DataCorruption:  func(pebble.DataCorruptionInfo) {},
			}
			db, err := disk.Open(t.Context(), dbPath, opts)
			if err != nil {
				t.Fatal(err)
			}
			mustCommit(t, db, 1, 2000)
			base.setDamage(damage)
			go func() {
				for n := uint64(2001); commit(db, n, pebble.Sync) == nil; n++ {
				}
			}()
			select {
			case <-disk.Failed():
			case <-time.After(20 * time.Second):
				t.Fatal("the disk does not fail")
			}
			state, cause := disk.State()
			if state != pebblefs.Failed || cause == nil || name == "read error" && !errors.Is(cause, syscall.EIO) {
				t.Errorf("State() = %v, %v", state, cause)
			}
			if err := disk.Sync(t.Context(), db); !errors.Is(err, cause) {
				t.Errorf("Sync: %v", err)
			}
			if err := disk.Close(t.Context(), db); !errors.Is(err, cause) {
				t.Errorf("Close: %v", err)
			}
			waitFor(t, "the caller's listener", func() bool { return heard.Load() > 0 })
		})
	}
}

// Pebble also reports errors that pass, or that do not matter.
func TestBackgroundErrorsThatAreNoFault(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*faultyFS){
		"free space": func(base *faultyFS) { base.setFree(0, syscall.EIO) },
		"too many open files": func(base *faultyFS) {
			var reads atomic.Int64
			base.setDamage(func([]byte) error {
				if reads.Add(1) <= 20 {
					return &fs.PathError{Op: "open", Path: "table", Err: syscall.EMFILE}
				}
				return nil
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := &faultyFS{FS: newSite(t)}
			disk, db := open(t, base)
			mustCommit(t, db, 1, 2000)
			set(base)
			mustCommit(t, db, 2001, 8000)
			if state, err := disk.State(); state != pebblefs.Running {
				t.Errorf("State() = %v, %v", state, err)
			}
			if err := disk.Close(t.Context(), db); err != nil {
				t.Error(err)
			}
		})
	}
}

// These errors answer a question that Pebble asks, and say nothing about the
// disk.
func TestAnswersPassThrough(t *testing.T) {
	t.Parallel()
	disk := pebblefs.New(newSite(t))
	files := disk.FS()
	for _, name := range []string{"site/a", "site/b"} {
		f, err := files.Create(name, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	_, statErr := files.Stat("site/none")
	_, openErr := files.Open("site/none")
	for name, c := range map[string]struct{ got, want error }{
		"Stat":            {statErr, fs.ErrNotExist},
		"Open":            {openErr, fs.ErrNotExist},
		"Remove":          {files.Remove("site/none"), fs.ErrNotExist},
		"Link from none":  {files.Link("site/none", "site/c"), fs.ErrNotExist},
		"Link to another": {files.Link("site/a", "site/b"), fs.ErrExist},
	} {
		if !errors.Is(c.got, c.want) {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}
	if state, err := disk.State(); state != pebblefs.Running {
		t.Errorf("the state is %v: %v", state, err)
	}
}

// A file that takes less than it was given without an error would lose data.
func TestShortWriteIsAFailure(t *testing.T) {
	t.Parallel()
	base := &shortFS{newSite(t)}
	disk := pebblefs.New(base)
	f, err := disk.FS().Create("site/file", "")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = f.Write([]byte("hello")) }()
	<-disk.Failed()
	if _, err := disk.State(); !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("State: %v", err)
	}
}

type shortFS struct{ vfs.FS }

func (s *shortFS) Create(name string, c vfs.DiskWriteCategory) (vfs.File, error) {
	f, err := s.FS.Create(name, c)
	return shortFile{f}, err
}

type shortFile struct{ vfs.File }

func (s shortFile) Write(p []byte) (int, error) { return s.File.Write(p[:1]) }

// Less than 10 MB free is a full disk, though every write succeeds. The
// reading follows the disk also when nothing is written: while the disk is
// full, nothing is filed.
func TestReserve(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	base.setFree(10<<20, nil)
	disk, db := open(t, base)
	if state, err := disk.State(); state != pebblefs.Running || err != nil {
		t.Errorf("with 10 MB free: %v, %v", state, err)
	}
	base.setFree(10<<20-1, nil)
	waitFor(t, "the full state", inState(disk, pebblefs.Full))
	if free, err := disk.Free(); free != 10<<20-1 || err != nil {
		t.Errorf("Free() = %d, %v", free, err)
	}
	if disk.Held() != 0 {
		t.Errorf("Held() = %d", disk.Held())
	}
	// Expiry still writes, flushes and syncs.
	mustCommit(t, db, 1, 2000)
	if err := disk.Sync(t.Context(), db); err != nil {
		t.Errorf("Sync in the reserve: %v", err)
	}
	base.setFree(1<<30, nil)
	waitFor(t, "the normal state", inState(disk, pebblefs.Running))
}

// Preallocating a log takes the size of a memtable at once, and must leave
// the reserve alone.
func TestPreallocationLeavesTheReserve(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	base.setFree(64<<20, nil)
	disk, _ := open(t, base)
	f, err := disk.FS().Create("site/1.log", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		length int64
		want   int
	}{{60 << 20, 0}, {50 << 20, 1}} {
		if err := f.Preallocate(0, c.length); err != nil {
			t.Fatal(err)
		}
		if got := base.count("preallocate 1.log"); got != c.want {
			t.Errorf("%d preallocations after one of %d bytes, want %d", got, c.length, c.want)
		}
	}
}

// If the free space cannot be read, writes decide whether the disk is full.
func TestFreeSpaceUnreadable(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	base.setFree(1, nil)
	disk, db := open(t, base)
	if state, _ := disk.State(); state != pebblefs.Full {
		t.Fatalf("the state is %v with 1 byte free", state)
	}
	base.setFree(0, syscall.EIO)
	waitFor(t, "the normal state", inState(disk, pebblefs.Running))
	if _, err := disk.Free(); !errors.Is(err, syscall.EIO) {
		t.Errorf("Free: %v", err)
	}
	base.failOn("write", syscall.ENOSPC, 0)
	go func() { _ = commit(db, 1, pebble.Sync) }()
	waitFor(t, "the full state", inState(disk, pebblefs.Full))
	base.heal()
	waitFor(t, "the normal state", inState(disk, pebblefs.Running))
}

// A filesystem that does not answer must not stop those that ask for the
// state, nor the writers.
func TestStateDoesNotWaitForTheDisk(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	disk, db := open(t, base)
	release := make(chan struct{})
	defer close(release)
	var asked atomic.Bool
	base.mu.Lock()
	base.usage = func() (uint64, error) { asked.Store(true); <-release; return 0, nil }
	base.mu.Unlock()
	waitFor(t, "a reading that hangs", asked.Load)
	done := make(chan struct{})
	go func() {
		defer close(done)
		mustCommit(t, db, 1, 100)
		_, _ = disk.State()
		_, _ = disk.Free()
		_ = disk.Held()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("waits for the free space")
	}
}

// Pebble changes to a newer format and never back.
func TestNewerFormatIsRefused(t *testing.T) {
	t.Parallel()
	base := newSite(t)
	db, err := pebble.Open(dbPath, &pebble.Options{FS: base, Logger: quiet{}, FormatMajorVersion: pebble.FormatWALSyncChunks})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	faulty := &faultyFS{FS: base}
	_, err = pebblefs.New(faulty).Open(t.Context(), dbPath, options())
	if err == nil || !strings.Contains(err.Error(), "format 20") || !strings.Contains(err.Error(), "up to 19") || !strings.Contains(err.Error(), dbPath) {
		t.Errorf("Open: %v", err)
	}
	if n := len(faulty.trace()); n > 0 && faulty.count("opendir")+faulty.count("close") != n {
		t.Errorf("Open changed the database: %v", faulty.trace())
	}

	// A format that this version of Pebble does not know.
	f, err := base.Create(dbPath+"/marker.format-version.000099.099", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := pebblefs.New(base).Open(t.Context(), dbPath, options()); err == nil || !strings.Contains(err.Error(), "unknown format major version 99") {
		t.Errorf("Open: %v", err)
	}
}

// The database stays at the format in which a power loss can be recovered,
// and Pebble does not sync its tables piece by piece.
func TestDatabaseOptions(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	disk := pebblefs.New(base)
	opts := options()
	opts.FormatMajorVersion = pebble.FormatNewest
	opts.MemTableSize = 8 << 20
	db, err := disk.Open(t.Context(), dbPath, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := db.FormatMajorVersion(); got != pebble.FormatColumnarBlocks {
		t.Errorf("the format is %v", got)
	}
	mustCommit(t, db, 1, 20000)
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := disk.Close(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	tables := base.count("create .sst")
	if syncs := base.count("sync .sst"); tables == 0 || syncs != tables || base.count("syncto") != 0 {
		t.Errorf("%d tables, %d syncs, %d of parts", tables, syncs, base.count("syncto"))
	}
}

// A store cannot finish its work while writes are held. Close leaves it as
// a crash would, and the held writes are not made when there is space again:
// another process may have opened the database by then.
func TestCloseWhileWritesAreHeld(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"write .log", "write .sst"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			mem := newSite(t)
			base := &faultyFS{FS: mem}
			disk, db := open(t, base)
			base.failOn(op, syscall.ENOSPC, 10)
			var acknowledged atomic.Uint64
			go func() {
				for commit(db, acknowledged.Load()+1, pebble.Sync) == nil {
					acknowledged.Add(1)
				}
			}()
			waitFor(t, "a held write", func() bool { return disk.Held() > 0 })
			began := time.Now()
			if err := disk.Close(context.Background(), db); !errors.Is(err, pebblefs.ErrFull) {
				t.Errorf("Close: %v", err)
			}
			if err := disk.Close(context.Background(), db); !errors.Is(err, pebblefs.ErrFull) {
				t.Errorf("the second Close: %v", err)
			}
			if took := time.Since(began); took > time.Second {
				t.Errorf("Close took %v", took)
			}
			time.Sleep(60 * time.Millisecond) // operations that were under way
			base.heal()
			before := len(base.trace())
			time.Sleep(150 * time.Millisecond)
			if after := base.trace()[before:]; len(after) > 0 {
				t.Errorf("after Close: %v", after)
			}
			_, again := open(t, everythingWritten(mem))
			mustHave(t, again, acknowledged.Load())
		})
	}
}

// A sync that never ends, or a flush, must not keep gonn from stopping. The
// files are left as after a kill.
func TestCloseIsGivenUp(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"sync .log", "create .sst"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			mem := newSite(t)
			reached, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			base := &faultyFS{FS: mem, before: func(c call) error {
				if c.is(op) {
					once.Do(func() { close(reached) })
					<-release
				}
				return nil
			}}
			disk, db := open(t, base)
			mustCommit(t, db, 1, 100)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() {
				if op == "create .sst" {
					_ = db.Flush()
				} else {
					_ = disk.Sync(ctx, db)
				}
			}()
			<-reached
			short, cancelShort := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancelShort()
			for range 2 {
				if err := disk.Close(short, db); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("Close: %v", err)
				}
			}
			if err := disk.Sync(t.Context(), db); err == nil {
				t.Error("Sync after Close succeeds")
			}
			before := len(base.trace())
			close(release)
			time.Sleep(100 * time.Millisecond)
			// The operation that hung may still end, and nothing follows it.
			if after := base.trace()[before:]; len(after) > 1 {
				t.Errorf("after Close: %v", after)
			}
			_, again := open(t, everythingWritten(mem))
			mustHave(t, again, 100)
		})
	}
}

// With a context that has ended, Close only stops the writing. It is what is
// left to a caller whose own calls hang.
func TestCloseWithAnEndedContext(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	base := &faultyFS{FS: mem}
	disk, db := open(t, base)
	mustCommit(t, db, 1, 100)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	before := len(base.trace())
	if err := disk.Close(ended, db); !errors.Is(err, context.Canceled) {
		t.Errorf("Close: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	mustHave(t, db, 100) // panics if Pebble has closed the database
	if after := base.trace()[before:]; len(after) > 0 {
		t.Errorf("Close made %v", after)
	}
}

func TestCloseTwice(t *testing.T) {
	t.Parallel()
	disk, db := open(t, newSite(t))
	mustCommit(t, db, 1, 10)
	for range 2 { // Pebble itself panics the second time.
		if err := disk.Close(context.Background(), db); err != nil {
			t.Fatal(err)
		}
	}
}
