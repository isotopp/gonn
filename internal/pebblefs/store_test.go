package pebblefs_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// quiet drops Pebble's messages. Pebble calls Fatalf where it would end the
// process, which must never happen here.
type quiet struct{}

func (quiet) Infof(string, ...any)  {}
func (quiet) Errorf(string, ...any) {}
func (quiet) Fatalf(format string, args ...any) {
	panic("Pebble ends the process: " + fmt.Sprintf(format, args...))
}

// options makes Pebble change its log, flush, compact and start a new
// manifest all the time.
func options() *pebble.Options {
	return &pebble.Options{Logger: quiet{}, MemTableSize: 64 << 10, MaxManifestFileSize: 1}
}

const dbPath = "site/db"

// newSite returns a disk in memory with the directory that a site has before
// its first start.
func newSite(t testing.TB) *vfs.MemFS {
	t.Helper()
	mem := vfs.NewCrashableMem()
	if err := mem.MkdirAll("site", 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := mem.OpenDir("")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Sync(); err != nil {
		t.Fatal(err)
	}
	return mem
}

func open(t testing.TB, base vfs.FS) (*pebblefs.Disk, *pebble.DB) {
	t.Helper()
	disk := pebblefs.New(base)
	db, err := disk.Open(t.Context(), dbPath, options())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = disk.Close(context.Background(), db) })
	return disk, db
}

// commit stores record n, in three keys that belong together.
func commit(db *pebble.DB, n uint64, how *pebble.WriteOptions) error {
	batch := db.NewBatch()
	defer batch.Close()
	value := make([]byte, 100) // of random bytes, so that tables do not shrink
	source := rand.New(rand.NewPCG(n, n))
	for i := 0; i+8 <= len(value); i += 8 {
		binary.BigEndian.PutUint64(value[i:], source.Uint64())
	}
	number := binary.BigEndian.AppendUint64(nil, n)
	for _, key := range []string{"a", "b"} {
		if err := batch.Set(append([]byte(key), number...), value, nil); err != nil {
			return err
		}
	}
	if err := batch.Set([]byte("last"), number, nil); err != nil {
		return err
	}
	return batch.Commit(how)
}

func mustCommit(t testing.TB, db *pebble.DB, from, to uint64) {
	t.Helper()
	for n := from; n <= to; n++ {
		if err := commit(db, n, pebble.Sync); err != nil {
			t.Fatal(err)
		}
	}
}

// check returns the number of the last record, after checking that the
// database has that record and all before it, each of them whole. Writing may
// go on meanwhile: an iterator keeps to what there was when it was made.
func check(db *pebble.DB) (uint64, error) {
	if _, closer, err := db.Get([]byte("last")); err == nil {
		_ = closer.Close()
	} else if !errors.Is(err, pebble.ErrNotFound) {
		return 0, err
	}
	it, err := db.NewIter(nil)
	if err != nil {
		return 0, err
	}
	defer it.Close()
	last, count := uint64(0), map[byte]uint64{}
	for it.First(); it.Valid(); it.Next() {
		prefix := it.Key()[0]
		if prefix == 'l' {
			last = binary.BigEndian.Uint64(it.Value())
			continue
		}
		if count[prefix]++; binary.BigEndian.Uint64(it.Key()[1:]) != count[prefix] {
			return 0, fmt.Errorf("record %c%d is missing", prefix, count[prefix])
		}
	}
	if err := it.Error(); err != nil {
		return 0, err
	}
	if count['a'] != last || count['b'] != last {
		return 0, fmt.Errorf("records %v, the last is %d", count, last)
	}
	return last, nil
}

func mustHave(t testing.TB, db *pebble.DB, atLeast uint64) uint64 {
	t.Helper()
	last, err := check(db)
	if err != nil {
		t.Fatal(err)
	}
	if last < atLeast {
		t.Fatalf("the last record is %d, want at least %d", last, atLeast)
	}
	return last
}

func waitFor(t testing.TB, what string, done func() bool) {
	t.Helper()
	for began := time.Now(); !done(); time.Sleep(time.Millisecond) {
		if time.Since(began) > 20*time.Second {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

func inState(disk *pebblefs.Disk, want pebblefs.State) func() bool {
	return func() bool { got, _ := disk.State(); return got == want }
}

// file reads a whole file.
func file(t testing.TB, base vfs.FS, name string) []byte {
	t.Helper()
	f, err := base.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
