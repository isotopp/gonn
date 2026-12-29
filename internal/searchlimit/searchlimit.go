package nntp

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"
)

const (
	// maxSearches is how many XPAT commands run at a time over the site. A
	// client that reads its result slowly keeps one busy, so there are more
	// than the processors need.
	maxSearches = 4
	// searchWait is how long a command waits for others. A search of
	// 100,000 articles takes less than a second, so nearly all get their
	// turn. It leaves most of readerBrowseTimeout, which counts from the
	// command, to the search.
	searchWait = 10 * time.Second
)

var errTooManySearches = errors.New("too many searches at once")

// searchLimit keeps searches from slowing down the feeds and other readers.
// Each account has one at a time, however many sessions it has, and all
// have maxSearches. Use newSearchLimit to create one.
type searchLimit struct {
	running chan struct{}
	// reading has a place for each goroutine that reads articles at this
	// moment for any search. The places leave half of the processors to
	// everything else.
	reading chan struct{}

	mu       sync.Mutex
	wait     time.Duration
	accounts map[string]*accountSearches // Those with searches.
}

type accountSearches struct {
	searches int // That run or wait.
	running  chan struct{}
}

func newSearchLimit() *searchLimit {
	return &searchLimit{
		running:  make(chan struct{}, maxSearches),
		reading:  make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2)),
		wait:     searchWait,
		accounts: make(map[string]*accountSearches),
	}
}

// begin waits until the account may search. It returns the function that
// ends the search, errTooManySearches when that takes too long, or the error
// of ctx when it ends first. The searches of one account wait for each other
// first, so they take one place among those of the others.
func (l *searchLimit) begin(ctx context.Context, account string) (end func(), err error) {
	l.mu.Lock()
	wait, own := l.wait, l.accounts[account]
	if own == nil {
		own = &accountSearches{running: make(chan struct{}, 1)}
		l.accounts[account] = own
	}
	own.searches++
	l.mu.Unlock()
	leave := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if own.searches--; own.searches == 0 {
			delete(l.accounts, account)
		}
	}

	waiting, cancel := context.WithTimeoutCause(ctx, wait, errTooManySearches)
	defer cancel()
	if err := takePlace(waiting, own.running); err != nil {
		leave()
		return nil, err
	}
	if err := takePlace(waiting, l.running); err != nil {
		<-own.running
		leave()
		return nil, err
	}
	return func() {
		<-l.running
		<-own.running
		leave()
	}, nil
}

// takePlace takes one of the places, which reading from the channel gives
// back, or returns why ctx ended first.
func takePlace(ctx context.Context, places chan struct{}) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	select {
	case places <- struct{}{}:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
