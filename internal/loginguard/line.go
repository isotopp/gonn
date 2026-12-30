package loginguard

import (
	"container/list"
	"net/netip"
	"sync"
)

// Place is a place in a line. Whoever has one waits for Ready, does what the
// line is for, and calls Leave, also without having been ready.
type Place struct {
	ready   chan struct{}
	waiting *list.Element // in its line, until it is ready
	leave   func()
}

// newPlace returns a place that calls leave once.
func newPlace(leave func(*Place)) *Place {
	p := &Place{ready: make(chan struct{})}
	p.leave = sync.OnceFunc(func() { leave(p) })
	return p
}

// Ready is closed when it is the turn of p.
func (p *Place) Ready() <-chan struct{} { return p.ready }

// Leave gives the place up and lets the next one in. It may be called more
// than once.
func (p *Place) Leave() { p.leave() }

// lineKey is whose attempts wait in one line.
type lineKey struct{ address, name string }

// line holds the attempts for one name from one address. It exists while
// there are any.
type line struct {
	running int       // attempts whose turn it is
	waiting list.List // of *Place, by arrival
}

// Join puts an attempt from addr for name in line. Its caller waits until the
// place is ready, then asks Check, and leaves after it called Fail or Succeed.
// Attempts run side by side only while they could all fail without a delay for
// the next one. From then on they run one after the other, so a client that
// sends many at once does not get more of them checked than one that waits for
// each answer. A failure from elsewhere does not count here: nobody can make
// the owner of a name wait in line.
func (c *Counter) Join(addr netip.Addr, name string) *Place {
	key := lineKey{AddressKey(addr), nameKey(name)}
	p := newPlace(func(p *Place) { c.leave(key, p) })
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.lines[key]
	if l == nil {
		l = &line{}
		c.lines[key] = l
	}
	p.waiting = l.waiting.PushBack(p)
	c.admit(key, l, &events)
	return p
}

// leave takes p out of its line.
func (c *Counter) leave(key lineKey, p *Place) {
	var events []Event
	defer func() { c.emit(events) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.lines[key]
	if p.waiting == nil {
		l.running--
	} else {
		l.waiting.Remove(p.waiting)
	}
	c.admit(key, l, &events)
	if l.running == 0 {
		delete(c.lines, key)
	}
}

// admit makes those at the front of l ready, as far as they may run now. One
// always may, so a line with somebody waiting has somebody running.
func (c *Counter) admit(key lineKey, l *line, events *[]Event) {
	if l.waiting.Len() == 0 {
		return
	}
	limit := c.opts.DelayAfter
	if a := c.addressEntry(key.address, c.now(), events); a != nil {
		limit -= a.names[key.name].failures()
	}
	for l.waiting.Len() > 0 && l.running < max(1, limit) {
		p := l.waiting.Remove(l.waiting.Front()).(*Place)
		p.waiting = nil
		close(p.ready)
		l.running++
	}
}
