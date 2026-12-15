// Package postlimit counts the posts of each reader account in any hour, in
// memory, and refuses those over the account's limits. It knows nothing
// about NNTP or mail: the reader service reserves a slot before it files or
// forwards a post, and gives it back if the post does not count.
//
// There are two limits, one for all posts and one for posts forwarded to a
// moderator. Reserve takes a slot of every limit a post counts for, or of
// none, so sessions posting in parallel cannot pass a limit together.
package postlimit

import (
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// window is the time a post counts for.
const window = time.Hour

// logInterval is how often refusals of one account are logged at most, and
// sweepInterval how often Reserve drops the accounts without a count.
const (
	logInterval   = time.Minute
	sweepInterval = time.Minute
)

// Kind is one of the limits a post can count for.
type Kind uint8

const (
	// Posts counts every post.
	Posts Kind = iota
	// Moderated counts the posts forwarded to a moderator.
	Moderated
	// Kinds is the number of limits.
	Kinds
)

// String is the limit's name in the log and the metrics.
func (k Kind) String() string {
	return [Kinds]string{"posts", "moderated"}[k]
}

// Limits are the posts an account may make in an hour. Zero is no limit.
type Limits struct {
	Posts     int
	Moderated int
}

func (l Limits) of(kind Kind) int {
	if kind == Moderated {
		return l.Moderated
	}
	return l.Posts
}

// Exceeded is the error for a post over a limit. Its text is fit for the
// poster.
type Exceeded struct {
	// Kind is the limit that was reached. When several were, it is the one
	// that is free last.
	Kind  Kind
	Limit int
	// Next is when the next such post is possible.
	Next time.Time
}

func (e *Exceeded) Error() string {
	what := "posts"
	if e.Kind == Moderated {
		what = "posts to moderated groups"
	}
	// Rounded up, so a post at the time given is not too early.
	next := e.Next.Add(time.Second - time.Nanosecond).Truncate(time.Second)
	return fmt.Sprintf("%s per hour are limited to %d; the next is possible at %s",
		what, e.Limit, next.UTC().Format("2006-01-02 15:04:05 UTC"))
}

// slot is one counted post.
type slot struct {
	at time.Time
	id uint64 // Of its reservation.
}

// account is the count of one account.
type account struct {
	// slots are the posts of the last hour by limit, oldest first.
	slots [Kinds][]slot
	// logged is when a refusal was last logged.
	logged time.Time
}

// expire drops the slots whose hour has passed.
func (a *account) expire(now time.Time) {
	for kind, slots := range a.slots {
		live := 0
		for live < len(slots) && now.Sub(slots[live].at) >= window {
			live++
		}
		a.slots[kind] = slots[live:]
	}
}

// idle reports whether nothing about the account needs remembering.
func (a *account) idle(now time.Time) bool {
	for _, slots := range a.slots {
		if len(slots) > 0 {
			return false
		}
	}
	return a.logged.IsZero() || now.Sub(a.logged) >= logInterval
}

// Counter counts the posts of all accounts. It is safe for concurrent use.
type Counter struct {
	now func() time.Time

	mu       sync.Mutex
	accounts map[string]*account
	lastID   uint64
	swept    time.Time
}

// New returns a counter. now is its clock, and nil selects time.Now.
func New(now func() time.Time) *Counter {
	if now == nil {
		now = time.Now
	}
	return &Counter{now: now, accounts: make(map[string]*account)}
}

// Reservation holds the slots of one post. They count until they are an
// hour old, unless Release gives them back.
type Reservation struct {
	counter *Counter
	account string
	id      uint64
}

// Reserve takes a slot of each of kinds for a post of the account now. If
// one of them is at its limit, it takes none and returns an *Exceeded,
// logging at most one a minute for each account. A limit of zero takes no
// slot and does not count the post.
func (c *Counter) Reserve(id string, limits Limits, kinds ...Kind) (*Reservation, error) {
	exceeded, reservation, log := c.reserve(id, limits, kinds)
	if exceeded == nil {
		return reservation, nil
	}
	if log {
		slog.Warn("post limit reached", "account", id, "limit", exceeded.Kind.String(), "per-hour", exceeded.Limit, "next", exceeded.Next)
	}
	return nil, exceeded
}

func (c *Counter) reserve(id string, limits Limits, kinds []Kind) (exceeded *Exceeded, _ *Reservation, log bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.sweep(now)
	a := c.accounts[id]
	if a == nil {
		a = &account{}
	}
	a.expire(now)
	for _, kind := range kinds {
		limit, slots := limits.of(kind), a.slots[kind]
		if limit <= 0 || len(slots) < limit {
			continue
		}
		// A slot is free once fewer than limit posts count.
		next := slots[len(slots)-limit].at.Add(window)
		if exceeded == nil || next.After(exceeded.Next) {
			exceeded = &Exceeded{Kind: kind, Limit: limit, Next: next}
		}
	}
	if exceeded != nil {
		if log = a.logged.IsZero() || now.Sub(a.logged) >= logInterval; log {
			a.logged = now
		}
		return exceeded, nil, log
	}
	c.lastID++
	for _, kind := range kinds {
		if limits.of(kind) > 0 {
			a.slots[kind] = append(a.slots[kind], slot{at: now, id: c.lastID})
			c.accounts[id] = a
		}
	}
	return nil, &Reservation{counter: c, account: id, id: c.lastID}, false
}

// Release gives back the slots of kinds, or every slot without any kinds.
// A slot that was given back or is an hour old already is left alone.
func (r *Reservation) Release(kinds ...Kind) {
	if len(kinds) == 0 {
		kinds = []Kind{Posts, Moderated}
	}
	r.counter.mu.Lock()
	defer r.counter.mu.Unlock()
	a := r.counter.accounts[r.account]
	if a == nil {
		return
	}
	for _, kind := range kinds {
		a.slots[kind] = slices.DeleteFunc(a.slots[kind], func(s slot) bool { return s.id == r.id })
	}
}

// Accounts returns the number of accounts the counter remembers: those with
// a post in the last hour, and older ones the next sweep will drop.
func (c *Counter) Accounts() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.accounts)
}

// sweep drops the idle accounts, at most once per sweepInterval.
func (c *Counter) sweep(now time.Time) {
	if !c.swept.IsZero() && now.Sub(c.swept) < sweepInterval {
		return
	}
	c.swept = now
	for id, a := range c.accounts {
		a.expire(now)
		if a.idle(now) {
			delete(c.accounts, id)
		}
	}
}
