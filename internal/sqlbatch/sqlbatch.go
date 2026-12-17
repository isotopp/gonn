// Package sqlbatch groups concurrent writes into shared transactions: of the
// peer queues, which are in SQLite, and of the article store, which uses only
// the Batcher.
//
// Both have one writer at a time, and every commit costs an append to a log.
// When many goroutines write at once, a Batcher collects the requests that
// are already waiting and commits them together. A lone request runs at
// once, so batching adds no latency when the database is idle.
package sqlbatch

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"gonn/internal/latency"
)

// ErrClosed is returned for a request submitted after Close.
var ErrClosed = errors.New("write batcher is closed")

// DefaultSize is the batch limit used when a caller passes zero.
const DefaultSize = 256

type pending[R any] struct {
	item R
	done chan error
}

// Batcher runs submitted items through run, at most size at a time, from a
// single goroutine. run returns one error per item, in order.
//
// Submissions go into a mutex-guarded queue rather than a channel, so
// handing off a request never parks the caller, and the batch goroutine wakes
// each caller only once, to deliver its result.
type Batcher[R any] struct {
	size    int
	run     func([]R) []error
	mu      sync.Mutex
	queue   []*pending[R]
	closed  bool
	wake    chan struct{}
	stopped chan struct{}

	batches, items, busyNanos atomic.Int64
	durations                 latency.Histogram
}

// Stats reports the batches run since the Batcher started, the items they
// held, and the time spent running them. Busy close to the elapsed time
// means the writer is saturated. Durations holds the time of each batch.
type Stats struct {
	Batches, Items int64
	Busy           time.Duration
	Durations      latency.Snapshot
}

func (b *Batcher[R]) Stats() Stats {
	return Stats{
		Batches: b.batches.Load(), Items: b.items.Load(), Busy: time.Duration(b.busyNanos.Load()),
		Durations: b.durations.Snapshot(),
	}
}

// New starts a batcher. A size of zero or less selects DefaultSize.
func New[R any](size int, run func([]R) []error) *Batcher[R] {
	if size <= 0 {
		size = DefaultSize
	}
	b := &Batcher[R]{
		size: size, run: run,
		wake:    make(chan struct{}, 1),
		stopped: make(chan struct{}),
	}
	go b.loop()
	return b
}

// Submit queues item and returns a function that waits for its result. It
// does not block, so a caller can submit to several batchers before waiting
// on any. A queued item runs even if ctx is later cancelled; run decides
// whether to skip it.
func (b *Batcher[R]) Submit(ctx context.Context, item R) func() error {
	if err := ctx.Err(); err != nil {
		return func() error { return err }
	}
	request := &pending[R]{item: item, done: make(chan error, 1)}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return func() error { return ErrClosed }
	}
	b.queue = append(b.queue, request)
	select { // Before the unlock, because Close closes the channel.
	case b.wake <- struct{}{}:
	default:
	}
	b.mu.Unlock()
	return func() error { return <-request.done }
}

// Do submits item and waits for its result.
func (b *Batcher[R]) Do(ctx context.Context, item R) error {
	return b.Submit(ctx, item)()
}

// Close runs every item already queued and refuses later submissions.
func (b *Batcher[R]) Close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		close(b.wake)
	}
	b.mu.Unlock()
	<-b.stopped
}

func (b *Batcher[R]) loop() {
	defer close(b.stopped)
	items := make([]R, 0, b.size)
	for {
		b.mu.Lock()
		count := min(len(b.queue), b.size)
		batch := b.queue[:count:count]
		b.queue = b.queue[count:]
		if len(b.queue) == 0 {
			b.queue = nil // Release the backing array between bursts.
		}
		closed := b.closed
		b.mu.Unlock()

		if count == 0 {
			if closed {
				return
			}
			<-b.wake // Closed by Close, which ends the loop once drained.
			continue
		}
		for _, request := range batch {
			items = append(items, request.item)
		}
		started := time.Now()
		errs := b.run(items)
		took := time.Since(started)
		b.busyNanos.Add(int64(took))
		b.durations.Observe(took)
		b.batches.Add(1)
		b.items.Add(int64(len(items)))
		for i, request := range batch {
			request.done <- errs[i]
		}
		clear(items)
		items = items[:0]
	}
}

// InTransaction runs each of count items in its own savepoint within one
// transaction, and returns one error per item. A failing item rolls back only
// its own changes. If the transaction itself fails, every item that had
// succeeded reports that failure instead.
//
// Statements must use the context passed to each, not a caller's request
// context: cancelling a statement interrupts the connection, and SQLite then
// rolls back the whole shared transaction.
func InTransaction(db *sql.DB, count int, each func(ctx context.Context, tx *sql.Tx, i int) error) []error {
	ctx := context.Background()
	errs := make([]error, count)
	fail := func(err error) []error {
		for i := range errs {
			if errs[i] == nil {
				errs[i] = err
			}
		}
		return errs
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	// Prepare the savepoint commands once: the driver otherwise parses them
	// again for every item.
	var savepoint, rollback, release *sql.Stmt
	for _, prepared := range []struct {
		stmt  **sql.Stmt
		query string
	}{{&savepoint, "SAVEPOINT batch_item"}, {&rollback, "ROLLBACK TO batch_item"}, {&release, "RELEASE batch_item"}} {
		if *prepared.stmt, err = tx.PrepareContext(ctx, prepared.query); err != nil {
			return fail(err)
		}
	}
	for i := range count {
		if _, err := savepoint.ExecContext(ctx); err != nil {
			return fail(err)
		}
		errs[i] = each(ctx, tx, i)
		if errs[i] != nil {
			if _, err := rollback.ExecContext(ctx); err != nil {
				return fail(fmt.Errorf("roll back failed batch item: %w", err))
			}
		}
		if _, err := release.ExecContext(ctx); err != nil {
			return fail(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return errs
}
