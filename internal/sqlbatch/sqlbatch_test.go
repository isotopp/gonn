package sqlbatch_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"

	"gonn/internal/sqlbatch"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	uri := url.URL{Scheme: "file", Path: filepath.Join(t.TempDir(), "batch.sqlite")}
	uri.RawQuery = url.Values{"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)"}}.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE items (name TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	return db
}

func count(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM items").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFailedItemRollsBackOnlyItself(t *testing.T) {
	db := openDB(t)
	names := []string{"a", "b", "a", "c"}
	errs := sqlbatch.InTransaction(db, len(names), func(ctx context.Context, tx *sql.Tx, i int) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO items (name) VALUES (?)", names[i]); err != nil {
			return err
		}
		if names[i] == "c" {
			// A second statement after the failure still lands.
			_, err := tx.ExecContext(ctx, "INSERT INTO items (name) VALUES ('d')")
			return err
		}
		return nil
	})
	for i, want := range []bool{false, false, true, false} {
		if (errs[i] != nil) != want {
			t.Fatalf("item %d error = %v, want failure %v", i, errs[i], want)
		}
	}
	if got := count(t, db); got != 4 {
		t.Fatalf("committed %d rows, want a, b, c, d", got)
	}
}

func TestPartialItemIsUndone(t *testing.T) {
	db := openDB(t)
	errs := sqlbatch.InTransaction(db, 2, func(ctx context.Context, tx *sql.Tx, i int) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO items (name) VALUES (?)", fmt.Sprint(i)); err != nil {
			return err
		}
		if i == 1 {
			return errors.New("callback refused after writing")
		}
		return nil
	})
	if errs[0] != nil || errs[1] == nil {
		t.Fatalf("errors = %v", errs)
	}
	if got := count(t, db); got != 1 {
		t.Fatalf("committed %d rows, want only the first item", got)
	}
}

func TestConcurrentSubmissionsShareTransactions(t *testing.T) {
	db := openDB(t)
	var mu sync.Mutex
	var batches []int
	batcher := sqlbatch.New(64, func(names []string) []error {
		mu.Lock()
		batches = append(batches, len(names))
		mu.Unlock()
		return sqlbatch.InTransaction(db, len(names), func(ctx context.Context, tx *sql.Tx, i int) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO items (name) VALUES (?)", names[i])
			return err
		})
	})
	defer batcher.Close()

	const writers = 500
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			if err := batcher.Do(t.Context(), fmt.Sprint(i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := count(t, db); got != writers {
		t.Fatalf("committed %d rows, want %d", got, writers)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(batches) >= writers {
		t.Fatalf("%d writers used %d transactions; want shared transactions", writers, len(batches))
	}
	for _, size := range batches {
		if size > 64 {
			t.Fatalf("batch of %d exceeds the limit of 64", size)
		}
	}
}

func TestSubmitAfterCloseFails(t *testing.T) {
	batcher := sqlbatch.New(1, func(items []int) []error { return make([]error, len(items)) })
	batcher.Close()
	batcher.Close()
	if err := batcher.Do(context.Background(), 1); !errors.Is(err, sqlbatch.ErrClosed) {
		t.Fatalf("Do after Close = %v, want ErrClosed", err)
	}
}

func TestCancelledSubmitFails(t *testing.T) {
	batcher := sqlbatch.New(1, func(items []int) []error { return make([]error, len(items)) })
	defer batcher.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := batcher.Do(ctx, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Do = %v", err)
	}
}

func TestCloseRunsQueuedItems(t *testing.T) {
	release := make(chan struct{})
	var ran []int
	batcher := sqlbatch.New(1, func(items []int) []error {
		<-release
		ran = append(ran, items...)
		return make([]error, len(items))
	})
	var waits []func() error
	for i := range 5 {
		waits = append(waits, batcher.Submit(context.Background(), i))
	}
	close(release)
	batcher.Close()
	for i, wait := range waits {
		if err := wait(); err != nil {
			t.Fatalf("item %d queued before Close: %v", i, err)
		}
	}
	if len(ran) != 5 {
		t.Fatalf("ran %v; want all five queued items", ran)
	}
}

// A caller that submits at the moment of Close gets ErrClosed or a result.
// Only the race detector finds a mistake here reliably.
func TestSubmitWhileClosing(t *testing.T) {
	for range 2_000 {
		b := sqlbatch.New(0, func(items []int) []error { return make([]error, len(items)) })
		done := make(chan error, 1)
		go func() { done <- b.Do(context.Background(), 1) }()
		b.Close()
		if err := <-done; err != nil && !errors.Is(err, sqlbatch.ErrClosed) {
			t.Fatal(err)
		}
	}
}
