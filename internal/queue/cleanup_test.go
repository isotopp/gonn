package queue_test

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPruneMissingDoesNotDeleteReenqueuedInstance(t *testing.T) {
	store := openQueue(t, filepath.Join(t.TempDir(), "peer.sqlite"))
	now := time.Now()
	const replaced = "<replaced@example.net>"
	const stale = "<stale@example.net>"
	appendEntry(t, store, replaced, now)
	appendEntry(t, store, stale, now.Add(time.Second))
	entries := expectQueue(t, store, time.Time{}, stale, replaced)

	removed, err := store.PruneMissing(t.Context(), func(id string) (bool, error) {
		if id == replaced {
			acked, err := store.Ack(t.Context(), entries[1])
			if err != nil || !acked {
				t.Fatalf("acknowledge old instance: %v, %v", acked, err)
			}
			appendEntry(t, store, replaced, now.Add(2*time.Second))
		}
		return false, nil
	})
	if err != nil || removed != 1 {
		t.Fatalf("pruned %d queue entries, error %v; want only the stale entry removed", removed, err)
	}
	expectQueue(t, store, time.Time{}, replaced)
}
