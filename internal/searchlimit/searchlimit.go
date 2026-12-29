// Package searchlimit keeps the searches of readers from slowing down the feeds
// and other readers. XPAT and the web newsreader share one Limit, so an account
// that uses both has no more than one that uses one of them.
package searchlimit

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	// MaxSearches is how many searches run at a time over the site. An NNTP
	// client that reads its result slowly keeps one busy, so there are more
	// than the processors need.
	MaxSearches = 4
	// Wait is how long a search waits for others. One of 100,000 articles takes
	// less than a second, so nearly all get their turn. It leaves most of the
	// time that a command of a reader may take to the search.
	Wait = 10 * time.Second
)

// ErrTooMany means that a search waited too long for others.
var ErrTooMany = errors.New("too many searches at once")

// Limit gives each account one search at a time, however many sessions and
// interfaces it uses, and all accounts together MaxSearches. Use New to create
// one.
type Limit struct {
	running chan struct{}

	mu       sync.Mutex
	wait     time.Duration
	accounts map[string]*accountSearches // Those with searches.
}

type accountSearches struct {
	searches int // That run or wait.
	running  chan struct{}
}

// New returns a Limit without searches.
func New() *Limit {
	return &Limit{running: make(chan struct{}, MaxSearches), wait: Wait, accounts: make(map[string]*accountSearches)}
}

// SetWait sets how long a search that begins to wait after the call waits for
// others. It is for tests.
func (l *Limit) SetWait(wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wait = wait
}

// Searches returns how many searches run or wait.
func (l *Limit) Searches() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	for _, account := range l.accounts {
		count += account.searches
	}
	return count
}

// Begin waits until the account may search. It returns the function that ends
// the search, ErrTooMany when that takes too long, or the error of ctx when it
// ends first. The searches of one account wait for each other first, so they
// take one place among those of the others.
func (l *Limit) Begin(ctx context.Context, account string) (end func(), err error) {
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

	waiting, cancel := context.WithTimeoutCause(ctx, wait, ErrTooMany)
	defer cancel()
	if err := TakePlace(waiting, own.running); err != nil {
		leave()
		return nil, err
	}
	if err := TakePlace(waiting, l.running); err != nil {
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

// TakePlace takes one of the places, which reading from the channel gives
// back, or returns why ctx ended first.
func TakePlace(ctx context.Context, places chan struct{}) error {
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
