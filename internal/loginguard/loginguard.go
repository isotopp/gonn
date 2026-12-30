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
// after its latest failure.
//
// At most maxPerName failures of one name count for an address. So one device
// with an old password does not lock out the others behind its address, and
// who tries many names is locked out.
//
// A success clears the count of its name, and what that name added to the count
// of its address. The failures of other names stay. Otherwise anybody with a
// login of their own could guess the passwords of others for ever, and log in
// now and then to begin anew. But the delay of the address begins anew with
// each success, so others behind it do not wait for the failures of a device.
//
// Failed logins of admins (FailAdmin) count in full, however many are for one
// name, and only the same admin clears them.
//
// The attempts for one name from one address wait in line (Join).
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

// maxPerName is how many failures of one name count towards the lockout of an
// address.
const maxPerName = 5

// maxNames bounds the names kept for one address. The failures of further names
// count too, but no success clears them. MaxEntries bounds the names of all
// addresses together: past it, the address whose latest failure is oldest goes.
const maxNames = 100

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

// Event reports that an address entered or left a lockout, or how many attempts
// a lockout refused. Each lockout is reported once when it starts and once when
// it ends.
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
	// Refused, if it is not 0, makes this a report on a lockout that goes on: so
	// many attempts were refused since the last such report.
	Refused int
}

// entry is the count of one address or name.
type entry struct {
	key      string
	failures int           // for an address, those that count towards the lockout
	last     time.Time     // latest failure that counted
	element  *list.Element // in table.order

	// The rest is for addresses only.

	until   time.Time // end of the lockout; zero when not locked out
	refused int       // attempts refused by the lockout and not reported yet
	// recent is how many of the failures delay the next attempt: those since
	// the latest success, and all of admins.
	recent int
	admin  int                      // how many of the failures were logins of admins
	names  map[string]*nameFailures // by name key; empty during a lockout
}

// nameFailures are the failures of one name from one address.
type nameFailures struct {
	users  int // of readers and peers; at most maxPerName count for the address
	admins int
}

// failures is how many there are; none for nil.
func (n *nameFailures) failures() int {
	if n == nil {
		return 0
	}
	return n.users + n.admins
}

// table holds the entries of one kind, ordered by latest failure, oldest
// first.
type table struct {
	entries map[string]*entry
	order   list.List
	names   int // in the names of all entries
}

func (t *table) init() { t.entries = map[string]*entry{} }

func (t *table) remove(e *entry) {
	t.forgetNames(e)
	t.order.Remove(e.element)
	delete(t.entries, e.key)
}

// forgetNames drops the names of e.
func (t *table) forgetNames(e *entry) {
	t.names -= len(e.names)
	e.names = nil
}

// Counter counts failed logins. It is safe for concurrent use.
type Counter struct {
	opts   Options
	now    func() time.Time
	report func(Event)

	mu        sync.Mutex
	addresses table
	names     table
	lines     map[lineKey]*line

	tally tally

	failed func(service, name string, addr netip.Addr)
}

// OnFailure makes Failed call do. Call it before the Counter is used.
func (c *Counter) OnFailure(do func(service, name string, addr netip.Addr)) { c.failed = do }

// Failed tells of a failed login beside its line in the log (LogFailure), with the same
// values. Call it before Fail, which can report a lockout.
func (c *Counter) Failed(service, name string, addr netip.Addr) {
	if c.failed != nil {
		c.failed(service, name, addr)
	}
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
	c := &Counter{opts: opts, now: now, report: report, lines: map[lineKey]*line{}}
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

// nameKey is the key an account is counted under: the name with its kind, or a
// hash of a long one.
func nameKey(account Account) string {
	name := account.key
	if len(name) <= maxNameKey {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	// Longer than any name kept as itself, so the two kinds of key never
	// meet.
	return name[:maxNameKey] + string(sum[:])
}

// Check returns how long an attempt from addr for name must wait before its
// answer, and whether addr is locked out. The delay is the largest of those of
// the address, of the name, and of the name from this address. The caller
// refuses an attempt from a locked-out address without a log line: Check counts
// it, and Sweep reports how many there were. It counts nothing else.
func (c *Counter) Check(addr netip.Addr, name Account) (delay time.Duration, lockedOut bool) {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	a := c.addressEntry(AddressKey(addr), now, &events)
	key := nameKey(name)
	n := c.nameEntry(key, now)
	if a != nil {
		delay = max(c.delay(a.recent), c.delay(a.names[key].failures()))
		if lockedOut = !a.until.IsZero(); lockedOut {
			a.refused++
		}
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
func (c *Counter) Fail(addr netip.Addr, name Account) { c.fail(addr, name, false) }

// FailAdmin is Fail for a login to the admin interface.
func (c *Counter) FailAdmin(addr netip.Addr, name Account) { c.fail(addr, name, true) }

func (c *Counter) fail(addr netip.Addr, name Account, admin bool) {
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
	c.countAtAddress(a, nameKey(name), admin, now, &events)
	if c.opts.LockoutAfter > 0 && a.until.IsZero() && a.failures >= c.opts.LockoutAfter {
		a.until = now.Add(c.opts.Lockout)
		c.addresses.forgetNames(a)
		events = append(events, Event{Address: key, Locked: true, At: now, Until: a.until})
	}

	key = nameKey(name)
	n := c.nameEntry(key, now)
	if n == nil {
		n = c.insert(&c.names, key, now, &events)
	}
	c.count(&c.names, n, now)
}

// countAtAddress adds a failure for the name key to a, unless enough of that
// name count already. One that does not count does not prolong the count either:
// a device that tries for ever would keep the failures of others alive.
func (c *Counter) countAtAddress(a *entry, name string, admin bool, now time.Time, events *[]Event) {
	if !a.until.IsZero() {
		return
	}
	n := a.names[name]
	if admin || n == nil || n.users < maxPerName {
		c.count(&c.addresses, a, now)
		a.recent++
	}
	if admin {
		a.admin++
	}
	if n == nil {
		if len(a.names) >= maxNames {
			return
		}
		for c.addresses.names >= MaxEntries {
			c.dropOldest(&c.addresses, now, events)
		}
		if a.names == nil {
			a.names = map[string]*nameFailures{}
		}
		n = &nameFailures{}
		a.names[name] = n
		c.addresses.names++
	}
	if admin {
		n.admins++
	} else {
		n.users++
	}
}

// Succeed clears the count of name after a successful login, and the failures
// of name in the count of addr. The delay of addr begins anew, but for failed
// logins of admins. It does not lift a lockout of addr; the caller refuses a
// locked-out address before it checks a password.
func (c *Counter) Succeed(addr netip.Addr, name Account) { c.succeed(addr, name, false) }

// SucceedAdmin is Succeed for a login to the admin interface. It clears the failed
// logins of admins, if all were for name.
func (c *Counter) SucceedAdmin(addr netip.Addr, name Account) { c.succeed(addr, name, true) }

func (c *Counter) succeed(addr netip.Addr, name Account, admin bool) {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	key := nameKey(name)
	if l := c.lines[lineKey{AddressKey(addr), key}]; l != nil {
		l.slow = false
	}
	if a := c.addressEntry(AddressKey(addr), now, &events); a != nil && a.until.IsZero() {
		if n := a.names[key]; n != nil {
			a.failures -= min(n.users, maxPerName)
			n.users = 0
			if admin && n.admins == a.admin {
				a.failures -= n.admins
				n.admins, a.admin = 0, 0
			}
			if n.admins == 0 {
				delete(a.names, key)
				c.addresses.names--
			}
		}
		a.recent = a.admin
		if a.failures == 0 {
			c.addresses.remove(a)
		}
	}
	if n := c.nameEntry(key, now); n != nil {
		c.names.remove(n)
	}
}

// Sweep drops every expired count, reports every lockout that has ended, and
// for each that goes on how many attempts it refused since the last call, if
// there were any. Without it, an entry goes only when it is next looked up or when
// a full table drops it, and a lockout's end is reported only at the next
// attempt from that address; the daemon calls it periodically. It also logs the logins
// that found no free slot and are not in the log yet.
func (c *Counter) Sweep() {
	c.tally.sweepBusy(c.now())
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for key := range c.addresses.entries {
		if a := c.addressEntry(key, now, &events); a != nil {
			reportRefused(a, now, &events)
		}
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
		reportRefused(e, e.until, events)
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

// reportRefused reports the attempts that the lockout of a refused since the last
// report, if there are any.
func reportRefused(a *entry, now time.Time, events *[]Event) {
	if a.refused > 0 {
		*events = append(*events, Event{Address: a.key, Locked: true, At: now, Until: a.until, Refused: a.refused})
		a.refused = 0
	}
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
func (c *Counter) insert(t *table, key string, now time.Time, events *[]Event) *entry {
	if len(t.entries) >= MaxEntries {
		c.dropOldest(t, now, events)
	}
	e := &entry{key: key}
	e.element = t.order.PushBack(e)
	t.entries[key] = e
	return e
}

// dropOldest drops the entry of t whose latest failure is oldest. If it is a
// locked-out address, the end of its lockout is reported.
func (c *Counter) dropOldest(t *table, now time.Time, events *[]Event) {
	oldest := t.order.Front().Value.(*entry)
	if !oldest.until.IsZero() {
		reportRefused(oldest, now, events)
		*events = append(*events, Event{Address: oldest.key, Locked: false, At: now})
	}
	t.remove(oldest)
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
