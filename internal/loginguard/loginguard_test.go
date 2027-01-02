package loginguard_test

import (
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
)

// clock is a fake clock that moves only when a test advances it.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock { return &clock{now: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// events collects the lockout reports of a counter, those of refused attempts
// apart.
type events struct {
	mu      sync.Mutex
	list    []loginguard.Event
	refused []loginguard.Event
}

func (e *events) report(ev loginguard.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ev.Refused > 0 {
		e.refused = append(e.refused, ev)
		return
	}
	e.list = append(e.list, ev)
}

func (e *events) take() []loginguard.Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	list := e.list
	e.list = nil
	return list
}

var testOptions = loginguard.Options{
	Window:       10 * time.Minute,
	DelayAfter:   5,
	MaxDelay:     30 * time.Second,
	LockoutAfter: 20,
	Lockout:      15 * time.Minute,
}

func newCounter(opts loginguard.Options) (*loginguard.Counter, *clock, *events) {
	clk := newClock()
	evs := &events{}
	return loginguard.New(opts, clk.Now, evs.report), clk, evs
}

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func check(t *testing.T, c *loginguard.Counter, a netip.Addr, name string, wantDelay time.Duration, wantLocked bool) {
	t.Helper()
	delay, locked := c.Check(a, loginguard.Reader(name))
	if delay != wantDelay || locked != wantLocked {
		t.Fatalf("Check(%s, %.40q) = %s, %t; want %s, %t", a, name, delay, locked, wantDelay, wantLocked)
	}
}

func TestNoDelayBelowTheThresholdThenOneSecondDoublingToTheCap(t *testing.T) {
	opts := testOptions
	opts.LockoutAfter = 0
	c, clk, _ := newCounter(opts)
	a := addr("192.0.2.1")
	want := []time.Duration{
		0, 0, 0, 0, 0, // before failures 1..5
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second,
		30 * time.Second, 30 * time.Second, 30 * time.Second,
	}
	for _, w := range want {
		check(t, c, a, "alice", w, false)
		c.Fail(a, loginguard.Reader("alice"))
		clk.Advance(time.Second)
	}
}

func TestTheLargerOfAddressAndNameDelayApplies(t *testing.T) {
	c, _, _ := newCounter(testOptions)
	a, b, fresh := addr("192.0.2.1"), addr("192.0.2.2"), addr("192.0.2.3")
	for i := range 7 { // address a: 7 failures, each for another name: 4s
		c.Fail(a, loginguard.Reader(fmt.Sprintf("name%d", i)))
	}
	for range 5 { // name bob: 5 failures from b: 1s
		c.Fail(b, loginguard.Reader("bob"))
	}
	check(t, c, fresh, "bob", time.Second, false)
	check(t, c, a, "nobody", 4*time.Second, false)
	check(t, c, a, "bob", 4*time.Second, false)
	for range 4 { // name bob: 9 failures: 16s
		c.Fail(b, loginguard.Reader("bob"))
	}
	check(t, c, a, "bob", 16*time.Second, false)
}

func TestAddressIsLockedOutAtTheThresholdUntilTheLockoutEnds(t *testing.T) {
	c, clk, evs := newCounter(testOptions)
	a := addr("192.0.2.7")
	for i := range 19 {
		c.Fail(a, loginguard.Reader(fmt.Sprintf("user%d", i)))
		clk.Advance(time.Second)
	}
	if _, locked := c.Check(a, loginguard.Reader("x")); locked {
		t.Fatal("locked out after 19 failures, threshold is 20")
	}
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("reports before the threshold: %v", got)
	}
	c.Fail(a, loginguard.Reader("user19"))
	start := clk.Now()
	if _, locked := c.Check(a, loginguard.Reader("x")); !locked {
		t.Fatal("not locked out after 20 failures")
	}
	got := evs.take()
	if len(got) != 1 || !got[0].Locked || got[0].Address != "192.0.2.7" || !got[0].At.Equal(start) ||
		!got[0].Until.Equal(start.Add(15*time.Minute)) {
		t.Fatalf("reports at the threshold = %+v, want one lockout start for 192.0.2.7 until +15m", got)
	}
	// Another address is not affected.
	check(t, c, addr("192.0.2.8"), "x", 0, false)

	clk.Advance(15*time.Minute - time.Second)
	if _, locked := c.Check(a, loginguard.Reader("x")); !locked {
		t.Fatal("lockout ended early")
	}
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("reports during the lockout: %v", got)
	}
	clk.Advance(time.Second)
	check(t, c, a, "x", 0, false)
	got = evs.take()
	if len(got) != 1 || got[0].Locked || got[0].Address != "192.0.2.7" || !got[0].At.Equal(start.Add(15*time.Minute)) {
		t.Fatalf("reports at the end = %+v, want one lockout end for 192.0.2.7 at +15m", got)
	}
	// Each transition is reported once.
	c.Check(a, loginguard.Reader("x"))
	c.Sweep()
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("reports repeated: %v", got)
	}
}

func TestSweepReportsTheEndOfALockoutWithoutAFurtherAttempt(t *testing.T) {
	c, clk, evs := newCounter(testOptions)
	a := addr("198.51.100.1")
	for i := range 20 {
		c.Fail(a, loginguard.Reader(fmt.Sprintf("x%d", i)))
	}
	evs.take()
	c.Sweep()
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("sweep during the lockout reported %v", got)
	}
	clk.Advance(20 * time.Minute)
	c.Sweep()
	got := evs.take()
	if len(got) != 1 || got[0].Locked || got[0].Address != "198.51.100.1" {
		t.Fatalf("sweep after the lockout reported %+v, want one end", got)
	}
}

// Attempts during a lockout are reported with their number, once for each sweep
// that finds some, and the rest at the end. Other attempts are not.
func TestAttemptsDuringALockoutAreReportedByNumber(t *testing.T) {
	c, clk, evs := newCounter(testOptions)
	a, other := addr("2001:db8::1"), addr("2001:db8:0:1::1")
	for i := range 20 {
		c.Check(a, loginguard.Reader("x"))
		c.Fail(a, loginguard.Reader(fmt.Sprintf("x%d", i)))
	}
	want := func(when string, refused ...int) {
		t.Helper()
		if len(evs.refused) != len(refused) {
			t.Fatalf("%s: %+v; want %v", when, evs.refused, refused)
		}
		for i, ev := range evs.refused {
			if ev.Refused != refused[i] || ev.Address != "2001:db8::/64" {
				t.Fatalf("%s: %+v; want %v for 2001:db8::/64", when, evs.refused, refused)
			}
		}
		evs.refused = nil
	}
	c.Sweep()
	want("before a refused attempt")
	for range 1000 {
		c.Check(a, loginguard.Reader("x"))
		c.Check(other, loginguard.Reader("x"))
	}
	want("before the sweep")
	c.Sweep()
	want("the sweep", 1000)
	clk.Advance(time.Minute)
	c.Sweep()
	want("a quiet minute")
	c.Check(a, loginguard.Reader("x"))
	c.Check(a, loginguard.Reader("y"))
	clk.Advance(testOptions.Lockout)
	c.Check(a, loginguard.Reader("x")) // The lockout is over, so this one is not refused.
	want("the end", 2)
}

func TestLockoutAfterZeroTurnsTheLockoutOff(t *testing.T) {
	opts := testOptions
	opts.LockoutAfter = 0
	c, _, evs := newCounter(opts)
	a := addr("192.0.2.9")
	for range 100 {
		c.Fail(a, loginguard.Reader("x"))
	}
	if _, locked := c.Check(a, loginguard.Reader("y")); locked {
		t.Fatal("locked out with LockoutAfter = 0")
	}
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("reports with LockoutAfter = 0: %v", got)
	}
}

func TestSuccessClearsItsOwnNameAndTheWaitOfTheAddress(t *testing.T) {
	c, _, _ := newCounter(testOptions)
	a, other := addr("192.0.2.10"), addr("192.0.2.11")
	for range 4 {
		c.Fail(a, loginguard.Reader("carol"))
	}
	for range 5 {
		c.Fail(a, loginguard.Reader("dave"))
	}
	check(t, c, a, "nobody", 16*time.Second, false)
	c.Succeed(a, loginguard.Reader("carol"))
	// The next login from the address need not wait, unless its own name failed.
	check(t, c, a, "nobody", 0, false)
	check(t, c, other, "carol", 0, false)
	check(t, c, a, "dave", time.Second, false)
	check(t, c, other, "dave", time.Second, false)

	// The 5 failures of dave still count towards the lockout, and those of carol do not.
	for i := range testOptions.LockoutAfter - 5 {
		if _, locked := c.Check(a, loginguard.Reader("nobody")); locked {
			t.Fatalf("locked out after %d failures", 5+i)
		}
		c.Fail(a, loginguard.Reader(fmt.Sprintf("guess%d", i)))
	}
	if _, locked := c.Check(a, loginguard.Reader("nobody")); !locked {
		t.Fatal("the login of carol cleared the failures of dave")
	}
}

// Who has a login of their own cannot begin the count of their address anew with it.
func TestLoginsInBetweenDoNotPutOffTheLockout(t *testing.T) {
	c, clk, _ := newCounter(testOptions)
	a := addr("192.0.2.10")
	for i := range testOptions.LockoutAfter {
		if _, locked := c.Check(a, loginguard.Reader("mallory")); locked {
			t.Fatalf("locked out after %d failures", i)
		}
		c.Fail(a, loginguard.Reader(fmt.Sprintf("name%d", i)))
		c.Succeed(a, loginguard.Reader("mallory"))
		clk.Advance(5 * time.Minute)
	}
	if _, locked := c.Check(a, loginguard.Reader("mallory")); !locked {
		t.Fatalf("no lockout after %d failures for as many names", testOptions.LockoutAfter)
	}
}

// A device with an old password tries again each minute. Others behind the same address
// mistype their passwords now and then, and get in.
func TestOneWrongDeviceLocksOutNobodyElse(t *testing.T) {
	c, clk, evs := newCounter(testOptions)
	a := addr("192.0.2.10")
	for minute := range 4 * 60 {
		c.Fail(a, loginguard.Reader("device"))
		if minute%7 == 0 {
			name := fmt.Sprintf("reader%d", minute%5)
			if delay, locked := c.Check(a, loginguard.Reader(name)); locked || delay > time.Second {
				t.Fatalf("minute %d: %s waits for %s, locked out: %t", minute, name, delay, locked)
			}
			c.Fail(a, loginguard.Reader(name))
			c.Succeed(a, loginguard.Reader(name))
		}
		clk.Advance(time.Minute)
	}
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("lockouts: %v", got)
	}
	// The device itself waits, also if its owner logs in elsewhere.
	c.Succeed(addr("192.0.2.11"), loginguard.Reader("device"))
	for range 8 {
		c.Fail(a, loginguard.Reader("device"))
		c.Succeed(addr("192.0.2.11"), loginguard.Reader("device"))
	}
	if delay, _ := c.Check(a, loginguard.Reader("device")); delay < 8*time.Second {
		t.Fatalf("the device waits for %s", delay)
	}
	check(t, c, addr("192.0.2.11"), "device", 0, false)
}

// Failures of other names are cleared by none of the logins, however many there are. Past
// the number of names kept for an address, they still count.
func TestManyNamesFromOneAddressCount(t *testing.T) {
	opts := testOptions
	opts.LockoutAfter = 1000
	c, _, _ := newCounter(opts)
	a := addr("192.0.2.10")
	for i := range opts.LockoutAfter {
		if _, locked := c.Check(a, loginguard.Reader("x")); locked {
			t.Fatalf("locked out after %d failures", i)
		}
		c.Fail(a, loginguard.Reader(fmt.Sprintf("name%d", i)))
	}
	if _, locked := c.Check(a, loginguard.Reader("x")); !locked {
		t.Fatal("not locked out after 1000 failures")
	}
}

// Somebody with a login of their own must not begin the count anew while they guess the
// password of an admin.
func TestOnlyTheSameAdminClearsFailedLoginsOfAdmins(t *testing.T) {
	c, clk, _ := newCounter(testOptions)
	a := addr("192.0.2.10")
	locked := func() bool {
		_, locked := c.Check(a, loginguard.Reader("nobody"))
		return locked
	}
	for i := range testOptions.LockoutAfter {
		if locked() {
			t.Fatalf("locked out after %d failures", i)
		}
		c.FailAdmin(a, loginguard.Admin("kris"))
		c.Succeed(a, loginguard.Reader("carol"))
		c.SucceedAdmin(a, loginguard.Admin("guest"))
	}
	if !locked() {
		t.Fatal("the logins of others cleared the failures of an admin")
	}
	clk.Advance(testOptions.Lockout)

	// Who mistypes their own password begins anew, but not after another admin's name.
	for range 6 {
		c.FailAdmin(a, loginguard.Admin("kris"))
	}
	c.SucceedAdmin(a, loginguard.Admin("kris"))
	check(t, c, a, "nobody", 0, false)
	c.FailAdmin(a, loginguard.Admin("guest"))
	for range 5 {
		c.FailAdmin(a, loginguard.Admin("kris"))
	}
	c.SucceedAdmin(a, loginguard.Admin("kris"))
	check(t, c, a, "nobody", 2*time.Second, false)
}

// How many more failures, each for another name, lock out the address after these logins.
func TestWhatCountsTowardsTheLockout(t *testing.T) {
	a := addr("192.0.2.10")
	names := func(c *loginguard.Counter, n int) {
		for i := range n {
			c.Fail(a, loginguard.Reader(fmt.Sprintf("name%d", i)))
		}
	}
	for _, test := range []struct {
		name         string
		lockoutAfter int
		logins       func(c *loginguard.Counter)
		more         int
	}{
		{"none", 20, func(*loginguard.Counter) {}, 20},
		{"five failures of a name count", 20, func(c *loginguard.Counter) {
			for range 100 {
				c.Fail(a, loginguard.Reader("device"))
			}
		}, 15},
		{"all failures of an admin count", 20, func(c *loginguard.Counter) {
			for range 12 {
				c.FailAdmin(a, loginguard.Admin("kris"))
			}
		}, 8},
		{"the login of an admin clears their own", 20, func(c *loginguard.Counter) {
			for range 12 {
				c.FailAdmin(a, loginguard.Admin("kris"))
			}
			c.Fail(a, loginguard.Reader("carol"))
			c.SucceedAdmin(a, loginguard.Admin("kris"))
		}, 19},
		// An address has 100 names, and no login clears the failures of further ones.
		{"the login of the 100th name", 110, func(c *loginguard.Counter) {
			names(c, 101)
			c.Succeed(a, loginguard.Reader("name99"))
		}, 10},
		{"the login of the 101st name", 110, func(c *loginguard.Counter) {
			names(c, 101)
			c.Succeed(a, loginguard.Reader("name100"))
		}, 9},
	} {
		opts := testOptions
		opts.LockoutAfter = test.lockoutAfter
		c, _, _ := newCounter(opts)
		test.logins(c)
		more := 0
		for ; more <= test.lockoutAfter; more++ {
			if _, locked := c.Check(a, loginguard.Reader("nobody")); locked {
				break
			}
			c.Fail(a, loginguard.Reader(fmt.Sprintf("guess%d", more)))
		}
		if more != test.more {
			t.Errorf("%s: %d more failures lock out the address; want %d", test.name, more, test.more)
		}
	}
}

// The names of all addresses together have a limit too. Past it, the address whose
// latest failure is oldest is forgotten with its names, and no other.
func TestTheOldestAddressGoesWhenThereAreTooManyNames(t *testing.T) {
	opts := testOptions
	opts.LockoutAfter = 0
	c, _, _ := newCounter(opts)
	from := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}) }
	fail := func(address int, names ...int) {
		for _, name := range names {
			c.Fail(from(address), loginguard.Reader(fmt.Sprintf("n%d", name)))
		}
	}
	forgotten := func(address int) bool {
		delay, _ := c.Check(from(address), loginguard.Reader("nobody"))
		return delay == 0
	}
	const addresses, each = loginguard.MaxEntries / 100, 100
	for i := range addresses {
		for name := range each {
			fail(i, name)
		}
	}
	c.Succeed(from(5), loginguard.Reader("n0")) // Room for one name.
	fail(addresses, 0)
	if forgotten(0) {
		t.Fatal("an address is forgotten although there was room")
	}
	fail(addresses, 1)
	if !forgotten(0) || forgotten(1) {
		t.Fatalf("one name too many: the oldest address is forgotten: %v, the next: %v; want only the oldest", forgotten(0), forgotten(1))
	}
	// Its 100 names made room for the last one and 99 more.
	for name := 2; name < each; name++ {
		fail(addresses, name)
	}
	fail(addresses+1, 0)
	if forgotten(1) {
		t.Fatal("an address is forgotten although the first one made room")
	}
	fail(addresses+1, 1)
	if !forgotten(1) || forgotten(2) {
		t.Fatalf("again one too many: the second address is forgotten: %v, the third: %v; want only the second", forgotten(1), forgotten(2))
	}
}

func TestNameFailingFromManyAddressesIsDelayedButNeverLockedOut(t *testing.T) {
	c, _, evs := newCounter(testOptions)
	for i := range 200 {
		c.Fail(addr(fmt.Sprintf("10.0.%d.%d", i/250, i%250+1)), loginguard.Reader("dave"))
	}
	fresh := addr("203.0.113.5")
	check(t, c, fresh, "dave", 30*time.Second, false)
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("a name failing from many addresses caused reports: %v", got)
	}
}

func TestIPv6IsGroupedBy64AndIPv4KeptWhole(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":                   "192.0.2.1",
		"::ffff:192.0.2.1":            "192.0.2.1",
		"2001:db8:1:2:3:4:5:6":        "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1":        "2001:db8:1:2::/64",
		"fe80::1%eth0":                "fe80::/64",
		"2001:db8:1:3:0:0:0:1":        "2001:db8:1:3::/64",
		"2001:0db8:0001:0002:0:0:0:1": "2001:db8:1:2::/64",
	} {
		if got := loginguard.AddressKey(addr(in)); got != want {
			t.Errorf("AddressKey(%s) = %q, want %q", in, got, want)
		}
	}

	c, _, evs := newCounter(testOptions)
	for i := range 20 {
		c.Fail(addr(fmt.Sprintf("2001:db8:1:2::%x", i+1)), loginguard.Reader(fmt.Sprintf("u%d", i)))
	}
	if _, locked := c.Check(addr("2001:db8:1:2:aaaa::1"), loginguard.Reader("z")); !locked {
		t.Fatal("another address in the same /64 is not locked out")
	}
	if got := evs.take(); len(got) != 1 || got[0].Address != "2001:db8:1:2::/64" {
		t.Fatalf("reports = %+v, want one for 2001:db8:1:2::/64", got)
	}
	check(t, c, addr("2001:db8:1:3::1"), "z", 0, false)

	for i := range 20 {
		c.Fail(addr(fmt.Sprintf("192.0.2.%d", i+1)), loginguard.Reader(fmt.Sprintf("v%d", i)))
	}
	check(t, c, addr("192.0.2.100"), "z", 0, false)
}

func TestCountsExpireAfterTheWindow(t *testing.T) {
	c, clk, _ := newCounter(testOptions)
	a := addr("192.0.2.20")
	for range 6 {
		c.Fail(a, loginguard.Reader("erin"))
	}
	clk.Advance(10*time.Minute - time.Second)
	check(t, c, a, "erin", 2*time.Second, false)
	// A failure within the window keeps the count; the window runs from
	// the latest failure.
	c.Fail(a, loginguard.Reader("erin"))
	clk.Advance(10*time.Minute - time.Second)
	check(t, c, a, "erin", 4*time.Second, false)
	clk.Advance(time.Second)
	check(t, c, a, "erin", 0, false)
	// Counting starts again from nothing.
	c.Fail(a, loginguard.Reader("erin"))
	check(t, c, a, "erin", 0, false)

	// Sweep drops expired entries too, with the same result.
	for range 6 {
		c.Fail(a, loginguard.Reader("erin"))
	}
	clk.Advance(10 * time.Minute)
	c.Sweep()
	check(t, c, a, "erin", 0, false)
}

func TestEachTableDropsTheOldestEntryWhenFull(t *testing.T) {
	opts := testOptions
	opts.DelayAfter = 1
	opts.LockoutAfter = 1
	c, clk, evs := newCounter(opts)
	first := addr("10.0.0.1")
	c.Fail(first, loginguard.Reader("first"))
	clk.Advance(time.Second)
	c.Fail(addr("10.0.0.2"), loginguard.Reader("second"))
	clk.Advance(time.Second)
	evs.take()

	// MaxEntries - 1 further addresses and names fill both tables.
	for i := range loginguard.MaxEntries - 2 {
		c.Fail(addr(fmt.Sprintf("10.%d.%d.%d", 1+i>>16, i>>8&0xff, i&0xff)), loginguard.Reader(fmt.Sprintf("n%d", i)))
	}
	evs.take()
	check(t, c, addr("10.0.0.1"), "first", time.Second, true)

	// One more address and name drops the oldest of each, "first" and
	// 10.0.0.1, whose lockout is reported as ended.
	c.Fail(addr("172.16.0.1"), loginguard.Reader("newest"))
	got := evs.take()
	var ended []string
	for _, ev := range got {
		if !ev.Locked {
			ended = append(ended, ev.Address)
		}
	}
	if len(ended) != 1 || ended[0] != "10.0.0.1" {
		t.Fatalf("ended lockouts = %v, want [10.0.0.1]", ended)
	}
	check(t, c, addr("10.0.0.1"), "first", 0, false)
	check(t, c, addr("10.0.0.2"), "second", time.Second, true)
	check(t, c, addr("172.16.0.1"), "newest", time.Second, true)
}

// An address that a full table drops had no lockout that could end.
func TestADroppedAddressWithoutALockoutIsNotReported(t *testing.T) {
	c, _, evs := newCounter(testOptions)
	for i := range loginguard.MaxEntries + 1 {
		c.Fail(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}), loginguard.Reader("x"))
	}
	if got := evs.take(); len(got) != 0 {
		t.Errorf("reports without a lockout: %+v", got)
	}
}

func TestLongNamesAreCountedApart(t *testing.T) {
	c, _, _ := newCounter(testOptions)
	long := strings.Repeat("n", 10000)
	for range 5 {
		c.Fail(addr("192.0.2.30"), loginguard.Reader(long+"a"))
	}
	check(t, c, addr("192.0.2.31"), long+"a", time.Second, false)
	check(t, c, addr("192.0.2.31"), long+"b", 0, false)
}

func TestZeroOptionsTakeTheDefaultsWithoutLockout(t *testing.T) {
	c, clk, evs := newCounter(loginguard.Options{})
	a := addr("192.0.2.40")
	for range 4 {
		c.Fail(a, loginguard.Reader("f"))
	}
	check(t, c, a, "f", 0, false)
	for range 100 {
		c.Fail(a, loginguard.Reader("f"))
	}
	check(t, c, a, "f", loginguard.DefaultMaxDelay, false)
	if got := evs.take(); len(got) != 0 {
		t.Fatalf("zero options locked out: %v", got)
	}
	clk.Advance(loginguard.DefaultWindow)
	check(t, c, a, "f", 0, false)

	d := loginguard.DefaultOptions()
	if d != (loginguard.Options{Window: 10 * time.Minute, DelayAfter: 5, MaxDelay: 30 * time.Second,
		LockoutAfter: 20, Lockout: 15 * time.Minute}) {
		t.Fatalf("DefaultOptions() = %+v", d)
	}
}

func TestConcurrentUse(t *testing.T) {
	c, _, _ := newCounter(testOptions)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 500 {
				a := addr(fmt.Sprintf("10.%d.%d.%d", g, i>>8, i&0xff))
				c.Check(a, loginguard.Reader("shared"))
				c.Fail(a, loginguard.Reader("shared"))
				if i%7 == 0 {
					c.Succeed(a, loginguard.Reader(fmt.Sprintf("u%d", i)))
				}
				if i%50 == 0 {
					c.Sweep()
				}
			}
		})
	}
	wg.Wait()
}
