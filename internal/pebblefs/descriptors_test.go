package pebblefs_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// fewFiles opens no more files of one kind while cause is set.
type fewFiles struct {
	faultyFS
	kind     string // a category, or "" for all, or "table" for reading one
	cause    atomic.Pointer[syscall.Errno]
	failures atomic.Int64
}

func (f *fewFiles) fails(name, kind string) error {
	if cause := f.cause.Load(); cause != nil && (f.kind == "" || f.kind == kind) {
		f.failures.Add(1)
		return &fs.PathError{Op: "open", Path: name, Err: *cause}
	}
	return nil
}

func (f *fewFiles) Create(name string, c vfs.DiskWriteCategory) (vfs.File, error) {
	if err := f.fails(name, string(c)); err != nil {
		return nil, err
	}
	return f.faultyFS.Create(name, c)
}

func (f *fewFiles) OpenReadWrite(name string, c vfs.DiskWriteCategory, opts ...vfs.OpenOption) (vfs.File, error) {
	if err := f.fails(name, string(c)); err != nil {
		return nil, err
	}
	return f.faultyFS.OpenReadWrite(name, c, opts...)
}

func (f *fewFiles) Open(name string, opts ...vfs.OpenOption) (vfs.File, error) {
	if strings.HasSuffix(name, ".sst") {
		if err := f.fails(name, "table"); err != nil {
			return nil, err
		}
	}
	return f.faultyFS.Open(name, opts...)
}

func (f *fewFiles) OpenDir(name string) (vfs.File, error) {
	if err := f.fails(name, "directory"); err != nil {
		return nil, err
	}
	return f.faultyFS.OpenDir(name)
}

// Without a free descriptor the store is as on a full disk, but says what it
// lacks, and goes on by itself.
func TestTooManyOpenFiles(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"pebble-wal", "pebble-memtable-flush", "pebble-compaction", "pebble-manifest", "directory", "table", ""} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			cause := syscall.EMFILE
			if kind == "" {
				cause = syscall.ENFILE
			}
			base := &fewFiles{faultyFS: faultyFS{FS: newSite(t)}, kind: kind}
			base.setFree(1<<30, nil)
			disk, db := open(t, base)
			mustCommit(t, db, 1, 500)
			base.cause.Store(&cause)
			acknowledged := uint64(500)
			var stop atomic.Bool
			var writing sync.WaitGroup
			writing.Go(func() {
				for !stop.Load() && commit(db, acknowledged+1, pebble.Sync) == nil {
					acknowledged++
				}
			})
			waitFor(t, "the full state, with its cause", func() bool {
				state, err := disk.State()
				return state == pebblefs.Full && errors.Is(err, cause) && !errors.Is(err, syscall.ENOSPC)
			})
			// A round needs only the log. If another file is missing, it may
			// finish before it sees that something is held.
			if err := disk.Sync(t.Context(), db); !errors.Is(err, cause) && (err != nil || kind == "pebble-wal") {
				t.Errorf("Sync: %v", err)
			}
			if n := base.failures.Load(); n > 200 {
				t.Errorf("%d attempts in a moment", n)
			}

			base.cause.Store(nil)
			waitFor(t, "the normal state", inState(disk, pebblefs.Running))
			stop.Store(true)
			writing.Wait()
			mustCommit(t, db, acknowledged+1, acknowledged+2000)
			if err := disk.Close(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			_, again := open(t, base)
			mustHave(t, again, acknowledged+2000)
		})
	}
}

// Close says what it did not wait for.
func TestCloseWithTooManyOpenFiles(t *testing.T) {
	t.Parallel()
	cause := syscall.EMFILE
	base := &fewFiles{faultyFS: faultyFS{FS: newSite(t)}, kind: "pebble-wal"}
	disk, db := open(t, base)
	base.cause.Store(&cause)
	go func() {
		for n := uint64(1); commit(db, n, pebble.Sync) == nil; n++ {
		}
	}()
	waitFor(t, "the full state", inState(disk, pebblefs.Full))
	if err := disk.Close(context.Background(), db); !errors.Is(err, cause) {
		t.Errorf("Close: %v", err)
	}
}

// Once a file is open, this error cannot come from a lack of descriptors.
func TestTheErrorOfAnOpenFileIsAFailure(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"write", "sync", "rename"} {
		base := &faultyFS{FS: newSite(t)}
		disk, db := open(t, base)
		base.failOn(op, syscall.EMFILE, 0)
		go func() {
			for n := uint64(1); commit(db, n, pebble.Sync) == nil; n++ {
			}
		}()
		select {
		case <-disk.Failed():
		case <-time.After(20 * time.Second):
			t.Errorf("%s: the disk does not fail", op)
		}
	}
}
