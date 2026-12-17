package queue_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"gonn/internal/queue"
)

var takeTime = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// fill queues n articles, <0@example.net> first, and returns the store.
func fill(t *testing.T, n int) *queue.Store {
	t.Helper()
	store := openQueue(t, filepath.Join(t.TempDir(), "peer.sqlite"))
	for i := range n {
		appendEntry(t, store, fmt.Sprintf("<%d@example.net>", i), takeTime.Add(time.Duration(i)))
	}
	return store
}

// expectTake takes up to limit entries at the given time and checks which.
func expectTake(t *testing.T, store *queue.Store, now time.Time, limit int, want ...string) []queue.Entry {
	t.Helper()
	entries, err := store.Take(t.Context(), now, time.Time{}, limit)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.MessageID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("took %v, want %v", ids, want)
	}
	return entries
}

func TestTakenEntriesComeBackOnlyWhenReleasedOrDue(t *testing.T) {
	store := fill(t, 5)
	newest := expectTake(t, store, takeTime, 3, "<4@example.net>", "<3@example.net>", "<2@example.net>")
	// The older ones are found behind those that are taken.
	expectTake(t, store, takeTime, 1, "<1@example.net>")

	due := takeTime.Add(2 * time.Second)
	if err := store.Settle(t.Context(), newest[:1]); err != nil {
		t.Fatal(err)
	}
	if err := store.Defer(t.Context(), newest[1:2], due); err != nil {
		t.Fatal(err)
	}
	store.Release(newest[2:])
	expectTake(t, store, due.Add(-1), 10, "<2@example.net>", "<0@example.net>")
	expectTake(t, store, due, 10, "<3@example.net>")
	expectTake(t, store, due, 10)
}

// An entry that vanishes while it is taken, and is queued again, waits until
// the first one is done with.
func TestArticleQueuedAgainWaitsForTheTakenEntry(t *testing.T) {
	store := fill(t, 1)
	taken := expectTake(t, store, takeTime, 1, "<0@example.net>")
	if _, err := store.Purge(t.Context()); err != nil {
		t.Fatal(err)
	}
	appendEntry(t, store, "<0@example.net>", takeTime)
	expectTake(t, store, takeTime, 1)
	if err := store.Settle(t.Context(), taken); err != nil {
		t.Fatal(err)
	}
	expectTake(t, store, takeTime, 1, "<0@example.net>")
}

// After a failed write the caller still has the entries.
func TestEntriesStayTakenAfterAFailedWrite(t *testing.T) {
	store := fill(t, 2)
	taken := expectTake(t, store, takeTime, 2, "<1@example.net>", "<0@example.net>")
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := store.Settle(canceled, taken[:1]); err == nil {
		t.Fatal("settled in a canceled context")
	}
	if err := store.Defer(canceled, taken[1:], takeTime.Add(time.Second)); err == nil {
		t.Fatal("deferred in a canceled context")
	}
	expectTake(t, store, takeTime.Add(time.Second), 2)
	store.Release(taken)
	expectTake(t, store, takeTime, 2, "<1@example.net>", "<0@example.net>")
}

// Many callers take and settle at the same time, so that reads of the queue
// meet commits. Nobody gets an entry that somebody else got.
func TestEachEntryIsTakenOnce(t *testing.T) {
	const n = 500
	store := fill(t, n)
	var mu sync.Mutex
	times := make(map[string]int)
	var callers sync.WaitGroup
	for range 8 {
		callers.Go(func() {
			for {
				entries, err := store.Take(t.Context(), takeTime, time.Time{}, 7)
				if err != nil {
					t.Error(err)
				}
				if len(entries) == 0 {
					return
				}
				mu.Lock()
				for _, entry := range entries {
					times[entry.MessageID]++
				}
				mu.Unlock()
				if err := store.Settle(t.Context(), entries); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	callers.Wait()
	for id, count := range times {
		if count != 1 {
			t.Errorf("%s was taken %d times", id, count)
		}
	}
	if len(times) != n {
		t.Errorf("%d entries were taken, want %d", len(times), n)
	}
}
