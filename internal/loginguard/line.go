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
	lost    chan struct{} // nil if the place cannot be lost
	waiting *list.Element // in its line, until it is ready or lost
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

// Lost is closed when p gave way to a later attempt before its turn (JoinLatest).
// Then it is never ready.
func (p *Place) Lost() <-chan struct{} { return p.lost }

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
	// slow is set once the name has a delay from its failures from this address, until
	// it succeeds from there. The count of the address may end earlier, while
	// the name keeps its delay.
	slow bool
}

// Join puts an attempt from addr for name in line. Its caller waits until the
// place is ready, then asks Check, and leaves after it called Fail or Succeed.
// Attempts run side by side only while they could all fail without a delay for
// the next one. From then on they run one after the other, so a client that
// sends many at once does not get more of them checked than one that waits for
// each answer. A failure from elsewhere does not count here: nobody can make
// the owner of a name wait in line.
func (c *Counter) Join(addr netip.Addr, name Account) *Place {
	return c.join(addr, name, nil)
}

// JoinLatest is Join for a service that does not see when a waiting client has
// gone. Once the name has a delay from its failures from addr, only the latest of
// these attempts keeps waiting. The others lose their place. So clients that give up
// and come back leave at most one attempt behind besides the one whose turn it is,
// and somebody who comes after them does not wait for them all.
func (c *Counter) JoinLatest(addr netip.Addr, name Account) *Place {
	return c.join(addr, name, make(chan struct{}))
}

func (c *Counter) join(addr netip.Addr, name Account, lost chan struct{}) *Place {
	key := lineKey{AddressKey(addr), nameKey(name)}
	p := newPlace(func(p *Place) { c.leave(key, p) })
	p.lost = lost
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
	select {
	case <-p.lost: // It is out of the line already.
		return
	default:
	}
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
// always may, so a line with somebody waiting has somebody running. If the next
// attempt has a delay, those that can lose their place do, except the latest.
func (c *Counter) admit(key lineKey, l *line, events *[]Event) {
	if l.waiting.Len() == 0 {
		return
	}
	limit := c.opts.DelayAfter
	if a := c.addressEntry(key.address, c.now(), events); a != nil {
		limit -= a.names[key.name].failures()
	}
	if l.slow = l.slow || limit <= 0; l.slow {
		limit = 1
	}
	for l.waiting.Len() > 0 && l.running < limit {
		p := l.waiting.Remove(l.waiting.Front()).(*Place)
		p.waiting = nil
		close(p.ready)
		l.running++
	}
	if !l.slow {
		return
	}
	latest := true
	for e := l.waiting.Back(); e != nil; {
		p, before := e.Value.(*Place), e.Prev()
		if p.lost != nil && !latest {
			l.waiting.Remove(e)
			p.waiting = nil
			close(p.lost)
		}
		latest = latest && p.lost == nil
		e = before
	}
}
