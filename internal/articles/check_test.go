package articles_test

import (
	"context"
	"errors"
	"testing"

	"gonn/internal/articles"
)

// storeWithTable returns an open store whose articles are in a table, and its
// disk.
func storeWithTable(t *testing.T) (*testDisk, *articles.Store) {
	t.Helper()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	for n := range 1000 { // More than the blocks that are read at the start.
		mustRecord(t, store, testArticle(n, "a"))
	}
	if err := store.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	return disk, openOn(t, disk, articles.Options{}) // This writes the table.
}

func TestCheck(t *testing.T) {
	t.Parallel()
	disk, store := storeWithTable(t)
	reads := disk.reads.Load()
	if err := store.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if disk.reads.Load() == reads {
		t.Error("Check did not read the disk")
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := store.Check(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("Check with an ended context: %v", err)
	}
	if state, err := store.State(); state != articles.Running {
		t.Errorf("State = %v, %v", state, err)
	}

	disk.damaged.Store(true)
	if err := store.Check(t.Context()); !errors.Is(err, articles.ErrDamaged) {
		t.Errorf("Check of a damaged table: %v", err)
	}
	if state, err := store.State(); state != articles.Failed || !permanent(err) {
		t.Errorf("State = %v, %v", state, err)
	}
}

// The sync round is what tells the daemon of damage that a reader found. What
// was filed before is synced all the same.
func TestSyncReportsDamage(t *testing.T) {
	t.Parallel()
	disk, store := storeWithTable(t)
	if err := store.Sync(t.Context()); err != nil || store.Changed() {
		t.Fatalf("Sync: %v, changed %v", err, store.Changed())
	}
	mustRecord(t, store, testArticle(2000, "a"))
	disk.damaged.Store(true)
	if _, err := store.Token(t.Context(), messageID(500)); !permanent(err) {
		t.Fatalf("Token from a damaged table: %v", err)
	}
	if !store.Changed() {
		t.Error("the round has nothing to do")
	}
	syncs := disk.syncs.Load()
	for range 2 {
		if err := store.Sync(t.Context()); !permanent(err) {
			t.Errorf("Sync of a damaged store: %v", err)
		}
	}
	if got := disk.syncs.Load() - syncs; got != 1 {
		t.Errorf("%d syncs of the log, want 1", got)
	}
}
