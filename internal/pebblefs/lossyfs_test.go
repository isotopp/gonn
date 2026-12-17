package pebblefs_test

import (
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"path"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/cockroachdb/pebble/v2/vfs"
)

// lossyFS is a disk in memory that loses more than vfs.MemFS when the power
// fails. A MemFS keeps every file whose removal or renaming was not synced.
// Here any change of a directory since its last sync may survive or not,
// whatever becomes of the others, and so may every block of a file.
//
// It has the methods that Pebble uses on this package's behalf. The others
// are those of the nil FS, and panic.
type lossyFS struct {
	vfs.FS

	mu      sync.Mutex
	entries map[string]*lossyNode // by path, what is there now
	durable map[string]*lossyNode // what is certain to be there
	pending []lossyChange         // the way from durable to entries
	locked  map[string]bool
}

type lossyNode struct {
	dir    bool
	data   []byte
	synced []byte
	// dirty are the parts of data that the next sync writes out, as pairs of
	// a first byte and the byte after the last.
	dirty [][2]int
}

// lossyChange is a step that a directory keeps or loses as a whole.
type lossyChange struct {
	removed string
	added   string
	node    *lossyNode
}

// newLossyFS returns a disk with the directory that a site has before its
// first start.
func newLossyFS() *lossyFS {
	entries := map[string]*lossyNode{".": {dir: true}, "site": {dir: true}}
	return &lossyFS{entries: entries, durable: maps.Clone(entries), locked: map[string]bool{}}
}

// afterKill returns the disk as a killed process leaves it. Everything is
// there, and what was not synced can still be lost.
func (f *lossyFS) afterKill() *lossyFS {
	f.mu.Lock()
	defer f.mu.Unlock()
	nodes := map[*lossyNode]*lossyNode{}
	node := func(n *lossyNode) *lossyNode {
		if n != nil && nodes[n] == nil {
			nodes[n] = &lossyNode{n.dir, append([]byte(nil), n.data...), append([]byte(nil), n.synced...), slices.Clone(n.dirty)}
		}
		return nodes[n]
	}
	c := &lossyFS{entries: map[string]*lossyNode{}, durable: map[string]*lossyNode{}, locked: map[string]bool{}}
	for name, n := range f.entries {
		c.entries[name] = node(n)
	}
	for name, n := range f.durable {
		c.durable[name] = node(n)
	}
	for _, p := range f.pending {
		c.pending = append(c.pending, lossyChange{p.removed, p.added, node(p.node)})
	}
	return c
}

// afterPowerLoss returns the disk as a power loss leaves it. Each change that
// was not synced survives with the given chance in percent. If inOrder is
// set, the directories keep the first of their changes and lose the rest, as
// a journal does.
func (f *lossyFS) afterPowerLoss(percent int, inOrder bool, random *rand.Rand) *lossyFS {
	f.mu.Lock()
	defer f.mu.Unlock()
	survives := func() bool { return random.IntN(100) < percent }
	names := maps.Clone(f.durable)
	for i, p := range f.pending {
		if inOrder && i >= len(f.pending)*percent/100 || !inOrder && !survives() {
			continue
		}
		delete(names, p.removed)
		if p.added != "" {
			names[p.added] = p.node
		}
	}
	c := &lossyFS{entries: map[string]*lossyNode{}, locked: map[string]bool{}}
	for name, n := range names {
		if names[path.Dir(name)] == nil {
			continue // its directory is lost
		}
		data := append([]byte(nil), n.synced...)
		const block = 512
		for i := 0; i < len(n.data); i += block {
			if survives() {
				end := min(i+block, len(n.data))
				data = append(data, make([]byte, max(0, end-len(data)))...)
				copy(data[i:], n.data[i:end])
			}
		}
		c.entries[name] = &lossyNode{dir: n.dir, data: data, synced: append([]byte(nil), data...)}
	}
	c.durable = maps.Clone(c.entries)
	return c
}

// change needs mu.
func (f *lossyFS) change(c lossyChange) {
	delete(f.entries, c.removed)
	if c.added != "" {
		f.entries[c.added] = c.node
	}
	f.pending = append(f.pending, c)
}

func (f *lossyFS) Create(name string, _ vfs.DiskWriteCategory) (vfs.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.entries[path.Dir(name)] == nil {
		return nil, &fs.PathError{Op: "create", Path: name, Err: fs.ErrNotExist}
	}
	n := &lossyNode{}
	f.change(lossyChange{added: name, node: n})
	return &lossyFile{fs: f, node: n, name: name}, nil
}

func (f *lossyFS) Open(name string, _ ...vfs.OpenOption) (vfs.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.entries[path.Clean(name)]
	if n == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &lossyFile{fs: f, node: n, name: path.Clean(name)}, nil
}

func (f *lossyFS) OpenReadWrite(name string, _ vfs.DiskWriteCategory, _ ...vfs.OpenOption) (vfs.File, error) {
	return f.Open(name)
}

func (f *lossyFS) OpenDir(name string) (vfs.File, error) { return f.Open(name) }

func (f *lossyFS) Remove(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.entries[name] == nil {
		return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrNotExist}
	}
	f.change(lossyChange{removed: name})
	return nil
}

func (f *lossyFS) Rename(oldname, newname string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.entries[oldname]
	if n == nil {
		return &fs.PathError{Op: "rename", Path: oldname, Err: fs.ErrNotExist}
	}
	f.change(lossyChange{removed: oldname, added: newname, node: n})
	return nil
}

// ReuseForWrite is for Pebble without this package.
func (f *lossyFS) ReuseForWrite(oldname, newname string, _ vfs.DiskWriteCategory) (vfs.File, error) {
	if err := f.Rename(oldname, newname); err != nil {
		return nil, err
	}
	return f.Open(newname)
}

func (f *lossyFS) MkdirAll(name string, _ fs.FileMode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.entries[name] == nil {
		f.change(lossyChange{added: name, node: &lossyNode{dir: true}})
	}
	return nil
}

func (f *lossyFS) Lock(name string) (io.Closer, error) {
	f.mu.Lock()
	inUse := f.locked[name]
	f.locked[name] = true
	f.mu.Unlock()
	if inUse {
		return nil, syscall.EAGAIN
	}
	if _, err := f.Create(name, ""); err != nil {
		return nil, err
	}
	return &lossyLock{f, name}, nil
}

type lossyLock struct {
	fs   *lossyFS
	name string
}

func (l *lossyLock) Close() error {
	l.fs.mu.Lock()
	defer l.fs.mu.Unlock()
	delete(l.fs.locked, l.name)
	return nil
}

func (f *lossyFS) List(dir string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.entries[path.Clean(dir)] == nil {
		return nil, &fs.PathError{Op: "list", Path: dir, Err: fs.ErrNotExist}
	}
	var names []string
	for name := range f.entries {
		if name != "." && path.Dir(name) == path.Clean(dir) {
			names = append(names, path.Base(name))
		}
	}
	return names, nil
}

func (f *lossyFS) Stat(name string) (vfs.FileInfo, error) {
	file, err := f.Open(name)
	if err != nil {
		return nil, err
	}
	return file.Stat()
}

func (f *lossyFS) PathBase(name string) string { return path.Base(name) }
func (f *lossyFS) PathJoin(p ...string) string { return path.Join(p...) }
func (f *lossyFS) PathDir(name string) string  { return path.Dir(name) }
func (f *lossyFS) Unwrap() vfs.FS              { return nil }
func (f *lossyFS) GetDiskUsage(string) (vfs.DiskUsage, error) {
	return vfs.DiskUsage{AvailBytes: 1 << 40}, nil
}

type lossyFile struct {
	vfs.File // nil, see lossyFS

	fs   *lossyFS
	node *lossyNode
	name string
	pos  int
}

func (f *lossyFile) Read(p []byte) (int, error) {
	n, err := f.ReadAt(p, int64(f.pos))
	f.pos += n
	if n > 0 {
		err = nil
	}
	return n, err
}

func (f *lossyFile) ReadAt(p []byte, offset int64) (int, error) {
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	n := copy(p, f.node.data[min(offset, int64(len(f.node.data))):])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (f *lossyFile) Write(p []byte) (int, error) {
	n, err := f.WriteAt(p, int64(f.pos))
	f.pos += n
	return n, err
}

func (f *lossyFile) WriteAt(p []byte, offset int64) (int, error) {
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	begin, n := int(offset), f.node
	end := begin + len(p)
	n.data = append(n.data, make([]byte, max(0, end-len(n.data)))...)
	copy(n.data[begin:], p)
	if last := len(n.dirty) - 1; last >= 0 && n.dirty[last][1] == begin {
		n.dirty[last][1] = end
	} else {
		n.dirty = append(n.dirty, [2]int{begin, end})
	}
	return len(p), nil
}

// failSync does what a kernel may do when it cannot write a file out. The
// content can still be read, but the kernel counts it as written, so later syncs
// succeed without it.
func (f *lossyFS) failSync(base string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for name, n := range f.entries {
		if path.Base(name) == base {
			n.dirty = nil
		}
	}
}

// Sync makes the content of a file certain, or the changes of a directory.
func (f *lossyFile) Sync() error {
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	if !f.node.dir {
		n := f.node
		for _, part := range n.dirty {
			n.synced = append(n.synced, make([]byte, max(0, part[1]-len(n.synced)))...)
			copy(n.synced[part[0]:part[1]], n.data[part[0]:part[1]])
		}
		n.dirty = nil
		return nil
	}
	var rest []lossyChange
	for _, p := range f.fs.pending {
		name := p.added // a rename stays in its directory
		if name == "" {
			name = p.removed
		}
		if path.Dir(name) != f.name {
			rest = append(rest, p)
			continue
		}
		delete(f.fs.durable, p.removed)
		if p.added != "" {
			f.fs.durable[p.added] = p.node
		}
	}
	f.fs.pending = rest
	return nil
}

func (f *lossyFile) SyncData() error                { return f.Sync() }
func (f *lossyFile) SyncTo(int64) (bool, error)     { return false, nil }
func (f *lossyFile) Preallocate(int64, int64) error { return nil }
func (f *lossyFile) Prefetch(int64, int64) error    { return nil }
func (f *lossyFile) Fd() uintptr                    { return vfs.InvalidFd }
func (f *lossyFile) Close() error                   { return nil }

func (f *lossyFile) Stat() (vfs.FileInfo, error) {
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	return lossyInfo{path.Base(f.name), int64(len(f.node.data)), f.node.dir}, nil
}

type lossyInfo struct {
	name string
	size int64
	dir  bool
}

func (i lossyInfo) Name() string           { return i.name }
func (i lossyInfo) Size() int64            { return i.size }
func (i lossyInfo) Mode() fs.FileMode      { return 0o644 }
func (i lossyInfo) ModTime() time.Time     { return time.Time{} }
func (i lossyInfo) IsDir() bool            { return i.dir }
func (i lossyInfo) Sys() any               { return nil }
func (i lossyInfo) DeviceID() vfs.DeviceID { return vfs.DeviceID{} }
