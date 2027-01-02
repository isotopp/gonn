package articles_test

import (
	"context"
	"errors"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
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
