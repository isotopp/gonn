// Package loginguard counts failed logins in memory, per source address and
// per login name, and answers for each attempt how long to delay it and
// whether its address is locked out (ADR 0001 of the security review). It
// knows nothing about NNTP or HTTP: the services that check passwords ask it
// before each attempt and tell it the outcome.
//
// An address is an IPv4 address, or the /64 prefix of an IPv6 address. After
// Options.DelayAfter failures of an address or a name, each further attempt
// for it waits: 1 s, then twice as long per further failure, up to
// Options.MaxDelay. After Options.LockoutAfter failures an address is locked
// out for Options.Lockout. A name is never locked out, so nobody can keep a
// real account from logging in by guessing at it. A count ends Options.Window
// after its latest failure, and a success clears the counts of its address
// and its name.
//
// Failed logins of admins are the exception (FailAdmin): only the same admin clears
// them from the count of an address. Otherwise anybody with a login of their own could
// guess the password of an admin for ever, and log in now and then to begin anew.
package loginguard

import (
	"container/list"
	"crypto/sha256"
	"net/netip"
	"sync"
	"time"
)

// The defaults of the GONN_LOGIN_* settings.
const (
	DefaultWindow       = 10 * time.Minute
	DefaultDelayAfter   = 5
	DefaultMaxDelay     = 30 * time.Second
	DefaultLockoutAfter = 20
	DefaultLockout      = 15 * time.Minute
)

// MaxEntries bounds each table, of addresses and of names. A failure for a
// new key in a full table drops the key whose latest failure is oldest.
const MaxEntries = 100_000

// firstDelay is the delay of the first attempt past DelayAfter failures.
const firstDelay = time.Second

// maxNameKey is the longest name kept as its own table key. Longer names are
// kept as a hash, so a table of MaxEntries names stays small whatever
// length a client sends.
const maxNameKey = 64

// Options are the thresholds of a Counter. New replaces a zero Window,
// DelayAfter, MaxDelay or Lockout with its default. A zero LockoutAfter
// turns the address lockout off.
type Options struct {
	// Window is how long a count lasts after its latest failure.
	Window time.Duration
	// DelayAfter is the number of failures after which attempts wait.
	DelayAfter int
	// MaxDelay caps the wait.
	MaxDelay time.Duration
	// LockoutAfter is the number of failures of an address that locks it
	// out. Zero turns the lockout off.
	LockoutAfter int
	// Lockout is how long an address stays locked out.
	Lockout time.Duration
}

// DefaultOptions returns the defaults of the GONN_LOGIN_* settings.
func DefaultOptions() Options {
	return Options{
		Window:       DefaultWindow,
		DelayAfter:   DefaultDelayAfter,
		MaxDelay:     DefaultMaxDelay,
		LockoutAfter: DefaultLockoutAfter,
		Lockout:      DefaultLockout,
	}
}

// Event reports that an address entered or left a lockout. Each lockout is
// reported once when it starts and once when it ends.
type Event struct {
	// Address is the address key, as AddressKey returns it.
	Address string
	// Locked is true when the lockout starts and false when it ends.
	Locked bool
	// At is when the lockout started or ended. An end is reported at the
	// first call that notices it, but At is the moment it ended, unless the
	// address was dropped from a full table, which ends its lockout then.
	At time.Time
	// Until is, for a start, when the lockout will end.
	Until time.Time
}

// entry is the count of one address or name.
type entry struct {
	key      string
	failures int
	last     time.Time     // latest failure
	until    time.Time     // end of the address lockout; zero when not locked out
	element  *list.Element // in table.order

	// admin is how many of the failures were logins of admins, for the name adminKey, or
	// for several if severalAdmins. Only an address has them.
	admin         int
	adminKey      string
	severalAdmins bool
}

// table holds the entries of one kind, ordered by latest failure, oldest
// first.
type table struct {
	entries map[string]*entry
	order   list.List
}

func (t *table) init() { t.entries = map[string]*entry{} }

func (t *table) remove(e *entry) {
	t.order.Remove(e.element)
	delete(t.entries, e.key)
}

// Counter counts failed logins. It is safe for concurrent use.
type Counter struct {
	opts   Options
	now    func() time.Time
	report func(Event)

	mu        sync.Mutex
	addresses table
	names     table
}

// New returns a counter with the given thresholds. now is its clock, and
// nil selects time.Now. report receives each lockout start and end, outside
// the counter's lock; nil discards them.
func New(opts Options, now func() time.Time, report func(Event)) *Counter {
	defaults := DefaultOptions()
	if opts.Window <= 0 {
		opts.Window = defaults.Window
	}
	if opts.DelayAfter <= 0 {
		opts.DelayAfter = defaults.DelayAfter
	}
	if opts.MaxDelay <= 0 {
		opts.MaxDelay = defaults.MaxDelay
	}
	if opts.Lockout <= 0 {
		opts.Lockout = defaults.Lockout
	}
	if opts.LockoutAfter < 0 {
		opts.LockoutAfter = 0
	}
	if now == nil {
		now = time.Now
	}
	if report == nil {
		report = func(Event) {}
	}
	c := &Counter{opts: opts, now: now, report: report}
	c.addresses.init()
	c.names.init()
	return c
}

// AddressKey is the key an address is counted under: an IPv4 address, also
// one mapped into IPv6, as itself, and an IPv6 address as its /64 prefix,
// without a zone.
func AddressKey(addr netip.Addr) string {
	addr = addr.Unmap().WithZone("")
	if !addr.Is6() {
		return addr.String()
	}
	prefix, _ := addr.Prefix(64)
	return prefix.String()
}

// nameKey is the key a name is counted under: the name itself, or a hash of
// a long one.
func nameKey(name string) string {
	if len(name) <= maxNameKey {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	// Longer than any name kept as itself, so the two kinds of key never
	// meet.
	return name[:maxNameKey] + string(sum[:])
}

// Check returns how long an attempt from addr for name must wait before its
// answer, the larger of the address's and the name's delay, and whether
// addr is locked out. It counts nothing.
func (c *Counter) Check(addr netip.Addr, name string) (delay time.Duration, lockedOut bool) {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	a := c.addressEntry(AddressKey(addr), now, &events)
	n := c.nameEntry(nameKey(name), now)
	if a != nil {
		delay = c.delay(a.failures)
		lockedOut = !a.until.IsZero()
	}
	if n != nil {
		delay = max(delay, c.delay(n.failures))
	}
	return delay, lockedOut
}

// Fail counts a failed login from addr for name. When it brings the
// address to LockoutAfter failures, the address is locked out, and the
// start is reported. A failure while locked out does not extend the
// lockout.
func (c *Counter) Fail(addr netip.Addr, name string) { c.fail(addr, name, false) }

// FailAdmin is Fail for a login to the admin interface.
func (c *Counter) FailAdmin(addr netip.Addr, name string) { c.fail(addr, name, true) }

func (c *Counter) fail(addr netip.Addr, name string, admin bool) {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()

	key := AddressKey(addr)
	a := c.addressEntry(key, now, &events)
	if a == nil {
		a = c.insert(&c.addresses, key, now, &events)
	}
	c.count(&c.addresses, a, now)
	if admin {
		a.severalAdmins = a.severalAdmins || a.admin > 0 && a.adminKey != nameKey(name)
		a.admin, a.adminKey = a.admin+1, nameKey(name)
	}
	if c.opts.LockoutAfter > 0 && a.until.IsZero() && a.failures >= c.opts.LockoutAfter {
		a.until = now.Add(c.opts.Lockout)
		events = append(events, Event{Address: key, Locked: true, At: now, Until: a.until})
	}

	key = nameKey(name)
	n := c.nameEntry(key, now)
	if n == nil {
		n = c.insert(&c.names, key, now, nil)
	}
	c.count(&c.names, n, now)
}

// Succeed clears the counts of addr and of name after a successful login.
// It does not lift a lockout of addr; the caller refuses a locked-out
// address before it checks a password. Failed logins of admins stay in the count of addr.
func (c *Counter) Succeed(addr netip.Addr, name string) { c.succeed(addr, name, false) }

// SucceedAdmin is Succeed for a login to the admin interface. It also clears the failed
// logins of admins, if all were for name.
func (c *Counter) SucceedAdmin(addr netip.Addr, name string) { c.succeed(addr, name, true) }

func (c *Counter) succeed(addr netip.Addr, name string, admin bool) {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if a := c.addressEntry(AddressKey(addr), now, &events); a != nil {
		switch {
		case a.admin > 0 && (!admin || a.severalAdmins || a.adminKey != nameKey(name)):
			a.failures = a.admin
		case a.until.IsZero():
			c.addresses.remove(a)
		default:
			a.failures, a.admin = 0, 0
		}
	}
	if n := c.nameEntry(nameKey(name), now); n != nil {
		c.names.remove(n)
	}
}

// Sweep drops every expired count and reports every lockout that has
// ended. Without it, an entry goes only when it is next looked up or when
// a full table drops it, and a lockout's end is reported only at the next
// attempt from that address; the daemon calls it periodically.
func (c *Counter) Sweep() {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for key := range c.addresses.entries {
		c.addressEntry(key, now, &events)
	}
	for key := range c.names.entries {
		c.nameEntry(key, now)
	}
}

// addressEntry returns the live entry of an address key, or nil. It ends
// a lockout that is over, reporting it, and drops the entry then: counting
// starts again from nothing after a lockout. It drops an expired entry.
func (c *Counter) addressEntry(key string, now time.Time, events *[]Event) *entry {
	e := c.addresses.entries[key]
	if e == nil {
		return nil
	}
	if !e.until.IsZero() {
		if now.Before(e.until) {
			return e
		}
		*events = append(*events, Event{Address: key, Locked: false, At: e.until})
		c.addresses.remove(e)
		return nil
	}
	if c.expired(e, now) {
		c.addresses.remove(e)
		return nil
	}
	return e
}

// nameEntry returns the live entry of a name key, or nil. It drops an
// expired entry.
func (c *Counter) nameEntry(key string, now time.Time) *entry {
	e := c.names.entries[key]
	if e == nil {
		return nil
	}
	if c.expired(e, now) {
		c.names.remove(e)
		return nil
	}
	return e
}

func (c *Counter) expired(e *entry, now time.Time) bool {
	return !now.Before(e.last.Add(c.opts.Window))
}

// insert adds a new entry to t, first dropping the oldest when t is full.
// A dropped address that is locked out has its lockout end reported.
func (c *Counter) insert(t *table, key string, now time.Time, events *[]Event) *entry {
	if len(t.entries) >= MaxEntries {
		oldest := t.order.Front().Value.(*entry)
		if !oldest.until.IsZero() && events != nil {
			*events = append(*events, Event{Address: oldest.key, Locked: false, At: now})
		}
		t.remove(oldest)
	}
	e := &entry{key: key}
	e.element = t.order.PushBack(e)
	t.entries[key] = e
	return e
}

// count adds a failure to e and moves it to the newest end of t.
func (c *Counter) count(t *table, e *entry, now time.Time) {
	e.failures++
	e.last = now
	t.order.MoveToBack(e.element)
}

// delay is the wait for an attempt after the given number of failures.
func (c *Counter) delay(failures int) time.Duration {
	if failures < c.opts.DelayAfter {
		return 0
	}
	d := firstDelay
	for range failures - c.opts.DelayAfter {
		if d >= c.opts.MaxDelay {
			break
		}
		d *= 2
	}
	return min(d, c.opts.MaxDelay)
}

func (c *Counter) emit(events []Event) {
	for _, ev := range events {
		c.report(ev)
	}
}
