package pebblefs_test

import (
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/cockroachdb/pebble/v2/vfs"
)

// call is one operation on the simulated disk that writes or syncs.
type call struct {
	op   string // the method, in lower case; "write" also for WriteAt
	name string // the base name of the file
}

// is reports whether the call matches a pattern such as "sync .log": the
// operation and a part of the name, both optional.
func (c call) is(pattern string) bool {
	op, name, _ := strings.Cut(pattern, " ")
	return (op == "" || op == c.op) && strings.Contains(c.name, name)
}

// faultyFS is a disk that fails on demand, and notes what reaches it.
type faultyFS struct {
	vfs.FS
	// before, if set, is called before each operation that writes or syncs.
	// It may block. An error it returns is the result of the operation.
	before func(call) error

	mu    sync.Mutex
	fault func(call) error
	part  int // bytes a failing write still writes
	calls []call
	usage func() (uint64, error) // nil: the filesystem below answers
	// damage, if set, is applied to what is read from a table.
	damage func(p []byte) error
}

// failOn makes the operations that match pattern fail with err, and a write
// among them take only part of its data.
func (f *faultyFS) failOn(pattern string, err error, part int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.part = part
	f.fault = func(c call) error {
		if c.is(pattern) {
			return &fs.PathError{Op: c.op, Path: c.name, Err: err}
		}
		return nil
	}
}

func (f *faultyFS) heal() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fault = nil
}

func (f *faultyFS) setFree(free uint64, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usage = func() (uint64, error) { return free, err }
}

func (f *faultyFS) setDamage(damage func(p []byte) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.damage = damage
}

// count returns how many operations matched pattern so far.
func (f *faultyFS) count(pattern string) int {
	n := 0
	for _, c := range f.trace() {
		if c.is(pattern) {
			n++
		}
	}
	return n
}

func (f *faultyFS) trace() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func (f *faultyFS) do(op, name string) (part int, err error) {
	c := call{op, f.FS.PathBase(name)}
	if f.before != nil {
		if err := f.before(c); err != nil {
			return 0, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fault != nil {
		if err := f.fault(c); err != nil {
			return f.part, err
		}
	}
	f.calls = append(f.calls, c)
	return 0, nil
}

func (f *faultyFS) file(op, name string, open func() (vfs.File, error)) (vfs.File, error) {
	if _, err := f.do(op, name); err != nil {
		return nil, err
	}
	file, err := open()
	if err != nil {
		return nil, err
	}
	return &faultyFile{File: file, fs: f, name: name}, nil
}

func (f *faultyFS) Lock(name string) (io.Closer, error) {
	if _, err := f.do("lock", name); err != nil {
		return nil, err
	}
	return f.FS.Lock(name)
}

// Open is for reading, so it is not in the trace.
func (f *faultyFS) Open(name string, opts ...vfs.OpenOption) (vfs.File, error) {
	file, err := f.FS.Open(name, opts...)
	if err != nil || !strings.HasSuffix(name, ".sst") {
		return file, err
	}
	return &damagedFile{File: file, fs: f}, nil
}

func (f *faultyFS) Create(name string, c vfs.DiskWriteCategory) (vfs.File, error) {
	return f.file("create", name, func() (vfs.File, error) { return f.FS.Create(name, c) })
}

func (f *faultyFS) OpenReadWrite(name string, c vfs.DiskWriteCategory, opts ...vfs.OpenOption) (vfs.File, error) {
	return f.file("open", name, func() (vfs.File, error) { return f.FS.OpenReadWrite(name, c, opts...) })
}

func (f *faultyFS) OpenDir(name string) (vfs.File, error) {
	return f.file("opendir", name, func() (vfs.File, error) { return f.FS.OpenDir(name) })
}

func (f *faultyFS) Rename(oldname, newname string) error {
	if _, err := f.do("rename", newname); err != nil {
		return err
	}
	return f.FS.Rename(oldname, newname)
}

func (f *faultyFS) Link(oldname, newname string) error {
	if _, err := f.do("link", newname); err != nil {
		return err
	}
	return f.FS.Link(oldname, newname)
}

func (f *faultyFS) MkdirAll(dir string, perm os.FileMode) error {
	if _, err := f.do("mkdir", dir); err != nil {
		return err
	}
	return f.FS.MkdirAll(dir, perm)
}

func (f *faultyFS) Remove(name string) error {
	if _, err := f.do("remove", name); err != nil {
		return err
	}
	return f.FS.Remove(name)
}

func (f *faultyFS) RemoveAll(name string) error {
	if _, err := f.do("remove", name); err != nil {
		return err
	}
	return f.FS.RemoveAll(name)
}

func (f *faultyFS) GetDiskUsage(path string) (vfs.DiskUsage, error) {
	f.mu.Lock()
	usage := f.usage
	f.mu.Unlock()
	if usage == nil {
		return f.FS.GetDiskUsage(path)
	}
	free, err := usage()
	return vfs.DiskUsage{AvailBytes: free}, err
}

type damagedFile struct {
	vfs.File
	fs *faultyFS
}

func (f *damagedFile) ReadAt(p []byte, offset int64) (int, error) {
	n, err := f.File.ReadAt(p, offset)
	f.fs.mu.Lock()
	damage := f.fs.damage
	f.fs.mu.Unlock()
	if damage != nil {
		if err := damage(p[:n]); err != nil {
			return 0, err
		}
	}
	return n, err
}

type faultyFile struct {
	vfs.File
	fs   *faultyFS
	name string
}

func (f *faultyFile) Write(p []byte) (int, error) {
	part, err := f.fs.do("write", f.name)
	if err == nil {
		return f.File.Write(p)
	}
	n, _ := f.File.Write(p[:min(part, len(p))])
	return n, err
}

func (f *faultyFile) WriteAt(p []byte, offset int64) (int, error) {
	part, err := f.fs.do("write", f.name)
	if err == nil {
		return f.File.WriteAt(p, offset)
	}
	n, _ := f.File.WriteAt(p[:min(part, len(p))], offset)
	return n, err
}

func (f *faultyFile) sync(sync func() error) error {
	if _, err := f.fs.do("sync", f.name); err != nil {
		return err
	}
	return sync()
}

func (f *faultyFile) Sync() error     { return f.sync(f.File.Sync) }
func (f *faultyFile) SyncData() error { return f.sync(f.File.SyncData) }

func (f *faultyFile) SyncTo(length int64) (bool, error) {
	if _, err := f.fs.do("syncto", f.name); err != nil {
		return false, err
	}
	return f.File.SyncTo(length)
}

func (f *faultyFile) Preallocate(offset, length int64) error {
	if _, err := f.fs.do("preallocate", f.name); err != nil {
		return err
	}
	return f.File.Preallocate(offset, length)
}

func (f *faultyFile) Close() error {
	_, err := f.fs.do("close", f.name)
	if closeErr := f.File.Close(); err == nil {
		err = closeErr
	}
	return err
}
