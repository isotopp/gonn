// Package syncround runs sync rounds: one pass that syncs every changed
// store of a site, group by group in a fixed order, so the stores are
// written out together (ADR 0001 of the durability epic). It knows nothing
// about what a store is; the daemon puts the cycbuffs in the first group,
// the article store in the second, the metadata database in the third and the
// peer queues in the fourth.
package syncround

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/latency"
)

// Store is anything a round can sync.
type Store interface {
	// Name identifies the store in errors, failure reports and Stats. It
	// should be unique within a Runner.
	Name() string
	// Changed reports whether the store has writes that its last
	// successful Sync did not cover. A round skips a store that has not
	// changed.
	Changed() bool
	// Sync makes the store's writes so far durable.
	Sync(ctx context.Context) error
}

// Group returns the stores of one group. A round calls it once, at the
// start of the round, so stores added or removed between rounds are picked
// up by the next round. It must not call the Runner.
type Group func() []Store

// Config configures a Runner.
type Config struct {
	// Interval is the time between ticked rounds. Zero or less turns the
	// ticker off, so only Kick, SyncNow and Close start rounds.
	Interval time.Duration
	// Groups are synced in order in each round: every changed store of
	// the first group, then of the second, and so on. Stores within a
	// group are synced one after another, in the order the group gives.
	Groups []Group
	// OnFailure, when set, is called from the round with the name and
	// error of each store whose Sync fails. It must not call the Runner.
	OnFailure func(name string, err error)
	// OnSlow, when set, is called with the name of a store whose Sync has run
	// for SlowAfter and has not returned, once for each such Sync. It is called
	// from a goroutine of its own, since the round's hangs in the Sync.
	OnSlow    func(name string)
	SlowAfter time.Duration
	// AfterRound, when set, is called from the round's goroutine after
	// every round, also one that synced nothing, and before the next
	// round starts. It runs once the round has been counted and its
	// SyncNow callers released, so it neither delays them nor counts in
	// the round's duration. It must not call the Runner.
	AfterRound func()
}

// ErrClosed is returned by SyncNow once Close has run the final round.
var ErrClosed = errors.New("sync rounds stopped")

// StoreError is the error of one store's Sync in a round.
type StoreError struct {
	Name string
	Err  error
}

func (e *StoreError) Error() string { return fmt.Sprintf("sync %s: %v", e.Name, e.Err) }
func (e *StoreError) Unwrap() error { return e.Err }

// Stats is a reading of a Runner.
type Stats struct {
	// Rounds is the number of rounds that have finished.
	Rounds int64
	// Overdue is for how long the round that runs has been running, or else for how
	// long a ticked one has been due. It is 0 between rounds, and grows while a round
	// hangs.
	Overdue time.Duration
	// Durations times each whole round.
	Durations latency.Snapshot
	// Failures holds, by store name, the error of every store whose Sync
	// failed in the last finished round. It is empty after a clean round.
	Failures map[string]error
	// Waiting is the number of SyncNow callers waiting for a round that
	// has not started yet.
	Waiting int
}

// Runner runs sync rounds in a goroutine of its own until Close.
type Runner struct {
	cfg  Config
	kick chan struct{}
	stop chan struct{}
	done chan struct{}

	closeOnce sync.Once
	final     error

	durations latency.Histogram

	mu       sync.Mutex
	pending  *round // the round SyncNow callers wait for, nil if none
	closed   bool
	rounds   int64
	ended    time.Time // of the last round, or the start
	began    time.Time // of the round that runs, zero if none does
	failures map[string]error
}

// round is one round that SyncNow callers wait for. done is closed when it
// has finished, and err is its error.
type round struct {
	waiting int
	done    chan struct{}
	err     error
}

// Start starts running rounds.
func Start(cfg Config) *Runner {
	r := &Runner{
		cfg:  cfg,
		kick: make(chan struct{}, 1),
		stop: make(chan struct{}),
		done: make(chan struct{}),

		ended: time.Now(),
	}
	go r.loop()
	return r
}

// Kick asks for a round soon, without waiting for it. It never blocks, so
// the write path can call it. Kicks that arrive while a round runs start one
// more round when it ends.
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// SyncNow starts a round, unless one is already due to start, and waits
// until a round that started after the call has finished. It returns that
// round's error: the StoreError of each failed store, joined with
// errors.Join, or nil if every changed store synced. Callers that arrive
// while a round runs share the next round. If ctx ends first, SyncNow
// returns ctx's error and the round still runs. After Close it returns
// ErrClosed.
func (r *Runner) SyncNow(ctx context.Context) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrClosed
	}
	next := r.pending
	if next == nil {
		next = &round{done: make(chan struct{})}
		r.pending = next
	}
	next.waiting++
	// Kicking under the lock means the round that takes this caller has
	// been asked for by the time Stats shows the caller waiting.
	r.Kick()
	r.mu.Unlock()

	select {
	case <-next.done:
		return next.err
	case <-ctx.Done():
		r.mu.Lock()
		if r.pending == next {
			next.waiting--
		}
		r.mu.Unlock()
		return ctx.Err()
	}
}

// Close runs a final round, stops the Runner and returns the final round's
// error. SyncNow callers already waiting share the final round. Later calls
// run no round and return the same error.
func (r *Runner) Close() error {
	r.closeOnce.Do(func() {
		close(r.stop)
		<-r.done
	})
	return r.final
}

// Stats reads the Runner's counters.
func (r *Runner) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := Stats{
		Rounds:    r.rounds,
		Durations: r.durations.Snapshot(),
		Failures:  make(map[string]error, len(r.failures)),
	}
	switch {
	case !r.began.IsZero():
		st.Overdue = time.Since(r.began)
	case r.cfg.Interval > 0:
		st.Overdue = max(time.Since(r.ended)-r.cfg.Interval, 0)
	}
	for name, err := range r.failures {
		st.Failures[name] = err
	}
	if r.pending != nil {
		st.Waiting = r.pending.waiting
	}
	return st
}

func (r *Runner) loop() {
	defer close(r.done)
	var ticks <-chan time.Time
	if r.cfg.Interval > 0 {
		ticker := time.NewTicker(r.cfg.Interval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-r.stop:
			r.final = r.run(true)
			return
		case <-ticks:
		case <-r.kick:
		}
		r.run(false)
	}
}

// run runs one round and hands its error to the callers waiting for it.
// The last round also marks the Runner closed, so no caller can wait for a
// round that will not come.
func (r *Runner) run(last bool) error {
	r.mu.Lock()
	waiters := r.pending
	r.pending = nil
	r.closed = last
	started := time.Now()
	r.began = started
	r.mu.Unlock()

	failures := map[string]error{}
	var errs []error
	for _, group := range r.cfg.Groups {
		for _, s := range group() {
			if !s.Changed() {
				continue
			}
			err := r.sync(s)
			if err == nil {
				continue
			}
			name := s.Name()
			failures[name] = err
			errs = append(errs, &StoreError{Name: name, Err: err})
			if r.cfg.OnFailure != nil {
				r.cfg.OnFailure(name, err)
			}
		}
	}
	r.durations.Observe(time.Since(started))
	err := errors.Join(errs...)

	r.mu.Lock()
	r.rounds++
	r.ended, r.began = time.Now(), time.Time{}
	r.failures = failures
	r.mu.Unlock()
	if waiters != nil {
		waiters.err = err
		close(waiters.done)
	}
	if r.cfg.AfterRound != nil {
		r.cfg.AfterRound()
	}
	return err
}

// sync syncs one store, and reports it if that takes long.
func (r *Runner) sync(s Store) error {
	if r.cfg.OnSlow != nil {
		slow := time.AfterFunc(r.cfg.SlowAfter, func() { r.cfg.OnSlow(s.Name()) })
		defer slow.Stop()
	}
	return s.Sync(context.Background())
}
