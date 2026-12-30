package loginguard

import (
	"container/list"
	"net/netip"
	"sync"
)

// Slots are the places for password checks that run at once. Those who wait for
// one are served in turn by network, and within one network by arrival. So a
// network with hundreds of logins delays those of others by a check or two, and
// nobody is refused for it. It is safe for concurrent use.
type Slots struct {
	mu       sync.Mutex
	free     int
	networks map[netip.Prefix]*network // those with somebody waiting
	turns    list.List                 // of *network; the first is next
}

// network is an IPv4 address, or an IPv6 /48, which is what a customer of a
// provider often has.
type network struct {
	prefix  netip.Prefix
	waiting list.List // of *Place, by arrival
	turn    *list.Element
}

// NewSlots returns n slots, all free.
func NewSlots(n int) *Slots {
	return &Slots{free: n, networks: map[netip.Prefix]*network{}}
}

// Join asks for a slot for a login from addr. The caller has one once the place
// is ready, and Leave gives it back, or gives up the wait for it.
func (s *Slots) Join(addr netip.Addr) *Place {
	addr = addr.Unmap().WithZone("")
	bits := addr.BitLen()
	if addr.Is6() {
		bits = 48
	}
	prefix, _ := addr.Prefix(bits)
	var n *network // that p waits in
	p := newPlace(func(p *Place) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.waiting == nil {
			s.free++
			s.serve()
			return
		}
		n.waiting.Remove(p.waiting)
		if n.waiting.Len() == 0 {
			s.drop(n)
		}
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	n = s.networks[prefix]
	if n == nil {
		n = &network{prefix: prefix}
		n.turn = s.turns.PushBack(n)
		s.networks[prefix] = n
	}
	p.waiting = n.waiting.PushBack(p)
	s.serve()
	return p
}

// serve gives the free slots to those whose turn it is.
func (s *Slots) serve() {
	for s.free > 0 && s.turns.Len() > 0 {
		n := s.turns.Front().Value.(*network)
		p := n.waiting.Remove(n.waiting.Front()).(*Place)
		if n.waiting.Len() == 0 {
			s.drop(n)
		} else {
			s.turns.MoveToBack(n.turn)
		}
		s.free--
		p.waiting = nil
		close(p.ready)
	}
}

// drop forgets a network in which nobody waits any more.
func (s *Slots) drop(n *network) {
	s.turns.Remove(n.turn)
	delete(s.networks, n.prefix)
}
