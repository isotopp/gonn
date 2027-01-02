package spamfilter

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
)

// keyOf is a key that looks like a hash.
func keyOf(n uint64) (k key) {
	binary.BigEndian.PutUint64(k[:], n*0x9E3779B97F4A7C15)
	binary.BigEndian.PutUint64(k[8:], n)
	return k
}

// A million invented keys come while floods run and new ones begin. No flood
// loses its place, and the table keeps its size.
func TestInventedKeys(t *testing.T) {
	const invented, floods = 1_000_000, 100
	f := newTable(bodyQuiet, bodyQuiet)
	at := noon
	for i := range uint64(invented) {
		f.add(keyOf(1000+i), at, at)
		if i%100 != 0 {
			continue
		}
		at = at.Add(100 * time.Millisecond)
		// Each flood has an article for every 10,000 invented keys, and they
		// begin one after the other.
		turn := i / 100
		number, round := turn%floods, turn/floods
		if got, _ := f.add(keyOf(number), at, at); got != int(round)+1 {
			t.Fatalf("flood %d has the count %d; want %d", number, got, round+1)
		}
	}
	if keys := f.keys.Load(); keys > MaxKeys || keys < MaxKeys*99/100 {
		t.Errorf("%d keys", keys)
	}
	if evicted, want := f.evicted.Load(), invented+floods-f.keys.Load(); evicted != want {
		t.Errorf("%d evicted; want %d", evicted, want)
	}
}

// A key that was quiet for the quiet time goes first, whatever its count was, and
// that is no loss.
func TestQuietKeysGoFirst(t *testing.T) {
	f := newTable(time.Hour, keepRuns)
	same := func(n uint64) (k key) { // All in one set.
		k[15] = byte(n)
		return k
	}
	for range 50 {
		f.add(same(0), noon, noon)
	}
	later := noon.Add(2 * time.Hour)
	for n := range uint64(ways) {
		later = later.Add(time.Second)
		f.add(same(1+n), later, later)
	}
	if f.evicted.Load() != 0 || f.setOf(same(0)).find(same(0)) != nil {
		t.Errorf("%d evicted", f.evicted.Load())
	}
	f.add(same(1), later, later)
	f.add(same(100), later, later)
	if f.evicted.Load() != 1 || f.setOf(same(0)).find(same(1)) == nil || f.setOf(same(0)).find(same(2)) != nil {
		t.Errorf("%d evicted, and not the one with the lowest count that was quiet longest", f.evicted.Load())
	}
}

// memoryStore is a store that a test can have fail.
type memoryStore struct {
	parts map[string]map[int][]byte
	err   error
	wrote int
}

func (m *memoryStore) SpamCountsKey(context.Context) ([]byte, error) { return make([]byte, 32), nil }

func (m *memoryStore) SpamCounts(_ context.Context, check string, add func([]byte)) error {
	for _, counts := range m.parts[check] {
		add(counts)
	}
	return m.err
}

func (m *memoryStore) ChangeSpamCounts(_ context.Context, check string, changed map[int][]byte) error {
	if m.err != nil {
		return m.err
	}
	if m.parts == nil {
		m.parts = map[string]map[int][]byte{}
	}
	if m.parts[check] == nil {
		m.parts[check] = map[int][]byte{}
	}
	m.wrote += len(changed)
	maps.Copy(m.parts[check], changed)
	return nil
}

func TestRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), metadata.Filename)
	open := func(now time.Time) (*Filter, *metadata.Store) {
		store, err := metadata.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Open(t.Context(), DefaultSettings(), store, now)
		if err != nil {
			t.Fatal(err)
		}
		return f, store
	}
	restart := func(f *Filter, store *metadata.Store, now time.Time) (*Filter, *metadata.Store) {
		if err := f.Save(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		return open(now)
	}
	flood := post{headers: account, body: words, date: noon}
	f, store := open(noon)
	for range 20 {
		f.Check(flood.article(t))
	}
	var stored []byte
	f, store = restart(f, store, noon.Add(time.Minute))
	for check := range f.tables() {
		if err := store.SpamCounts(t.Context(), string(check), func(counts []byte) { stored = append(stored, counts...) }); err != nil {
			t.Fatal(err)
		}
	}
	if len(stored) != 3*placeSize || bytes.Contains(stored, []byte("example")) || bytes.Contains(stored, []byte("joe")) {
		t.Errorf("stored: %q", stored)
	}
	verdict := f.Check(flood.article(t))
	if len(verdict.Hits) != 3 {
		t.Fatalf("after a restart: %+v", verdict.Hits)
	}
	for _, hit := range verdict.Hits {
		if hit.Count != 21 {
			t.Errorf("after a restart: %+v", hit)
		}
	}
	// Quiet keys go, also from the database.
	f, store = restart(f, store, noon.Add(25*time.Hour))
	defer store.Close()
	for _, table := range f.Tables() {
		if table.Keys != 0 {
			t.Errorf("a day later: %+v", table)
		}
		if err := store.SpamCounts(t.Context(), string(table.Check), func([]byte) { t.Errorf("%s has a row", table.Check) }); err != nil {
			t.Fatal(err)
		}
	}
}

// Only what changed is written, and what could not be written comes the next time.
func TestFailedSave(t *testing.T) {
	store := &memoryStore{}
	f, err := Open(t.Context(), only(Body), store, noon)
	if err != nil {
		t.Fatal(err)
	}
	f.send(t, post{body: words, date: noon})
	store.err = errors.New("no space")
	if err := f.Save(t.Context(), noon); !errors.Is(err, store.err) {
		t.Errorf("%v", err)
	}
	store.err = nil
	for range 2 {
		if err := f.Save(t.Context(), noon); err != nil || store.wrote != 1 {
			t.Errorf("%d parts written, %v; want 1", store.wrote, err)
		}
	}
}

// If the counts cannot be read, the filter counts, but writes nothing.
func TestUnreadableCounts(t *testing.T) {
	store := &memoryStore{err: errors.New("broken")}
	f, err := Open(t.Context(), only(Body), store, noon)
	if !errors.Is(err, store.err) {
		t.Fatalf("%v", err)
	}
	store.err = nil
	for range 5 {
		f.send(t, post{body: words, date: noon})
	}
	if got := f.send(t, post{body: words, date: noon}); got != 6 {
		t.Errorf("a count of %d", got)
	}
	if err := f.Save(t.Context(), noon); err != nil || store.wrote != 0 {
		t.Errorf("%d parts written, %v", store.wrote, err)
	}
}

// What is stored may be cut off or from a clock that was wrong.
func TestLoadBrokenCounts(t *testing.T) {
	f := newTable(time.Hour, time.Hour)
	f.add(keyOf(1), noon.Add(1000*time.Hour), noon.Add(1000*time.Hour))
	f.add(keyOf(2), noon, noon)
	g := newTable(time.Hour, time.Hour)
	for _, stored := range f.unsaved(noon) {
		g.load(append(stored, stored[:placeSize-1]...), noon)
	}
	g.load(make([]byte, 3*placeSize), noon)
	if g.keys.Load() != 2 {
		t.Errorf("%d keys", g.keys.Load())
	}
	g.unsaved(noon.Add(2 * time.Hour))
	if g.keys.Load() != 0 {
		t.Errorf("%d keys later", g.keys.Load())
	}
}

func fullTable() *table {
	f := newTable(bodyQuiet, bodyQuiet)
	for i := range uint64(3 * MaxKeys) {
		f.add(keyOf(i), noon, noon)
	}
	return f
}

func BenchmarkAdd(b *testing.B) {
	for name, f := range map[string]*table{"empty": newTable(bodyQuiet, bodyQuiet), "full": fullTable()} {
		b.Run(name, func(b *testing.B) {
			start := uint64(b.N) << 32
			for i := range uint64(b.N) {
				if name == "empty" && i%(MaxKeys/10) == 0 {
					b.StopTimer()
					f = newTable(bodyQuiet, bodyQuiet)
					b.StartTimer()
				}
				f.add(keyOf(start+i), noon, noon)
			}
		})
	}
}

// BenchmarkSave writes a whole table that has changed.
func BenchmarkSave(b *testing.B) {
	store, err := metadata.Open(b.Context(), filepath.Join(b.TempDir(), metadata.Filename))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	f, err := Open(b.Context(), DefaultSettings(), store, noon)
	if err != nil {
		b.Fatal(err)
	}
	f.body = fullTable()
	for b.Loop() {
		for i := range f.body.sets {
			f.body.sets[i].changed = true
		}
		if err := f.Save(b.Context(), noon); err != nil {
			b.Fatal(err)
		}
	}
}
