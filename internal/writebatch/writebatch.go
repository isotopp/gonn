// Package writebatch groups the concurrent writes of the article store into
// shared commits.
//
// The store has one writer at a time, and every commit costs an append to a log.
// When many goroutines write at once, a Batcher collects the requests that
// are already waiting and commits them together. A lone request runs at
// once, so batching adds no latency when the store is idle.
package writebatch

import (
	"context"
	"errors"
	"sync"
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

// Do submits item and waits for its result. Once submitted, an item runs even if
// ctx is cancelled; run decides whether to skip it.
func (b *Batcher[R]) Do(ctx context.Context, item R) error {
	return b.submit(ctx, item)()
}

// submit queues item and returns a function that waits for its result.
func (b *Batcher[R]) submit(ctx context.Context, item R) func() error {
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
		errs := b.run(items)
		for i, request := range batch {
			request.done <- errs[i]
		}
		clear(items)
		items = items[:0]
	}
}
