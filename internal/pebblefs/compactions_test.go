package pebblefs_test

import (
	"context"
	"errors"
	"io/fs"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// tightDisk has space for everything but the tables that compactions write, or
// those of flushes.
type tightDisk struct {
	faultyFS
	flushes  bool
	noSpace  atomic.Pointer[string] // the operation that finds none
	failures atomic.Int64

	tablesMu sync.Mutex
	tables   map[string]bool // what compactions could not finish
}

func (d *tightDisk) fails(op, name string) error {
	if failing := d.noSpace.Load(); failing != nil && *failing == op {
		d.failures.Add(1)
		d.tablesMu.Lock()
		d.tables[name] = true
		d.tablesMu.Unlock()
		return &fs.PathError{Op: op, Path: "table", Err: syscall.ENOSPC}
	}
	return nil
}

func (d *tightDisk) Create(name string, c vfs.DiskWriteCategory) (vfs.File, error) {
	want := vfs.DiskWriteCategory("pebble-compaction")
	if d.flushes {
		want = "pebble-memtable-flush"
	}
	if c != want {
		return d.faultyFS.Create(name, c)
	}
	if err := d.fails("create", name); err != nil {
		return nil, err
	}
	file, err := d.faultyFS.Create(name, c)
	if err != nil {
		return nil, err
	}
	return &tightTable{file, d, name}, nil
}

// left returns how many of the tables are still there.
func (d *tightDisk) left() int {
	d.tablesMu.Lock()
	defer d.tablesMu.Unlock()
	n := 0
	for name := range d.tables {
		if _, err := d.Stat(name); err == nil {
			n++
		}
	}
	return n
}

type tightTable struct {
	vfs.File
	disk *tightDisk
	name string
}

func (f *tightTable) Write(p []byte) (int, error) {
	if err := f.disk.fails("write", f.name); err != nil {
		n, _ := f.File.Write(p[:len(p)/2])
		return n, err
	}
	return f.File.Write(p)
}

func (f *tightTable) Sync() error {
	if err := f.disk.fails("sync", f.name); err != nil {
		return err
	}
	return f.File.Sync()
}

func (f *tightTable) SyncData() error {
	if err := f.disk.fails("sync", f.name); err != nil {
		return err
	}
	return f.File.SyncData()
}

// starve commits until Pebble lets no commit through any more, because its
// compactions find no space. It returns the number of acknowledged records,
// and a function that ends the commits.
func starve(t *testing.T, op string) (*tightDisk, *pebblefs.Disk, *pebble.DB, *atomic.Uint64, func()) {
	t.Helper()
	base := &tightDisk{faultyFS: faultyFS{FS: newSite(t)}, tables: map[string]bool{}}
	base.setFree(1<<30, nil)
	disk, db := open(t, base)
	mustCommit(t, db, 1, 2000)
	base.noSpace.Store(&op)
	var writing sync.WaitGroup
	var stop atomic.Bool
	acknowledged := &atomic.Uint64{}
	acknowledged.Store(2000)
	writing.Go(func() {
		for !stop.Load() && commit(db, acknowledged.Load()+1, pebble.Sync) == nil {
			acknowledged.Add(1)
		}
	})
	waitFor(t, "a commit that waits for a compaction", func() bool { return disk.Held() > 0 })
	return base, disk, db, acknowledged, func() { stop.Store(true); writing.Wait() }
}

// A compaction that finds no space gives back what it has taken, and is tried
// again now and then. Writing goes on until Pebble makes it wait. Then the
// disk counts as full, until there is space.
func TestCompactionWithoutSpace(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"create", "write", "sync"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			base, disk, db, acknowledged, stop := starve(t, op)
			waitFor(t, "another attempt", func() bool { return base.failures.Load() > 1 })
			// Each attempt can write as much as is free, so they must be rare.
			if n := base.failures.Load(); n > 4 {
				t.Errorf("%d attempts in a moment", n)
			}
			// A commit may wait only for a moment at first, for a flush.
			waitFor(t, "the full state", func() bool {
				state, err := disk.State()
				return state == pebblefs.Full && errors.Is(err, syscall.ENOSPC)
			})
			waitFor(t, "a round that gives up", func() bool {
				return errors.Is(disk.Sync(t.Context(), db), pebblefs.ErrFull)
			})
			waitFor(t, "the deletion of the tables", func() bool { return base.left() == 0 })
			answersReads(t, db, 2000)

			// Not after every pause, which is longer by now, but at once.
			base.noSpace.Store(nil)
			base.setFree(2<<30, nil)
			began := time.Now()
			waiting := acknowledged.Load()
			waitFor(t, "the normal state", inState(disk, pebblefs.Running))
			waitFor(t, "writing again", func() bool { return acknowledged.Load() > waiting+1000 })
			t.Logf("%d attempts; %v after there was space, writing went on", base.failures.Load(), time.Since(began))
			stop()
			if err := disk.Close(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			_, again := open(t, base)
			mustHave(t, again, acknowledged.Load())
		})
	}
}

// Some filesystems find room for data only when it is synced. A flush that then
// fails is repeated with a new table, and nothing is lost.
func TestFlushWithoutSpaceForTheSync(t *testing.T) {
	t.Parallel()
	for _, heals := range []bool{true, false} {
		base := &tightDisk{faultyFS: faultyFS{FS: newSite(t)}, flushes: true, tables: map[string]bool{}}
		disk, db := open(t, base)
		mustCommit(t, db, 1, 100)
		op := "sync"
		base.noSpace.Store(&op)
		if _, err := db.AsyncFlush(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "another attempt", func() bool { return base.failures.Load() > 1 })
		if state, err := disk.State(); state != pebblefs.Full || !errors.Is(err, syscall.ENOSPC) {
			t.Errorf("State() = %v, %v", state, err)
		}
		answersReads(t, db, 100)
		if heals {
			base.noSpace.Store(nil)
			waitFor(t, "the normal state", inState(disk, pebblefs.Running))
			waitFor(t, "the deletion of the tables", func() bool { return base.left() == 0 })
			mustCommit(t, db, 101, 200)
			if err := disk.Close(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			_, again := open(t, base)
			mustHave(t, again, 200)
			continue
		}
		began := time.Now()
		if err := disk.Close(context.Background(), db); !errors.Is(err, pebblefs.ErrFull) {
			t.Errorf("Close: %v", err)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("Close took %v", took)
		}
	}
}

// Close does not wait for the next attempt.
func TestCloseWhileACompactionWaits(t *testing.T) {
	t.Parallel()
	base := &tightDisk{faultyFS: faultyFS{FS: newSite(t)}, tables: map[string]bool{}}
	disk, db := open(t, base)
	op := "write"
	base.noSpace.Store(&op)
	last := uint64(0)
	for base.failures.Load() == 0 {
		last++
		mustCommit(t, db, last, last)
	}
	began := time.Now()
	if err := disk.Close(context.Background(), db); err != nil {
		t.Errorf("Close: %v", err)
	}
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Errorf("Close took %v", took)
	}
	base.noSpace.Store(nil)
	_, again := open(t, base)
	mustHave(t, again, last)
}

// The full state ends only when clearly more than the reserve is free.
func TestFullStateHasAMargin(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	base.setFree(15<<20, nil)
	disk, _ := open(t, base)
	expect := func(free uint64, want pebblefs.State) {
		t.Helper()
		base.setFree(free, nil)
		waitFor(t, "the reading", func() bool { got, _ := disk.Free(); return got == free })
		if state, _ := disk.State(); state != want {
			t.Errorf("with %d bytes free: %v, want %v", free, state, want)
		}
	}
	expect(10<<20, pebblefs.Running)
	expect(10<<20-1, pebblefs.Full)
	expect(20<<20-1, pebblefs.Full)
	expect(20<<20, pebblefs.Running)
	expect(20<<20-1, pebblefs.Running)
}
