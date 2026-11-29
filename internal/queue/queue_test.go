package queue_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gonn/internal/queue"
)

func TestAgeAndNewestFirst(t *testing.T) {
	store := openQueue(t, filepath.Join(t.TempDir(), "peer.sqlite"))
	now := time.Date(2026, 11, 29, 13, 0, 0, 0, time.UTC)
	cutoff := now.Add(-7 * 24 * time.Hour)
	appendEntry(t, store, "<expired@example.net>", cutoff)
	appendEntry(t, store, "<first@example.net>", now.Add(-time.Hour))
	appendEntry(t, store, "<latest@example.net>", now)
	appendEntry(t, store, "<first@example.net>", now.Add(time.Second))

	entries := expectQueue(t, store, cutoff, "<latest@example.net>", "<first@example.net>")
	acked, err := store.Ack(t.Context(), entries[0])
	if err != nil || !acked {
		t.Fatalf("acknowledge latest entry: %t, %v", acked, err)
	}
	if count, err := store.Expire(t.Context(), cutoff, 64); err != nil || count != 1 {
		t.Fatalf("expire oldest entry: %d, %v", count, err)
	}
	expectQueue(t, store, time.Time{}, "<first@example.net>")
	if count, err := store.Purge(t.Context()); err != nil || count != 1 {
		t.Fatalf("purge remaining queue: %d, %v", count, err)
	}
	appendEntry(t, store, "<latest@example.net>", now)
	if acked, err := store.Ack(t.Context(), entries[0]); err != nil || acked {
		t.Fatalf("stale acknowledgement affected a new entry: %t, %v", acked, err)
	}
	expectQueue(t, store, cutoff, "<latest@example.net>")
}

func TestOpenRecoversCompleteWALPrefix(t *testing.T) {
	source := t.TempDir()
	firstPath := filepath.Join(source, "first.sqlite")
	secondPath := filepath.Join(source, "second.sqlite")
	first := openQueue(t, firstPath)
	second := openQueue(t, secondPath)
	now := time.Now()
	appendEntry(t, first, "<first-old@example.net>", now)
	appendEntry(t, first, "<first-new@example.net>", now.Add(time.Second))
	appendEntry(t, first, "<interrupted@example.net>", now.Add(2*time.Second))
	appendEntry(t, second, "<independent@example.net>", now)

	// Copy a real writer's database and WAL without its transient index, as
	// left by a crash. Remove the last bytes of the latest WAL transaction.
	recovered := t.TempDir()
	firstRecovered := filepath.Join(recovered, "first.sqlite")
	secondRecovered := filepath.Join(recovered, "second.sqlite")
	copyQueueFile(t, firstPath, firstRecovered, 0)
	copyQueueFile(t, firstPath+"-wal", firstRecovered+"-wal", 17)
	copyQueueFile(t, secondPath, secondRecovered, 0)
	copyQueueFile(t, secondPath+"-wal", secondRecovered+"-wal", 0)

	first = openQueue(t, firstRecovered)
	second = openQueue(t, secondRecovered)
	expectQueue(t, first, time.Time{}, "<first-new@example.net>", "<first-old@example.net>")
	expectQueue(t, second, time.Time{}, "<independent@example.net>")
	appendEntry(t, first, "<after-recovery@example.net>", now.Add(3*time.Second))
	expectQueue(t, first, time.Time{}, "<after-recovery@example.net>", "<first-new@example.net>", "<first-old@example.net>")
	expectQueue(t, second, time.Time{}, "<independent@example.net>")
}

func openQueue(t *testing.T, path string) *queue.Store {
	t.Helper()
	store, err := queue.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func appendEntry(t *testing.T, store *queue.Store, id string, at time.Time) {
	t.Helper()
	if err := store.Enqueue(t.Context(), id, at, time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func expectQueue(t *testing.T, store *queue.Store, cutoff time.Time, want ...string) []queue.Entry {
	t.Helper()
	entries, err := store.Newest(context.Background(), cutoff, 64)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.MessageID)
	}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("queue contains %v, want %v", ids, want)
	}
	return entries
}

func copyQueueFile(t *testing.T, src, dest string, truncate int) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) <= truncate {
		t.Fatalf("queue file %s has only %d bytes", src, len(data))
	}
	if err := os.WriteFile(dest, data[:len(data)-truncate], 0600); err != nil {
		t.Fatal(err)
	}
}
