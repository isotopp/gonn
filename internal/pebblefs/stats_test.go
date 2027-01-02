package pebblefs_test

import (
	"context"
	"errors"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// What Pebble counts itself is the measure of what the Disk counts.
func TestStatisticsAgreeWithPebble(t *testing.T) {
	t.Parallel()
	disk, db := open(t, newSite(t))
	if got := disk.Written(); got.Flushes != 0 || got.Compactions != 0 {
		t.Fatalf("a new database has written %+v", got)
	}
	logged := disk.Written().Log
	mustCommit(t, db, 1, 2000) // of more than 200 bytes each
	if got := disk.Written().Log - logged; got < 2000*200 || got > 2000*400 {
		t.Errorf("the log took %d bytes for 2000 records", got)
	}
	// Two layers of tables with the same keys, so that a compaction cannot
	// just move them.
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	mustCommit(t, db, 1, 2000)
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := db.Compact(t.Context(), []byte("a"), []byte("z"), false); err != nil {
		t.Fatal(err)
	}

	var flushed, compacted int64
	waitFor(t, "the compactions to end", func() bool { return db.Metrics().Compact.NumInProgress == 0 })
	metrics := db.Metrics()
	for _, level := range metrics.Levels {
		flushed += int64(level.TableBytesFlushed)
		compacted += int64(level.TableBytesCompacted)
	}
	if got := disk.Written(); flushed == 0 || compacted == 0 || got.Flushes != flushed || got.Compactions != compacted {
		t.Errorf("written %+v; Pebble has flushed %d and compacted %d", got, flushed, compacted)
	}

	// Pebble leaves the lock file and the markers out, which have a few bytes.
	waitFor(t, "the size to be what Pebble counts", func() bool {
		size, err := disk.Size()
		if err != nil {
			t.Fatal(err)
		}
		want := int64(db.Metrics().DiskSpaceUsage())
		return want > 0 && size >= want*9/10 && size <= want*11/10
	})
	debt, err := disk.CompactionDebt(db)
	if want := db.Metrics().Compact.EstimatedDebt; err != nil || debt != want {
		t.Errorf("compaction debt %d, %v; want %d", debt, err, want)
	}
}

// holdingFS is a disk that can become slow after the database is open.
type holdingFS struct {
	*faultyFS
	hold atomic.Pointer[func(call)]
}

// Pebble answers no question about its tables while it writes the manifest.
// The statistics must not wait for that.
func TestStatisticsWhileTheManifestIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		hold  func(*holdingFS) (release func())
		state pebblefs.State
	}{
		{"full disk", func(base *holdingFS) func() {
			base.failOn("write MANIFEST", syscall.ENOSPC, 0)
			return base.heal
		}, pebblefs.Full},
		{"failed disk", func(base *holdingFS) func() {
			base.failOn("write MANIFEST", syscall.EIO, 0)
			return nil
		}, pebblefs.Failed},
		{"slow disk", func(base *holdingFS) func() {
			released := make(chan struct{})
			hold := func(c call) {
				if c.is("write MANIFEST") {
					<-released
				}
			}
			base.hold.Store(&hold)
			return func() { close(released) }
		}, pebblefs.Running},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			base := &holdingFS{faultyFS: &faultyFS{FS: newSite(t)}}
			base.before = func(c call) error {
				if hold := base.hold.Load(); hold != nil {
					(*hold)(c)
				}
				return nil
			}
			disk, db := open(t, base)
			mustCommit(t, db, 1, 10)
			release := c.hold(base)
			flushed, err := db.AsyncFlush()
			if err != nil {
				t.Fatal(err)
			}
			if c.state != pebblefs.Running {
				waitFor(t, "the write to be held", inState(disk, c.state))
			}
			waitFor(t, "the question to go unanswered", func() bool {
				_, err := disk.CompactionDebt(db)
				return errors.Is(err, pebblefs.ErrBusy)
			})

			// Later questions do not wait again, however many there are.
			began := time.Now()
			for range 1000 {
				if _, err := disk.CompactionDebt(db); !errors.Is(err, pebblefs.ErrBusy) {
					t.Fatalf("the debt was read while the manifest was held: %v", err)
				}
			}
			if written := disk.Written(); written.Log == 0 || written.Flushes == 0 {
				t.Errorf("written %+v", written)
			}
			if size, err := disk.Size(); err != nil || size == 0 {
				t.Errorf("size %d, %v", size, err)
			}
			if took := time.Since(began); took > 5*time.Second {
				t.Errorf("the statistics took %s while the manifest was held", took)
			}

			if release == nil {
				return
			}
			release()
			<-flushed
			waitFor(t, "the debt to be read again", func() bool {
				_, err := disk.CompactionDebt(db)
				return err == nil
			})
		})
	}
}

func TestStatisticsAfterClose(t *testing.T) {
	t.Parallel()
	disk, db := open(t, newSite(t))
	mustCommit(t, db, 1, 10)
	if err := disk.Close(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := disk.CompactionDebt(db); !errors.Is(err, pebble.ErrClosed) {
		t.Errorf("compaction debt: %v", err)
	}
	if size, err := disk.Size(); err != nil || size == 0 {
		t.Errorf("size %d, %v", size, err)
	}
}

// A question that waits for a held write of the manifest does not keep Close
// from giving up.
func TestCloseWhileAQuestionWaits(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	base := &faultyFS{FS: mem}
	disk, db := open(t, base)
	mustCommit(t, db, 1, 10)
	base.failOn("write MANIFEST", syscall.ENOSPC, 0)
	if _, err := db.AsyncFlush(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the write to be held", inState(disk, pebblefs.Full))
	waitFor(t, "the question to go unanswered", func() bool {
		_, err := disk.CompactionDebt(db)
		return errors.Is(err, pebblefs.ErrBusy)
	})
	began := time.Now()
	if err := disk.Close(context.Background(), db); !errors.Is(err, pebblefs.ErrFull) {
		t.Errorf("Close: %v", err)
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("Close took %v", took)
	}
	_, again := open(t, everythingWritten(mem))
	mustHave(t, again, 10)
}
