package queue_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/queue"
)

func TestRetryEligibilitySurvivesQueueReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retry.sqlite")
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)
	cutoff := now.Add(-time.Hour)
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(t.Context(), `
		CREATE TABLE entries (
		    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
		    message_id TEXT NOT NULL UNIQUE COLLATE BINARY,
		    queued_at INTEGER NOT NULL
		);
		CREATE INDEX entries_by_age ON entries (queued_at, sequence);
		PRAGMA user_version = 1;
		INSERT INTO entries (message_id, queued_at) VALUES ('<old@example.net>', ?);
	`, now.Add(-time.Minute).UnixNano()); err != nil {
		_ = old.Close()
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := queue.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := range 64 {
		appendEntry(t, store, fmt.Sprintf("<future-%02d@example.net>", i), now)
	}
	first, err := store.NewestEligible(t.Context(), cutoff, now, 64)
	if err != nil || len(first) != 64 || first[0].MessageID != "<future-63@example.net>" {
		t.Fatalf("initial eligible entries = %d, %v", len(first), err)
	}
	retryAt := now.Add(time.Minute)
	if err := store.Defer(t.Context(), first, retryAt); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openQueue(t, path)
	eligible, err := reopened.NewestEligible(t.Context(), cutoff, now, 64)
	if err != nil || len(eligible) != 1 || eligible[0].MessageID != "<old@example.net>" {
		t.Fatalf("deferred head blocked older work after reopen: %+v, %v", eligible, err)
	}
	eligible, err = reopened.NewestEligible(t.Context(), cutoff, retryAt, 64)
	if err != nil || len(eligible) != 64 || eligible[0].MessageID != first[0].MessageID {
		t.Fatalf("retry boundary entries = %d, %v", len(eligible), err)
	}
	if acked, err := reopened.Ack(t.Context(), first[0]); err != nil || !acked {
		t.Fatalf("acknowledge first attempt: %v, %v", acked, err)
	}
	appendEntry(t, reopened, first[0].MessageID, now.Add(time.Second))
	if err := reopened.Defer(t.Context(), first[:1], retryAt); err != nil {
		t.Fatal(err)
	}
	eligible, err = reopened.NewestEligible(t.Context(), cutoff, now, 64)
	if err != nil || len(eligible) != 2 || eligible[0].MessageID != first[0].MessageID {
		t.Fatalf("stale retry affected a new queue entry: %+v, %v", eligible, err)
	}
}
