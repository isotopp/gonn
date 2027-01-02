package articles_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/articles"
)

func TestDiskStatsRise(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	read := func() articles.DiskStats {
		t.Helper()
		stats := store.DiskStats()
		if stats.SizeErr != nil || stats.CompactionDebtErr != nil {
			t.Fatalf("stats %+v", stats)
		}
		return stats
	}
	empty := read()
	if empty.Flushed != 0 || empty.Compacted != 0 {
		t.Errorf("a new store has %+v", empty)
	}
	for n := range 100 {
		mustRecord(t, store, testArticle(n, "a.group"))
	}
	filed := read()
	if filed.Logged < empty.Logged+100*50 || filed.Size <= empty.Size {
		t.Errorf("filing 100 articles took the store from %+v to %+v", empty, filed)
	}
	if err := store.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The groups' marks and the weeks are in both tables, so this compaction
	// has to merge them.
	for n := range 100 {
		mustRecord(t, store, testArticle(100+n, "a.group"))
	}
	if err := store.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if compacted := read(); compacted.Flushed == 0 || compacted.Compacted == 0 {
		t.Errorf("after two flushes and a compaction: %+v", compacted)
	}
}

// Filing waits while the disk is full. Who asks for the statistics does not.
func TestDiskStatsOnAFullDisk(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	mustRecord(t, store, testArticle(1, "a.group"))
	disk.fill()
	filed := make(chan error, 1)
	go func() { filed <- store.Record(t.Context(), testArticle(2, "a.group"), nil) }()
	waitForState(t, store, articles.Full)
	_ = within(t, "DiskStats", func() error {
		if stats := store.DiskStats(); stats.SizeErr != nil || stats.Size == 0 || stats.Logged == 0 {
			t.Errorf("stats on a full disk: %+v", stats)
		}
		return nil
	})
	disk.heal()
	if err := within(t, "Record", func() error { return <-filed }); err != nil {
		t.Error(err)
	}
}
