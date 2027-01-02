package pebblefs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/disksync"
)

// diskFS is the filesystem that Pebble sees. It names every method instead
// of embedding the filesystem below, so that a method which a new version of
// Pebble adds is looked at before it compiles.
type diskFS struct {
	base vfs.FS
	disk *Disk
}

// Reading, and what only looks at names, goes straight through.
func (f *diskFS) List(dir string) ([]string, error)      { return f.base.List(dir) }
func (f *diskFS) Stat(name string) (vfs.FileInfo, error) { return f.base.Stat(name) }
func (f *diskFS) PathBase(path string) string            { return f.base.PathBase(path) }
func (f *diskFS) PathJoin(elem ...string) string         { return f.base.PathJoin(elem...) }
func (f *diskFS) PathDir(path string) string             { return f.base.PathDir(path) }
func (f *diskFS) Unwrap() vfs.FS                         { return f.base }

// Open does not wait for a free descriptor, because most files are opened for a
// reader, who should get an answer. But it cannot know whether a compaction
// asks. After other errors Pebble leaves the tables of that compaction alone,
// and does not come back to them while commits wait for it. After this one it
// starts another compaction at once, so the pause is here.
func (f *diskFS) Open(name string, opts ...vfs.OpenOption) (vfs.File, error) {
	file, err := f.base.Open(name, opts...)
	if err != nil && lack("open", err) != nil {
		time.Sleep(retryEvery)
		return nil, &givenUp{err}
	}
	return file, err
}

// GetDiskUsage hides the error from Pebble, which would report it like that
// of a compaction. With ErrUnsupported it goes on with the last value.
func (f *diskFS) GetDiskUsage(name string) (vfs.DiskUsage, error) {
	usage, err := f.base.GetDiskUsage(name)
	if err != nil {
		return usage, vfs.ErrUnsupported
	}
	return usage, nil
}

// Lock creates the lock file, and waits if there is no space for it. Pebble
// returns any other error, and it is not a failure of the disk: usually it
// says that the database is in use.
func (f *diskFS) Lock(name string) (lock io.Closer, answer error) {
	f.disk.try("lock", name, func() error {
		if lock, answer = f.base.Lock(name); vfs.IsNoSpaceError(answer) {
			return answer
		}
		return nil
	})
	return lock, inUse(answer)
}

// inUse marks the error of a lock that another process holds. These numbers
// come from the lock itself. If the file cannot be opened, the error has its
// name.
func inUse(err error) error {
	if err == syscall.EAGAIN || err == syscall.EACCES {
		return fmt.Errorf("%w: %w", ErrInUse, err)
	}
	return err
}

// OpenDir opens a directory to sync it. Pebble does this only when it opens
// a database, and returns the error, also when too many files are open.
func (f *diskFS) OpenDir(name string) (vfs.File, error) {
	base, err := f.base.OpenDir(name)
	if err != nil {
		return nil, err
	}
	opened := f.file(name, base)
	opened.dir = true
	return opened, nil
}

// No error of the following four is an answer that Pebble could use. Even if
// the file or the directory is missing, it ends the process. The exception is
// a table that a compaction creates when the disk is full or too many files
// are open: see compactions.

func (f *diskFS) Create(name string, category vfs.DiskWriteCategory) (vfs.File, error) {
	f.settleMarker(name)
	var base vfs.File
	create := func() (err error) {
		base, err = f.base.Create(name, category)
		return err
	}
	if category == compactionCategory {
		if err := f.disk.waitToCompact(); err != nil {
			return nil, err
		}
		if err := f.disk.tryCompaction("create", name, create); err != nil {
			return nil, err
		}
	} else {
		f.disk.try("create", name, create)
	}
	opened := f.file(name, base)
	opened.compaction = category == compactionCategory
	opened.flush = category == flushCategory
	opened.count = f.disk.counts.of(category)
	return opened, nil
}

func (f *diskFS) OpenReadWrite(name string, category vfs.DiskWriteCategory, opts ...vfs.OpenOption) (vfs.File, error) {
	var base vfs.File
	f.disk.try("open", name, func() (err error) {
		base, err = f.base.OpenReadWrite(name, category, opts...)
		return err
	})
	return f.counted(name, category, base), nil
}

// ReuseForWrite makes an old log the new one. It takes the two steps itself,
// because the method below cannot be repeated if only the first succeeded.
func (f *diskFS) ReuseForWrite(oldname, newname string, category vfs.DiskWriteCategory) (vfs.File, error) {
	if err := f.Rename(oldname, newname); err != nil {
		return nil, err
	}
	return f.OpenReadWrite(newname, category)
}

func (f *diskFS) Rename(oldname, newname string) error {
	f.disk.try("rename", oldname, func() error { return f.base.Rename(oldname, newname) })
	return nil
}

func (f *diskFS) MkdirAll(dir string, perm os.FileMode) error {
	f.disk.try("mkdir", dir, func() error { return f.base.MkdirAll(dir, perm) })
	return nil
}

// Link returns the errors after which Pebble copies the file or gives up on
// a copy of the database. They say nothing about the disk.
func (f *diskFS) Link(oldname, newname string) (answer error) {
	f.disk.try("link", newname, func() error {
		err := f.base.Link(oldname, newname)
		for _, known := range []error{fs.ErrExist, fs.ErrNotExist, fs.ErrPermission, syscall.EXDEV, errors.ErrUnsupported} {
			if errors.Is(err, known) {
				answer = err
				return nil
			}
		}
		return err
	})
	return answer
}

func (f *diskFS) Remove(name string) error {
	if !f.disk.halted() {
		f.settleMarker(name)
	}
	return f.remove(name, f.base.Remove)
}

func (f *diskFS) RemoveAll(name string) error {
	return f.remove(name, f.base.RemoveAll)
}

// settleMarker syncs the directory before a marker is created or removed. The
// name of a marker says which manifest the database has. To change to a new
// manifest, Pebble creates it, creates the new marker, removes the old one,
// and only then syncs the directory. A power loss may keep some of these
// steps and lose those before them. If only the new marker is there, it names
// a missing file, and Pebble refuses to open the database. If only the
// removal of the old one is, there is no marker, and Pebble takes the
// database for a new one: it opens empty, without an error. The usual
// filesystems keep the order, but nothing says that they must. The syncs are rare: one manifest takes
// many thousands of flushes and compactions.
func (f *diskFS) settleMarker(name string) {
	if !strings.HasPrefix(f.base.PathBase(name), "marker.") {
		return
	}
	dir := f.base.PathDir(name)
	var base vfs.File
	f.disk.try("opendir", dir, func() (err error) {
		base, err = f.base.OpenDir(dir)
		return err
	})
	opened := f.file(dir, base)
	opened.dir = true
	_ = opened.Sync()
	_ = opened.Close()
}

// remove is never held, though the sync before the removal of a marker is. Pebble deletes other files on a goroutine of its
// own and goes on if that fails: the file is deleted at the next start. If that
// goroutine were held, deletions would queue up until Pebble waits for the queue with the lock that readers need. And on a full
// disk, deletions are what makes room.
func (f *diskFS) remove(name string, remove func(string) error) error {
	if f.disk.halted() {
		return &fs.PathError{Op: "remove", Path: name, Err: errors.New("the article store no longer writes")}
	}
	err := remove(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !vfs.IsNoSpaceError(err) {
		f.disk.fail("remove", name, err)
	}
	return err
}

// counted is file for one whose writes may have to be counted.
func (f *diskFS) counted(name string, category vfs.DiskWriteCategory, base vfs.File) vfs.File {
	opened := f.file(name, base)
	opened.count = f.disk.counts.of(category)
	return opened
}

func (f *diskFS) file(name string, base vfs.File) *file {
	// A new log owes nothing to the rounds that began before it: the commits
	// they cover are in the logs before it, which were synced when closed.
	return &file{base: base, disk: f.disk, name: name, log: strings.HasSuffix(name, ".log"), rounds: f.disk.rounds.Load()}
}

// file is a file that Pebble writes, or a directory that it syncs. Pebble
// never makes two calls that write or sync the same file at once, so the
// fields need no lock. But a flush and a compaction can sync the directory at
// once, so no sync changes a field of a directory.
type file struct {
	base vfs.File
	disk *Disk
	name string
	log  bool
	dir  bool
	// compaction is set for a table that a compaction writes. Pebble can do
	// without it, so it gets an error when the disk is full.
	compaction bool
	// flush is set for a table that a flush writes.
	flush bool
	size  int64 // written so far
	// unsynced is the end of the file, written since the last sync. It is kept
	// for every file that must be written again if a sync finds no space: the
	// logs, the manifest and other small ones, but not the tables. A round syncs
	// the log about once a second, and Pebble changes to a new one when a memtable
	// is full, so this is no more than that.
	unsynced []byte
	// count, if not nil, adds up the bytes written. See Disk.Written.
	count *atomic.Int64

	// For a log: whether something was written since the last sync, and the
	// number of rounds that had begun when that sync did, or when the file was
	// opened.
	dirty  bool
	rounds int64
}

func (f *file) Read(p []byte) (int, error)                 { return f.base.Read(p) }
func (f *file) ReadAt(p []byte, offset int64) (int, error) { return f.base.ReadAt(p, offset) }
func (f *file) Prefetch(offset, length int64) error        { return f.base.Prefetch(offset, length) }
func (f *file) Fd() uintptr                                { return f.base.Fd() }

// Stat holds on an error, because Pebble ends the process if it cannot learn
// the size of a log that it reuses.
func (f *file) Stat() (info vfs.FileInfo, err error) {
	f.disk.try("stat", f.name, func() error {
		info, err = f.base.Stat()
		return err
	})
	return info, nil
}

func (f *file) Write(p []byte) (int, error) {
	return f.write(p, f.base.Write)
}

// WriteAt is for tables. Pebble writes all other files from start to end, and
// unsynced depends on it.
func (f *file) WriteAt(p []byte, offset int64) (int, error) {
	return f.write(p, func(rest []byte) (int, error) {
		return f.base.WriteAt(rest, offset+int64(len(p)-len(rest)))
	})
}

// write writes all of p. A disk that runs full can take the first part of a
// write, so each attempt goes on with the rest.
func (f *file) write(p []byte, write func([]byte) (int, error)) (int, error) {
	f.dirty = true
	rest := p
	attempt := func() error {
		n, err := write(rest)
		rest = rest[n:]
		if err == nil && len(rest) > 0 {
			err = io.ErrShortWrite
		}
		return err
	}
	if f.compaction {
		if err := f.disk.tryCompaction("write", f.name, attempt); err != nil {
			return len(p) - len(rest), err
		}
	} else {
		f.disk.try("write", f.name, attempt)
	}
	f.size += int64(len(p))
	if !f.isTable() {
		f.unsynced = append(f.unsynced, p...)
	}
	f.disk.wrote(len(p))
	if f.count != nil {
		f.count.Add(int64(len(p)))
	}
	return len(p), nil
}

// Preallocate reserves space for a log, more than the size of a memtable at
// once. It is only for speed, so it is left out when it would eat into the
// space that expiry and compactions need.
//
// Ignoring every error is safe. The call changes neither the content nor the
// size of the file, so nothing is lost if it fails, and Pebble asks for no
// result. A write that then finds no space is held, and if the disk is
// broken, the write or the sync that follows reports it.
func (f *file) Preallocate(offset, length int64) error {
	if free, err := f.disk.Free(); f.disk.halted() || err == nil && free < uint64(length)+reserve {
		return nil
	}
	_ = f.base.Preallocate(offset, length)
	return nil
}

func (f *file) Sync() error {
	return f.syncUnlessSkipped(f.base.Sync)
}

func (f *file) SyncData() error {
	return f.syncUnlessSkipped(f.base.SyncData)
}

// SyncTo may start writing out a part of the file. The false it returns says
// that nothing is certain to be on disk, which allows it to do nothing.
func (f *file) SyncTo(length int64) (full bool, err error) {
	if !f.log {
		err = f.sync(func() (err error) {
			full, err = f.base.SyncTo(length)
			return err
		})
	}
	return full, err
}

// syncUnlessSkipped syncs the file, except a log if no round has begun since
// its last sync began, or since it was created.
//
// That is enough for a round that shares a sync with an earlier one. The
// round covers the commits acknowledged before it began. They were in the
// log by then, and so before that sync. If the sync is still running, Pebble
// calls this only after it, since syncs of one log follow each other.
func (f *file) syncUnlessSkipped(sync func() error) error {
	if !f.log {
		return f.sync(sync)
	}
	rounds := f.disk.rounds.Load() // before the sync, not after it
	if f.rounds == rounds {
		f.disk.enter()
		return nil
	}
	_ = f.sync(sync) // It returns no error for a log.
	f.rounds = rounds
	f.dirty = false
	// A build that leaves out the syncs claims them too, because it must find
	// the same damage.
	if number, ok := logNumber(f.disk.base.PathBase(f.name)); ok {
		f.disk.synced.Store(&claim{uint32(number), f.size})
	}
	return nil
}

func (f *file) isTable() bool {
	return f.compaction || f.flush || strings.HasSuffix(f.name, ".sst")
}

// syncAgain goes on after a sync that found no space, which some filesystems
// say only then. The kernel may have dropped what it could not write, and would
// let a second sync succeed without it. So everything since the last sync that
// succeeded is written again before each attempt.
func (f *file) syncAgain(sync func() error, err error) {
	first := true
	f.disk.try("sync", f.name, func() error {
		if first {
			first = false
			return err
		}
		if len(f.unsynced) == 0 {
			return sync()
		}
		n, err := f.base.WriteAt(f.unsynced, f.size-int64(len(f.unsynced)))
		if err == nil && n < len(f.unsynced) {
			err = io.ErrShortWrite
		}
		if err != nil {
			return err
		}
		return sync()
	})
}

// sync returns only if the sync succeeds, except for a table of a flush or a
// compaction on a full disk. It follows the rules of package
// disksync: the calls that Pebble makes below are the same, and a build that
// does not sync leaves them out. Files in memory, which are there to
// simulate a power loss, have no descriptor and are synced in any build.
func (f *file) sync(sync func() error) error {
	f.disk.enter()
	if !disksync.Enabled && f.base.Fd() != vfs.InvalidFd {
		f.isSynced()
		return nil
	}
	if f.compaction {
		return f.disk.tryCompaction("sync", f.name, sync)
	}
	if err := sync(); err != nil {
		if f.flush && vfs.IsNoSpaceError(err) {
			return f.disk.retryFlush(err)
		}
		if f.dir || f.isTable() || !vfs.IsNoSpaceError(err) {
			f.disk.fail("sync", f.name, err)
			f.disk.holdForGood()
		}
		f.syncAgain(sync, err)
	}
	f.isSynced()
	return nil
}

func (f *file) isSynced() {
	if !f.dir {
		f.unsynced = f.unsynced[:0]
	}
}

// Close makes up for the syncs that were left out of a log, since no later
// round reaches it. Like a write, closing a file can report that data was
// lost.
func (f *file) Close() error {
	if f.log && f.dirty {
		_ = f.sync(f.base.SyncData)
	}
	err := f.base.Close()
	if f.compaction && vfs.IsNoSpaceError(err) {
		return f.disk.compactions.failed(ErrFull, err)
	}
	if err != nil && !errors.Is(err, fs.ErrClosed) {
		f.disk.fail("close", f.name, err)
		f.disk.holdForGood()
	}
	return err
}
