package writebatch

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

// queue calls Do on a goroutine of its own, and returns once the item is queued.
// The function that it returns waits for the result.
func queue(t *testing.T, b *Batcher[int], item int) (wait func() error) {
	t.Helper()
	length := func() int {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.queue)
	}
	before, done := length(), make(chan error, 1)
	go func() { done <- b.Do(context.Background(), item) }()
	for length() == before {
		runtime.Gosched()
	}
	return func() error { return <-done }
}

func TestWaitingItemsShareBatches(t *testing.T) {
	started, release := make(chan struct{}, 10), make(chan struct{})
	var batches []int
	batcher := New(64, func(items []int) []error {
		started <- struct{}{}
		<-release
		batches = append(batches, len(items))
		errs := make([]error, len(items))
		for i, item := range items {
			if item == 70 {
				errs[i] = errors.New("refused")
			}
		}
		return errs
	})
	first := make(chan error, 1)
	go func() { first <- batcher.Do(t.Context(), 0) }()
	<-started
	waits := []func() error{func() error { return <-first }}
	for item := 1; item <= 100; item++ {
		waits = append(waits, queue(t, batcher, item))
	}
	close(release)
	for item, wait := range waits {
		if err := wait(); (err != nil) != (item == 70) {
			t.Errorf("item %d: %v", item, err)
		}
	}
	batcher.Close()
	if len(batches) != 3 || batches[0] != 1 || batches[1] != 64 || batches[2] != 36 {
		t.Errorf("batches of %v items; want 1, 64 and 36", batches)
	}
}

func TestSubmitAfterCloseFails(t *testing.T) {
	batcher := New(1, func(items []int) []error { return make([]error, len(items)) })
	batcher.Close()
	batcher.Close()
	if err := batcher.Do(context.Background(), 1); !errors.Is(err, ErrClosed) {
		t.Fatalf("Do after Close = %v, want ErrClosed", err)
	}
}

func TestCancelledSubmitFails(t *testing.T) {
	batcher := New(1, func(items []int) []error { return make([]error, len(items)) })
	defer batcher.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := batcher.Do(ctx, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Do = %v", err)
	}
}

func TestCloseRunsQueuedItems(t *testing.T) {
	started, release := make(chan struct{}, 10), make(chan struct{})
	var ran []int
	batcher := New(1, func(items []int) []error {
		started <- struct{}{}
		<-release
		ran = append(ran, items...)
		return make([]error, len(items))
	})
	first := make(chan error, 1)
	go func() { first <- batcher.Do(t.Context(), 0) }()
	<-started
	waits := []func() error{func() error { return <-first }}
	for i := 1; i < 5; i++ {
		waits = append(waits, queue(t, batcher, i))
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
		b := New(0, func(items []int) []error { return make([]error, len(items)) })
		done := make(chan error, 1)
		go func() { done <- b.Do(context.Background(), 1) }()
		b.Close()
		if err := <-done; err != nil && !errors.Is(err, ErrClosed) {
			t.Fatal(err)
		}
	}
}
