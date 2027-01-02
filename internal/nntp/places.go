package nntp

import (
	"net"
	"net/netip"
	"slices"
	"sync"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/loginguard"
)

// sessionPlaces has a place for each open session of a service, and shares them
// out, so that nobody can take all of them:
//
//   - Sessions that have not logged in may have half of the places, and
//     perAddress of them may come from one address. An address is an IPv4 address
//     alone, or an IPv6 address with the rest of its /64, as the login failure
//     counter groups them (loginguard.AddressKey).
//   - Each peer may have a quarter, by login or as a legacy peer.
//   - Readers together may have three quarters, and each account as many as
//     Settings.SessionsPerReader says.
//
// Every share is at least one place. If a session would have to wait for its
// login and no place is left for that, it gets the place of another that waits:
// see findRoom.
//
// Its lock is a leaf.
type sessionPlaces struct {
	limit        int
	waitingLimit int
	perAddress   int
	perPeer      int
	readersLimit int

	mu        sync.Mutex
	open      int
	waiting   []*place // Those that have not logged in, in the order they came.
	byAddress map[string]int
	byNetwork map[netip.Prefix]int
	peers     map[string]int
	readers   map[string]int // By the ID of the account.
	reading   int            // The sum of readers.
}

func newSessionPlaces(sessionLimit, perAddress int) *sessionPlaces {
	return &sessionPlaces{
		limit:        sessionLimit,
		waitingLimit: max(1, sessionLimit/2),
		perAddress:   max(1, perAddress),
		perPeer:      max(1, sessionLimit/4),
		readersLimit: max(1, sessionLimit*3/4),
		byAddress:    make(map[string]int),
		byNetwork:    make(map[netip.Prefix]int),
		peers:        make(map[string]int),
		readers:      make(map[string]int),
	}
}

// place is the place of one session. It counts among those that wait for a
// login, for a peer, or for a reader account. A paused legacy peer counts for the
// peer and waits as well.
type place struct {
	places  *sessionPlaces
	remote  net.Addr
	address string
	network netip.Prefix
	end     func() // Ends the session. It must not wait.

	// These belong to places.mu.
	waits  bool
	peer   string
	reader string
	left   bool
}

// addressNetwork is the network that an address counts for when sessions
// compete for a place before the login: its IPv4 /24 or IPv6 /48, which is about
// what one customer or one hoster's machine gets at most.
func addressNetwork(addr netip.Addr) netip.Prefix {
	addr = addr.Unmap().WithZone("")
	bits := 48
	if addr.Is4() {
		bits = 24
	}
	network, _ := addr.Prefix(bits) // The zero value for no address.
	return network
}

// admit gives a new session from remote a place, or returns the reason that it
// gets none. peer is the legacy peer that it is from, else empty, and waits says
// whether it needs a login. end ends the session if its place goes to another;
// the caller calls leave when the session has ended, in any case. displaced is
// the session that had to go, if any.
func (s *sessionPlaces) admit(remote net.Addr, peer string, waits bool, end func()) (p, displaced *place, refusal *nntpReply) {
	addr := remoteAddr(remote)
	p = &place{places: s, remote: remote, address: loginguard.AddressKey(addr), network: addressNetwork(addr), end: end}
	s.mu.Lock()
	defer s.mu.Unlock()
	if displaced, refusal = s.findRoom(p, waits, s.open >= s.limit); refusal != nil {
		return nil, nil, refusal
	}
	if peer != "" && s.peers[peer] >= s.perPeer {
		return nil, nil, &refusedPeer
	}
	displaced.displace()
	s.open++
	if waits {
		p.startWaiting()
	}
	if peer != "" {
		p.peer = peer
		s.peers[peer]++
	}
	return p, displaced, nil
}

// findRoom looks for room for p, which has to wait for a login if waits is set, and
// finds all places taken if full is set. If there is none, it returns the session
// that is to go: the oldest before its login, of the network that has the most of
// them. So one network cannot keep the others out by connecting and never logging
// in, and it gains nothing by connecting more: within the network with the most, the
// newcomer is refused. A legacy peer that feeds is known already, so it always gets
// a place.
func (s *sessionPlaces) findRoom(p *place, waits, full bool) (displaced *place, refusal *nntpReply) {
	addressFull := waits && s.byAddress[p.address] >= s.perAddress
	switch {
	case full:
		refusal = &refusedSessions
	case waits && len(s.waiting) >= s.waitingLimit:
		refusal = &refusedWaiting
	case addressFull:
		return nil, &refusedWaitingFromAddr
	default:
		return nil, nil
	}
	most := 0
	for _, count := range s.byNetwork {
		most = max(most, count)
	}
	if most == 0 || waits && s.byNetwork[p.network] >= most {
		return nil, refusal
	}
	if addressFull {
		return nil, &refusedWaitingFromAddr
	}
	oldest := slices.IndexFunc(s.waiting, func(w *place) bool { return s.byNetwork[w.network] == most })
	return s.waiting[oldest], nil
}

// displace takes the place from a session and ends it. It requires places.mu, and
// does nothing for nil.
func (p *place) displace() {
	if p != nil {
		p.leaveLocked()
		p.end()
	}
}

// startWaiting requires places.mu, and that there is room.
func (p *place) startWaiting() {
	s := p.places
	p.waits = true
	s.waiting = append(s.waiting, p)
	s.byAddress[p.address]++
	s.byNetwork[p.network]++
}

// stopWaiting requires places.mu.
func (p *place) stopWaiting() {
	if !p.waits {
		return
	}
	s := p.places
	p.waits = false
	i := slices.Index(s.waiting, p)
	s.waiting = slices.Delete(s.waiting, i, i+1)
	takeOne(s.byAddress, p.address)
	takeOne(s.byNetwork, p.network)
}

// logInPeer counts the session for the peer after its login, or returns the
// reason that it must end.
func (p *place) logInPeer(peer string) (refusal *nntpReply) {
	s := p.places
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case p.left:
		return &refusedDisplaced
	case s.peers[peer] >= s.perPeer:
		return &refusedPeer
	}
	p.stopWaiting()
	p.peer = peer
	s.peers[peer]++
	return nil
}

// logInReader is logInPeer for a reader account, which may have limit sessions.
func (p *place) logInReader(account string, limit int) (refusal *nntpReply) {
	s := p.places
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case p.left:
		return &refusedDisplaced
	case s.readers[account] >= limit:
		return &refusedAccount
	case s.reading >= s.readersLimit:
		return &refusedReaders
	}
	p.stopWaiting()
	p.reader = account
	s.readers[account]++
	s.reading++
	return nil
}

// leaveLegacy stops counting the session for its legacy peer. It waits for a
// login from now on, if it did not before. If there is no room for that, the
// session must end for the reason returned. displaced is as for admit.
func (p *place) leaveLegacy() (displaced *place, refusal *nntpReply) {
	s := p.places
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.left {
		return nil, &refusedDisplaced
	}
	p.leavePeer()
	if p.waits {
		return nil, nil
	}
	if displaced, refusal = s.findRoom(p, true, false); refusal != nil {
		return nil, refusal
	}
	displaced.displace()
	p.startWaiting()
	return displaced, nil
}

// count returns how many sessions there are in each state.
func (s *sessionPlaces) count() (counts [len(counters.SessionStates)]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts[counters.SessionLogin], counts[counters.SessionReader] = len(s.waiting), s.reading
	counts[counters.SessionPeer] = s.open - len(s.waiting) - s.reading
	return counts
}

// leave gives the place back. It may be called more than once.
func (p *place) leave() {
	p.places.mu.Lock()
	defer p.places.mu.Unlock()
	p.leaveLocked()
}

func (p *place) leaveLocked() {
	if p.left {
		return
	}
	s := p.places
	p.left = true
	p.stopWaiting()
	p.leavePeer()
	if p.reader != "" {
		takeOne(s.readers, p.reader)
		s.reading--
	}
	s.open--
}

// leavePeer requires places.mu.
func (p *place) leavePeer() {
	if p.peer != "" {
		takeOne(p.places.peers, p.peer)
		p.peer = ""
	}
}

// takeOne takes one from a count, and drops it at 0.
func takeOne[K comparable](counts map[K]int, key K) {
	if counts[key]--; counts[key] == 0 {
		delete(counts, key)
	}
}
