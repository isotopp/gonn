package pebblefs_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// damageOptions keeps one manifest and has a log that holds many records.
func damageOptions() *pebble.Options {
	opts := options()
	opts.MaxManifestFileSize = 1 << 20
	opts.EventListener = &pebble.EventListener{DataCorruption: func(pebble.DataCorruptionInfo) {}}
	return opts
}

// closedDatabase returns a disk with a database that has tables, a manifest
// with several records, and a log that was synced four times.
func closedDatabase(t testing.TB) *vfs.MemFS {
	t.Helper()
	mem := newSite(t)
	next := uint64(1)
	for range 2 {
		disk := pebblefs.New(mem)
		db, err := disk.Open(t.Context(), dbPath, damageOptions())
		if err != nil {
			t.Fatal(err)
		}
		for range 4 {
			mustCommit(t, db, next, next+49)
			next += 50
			if err := disk.Sync(t.Context(), db); err != nil {
				t.Fatal(err)
			}
		}
		if err := disk.Close(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	return mem
}

// content returns the files of the database.
func content(t testing.TB, disk vfs.FS) map[string][]byte {
	t.Helper()
	names, err := disk.List(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		file, err := disk.Open(disk.PathJoin(dbPath, name))
		if err != nil {
			t.Fatal(err)
		}
		if files[name], err = io.ReadAll(file); err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
	}
	return files
}

// last returns the last file whose name has this beginning or this end. The
// highest number is the one in use.
func last(t testing.TB, files map[string][]byte, part string) string {
	t.Helper()
	found := ""
	for name := range files {
		if (strings.HasPrefix(name, part) || strings.HasSuffix(name, part)) && name > found {
			found = name
		}
	}
	if found == "" {
		t.Fatalf("no file %s", part)
	}
	return found
}

func put(t testing.TB, disk vfs.FS, name string, data []byte) {
	t.Helper()
	file, err := disk.Create(disk.PathJoin(dbPath, name), vfs.WriteCategoryUnspecified)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func flip(data []byte, at int) []byte {
	data = bytes.Clone(data)
	data[at] ^= 0x55
	return data
}

func unchanged(t testing.TB, disk vfs.FS, before map[string][]byte) {
	t.Helper()
	after := content(t, disk)
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s is new", name)
		}
	}
	for name, data := range before {
		if now, ok := after[name]; !ok || !bytes.Equal(now, data) {
			t.Errorf("%s has changed or is gone", name)
		}
	}
}

func verify(t testing.TB, disk vfs.FS) error {
	t.Helper()
	return pebblefs.Verify(t.Context(), disk, dbPath, damageOptions())
}

// synced returns an offset in the log up to which it was synced: the first
// sync note comes after it.
func synced(log []byte) int { return bytes.Index(log, []byte("gonn synced")) - 100 }

func TestDamagedFiles(t *testing.T) {
	t.Parallel()
	mem := closedDatabase(t)
	sound := content(t, mem)
	if err := verify(t, mem); err != nil {
		t.Fatal(err)
	}
	unchanged(t, mem, sound)
	for _, c := range []struct {
		name, file string
		damage     func(data []byte) []byte // nil: the file is removed
		// opens is set if only Verify finds it.
		opens bool
	}{
		{"a block of a table", ".sst", func(d []byte) []byte { return flip(d, len(d)/2) }, true},
		{"the end of a table", ".sst", func(d []byte) []byte { return flip(d, len(d)-1) }, true},
		{"the last block of a table is zero", ".sst", func(d []byte) []byte { clear(d[len(d)-4096:]); return d }, true},
		{"a table is cut off", ".sst", func(d []byte) []byte { return d[:len(d)/2] }, false},
		{"a table is missing", ".sst", nil, false},
		{"a record of the log", ".log", func(d []byte) []byte { return flip(d, synced(d)/2) }, false},
		{"the start of the log", ".log", func(d []byte) []byte { return flip(d, 4) }, false},
		{"zeros in the log", ".log", func(d []byte) []byte { clear(d[1024:1536]); return d }, false},
		{"the first record of the manifest", "MANIFEST", func(d []byte) []byte { return flip(d, 20) }, false},
		{"a later record of the manifest", "MANIFEST", func(d []byte) []byte { return flip(d, 2*len(d)/3) }, false},
		{"the length of a manifest record", "MANIFEST", func(d []byte) []byte { return flip(d, 4) }, false},
		{"an empty manifest", "MANIFEST", func([]byte) []byte { return nil }, false},
		{"the manifest is missing", "MANIFEST", nil, false},
		{"the marker is missing", "marker.manifest", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			disk := everythingWritten(mem)
			name := last(t, sound, c.file)
			if c.damage == nil {
				if err := disk.Remove(disk.PathJoin(dbPath, name)); err != nil {
					t.Fatal(err)
				}
			} else {
				put(t, disk, name, c.damage(bytes.Clone(sound[name])))
			}
			before := content(t, disk)
			err := verify(t, disk)
			t.Log(err)
			if err == nil {
				t.Error("Verify finds nothing")
			}
			// Of a table with the wrong size Pebble gives a plain error.
			if c.file != ".sst" && !errors.Is(err, pebblefs.ErrDamaged) {
				t.Errorf("Verify: %v", err)
			}
			unchanged(t, disk, before)
			if c.opens {
				return
			}
			if _, err := pebblefs.New(disk).Open(t.Context(), dbPath, damageOptions()); err == nil {
				t.Error("the database opens")
			}
			unchanged(t, disk, before)
		})
	}
}

// Every byte of a table counts, but for those of the footer that mean nothing.
// This looks at some of them.
func TestDamageAnywhereInATable(t *testing.T) {
	t.Parallel()
	mem := closedDatabase(t)
	name := last(t, content(t, mem), ".sst")
	table := content(t, mem)[name]
	const footer = 53
	for at := 0; at < len(table)-footer; at += 2111 {
		put(t, mem, name, flip(table, at))
		if err := verify(t, mem); !errors.Is(err, pebblefs.ErrDamaged) {
			t.Errorf("byte %d of %d: %v", at, len(table), err)
		}
	}
}

// What a kill or a power loss leaves at the end of a log is no damage. The
// database opens with all that was synced. TestPowerLoss has more of this.
func TestTornLogIsNoDamage(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	disk, db := open(t, mem)
	mustCommit(t, db, 1, 50)
	if err := disk.Sync(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	mustCommit(t, db, 51, 60)
	killed := everythingWritten(mem)
	name := last(t, content(t, killed), ".log")
	log := content(t, killed)[name]
	for what, torn := range map[string][]byte{
		"cut off":             log[:len(log)-10],
		"a hole near the end": flip(log, len(log)-1000), // in a record, with others after it
		"zeros at the end":    append(bytes.Clone(log), make([]byte, 5000)...),
	} {
		after := everythingWritten(killed)
		put(t, after, name, torn)
		if err := verify(t, after); err != nil {
			t.Errorf("%s: %v", what, err)
		}
		_, again := open(t, after)
		mustHave(t, again, 50)
	}
}

// While a memtable waits to be written out, two logs are needed. The first was
// closed, so it must be whole, also after its last sync round.
func TestDamageInAnOlderLog(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	release := make(chan struct{})
	base := &faultyFS{FS: mem, before: func(c call) error {
		if c.is("create .sst") {
			<-release
		}
		return nil
	}}
	_, db := open(t, base)
	defer close(release)
	for n := uint64(1); base.count("create .log") < 2; n++ {
		mustCommit(t, db, n, n)
	}
	killed := everythingWritten(mem)
	files := content(t, killed)
	var logs []string
	for name := range files {
		if strings.HasSuffix(name, ".log") {
			logs = append(logs, name)
		}
	}
	slices.Sort(logs)
	first := files[logs[0]]
	if err := verify(t, everythingWritten(killed)); err != nil {
		t.Fatal(err)
	}
	put(t, killed, logs[0], flip(first, len(first)-100))
	before := content(t, killed)
	if err := verify(t, killed); !errors.Is(err, pebblefs.ErrDamaged) {
		t.Errorf("Verify: %v", err)
	}
	if _, err := pebblefs.New(killed).Open(t.Context(), dbPath, options()); !errors.Is(err, pebblefs.ErrDamaged) {
		t.Errorf("Open: %v", err)
	}
	unchanged(t, killed, before)
}

func TestVerifyWithoutADatabase(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	if err := verify(t, mem); err != nil {
		t.Errorf("no directory: %v", err)
	}
	if _, err := mem.Stat(dbPath); err == nil {
		t.Error("Verify makes the directory")
	}
	if err := mem.MkdirAll(dbPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, mem); err != nil {
		t.Errorf("an empty directory: %v", err)
	}
}

func TestVerifyADatabaseInUse(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	open(t, mem)
	if err := verify(t, mem); !errors.Is(err, pebblefs.ErrInUse) {
		t.Errorf("Verify: %v", err)
	}
}

// Compactions replace tables while they are verified. A table that is gone is
// damage only if the database still needs it.
func TestVerifyTablesWhileTheyChange(t *testing.T) {
	t.Parallel()
	mem := closedDatabase(t)
	var tables []uint64
	now := func() ([]uint64, error) { return append(tables, 999), nil }
	if err := pebblefs.VerifyTables(t.Context(), mem, dbPath, damageOptions(), now); !errors.Is(err, pebblefs.ErrDamaged) {
		t.Errorf("a table that is missing: %v", err)
	}
	calls := 0
	now = func() ([]uint64, error) {
		if calls++; calls > 1 {
			return nil, nil
		}
		return []uint64{999}, nil
	}
	if err := pebblefs.VerifyTables(t.Context(), mem, dbPath, damageOptions(), now); err != nil {
		t.Errorf("a table that was replaced: %v", err)
	}
}

func TestVerifyStops(t *testing.T) {
	t.Parallel()
	mem := closedDatabase(t)
	ctx, cancel := context.WithCancel(t.Context())
	base := &faultyFS{FS: mem}
	base.setDamage(func([]byte) error { cancel(); return nil }) // during the first read
	if err := pebblefs.Verify(ctx, base, dbPath, damageOptions()); !errors.Is(err, context.Canceled) {
		t.Errorf("Verify: %v", err)
	}
}

// Pebble writes the note that follows a sync together with the next record. If
// there is no space by then, that round gives up, and Close does too.
func TestNoteWithoutSpace(t *testing.T) {
	t.Parallel()
	mem := newSite(t)
	base := &faultyFS{FS: mem}
	var armed, synced atomic.Bool
	base.before = func(c call) error {
		switch {
		case !armed.Load():
		case c.is("sync .log"):
			synced.Store(true)
		case c.is("write .log") && synced.Load():
			return syscall.ENOSPC
		}
		return nil
	}
	disk, db := open(t, base)
	mustCommit(t, db, 1, 10)
	armed.Store(true)
	began := time.Now()
	if err := disk.Sync(t.Context(), db); err != nil {
		t.Errorf("the round: %v", err)
	}
	if err := disk.Sync(t.Context(), db); !errors.Is(err, pebblefs.ErrFull) {
		t.Errorf("the next round: %v", err)
	}
	if err := disk.Close(context.Background(), db); !errors.Is(err, pebblefs.ErrFull) {
		t.Errorf("Close: %v", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("that took %v", took)
	}
	_, again := open(t, everythingWritten(mem))
	mustHave(t, again, 10)
}

// The log of a quiet site can have a single note of how far it was synced.
// Damage is found wherever in a block of 32 KiB that note is, also when the end
// of the block cuts it in two.
func TestDamageIsFoundWhereverTheClaimIs(t *testing.T) {
	t.Parallel()
	const block = 32 << 10
	for before := block - 300; before < block; before++ {
		mem := newSite(t)
		big := options()
		big.MemTableSize = 1 << 20 // Else the record goes to a table at once.
		disk := pebblefs.New(mem)
		db, err := disk.Open(t.Context(), dbPath, big)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Set([]byte("a"), make([]byte, before), pebble.Sync); err != nil {
			t.Fatal(err)
		}
		if err := disk.Sync(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		if err := disk.Close(context.Background(), db); err != nil {
			t.Fatal(err)
		}
		names, err := mem.List(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if mem.PathBase(name)[0] != '0' {
				continue
			}
			f, err := mem.OpenReadWrite(mem.PathJoin(dbPath, name), vfs.WriteCategoryUnspecified)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteAt([]byte("damage"), 1000); err != nil {
				t.Fatal(err)
			}
			_ = f.Close()
		}
		again := pebblefs.New(mem)
		if db, err := again.Open(t.Context(), dbPath, options()); !errors.Is(err, pebblefs.ErrDamaged) {
			t.Errorf("%d bytes before the claim: Open: %v", before, err)
			if err == nil {
				_ = again.Close(context.Background(), db)
			}
		}
	}
}
