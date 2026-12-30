// Package searchlimit keeps the searches of readers from slowing down the feeds
// and other readers. XPAT, the commands of newsreaders over long ranges and the web
// newsreader share one Limit, so an account that uses several has no more than one
// that uses one of them. But each has places of its own, so none can take all from
// the others.
package searchlimit

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	// MaxSearches is how many searches of each Interface but Ranges run at a
	// time over the site.
	MaxSearches = 4
	// MaxRanges is how many of Ranges do. They read whole headers, and many
	// newsreaders may load large groups at once, so there are fewer.
	MaxRanges = 2
	// Wait is how long a search waits for others. One of 100,000 articles takes
	// less than a second, so nearly all get their turn. It leaves most of the
	// time that a command of a reader may take to the search.
	Wait = 10 * time.Second
)

// ErrTooMany means that a search waited too long for others.
var ErrTooMany = errors.New("too many searches at once")

// Interface is where a search comes from.
type Interface int

const (
	XPAT Interface = iota
	Web
	// Ranges is for HDR, XHDR, OVER and XOVER over many articles, and NEWNEWS
	// over much of the history. They call Yield often, so they take turns.
	Ranges
	interfaces // How many there are.
)

// Limit gives each account one search at a time, however many sessions and
// interfaces it uses, and all accounts together MaxSearches on each Interface, or MaxRanges.
// Use New to create one.
type Limit struct {
	running [interfaces]chan struct{}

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
	l := &Limit{wait: Wait, accounts: make(map[string]*accountSearches)}
	for i := range l.running {
		l.running[i] = make(chan struct{}, MaxSearches)
	}
	l.running[Ranges] = make(chan struct{}, MaxRanges)
	return l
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

// Search is a search that Begin let run. It is for one goroutine.
type Search struct {
	limit   *Limit
	account string
	own     *accountSearches
	places  chan struct{}
	paused  bool // It has given back its place.
	yielded bool // And that of its account.
}

// Begin waits until the account may search. The caller calls End after the
// search. The error is ErrTooMany when the wait takes too long, or that of ctx
// when it ends first. The searches of one account wait for each other first, so
// they take one place among those of the others.
func (l *Limit) Begin(ctx context.Context, from Interface, account string) (*Search, error) {
	l.mu.Lock()
	wait, own := l.wait, l.accounts[account]
	if own == nil {
		own = &accountSearches{running: make(chan struct{}, 1)}
		l.accounts[account] = own
	}
	own.searches++
	l.mu.Unlock()
	s := &Search{limit: l, account: account, own: own, places: l.running[from]}

	waiting, cancel := context.WithTimeoutCause(ctx, wait, ErrTooMany)
	defer cancel()
	if err := TakePlace(waiting, own.running); err != nil {
		s.leave()
		return nil, err
	}
	if err := TakePlace(waiting, s.places); err != nil {
		<-own.running
		s.leave()
		return nil, err
	}
	return s, nil
}

// Pause gives the place back while the search waits for its client. The account
// still cannot begin another one.
func (s *Search) Pause() {
	if !s.paused {
		<-s.places
		s.paused = true
	}
}

// Yield is Pause, but another search of the account may run meanwhile, too.
func (s *Search) Yield() {
	s.Pause()
	if !s.yielded {
		<-s.own.running
		s.yielded = true
	}
}

// Resume waits for a place again after Pause or Yield. It returns the error of ctx if
// that ends first, and the search stays paused then.
func (s *Search) Resume(ctx context.Context) error {
	if !s.paused {
		return nil
	}
	if s.yielded {
		if err := TakePlace(ctx, s.own.running); err != nil {
			return err
		}
		s.yielded = false
	}
	if err := TakePlace(ctx, s.places); err != nil {
		return err
	}
	s.paused = false
	return nil
}

// End ends the search, also a paused one. It is called once.
func (s *Search) End() {
	s.Yield()
	s.leave()
}

func (s *Search) leave() {
	s.limit.mu.Lock()
	defer s.limit.mu.Unlock()
	if s.own.searches--; s.own.searches == 0 {
		delete(s.limit.accounts, s.account)
	}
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
