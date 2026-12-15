package postlimit_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/postlimit"
)

// clock is a test clock that moves only when a test moves it.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func newClock() *clock {
	return &clock{at: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

var siteLimits = postlimit.Limits{Posts: 60, Moderated: 10}

func reserve(t *testing.T, c *postlimit.Counter, account string, limits postlimit.Limits, kinds ...postlimit.Kind) *postlimit.Reservation {
	t.Helper()
	r, err := c.Reserve(account, limits, kinds...)
	if err != nil {
		t.Fatalf("reserve %v for %s: %v", kinds, account, err)
	}
	return r
}

func refused(t *testing.T, c *postlimit.Counter, account string, limits postlimit.Limits, kinds ...postlimit.Kind) *postlimit.Exceeded {
	t.Helper()
	r, err := c.Reserve(account, limits, kinds...)
	var exceeded *postlimit.Exceeded
	if r != nil || !errors.As(err, &exceeded) {
		t.Fatalf("reserve %v for %s = %v, %v; want it over the limit", kinds, account, r, err)
	}
	return exceeded
}

func TestThe61stPostWaitsUntilTheFirstIsAnHourOld(t *testing.T) {
	clock := newClock()
	start := clock.now()
	c := postlimit.New(clock.now)
	for range 60 {
		reserve(t, c, "alice", siteLimits, postlimit.Posts)
		clock.advance(30 * time.Second)
	}
	got := refused(t, c, "alice", siteLimits, postlimit.Posts)
	if want := (postlimit.Exceeded{Kind: postlimit.Posts, Limit: 60, Next: start.Add(time.Hour)}); *got != want {
		t.Fatalf("61st post: %+v; want %+v", *got, want)
	}
	// Another account has its own count.
	reserve(t, c, "bob", siteLimits, postlimit.Posts)

	clock.advance(got.Next.Sub(clock.now()) - time.Nanosecond)
	refused(t, c, "alice", siteLimits, postlimit.Posts)
	clock.advance(time.Nanosecond)
	reserve(t, c, "alice", siteLimits, postlimit.Posts)
	// The window rolls: the next slot is free when the second post is an
	// hour old.
	if got := refused(t, c, "alice", siteLimits, postlimit.Posts); !got.Next.Equal(start.Add(time.Hour + 30*time.Second)) {
		t.Fatalf("next = %v; want an hour after the second post", got.Next)
	}
}

func TestAReleasedSlotIsFreeAtOnce(t *testing.T) {
	c := postlimit.New(newClock().now)
	limits := postlimit.Limits{Posts: 2, Moderated: 10}
	first := reserve(t, c, "alice", limits, postlimit.Posts)
	reserve(t, c, "alice", limits, postlimit.Posts)
	refused(t, c, "alice", limits, postlimit.Posts)
	first.Release()
	// A second release does not free another's slot.
	first.Release()
	reserve(t, c, "alice", limits, postlimit.Posts)
	refused(t, c, "alice", limits, postlimit.Posts)
}

// Parallel sessions of one account reserve under one limit.
func TestParallelReservationsCannotPassTheLimit(t *testing.T) {
	c := postlimit.New(newClock().now)
	var granted atomic.Int64
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			if _, err := c.Reserve("alice", siteLimits, postlimit.Posts, postlimit.Moderated); err == nil {
				granted.Add(1)
			}
		})
	}
	all.Wait()
	if granted.Load() != 10 {
		t.Fatalf("%d of 20 parallel reservations granted; want 10", granted.Load())
	}
}

// A forwarded post takes a slot of both limits or of neither.
func TestBothLimitsAreReservedTogetherOrNotAtAll(t *testing.T) {
	clock := newClock()
	start := clock.now()
	c := postlimit.New(clock.now)
	limits := postlimit.Limits{Posts: 3, Moderated: 1}
	reserve(t, c, "alice", limits, postlimit.Posts, postlimit.Moderated)
	clock.advance(time.Minute)
	got := refused(t, c, "alice", limits, postlimit.Posts, postlimit.Moderated)
	if want := (postlimit.Exceeded{Kind: postlimit.Moderated, Limit: 1, Next: start.Add(time.Hour)}); *got != want {
		t.Fatalf("second forwarded post: %+v; want %+v", *got, want)
	}
	// The refusal took no slot of the other limit: two are still free.
	reserve(t, c, "alice", limits, postlimit.Posts)
	reserve(t, c, "alice", limits, postlimit.Posts)
	refused(t, c, "alice", limits, postlimit.Posts)
}

// With both limits reached, the answer names the one that is free last.
func TestNextIsWhenBothLimitsAreFree(t *testing.T) {
	clock := newClock()
	c := postlimit.New(clock.now)
	limits := postlimit.Limits{Posts: 2, Moderated: 1}
	reserve(t, c, "alice", limits, postlimit.Posts)
	clock.advance(10 * time.Minute)
	reserve(t, c, "alice", limits, postlimit.Posts, postlimit.Moderated)
	want := postlimit.Exceeded{Kind: postlimit.Moderated, Limit: 1, Next: clock.now().Add(time.Hour)}
	if got := refused(t, c, "alice", limits, postlimit.Posts, postlimit.Moderated); *got != want {
		t.Fatalf("both limits reached: %+v; want %+v", *got, want)
	}
}

// A failed mail submission gives the post's slot back and keeps the
// moderated one.
func TestReleaseOfOneKindKeepsTheOther(t *testing.T) {
	c := postlimit.New(newClock().now)
	limits := postlimit.Limits{Posts: 1, Moderated: 1}
	reserve(t, c, "alice", limits, postlimit.Posts, postlimit.Moderated).Release(postlimit.Posts)
	if got := refused(t, c, "alice", limits, postlimit.Posts, postlimit.Moderated); got.Kind != postlimit.Moderated {
		t.Fatalf("over the limit of %v; want moderated", got.Kind)
	}
	reserve(t, c, "alice", limits, postlimit.Posts)
}

func TestZeroIsNoLimit(t *testing.T) {
	c := postlimit.New(newClock().now)
	for range 1000 {
		reserve(t, c, "alice", postlimit.Limits{Moderated: 1}, postlimit.Posts)
	}
	if got := c.Accounts(); got != 0 {
		t.Fatalf("%d accounts counted without a limit; want none", got)
	}
	// The other limit still holds.
	reserve(t, c, "alice", postlimit.Limits{Moderated: 1}, postlimit.Posts, postlimit.Moderated)
	refused(t, c, "alice", postlimit.Limits{Moderated: 1}, postlimit.Posts, postlimit.Moderated)
}

// A changed limit applies to the posts already counted.
func TestAChangedLimitAppliesAtOnce(t *testing.T) {
	clock := newClock()
	start := clock.now()
	c := postlimit.New(clock.now)
	for range 5 {
		reserve(t, c, "alice", postlimit.Limits{Posts: 5}, postlimit.Posts)
		clock.advance(time.Minute)
	}
	reserve(t, c, "alice", postlimit.Limits{Posts: 6}, postlimit.Posts)
	// Six posts count. Under a limit of 2 the next is possible once only
	// one is left, when the fifth is an hour old.
	if got := refused(t, c, "alice", postlimit.Limits{Posts: 2}, postlimit.Posts); !got.Next.Equal(start.Add(4*time.Minute + time.Hour)) {
		t.Fatalf("next = %v; want %v", got.Next, start.Add(4*time.Minute+time.Hour))
	}
}

// An account is dropped once its hour has passed, also when it does not
// post again.
func TestIdleAccountsAreDropped(t *testing.T) {
	clock := newClock()
	c := postlimit.New(clock.now)
	for i := range 100 {
		reserve(t, c, fmt.Sprint("account-", i), siteLimits, postlimit.Posts)
	}
	clock.advance(time.Hour)
	late := reserve(t, c, "alice", siteLimits, postlimit.Posts)
	if got := c.Accounts(); got != 1 {
		t.Fatalf("%d accounts kept; want 1", got)
	}
	// Its reservation outlives the count without harm.
	clock.advance(time.Hour)
	reserve(t, c, "bob", siteLimits, postlimit.Posts)
	late.Release()
	if got := c.Accounts(); got != 1 {
		t.Fatalf("%d accounts kept; want 1", got)
	}
}

// The text names the limit and the next moment a post is possible, in
// whole seconds and never too early.
func TestExceededText(t *testing.T) {
	at := time.Date(2026, 12, 14, 14, 5, 8, 1, time.FixedZone("CET", 3600))
	for _, test := range []struct {
		exceeded postlimit.Exceeded
		want     string
	}{
		{postlimit.Exceeded{Kind: postlimit.Posts, Limit: 60, Next: at},
			"posts per hour are limited to 60; the next is possible at 2026-12-14 13:05:09 UTC"},
		{postlimit.Exceeded{Kind: postlimit.Moderated, Limit: 1, Next: at.Truncate(time.Second)},
			"posts to moderated groups per hour are limited to 1; the next is possible at 2026-12-14 13:05:08 UTC"},
	} {
		if got := test.exceeded.Error(); got != test.want {
			t.Errorf("text %q; want %q", got, test.want)
		}
	}
}

func TestRefusalsAreLoggedOncePerAccountAndMinute(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	clock := newClock()
	c := postlimit.New(clock.now)
	limits := postlimit.Limits{Posts: 2, Moderated: 1}
	for _, account := range []string{"alice", "bob"} {
		reserve(t, c, account, limits, postlimit.Posts, postlimit.Moderated)
		reserve(t, c, account, limits, postlimit.Posts)
	}
	refused(t, c, "alice", limits, postlimit.Posts)
	refused(t, c, "alice", limits, postlimit.Moderated)
	refused(t, c, "bob", limits, postlimit.Moderated)
	clock.advance(time.Minute - time.Nanosecond)
	refused(t, c, "alice", limits, postlimit.Posts)
	clock.advance(time.Nanosecond)
	refused(t, c, "alice", limits, postlimit.Posts)

	var got []string
	for line := range strings.Lines(buf.String()) {
		_, line, _ = strings.Cut(strings.TrimSpace(line), " ")
		got = append(got, line)
	}
	want := []string{
		`level=WARN msg="post limit reached" account=alice limit=posts per-hour=2 next=2026-12-14T13:00:00.000Z`,
		`level=WARN msg="post limit reached" account=bob limit=moderated per-hour=1 next=2026-12-14T13:00:00.000Z`,
		`level=WARN msg="post limit reached" account=alice limit=posts per-hour=2 next=2026-12-14T13:00:00.000Z`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The log stays throttled when a slot given back leaves an account
// without a count.
func TestAReleaseDoesNotResetTheLogThrottle(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	c := postlimit.New(newClock().now)
	limits := postlimit.Limits{Posts: 1}
	for range 3 {
		held := reserve(t, c, "alice", limits, postlimit.Posts)
		refused(t, c, "alice", limits, postlimit.Posts)
		held.Release()
	}
	if got := strings.Count(buf.String(), "post limit reached"); got != 1 {
		t.Fatalf("%d log lines within a minute; want 1:\n%s", got, buf.String())
	}
}
