package articles_test

import (
	"io/fs"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/cockroachdb/pebble/v2/vfs"
)

// testDisk fails on demand. fault, if set, is asked before each operation
// that writes or syncs a log.
type testDisk struct {
	vfs.FS
	fault atomic.Pointer[func(op string) error]
	// before, if set, is called before a file is created, and before each
	// operation on a log.
	before func()
	// syncs counts the syncs of logs, and reads the blocks read from tables.
	syncs, reads atomic.Int64
	// damaged spoils every block that is read from a table.
	damaged atomic.Bool
	// free is the free space in bytes, unlimited if zero.
	free atomic.Uint64
}

func (d *testDisk) GetDiskUsage(string) (vfs.DiskUsage, error) {
	free := d.free.Load()
	if free == 0 {
		free = 1 << 40
	}
	return vfs.DiskUsage{AvailBytes: free, TotalBytes: 1 << 40, UsedBytes: 1<<40 - free}, nil
}

// failOn makes the operation "write", "sync" or "create" fail with err from now on.
func (d *testDisk) failOn(op string, err error) {
	fault := func(current string) error {
		if current == op {
			return &fs.PathError{Op: op, Path: "log", Err: err}
		}
		return nil
	}
	d.fault.Store(&fault)
}

// fill makes the disk full until heal.
func (d *testDisk) fill() { d.failOn("write", syscall.ENOSPC) }
func (d *testDisk) heal() { d.fault.Store(nil) }

func (d *testDisk) do(op string) error {
	if d.before != nil {
		d.before()
	}
	if fault := d.fault.Load(); fault != nil {
		return (*fault)(op)
	}
	return nil
}

func (d *testDisk) Create(name string, category vfs.DiskWriteCategory) (vfs.File, error) {
	if d.before != nil {
		d.before()
	}
	if fault := d.fault.Load(); fault != nil && strings.HasSuffix(name, ".log") {
		if err := (*fault)("create"); err != nil {
			return nil, err
		}
	}
	file, err := d.FS.Create(name, category)
	if err != nil || !strings.HasSuffix(name, ".log") {
		return file, err
	}
	return &testLog{file, d}, nil
}

func (d *testDisk) OpenReadWrite(name string, category vfs.DiskWriteCategory, opts ...vfs.OpenOption) (vfs.File, error) {
	if fault := d.fault.Load(); fault != nil && strings.HasSuffix(name, ".log") {
		if err := (*fault)("create"); err != nil {
			return nil, err
		}
	}
	file, err := d.FS.OpenReadWrite(name, category, opts...)
	if err != nil || !strings.HasSuffix(name, ".log") {
		return file, err
	}
	return &testLog{file, d}, nil
}

func (d *testDisk) Open(name string, opts ...vfs.OpenOption) (vfs.File, error) {
	file, err := d.FS.Open(name, opts...)
	if err != nil || !strings.HasSuffix(name, ".sst") {
		return file, err
	}
	return &testTable{file, d}, nil
}

type testLog struct {
	vfs.File
	disk *testDisk
}

func (f *testLog) Write(p []byte) (int, error) {
	if err := f.disk.do("write"); err != nil {
		return 0, err
	}
	return f.File.Write(p)
}

func (f *testLog) SyncData() error {
	f.disk.syncs.Add(1)
	if err := f.disk.do("sync"); err != nil {
		return err
	}
	return f.File.SyncData()
}

func (f *testLog) Sync() error { return f.SyncData() }

type testTable struct {
	vfs.File
	disk *testDisk
}

func (f *testTable) ReadAt(p []byte, offset int64) (int, error) {
	f.disk.reads.Add(1)
	n, err := f.File.ReadAt(p, offset)
	if f.disk.damaged.Load() && n > 0 {
		p[0] ^= 0xff
	}
	return n, err
}
