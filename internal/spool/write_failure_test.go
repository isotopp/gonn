package spool_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spool"
)

// A cycbuff write that fails with an error admissionstate.Classify calls
// permanent marks the buffer failed, as a failed sync does (US-06 of the
// durability epic). Any other write error defers only that article. These
// tests inject the errors through the FileWrite seam.

// failingWrites returns a FileWrite seam that fails every write with the
// errno in fail while it is set, as os.File.WriteAt would, and counts the
// writes that went through.
func failingWrites(fail *atomic.Value, written *atomic.Int64) func(*os.File, []byte, int64) (int, error) {
	return func(file *os.File, p []byte, offset int64) (int, error) {
		if errno, _ := fail.Load().(syscall.Errno); errno != 0 {
			return 0, &os.PathError{Op: "write", Path: file.Name(), Err: errno}
		}
		written.Add(1)
		return file.WriteAt(p, offset)
	}
}

func TestPermanentWriteFailureMarksTheBufferFailed(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EIO, syscall.EROFS} {
		t.Run(errno.Error(), func(t *testing.T) {
			var fail atomic.Value
			fail.Store(syscall.Errno(0))
			var written, kicks, syncs atomic.Int64
			path := filepath.Join(t.TempDir(), "write.cycbuff")
			if err := spool.Create(path, 1<<20); err != nil {
				t.Fatal(err)
			}
			buffer, err := spool.OpenWithOptions(path, spool.Options{
				Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1,
				Kick:      func() { kicks.Add(1) },
				FileSync:  func(file *os.File) error { syncs.Add(1); return file.Sync() },
				FileWrite: failingWrites(&fail, &written),
			})
			if err != nil {
				t.Fatal(err)
			}
			earlier, err := buffer.Store([]byte("stored before the failure"))
			if err != nil {
				t.Fatal(err)
			}
			if err := buffer.Sync(); err != nil {
				t.Fatal(err)
			}
			unsynced, err := buffer.Store([]byte("stored before the failure, not yet synced"))
			if err != nil {
				t.Fatal(err)
			}

			fail.Store(errno)
			if _, err := buffer.Store([]byte("its write fails")); !errors.Is(err, errno) {
				t.Fatalf("Store with a failing write = %v; want %v", err, errno)
			}
			// The owner is asked for a round at once, and the round
			// syncs the buffer to find the failure.
			if kicks.Load() != 1 {
				t.Fatalf("a failed write kicked %d times; want 1", kicks.Load())
			}
			if !buffer.Changed() {
				t.Fatal("a buffer whose write failed reports unchanged, so no round would report it")
			}

			// Lifting the fault does not return the buffer to service.
			fail.Store(syscall.Errno(0))
			before := written.Load()
			if _, err := buffer.Store([]byte("after the failure")); !errors.Is(err, errno) {
				t.Fatalf("Store after a failed write = %v; want the write error", err)
			}
			if written.Load() != before {
				t.Fatal("a failed buffer still wrote an article")
			}

			// The round's sync still syncs what was written before, and
			// reports the failure, once.
			syncsBefore := syncs.Load()
			if err := buffer.Sync(); !errors.Is(err, errno) {
				t.Fatalf("Sync after a failed write = %v; want the write error", err)
			}
			if syncs.Load() != syncsBefore+1 {
				t.Fatalf("Sync after a failed write synced %d times; want once", syncs.Load()-syncsBefore)
			}
			if buffer.Changed() {
				t.Fatal("the buffer still reports changed after the round reported its failure")
			}

			// Readers still retrieve earlier articles.
			for _, token := range []spool.Token{earlier, unsynced} {
				if _, err := buffer.Read(token); err != nil {
					t.Fatalf("Read of an earlier article after a failed write: %v", err)
				}
			}

			// Only a restart returns the buffer to service.
			if err := buffer.Close(); !errors.Is(err, errno) {
				t.Fatalf("Close of a failed buffer = %v; want the write error", err)
			}
			reopened, err := spool.OpenWithOptions(path, spool.Options{Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1, Kick: func() {}})
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			for _, token := range []spool.Token{earlier, unsynced} {
				if _, err := reopened.Read(token); err != nil {
					t.Fatalf("Read of an earlier article after the restart: %v", err)
				}
			}
			if _, err := reopened.Store([]byte("after the restart")); err != nil {
				t.Fatalf("Store after the restart: %v", err)
			}
		})
	}
}

func TestOtherWriteFailuresDeferOnlyThatArticle(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.ENOSPC, syscall.EDQUOT, syscall.EBADF} {
		t.Run(errno.Error(), func(t *testing.T) {
			var fail atomic.Value
			fail.Store(syscall.Errno(0))
			var written, kicks atomic.Int64
			buffer := newRoundBuffer(t, spool.Options{
				Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1,
				Kick:      func() { kicks.Add(1) },
				FileWrite: failingWrites(&fail, &written),
			})
			earlier, err := buffer.Store([]byte("stored before the failure"))
			if err != nil {
				t.Fatal(err)
			}
			if err := buffer.Sync(); err != nil {
				t.Fatal(err)
			}
			fail.Store(errno)
			if _, err := buffer.Store([]byte("its write fails")); !errors.Is(err, errno) {
				t.Fatalf("Store with a failing write = %v; want %v", err, errno)
			}
			if kicks.Load() != 0 || buffer.Changed() {
				t.Fatalf("a %v write kicked %d times, changed %v; want neither", errno, kicks.Load(), buffer.Changed())
			}
			if err := buffer.Sync(); err != nil {
				t.Fatalf("Sync after a %v write = %v; want nil", errno, err)
			}

			fail.Store(syscall.Errno(0))
			article := bytes.Repeat([]byte{'n'}, 100)
			token, err := buffer.Store(article)
			if err != nil {
				t.Fatalf("Store once the fault is lifted: %v", err)
			}
			for _, token := range []spool.Token{earlier, token} {
				if _, err := buffer.Read(token); err != nil {
					t.Fatalf("Read after a %v write: %v", errno, err)
				}
			}
			if err := buffer.Sync(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFailedWriteWithoutKickIsSyncedByTheFlusher(t *testing.T) {
	var fail atomic.Value
	fail.Store(syscall.Errno(0))
	var written, syncs atomic.Int64
	buffer := newRoundBuffer(t, spool.Options{
		Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1,
		FileSync:  func(file *os.File) error { syncs.Add(1); return file.Sync() },
		FileWrite: failingWrites(&fail, &written),
	})
	if _, err := buffer.Store([]byte("stored before the failure")); err != nil {
		t.Fatal(err)
	}
	before := syncs.Load()
	fail.Store(syscall.EIO)
	if _, err := buffer.Store([]byte("its write fails")); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Store with a failing write = %v; want EIO", err)
	}
	waitFor(t, "the flusher to sync after a failed write", func() bool {
		return syncs.Load() > before && !buffer.Changed()
	})
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// A failed sync of the cursor that reserves positions fails the buffer as
// a failed round sync does. The buffer has the round find the failure, so
// that it is reported also on a site with no other writes.
func TestFailedReservationSyncIsReportedToTheRound(t *testing.T) {
	var fail atomic.Bool
	var kicks, syncs atomic.Int64
	path := filepath.Join(t.TempDir(), "reserve.cycbuff")
	if err := spool.Create(path, 1<<20); err != nil {
		t.Fatal(err)
	}
	buffer, err := spool.OpenWithOptions(path, spool.Options{
		Reserve: 4 << 10, SyncInterval: -1, SyncBytes: -1,
		Kick: func() { kicks.Add(1) },
		FileSync: func(file *os.File) error {
			syncs.Add(1)
			if fail.Load() {
				return &os.PathError{Op: "sync", Path: file.Name(), Err: syscall.EIO}
			}
			return file.Sync()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	earlier, err := buffer.Store([]byte("stored before the failure"))
	if err != nil {
		t.Fatal(err)
	}
	if err := buffer.Sync(); err != nil {
		t.Fatal(err)
	}
	if buffer.Changed() || kicks.Load() != 0 {
		t.Fatalf("after a clean sync: changed %v, %d kicks; want unchanged and none", buffer.Changed(), kicks.Load())
	}

	// The article needs more positions than the reservation holds, so
	// its Store writes and syncs the cursor first.
	fail.Store(true)
	if _, err := buffer.Store(bytes.Repeat([]byte("x"), 8<<10)); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Store whose reservation sync fails = %v; want EIO", err)
	}
	if kicks.Load() != 1 {
		t.Fatalf("a failed reservation sync kicked %d times; want 1", kicks.Load())
	}
	if !buffer.Changed() {
		t.Fatal("a buffer whose reservation sync failed reports unchanged, so no round would report it")
	}

	// The buffer refuses appends, also once the disk recovers.
	fail.Store(false)
	if _, err := buffer.Store([]byte("after the failure")); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Store after a failed reservation sync = %v; want the sync error", err)
	}

	// The round's sync returns the failure once and syncs nothing more:
	// the kernel may have dropped the pages it could not write.
	syncsBefore := syncs.Load()
	if err := buffer.Sync(); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Sync after a failed reservation sync = %v; want the sync error", err)
	}
	if syncs.Load() != syncsBefore {
		t.Fatal("Sync after a failed sync synced the file again")
	}
	if buffer.Changed() {
		t.Fatal("the buffer still reports changed after the round reported its failure")
	}
	if kicks.Load() != 1 {
		t.Fatalf("the buffer kicked %d times in all; want 1", kicks.Load())
	}
	if _, err := buffer.Read(earlier); err != nil {
		t.Fatalf("Read of an earlier article after a failed reservation sync: %v", err)
	}
	if err := buffer.Close(); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Close of a failed buffer = %v; want the sync error", err)
	}
}
