package pebblefs_test

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"gonn/internal/pebblefs"
)

// everythingWritten is the disk as a killed process leaves it: what was
// written is there, synced or not.
func everythingWritten(mem *vfs.MemFS) *vfs.MemFS {
	return mem.CrashClone(vfs.CrashCloneCfg{UnsyncedDataPercent: 100, RNG: rand.New(rand.NewPCG(1, 1))})
}

// onlySynced is the disk after a power loss that took all that it could.
func onlySynced(mem *vfs.MemFS) *vfs.MemFS { return mem.CrashClone(vfs.CrashCloneCfg{}) }

// An acknowledged commit is in the log, though the log is synced only when a
// round asks for it.
func TestCommitWritesAndRoundSyncs(t *testing.T) {
	mem := newSite(t)
	base := &faultyFS{FS: mem}
	disk, db := open(t, base)
	for n := uint64(1); n <= 50; n++ {
		mustCommit(t, db, n, n)
		_, killed := open(t, everythingWritten(mem))
		mustHave(t, killed, n)
	}
	if got := base.count("sync .log"); got != 0 {
		t.Errorf("%d syncs of the log without a round", got)
	}
	for round := 1; round <= 3; round++ {
		if err := disk.Sync(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		if got := base.count("sync .log"); got != round {
			t.Errorf("%d syncs of the log after %d rounds", got, round)
		}
		_, cut := open(t, onlySynced(mem))
		mustHave(t, cut, uint64(50*round))
		mustCommit(t, db, uint64(50*round)+1, uint64(50*round)+50)
	}
}

// Pebble changes to a new log whenever a memtable is full. No round reaches
// the old log any more, so it is synced before the new one is there.
func TestClosedLogIsSynced(t *testing.T) {
	mem := newSite(t)
	base := &faultyFS{FS: mem}
	_, db := open(t, base)
	mustCommit(t, db, 1, 5000)
	dirty, logs := map[string]bool{}, 0
	for _, c := range base.trace() {
		switch {
		case c.is("write .log"):
			dirty[c.name] = true
		case c.is("sync .log"):
			delete(dirty, c.name)
		case c.is("create .log"), c.is("rename .log"):
			if logs++; len(dirty) > 0 {
				t.Fatalf("%s is there before %v is synced", c.name, dirty)
			}
		}
	}
	if logs < 10 || base.count("rename .log") == 0 {
		t.Fatalf("only %d logs, %d of them reused", logs, base.count("rename .log"))
	}
}

// The marker names the manifest with which Pebble opens the database. A power
// loss must not leave the new marker without the new manifest, nor none of
// the markers.
func TestMarkerFollowsTheDirectory(t *testing.T) {
	base := &faultyFS{FS: newSite(t)}
	_, db := open(t, base)
	mustCommit(t, db, 1, 5000)
	moves, entries := 0, map[string]bool{} // created, with a directory not synced since
	for _, c := range base.trace() {
		switch {
		case c.is("create marker.manifest"):
			if len(entries) > 0 {
				t.Fatalf("%s is there before %v are certain to be", c.name, entries)
			}
			entries[c.name] = true
			moves++
		case c.is("create MANIFEST"):
			entries[c.name] = true
		case c.is("sync db"):
			clear(entries)
		case c.is("remove marker.manifest"):
			if len(entries) > 0 {
				t.Fatalf("%s is removed before %v is certain to be there", c.name, entries)
			}
		}
	}
	if moves < 10 {
		t.Fatalf("only %d markers", moves)
	}
}

// A round that begins during the sync of an earlier one waits for that sync,
// and a commit that was acknowledged after it needs another.
func TestRoundDuringASync(t *testing.T) {
	mem := newSite(t)
	syncing, release := make(chan struct{}), make(chan struct{})
	var block atomic.Bool
	base := &faultyFS{FS: mem, before: func(c call) error {
		if c.is("sync .log") && block.CompareAndSwap(true, false) {
			close(syncing)
			<-release
		}
		return nil
	}}
	disk, db := open(t, base)
	mustCommit(t, db, 1, 10)
	block.Store(true)
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- disk.Sync(context.Background(), db) }()
	<-syncing
	go func() { second <- disk.Sync(context.Background(), db) }()
	select {
	case err := <-second:
		t.Fatalf("a round finished during the sync before it: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := errors.Join(<-first, <-second); err != nil {
		t.Fatal(err)
	}
	mustCommit(t, db, 11, 11)
	if err := disk.Sync(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	_, cut := open(t, onlySynced(mem))
	mustHave(t, cut, 11)
}

// Rounds, commits and changes of the log overlap in every way. What was
// acknowledged before a round began is on the disk when it ends.
func TestConcurrentRounds(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	disk, db := open(t, mem)
	var acknowledged atomic.Uint64
	stop := make(chan struct{})
	var all sync.WaitGroup
	all.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				mustCommit(t, db, acknowledged.Load()+1, acknowledged.Load()+1)
				acknowledged.Add(1)
			}
		}
	})
	for range 4 {
		all.Go(func() {
			for range 20 {
				covered := acknowledged.Load()
				if err := disk.Sync(context.Background(), db); err != nil {
					t.Error(err)
					return
				}
				cut := pebblefs.New(onlySynced(mem))
				after, err := cut.Open(context.Background(), dbPath, options())
				if err != nil {
					t.Error(err)
					return
				}
				if last, err := check(after); err != nil || last < covered {
					t.Errorf("%d records after a power loss, %d were synced: %v", last, covered, err)
				}
				_ = cut.Close(context.Background(), after)
			}
		})
	}
	finished := make(chan struct{})
	go func() { all.Wait(); close(finished) }()
	time.AfterFunc(time.Second, func() { close(stop) })
	<-finished
}

// A round cannot finish on a full disk. It says so, and leaves at most one
// call behind in Pebble.
func TestRoundOnAFullDisk(t *testing.T) {
	t.Parallel()
	base := &faultyFS{FS: newSite(t)}
	disk, db := open(t, base)
	mustCommit(t, db, 1, 10)
	base.failOn("write .log", syscall.ENOSPC, 1)
	for range 5 {
		if err := disk.Sync(t.Context(), db); !errors.Is(err, pebblefs.ErrFull) {
			t.Fatalf("Sync: %v", err)
		}
	}
	base.heal()
	waitFor(t, "the normal state", inState(disk, pebblefs.Running))
	if err := disk.Sync(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	// The round that gave up may have cost a sync, the others did not.
	if got := base.count("sync .log"); got > 2 {
		t.Errorf("%d syncs of the log", got)
	}
}

// A caller may leave a round behind in Pebble, and then close the database.
// Pebble panics if the round gets there later. So Close waits for it, and the
// database is open until then.
func TestCloseWaitsForAbandonedRounds(t *testing.T) {
	for _, reason := range []string{"canceled", "full"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			syncing, release := make(chan struct{}), make(chan struct{})
			var block atomic.Bool
			base := &faultyFS{FS: newSite(t), before: func(c call) error {
				if c.is("sync .log") && block.CompareAndSwap(true, false) {
					close(syncing)
					<-release
				}
				return nil
			}}
			disk, db := open(t, base)
			mustCommit(t, db, 1, 10)
			block.Store(true)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			round := make(chan error, 1)
			go func() { round <- disk.Sync(ctx, db) }()
			<-syncing
			want := context.Canceled
			if reason == "full" {
				// Another write is held, and space returns before Close.
				want = pebblefs.ErrFull
				base.failOn("create other", syscall.ENOSPC, 0)
				created := make(chan struct{})
				go func() { _, _ = disk.FS().Create("site/other", ""); close(created) }()
				if err := <-round; !errors.Is(err, want) {
					t.Fatalf("Sync: %v", err)
				}
				base.heal()
				<-created
			} else {
				cancel()
				if err := <-round; !errors.Is(err, want) {
					t.Fatalf("Sync: %v", err)
				}
			}
			closed := make(chan error, 1)
			go func() { closed <- disk.Close(context.Background(), db) }()
			time.Sleep(60 * time.Millisecond)
			mustHave(t, db, 10) // panics if the database is closed
			select {
			case err := <-closed:
				t.Fatalf("Close did not wait for the round: %v", err)
			default:
			}
			close(release)
			if err := <-closed; err != nil {
				t.Fatal(err)
			}
			if err := disk.Sync(t.Context(), db); !errors.Is(err, pebble.ErrClosed) {
				t.Errorf("Sync after Close: %v", err)
			}
		})
	}
}

// The same when the context ends at any moment of the round, also before it
// has reached Pebble.
func TestCloseRightAfterACanceledRound(t *testing.T) {
	t.Parallel()
	for range 300 {
		disk, db := open(t, newSite(t))
		mustCommit(t, db, 1, 3)
		ctx, cancel := context.WithCancel(t.Context())
		go cancel()
		if err := disk.Sync(ctx, db); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err := disk.Close(context.Background(), db); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRoundWithAnEndedContext(t *testing.T) {
	base := &faultyFS{FS: newSite(t)}
	disk, db := open(t, base)
	mustCommit(t, db, 1, 3)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := disk.Sync(ctx, db); !errors.Is(err, context.Canceled) {
		t.Errorf("Sync: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if got := base.count("sync .log"); got != 0 {
		t.Errorf("%d syncs of the log", got)
	}
}

// A process is killed and started again, and then the power fails. The log
// of the first process was never synced.
func TestPowerLossAfterAKill(t *testing.T) {
	t.Parallel()
	for seed := range uint64(20) {
		// everythingWritten would count all as synced, so the first process
		// stays, stopped, on the same disk.
		mem := newSite(t)
		shared := unlockedFS{mem}
		first, db := open(t, shared)
		mustCommit(t, db, 1, 300)
		if err := first.Sync(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		mustCommit(t, db, 301, 320+seed*40)
		first.Stop()
		second, db := open(t, shared)
		kept := mustHave(t, db, 320+seed*40)
		mustCommit(t, db, kept+1, kept+100)
		if err := second.Sync(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		mustCommit(t, db, kept+101, kept+150)
		cut := mem.CrashClone(vfs.CrashCloneCfg{UnsyncedDataPercent: 50, RNG: rand.New(rand.NewPCG(seed, 3))})
		_, after := open(t, cut)
		mustHave(t, after, kept+100)
	}
}

// unlockedFS lets a second process open a database whose first one is dead.
type unlockedFS struct{ vfs.FS }

func (u unlockedFS) Lock(name string) (io.Closer, error) { return u.FS.Create(name, "") }
