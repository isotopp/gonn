// Package peerflow tracks the transit links of each peer: the inbound
// sessions a peer has open and the outbound delivery worker for it, with the
// article transfers in progress on each. Pausing, resuming or removing a peer
// in the published registry fences its links, a new login fences the inbound
// sessions of the old one, a purge keeps a peer's outbound worker away while
// waiting deliveries are removed, and Remove ends a removed peer's links
// without waiting for their transfers.
//
// # Locks
//
// The Flow's lock guards the registry it was last given and all link state.
// All session registration and transfer boundaries take it, so publishing a
// registry fences the next transaction before Publish returns, even when a
// worker already fetched its queue batch. It replaces the daemon's mutex,
// which guarded peer flow before the package split.
//
// Lock order: the daemon's mutex (when a caller holds it), then the Flow's
// lock. A link's close function, the covered function of a legacy link and a
// context's cancel run under the Flow's lock and must not take either. Nothing in this package takes the
// daemon's mutex.
package peerflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/isotopp/gonn/internal/peers"
)

// Flow is the link state of every peer. Use New to create one.
type Flow struct {
	mu       sync.Mutex
	peers    peers.Registry
	inbound  map[*InboundLink]struct{}
	outbound map[string]*OutboundLink
	purging  map[string]bool
}

// Kind is how the peer of a link is known. A link ends when its peer changes
// from one kind to the other, as a reload can do in one step.
type Kind int

const (
	Login  Kind = iota // By a login, over TLS.
	Legacy             // By its address, without TLS.
)

func hasOutbound(peer peers.Peer, kind Kind) bool {
	if kind == Legacy {
		return peer.HasLegacyOutbound()
	}
	return peer.Outbound != nil
}

// InboundLink is one inbound session of a peer, which has logged in or was
// known by its address.
type InboundLink struct {
	peer     string
	kind     Kind
	login    peers.FeedIdentity // Of a Login link.
	close    func()
	covered  func() bool // Of a Legacy link; see AttachLegacyInbound.
	inFlight int         // Article transfers in progress, which can be pipelined.
	retiring bool
}

// agreed reports whether peer may still feed this site as the session does: from
// its address, or with the login that the session used.
func (l *InboundLink) agreed(peer peers.Peer) bool {
	if l.kind == Legacy {
		return peer.HasLegacyInbound()
	}
	return peer.FeedIdentity() == l.login
}

// OutboundLink is the delivery worker of one peer.
type OutboundLink struct {
	kind     Kind
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{} // Closed by DetachOutbound.
	inFlight map[int64]bool
	retiring bool
}

// New returns the link state for a site whose peers are registry.
func New(registry peers.Registry) *Flow {
	return &Flow{peers: registry}
}

// AttachInbound registers an inbound session that has logged in as identity
// and which close interrupts. It returns nil when that is not the peer's login
// any more, or its inbound traffic is paused.
func (f *Flow) AttachInbound(identity peers.FeedIdentity, close func()) *InboundLink {
	return f.attachInbound(&InboundLink{peer: identity.Peer, kind: Login, login: identity, close: close})
}

// AttachLegacyInbound registers an inbound session of the named peer that is
// known by its address. covered reports whether the address is the peer's now.
// It runs under the Flow's lock and must neither wait nor take a lock. By the
// time a registry is published here, it must answer by that registry.
//
// The result is nil also when the address is not the peer's any more. Later
// covered is asked again only when the peer's sources change: a change in the
// DNS alone ends no session.
func (f *Flow) AttachLegacyInbound(name string, covered func() bool, close func()) *InboundLink {
	return f.attachInbound(&InboundLink{peer: name, kind: Legacy, covered: covered, close: close})
}

func (f *Flow) attachInbound(link *InboundLink) *InboundLink {
	f.mu.Lock()
	defer f.mu.Unlock()
	peer, found := f.peers.Lookup(link.peer)
	if !found || !link.agreed(peer) || peer.InboundPaused || link.kind == Legacy && !link.covered() {
		return nil
	}
	if f.inbound == nil {
		f.inbound = make(map[*InboundLink]struct{})
	}
	f.inbound[link] = struct{}{}
	return link
}

// DetachInbound forgets an inbound session when it ends.
func (f *Flow) DetachInbound(link *InboundLink) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.inbound, link)
}

// BeginInbound reports whether the session may start a transaction. When
// body is set, the transaction transfers an article, and the caller ends it
// with FinishInbound.
func (f *Flow) BeginInbound(link *InboundLink, body bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if link.retiring {
		return false
	}
	if body {
		link.inFlight++
	}
	return true
}

// FinishInbound ends an article transfer. A retiring session is closed when
// its last transfer ends.
func (f *Flow) FinishInbound(link *InboundLink) {
	f.mu.Lock()
	defer f.mu.Unlock()
	link.inFlight--
	if link.retiring && link.inFlight == 0 {
		link.close()
	}
}

// AttachOutbound registers the delivery worker of the named peer, with a
// context derived from ctx that ends when the link retires or detaches. It
// returns nil when the peer has no outbound agreement of that kind, its
// outbound traffic is paused, a purge is in progress, or the peer already has
// a worker.
func (f *Flow) AttachOutbound(ctx context.Context, name string, kind Kind) *OutboundLink {
	f.mu.Lock()
	defer f.mu.Unlock()
	peer, found := f.peers.Lookup(name)
	if !found || !hasOutbound(peer, kind) || peer.OutboundPaused ||
		f.purging[name] || f.outbound[name] != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	link := &OutboundLink{kind: kind, ctx: ctx, cancel: cancel, done: make(chan struct{}), inFlight: make(map[int64]bool)}
	if f.outbound == nil {
		f.outbound = make(map[string]*OutboundLink)
	}
	f.outbound[name] = link
	return link
}

// DetachOutbound forgets the named peer's delivery worker when it ends, and
// cancels its context.
func (f *Flow) DetachOutbound(name string, link *OutboundLink) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.outbound, name)
	link.cancel()
	close(link.done)
}

// BeginOutbound reports whether the worker may start a transaction. A
// nonzero sequence moves that queued article into transfer until
// FinishOutbound.
func (f *Flow) BeginOutbound(link *OutboundLink, sequence int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if link.retiring {
		return false
	}
	// An offer probe does not move a queued article into transfer.
	if sequence != 0 {
		link.inFlight[sequence] = true
	}
	return true
}

// FinishOutbound ends the transfer of a queued article.
func (f *Flow) FinishOutbound(link *OutboundLink, sequence int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(link.inFlight, sequence)
}

// Context is the worker's context. It ends when the link retires with no
// transfer in progress, or when it detaches.
func (l *OutboundLink) Context() context.Context {
	return l.ctx
}

func (l *OutboundLink) retire() {
	l.retiring = true
	if len(l.inFlight) == 0 {
		l.cancel()
	}
}

// inFlight requires Flow.mu.
func (f *Flow) inFlight(name string) []int64 {
	var ids []int64
	if link := f.outbound[name]; link != nil {
		for sequence := range link.inFlight {
			ids = append(ids, sequence)
		}
	}
	return ids
}

// Publish replaces the registry and retires the links of peers that are
// gone, lost the direction, are paused in it, or changed their kind, the
// inbound sessions of a login that is not the peer's any more, and those of
// legacy peers whose new sources do not cover their address.
// Retiring sessions stay fenced, even if an operator resumes the peer before
// their transfer ends.
func (f *Flow) Publish(next peers.Registry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	previous := f.peers
	f.peers = next
	for link := range f.inbound {
		peer, found := next.Lookup(link.peer)
		if !found || !link.agreed(peer) || peer.InboundPaused ||
			link.kind == Legacy && movedSources(previous, peer) && !link.covered() {
			link.retiring = true
			if link.inFlight == 0 {
				link.close()
			}
		}
	}
	for name, link := range f.outbound {
		peer, found := next.Lookup(name)
		if !found || !hasOutbound(peer, link.kind) || peer.OutboundPaused {
			link.retire()
		}
	}
}

// movedSources reports whether the peer connects from other sources than in
// the previous registry.
func movedSources(previous peers.Registry, peer peers.Peer) bool {
	before, found := previous.Lookup(peer.Name)
	return !found || before.Legacy == nil || !slices.Equal(before.Legacy.From, peer.Legacy.From)
}

// Remove ends the named peer's links at once, transfers in progress
// included: it closes the peer's inbound sessions and cancels its delivery
// worker. Call it after publishing a registry without the peer, so no link
// attaches again. The returned channel is closed once the worker has
// detached, at once when the peer has none.
func (f *Flow) Remove(name string) <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	for link := range f.inbound {
		if link.peer == name {
			link.retiring = true
			link.close()
		}
	}
	link := f.outbound[name]
	if link == nil {
		done := make(chan struct{})
		close(done)
		return done
	}
	link.retiring = true
	link.cancel()
	return link.done
}

// Pause returns the peer named by args with its pause state set for the
// direction args name ("all" when omitted). The caller saves and publishes
// it. A pause belongs to an agreement, so Pause refuses to pause a direction
// that has none; with "all", one of the two is enough.
func (f *Flow) Pause(args []string, pause bool) (peers.Peer, error) {
	if len(args) < 1 || len(args) > 2 {
		return peers.Peer{}, errors.New("expected a peer name and optional direction")
	}
	direction := "all"
	if len(args) == 2 {
		direction = args[1]
	}
	f.mu.Lock()
	peer, found := f.peers.Lookup(args[0])
	f.mu.Unlock()
	if !found {
		return peers.Peer{}, fmt.Errorf("unknown peer %q", args[0])
	}
	agreed := false
	switch direction {
	case "all":
		peer.InboundPaused, peer.OutboundPaused = pause, pause
		agreed = peer.HasInbound() || peer.HasOutbound()
	case "inbound":
		peer.InboundPaused = pause
		agreed = peer.HasInbound()
	case "outbound":
		peer.OutboundPaused = pause
		agreed = peer.HasOutbound()
	default:
		return peers.Peer{}, fmt.Errorf("unknown peer direction %q", direction)
	}
	if pause && !agreed {
		if direction == "all" {
			return peers.Peer{}, fmt.Errorf("peer %q has no agreement to pause", args[0])
		}
		return peers.Peer{}, fmt.Errorf("peer %q has no %s agreement to pause", args[0], direction)
	}
	return peer, nil
}

// Status returns the named peer and the sequences of its queued articles in
// transfer, read together.
func (f *Flow) Status(name string) (peers.Peer, []int64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	peer, found := f.peers.Lookup(name)
	return peer, f.inFlight(name), found
}

// BeginPurge keeps the named peer's delivery worker away until EndPurge,
// and retires the worker it has. It returns the peer and the sequences of
// its queued articles still in transfer, which the purge leaves alone.
func (f *Flow) BeginPurge(name string) (peers.Peer, []int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	peer, found := f.peers.Lookup(name)
	if !found {
		return peers.Peer{}, nil, fmt.Errorf("unknown peer %q", name)
	}
	if f.purging[name] {
		return peers.Peer{}, nil, fmt.Errorf("purge for peer %q is already in progress", name)
	}
	if f.purging == nil {
		f.purging = make(map[string]bool)
	}
	f.purging[name] = true
	inFlight := f.inFlight(name)
	if link := f.outbound[name]; link != nil {
		link.retire()
	}
	return peer, inFlight, nil
}

// EndPurge lets the named peer's delivery worker attach again.
func (f *Flow) EndPurge(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.purging, name)
}
