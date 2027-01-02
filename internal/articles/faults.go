package articles

import (
	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/disksync"
)

// Faults are calls that a test can put before the store's operations on the
// disk. The daemon sets them only in a gonnfaults build. They work below
// package pebblefs, so the store meets an injected error as one of the disk.
// Zero fields change nothing.
type Faults struct {
	// Write is called before each write to a file. If it returns an error,
	// nothing is written and the write fails with it.
	Write func(file string) error
	// Sync is called before each sync of a file or a directory. The sync
	// waits for it, and fails with the error that it returns. It is also
	// called in a build that does not sync (package disksync).
	Sync func(file string) error
	// Free returns the free space in bytes on the filesystem of path,
	// instead of the filesystem's own answer.
	Free func(path string) (uint64, error)
}

// wrap returns base with the faults before it.
func (f Faults) wrap(base vfs.FS) vfs.FS {
	if f.Write == nil && f.Sync == nil && f.Free == nil {
		return base
	}
	return faultFS{base, f}
}

type faultFS struct {
	vfs.FS
	faults Faults
}

func (f faultFS) Unwrap() vfs.FS { return f.FS }

func (f faultFS) file(name string, base vfs.File, err error) (vfs.File, error) {
	if err != nil {
		return nil, err
	}
	return faultFile{base, name, f.faults}, nil
}

func (f faultFS) Create(name string, category vfs.DiskWriteCategory) (vfs.File, error) {
	base, err := f.FS.Create(name, category)
	return f.file(name, base, err)
}

func (f faultFS) OpenReadWrite(name string, category vfs.DiskWriteCategory, opts ...vfs.OpenOption) (vfs.File, error) {
	base, err := f.FS.OpenReadWrite(name, category, opts...)
	return f.file(name, base, err)
}

func (f faultFS) OpenDir(name string) (vfs.File, error) {
	base, err := f.FS.OpenDir(name)
	return f.file(name, base, err)
}

func (f faultFS) GetDiskUsage(path string) (vfs.DiskUsage, error) {
	if f.faults.Free == nil {
		return f.FS.GetDiskUsage(path)
	}
	free, err := f.faults.Free(path)
	return vfs.DiskUsage{AvailBytes: free}, err
}

type faultFile struct {
	vfs.File
	name   string
	faults Faults
}

// Fd hides the descriptor. Package pebblefs leaves out the syncs of files that
// have one if the build does not sync, and would not call Sync below.
func (f faultFile) Fd() uintptr { return vfs.InvalidFd }

func (f faultFile) write(write func() (int, error)) (int, error) {
	if f.faults.Write != nil {
		if err := f.faults.Write(f.name); err != nil {
			return 0, err
		}
	}
	return write()
}

func (f faultFile) Write(p []byte) (int, error) {
	return f.write(func() (int, error) { return f.File.Write(p) })
}

func (f faultFile) WriteAt(p []byte, offset int64) (int, error) {
	return f.write(func() (int, error) { return f.File.WriteAt(p, offset) })
}

func (f faultFile) sync(sync func() error) error {
	if f.faults.Sync != nil {
		if err := f.faults.Sync(f.name); err != nil {
			return err
		}
	}
	if !disksync.Enabled {
		return nil
	}
	return sync()
}

func (f faultFile) Sync() error     { return f.sync(f.File.Sync) }
func (f faultFile) SyncData() error { return f.sync(f.File.SyncData) }
func (f faultFile) SyncTo(length int64) (full bool, err error) {
	err = f.sync(func() (err error) {
		full, err = f.File.SyncTo(length)
		return err
	})
	return full, err
}
