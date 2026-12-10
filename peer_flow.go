package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gonn/internal/peers"
)

// All session registration and transfer boundaries use controlServer.mu.
// An operator change therefore fences the next transaction before publication
// returns, even when a worker already fetched its queue batch.
type peerFlow struct {
	inbound  map[*inboundLink]struct{}
	outbound map[string]*outboundLink
	purging  map[string]bool
}

type inboundLink struct {
	peer     string
	close    func()
	inFlight int // Article transfers in progress, which can be pipelined.
	retiring bool
}

type outboundLink struct {
	ctx      context.Context
	cancel   context.CancelFunc
	inFlight map[int64]bool
	retiring bool
}

func (s *controlServer) attachInbound(name string, close func()) *inboundLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, found := s.peers.Lookup(name)
	if !found || peer.Inbound == nil || peer.InboundPaused {
		return nil
	}
	link := &inboundLink{peer: name, close: close}
	if s.flow.inbound == nil {
		s.flow.inbound = make(map[*inboundLink]struct{})
	}
	s.flow.inbound[link] = struct{}{}
	return link
}

func (s *controlServer) detachInbound(link *inboundLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.flow.inbound, link)
}

func (s *controlServer) beginInbound(link *inboundLink, body bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if link.retiring {
		return false
	}
	if body {
		link.inFlight++
	}
	return true
}

func (s *controlServer) finishInbound(link *inboundLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	link.inFlight--
	if link.retiring && link.inFlight == 0 {
		link.close()
	}
}

func (s *controlServer) attachOutbound(ctx context.Context, name string) *outboundLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, found := s.peers.Lookup(name)
	if !found || peer.Outbound == nil || peer.OutboundPaused || !s.cfg.Transit.Enabled ||
		s.flow.purging[name] || s.flow.outbound[name] != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	link := &outboundLink{ctx: ctx, cancel: cancel, inFlight: make(map[int64]bool)}
	if s.flow.outbound == nil {
		s.flow.outbound = make(map[string]*outboundLink)
	}
	s.flow.outbound[name] = link
	return link
}

func (s *controlServer) detachOutbound(name string, link *outboundLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.flow.outbound, name)
	link.cancel()
}

func (s *controlServer) beginOutbound(link *outboundLink, sequence int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if link.retiring {
		return false
	}
	// An offer probe does not move a queued article into transfer.
	if sequence != 0 {
		link.inFlight[sequence] = true
	}
	return true
}

func (s *controlServer) finishOutbound(link *outboundLink, sequence int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(link.inFlight, sequence)
}

func (l *outboundLink) retire() {
	l.retiring = true
	if len(l.inFlight) == 0 {
		l.cancel()
	}
}

func (s *controlServer) outboundInFlight(name string) []int64 {
	var ids []int64
	if link := s.flow.outbound[name]; link != nil {
		for sequence := range link.inFlight {
			ids = append(ids, sequence)
		}
	}
	return ids
}

// publishPeerRegistry requires controlServer.mu. Retiring sessions stay
// fenced, even if an operator resumes the peer before their transfer ends.
func (s *controlServer) publishPeerRegistry(next peers.Registry) {
	s.peers = next
	for link := range s.flow.inbound {
		peer, found := next.Lookup(link.peer)
		if !found || peer.Inbound == nil || peer.InboundPaused {
			link.retiring = true
			if link.inFlight == 0 {
				link.close()
			}
		}
	}
	for name, link := range s.flow.outbound {
		peer, found := next.Lookup(name)
		if !found || peer.Outbound == nil || peer.OutboundPaused {
			link.retire()
		}
	}
}

func (s *controlServer) pausePeer(args []string, pause bool) (string, error) {
	if len(args) < 1 || len(args) > 2 {
		return "", errors.New("expected a peer name and optional direction")
	}
	direction := "all"
	if len(args) == 2 {
		direction = args[1]
	}
	peer, found := s.peers.Lookup(args[0])
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	switch direction {
	case "all":
		peer.InboundPaused, peer.OutboundPaused = pause, pause
	case "inbound":
		peer.InboundPaused = pause
	case "outbound":
		peer.OutboundPaused = pause
	default:
		return "", fmt.Errorf("unknown peer direction %q", direction)
	}
	return s.savePeer(peer)
}

func (s *controlServer) peerStatus(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	s.mu.Lock()
	peer, found := s.peers.Lookup(args[0])
	inFlight := s.outboundInFlight(args[0])
	s.mu.Unlock()
	if !found {
		return "", fmt.Errorf("unknown peer %q", args[0])
	}
	inbound, outbound := "disabled", "disabled"
	if peer.Inbound != nil {
		inbound = fmt.Sprintf("%s (%s)", peerDirectionState(peer.InboundPaused), peer.Inbound.Username)
	}
	if peer.Outbound != nil {
		outbound = fmt.Sprintf("%s (%s as %s)", peerDirectionState(peer.OutboundPaused), peer.Outbound.Address, peer.Outbound.Username)
	}
	waiting, err := s.waitingDeliveries(ctx, peer.Name)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\ninbound: %s\noutbound: %s\noutbound queue: %d waiting\noutbound in flight: %d\n",
		peer.Name, inbound, outbound, waiting, len(inFlight)), nil
}

func peerDirectionState(paused bool) string {
	if paused {
		return "paused"
	}
	return "active"
}

// waitingDeliveries counts a peer's queued articles that are not in transfer.
func (s *controlServer) waitingDeliveries(ctx context.Context, name string) (int64, error) {
	s.mu.Lock()
	peer, _ := s.peers.Lookup(name)
	inFlight := s.outboundInFlight(name)
	s.mu.Unlock()
	store, err := s.queues.existingForPeer(ctx, name)
	if err != nil || store == nil {
		return 0, err
	}
	return store.CountWaiting(ctx, peerQueueCutoff(peer), inFlight)
}

func peerQueueCutoff(peer peers.Peer) time.Time {
	if peer.Outbound == nil {
		return time.Time{}
	}
	return time.Now().Add(-peer.Outbound.QueueRetention())
}

func (s *controlServer) purgePeer(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	name := args[0]
	s.mu.Lock()
	peer, found := s.peers.Lookup(name)
	if !found {
		s.mu.Unlock()
		return "", fmt.Errorf("unknown peer %q", name)
	}
	if s.flow.purging[name] {
		s.mu.Unlock()
		return "", fmt.Errorf("purge for peer %q is already in progress", name)
	}
	if s.flow.purging == nil {
		s.flow.purging = make(map[string]bool)
	}
	s.flow.purging[name] = true
	inFlight := s.outboundInFlight(name)
	if link := s.flow.outbound[name]; link != nil {
		link.retire()
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.flow.purging, name)
		s.mu.Unlock()
	}()

	store, err := s.queues.existingForPeer(ctx, name)
	if err != nil {
		return "", err
	}
	var count int64
	if store != nil {
		count, err = store.PurgeWaiting(ctx, peerQueueCutoff(peer), inFlight)
		if err != nil {
			return "", fmt.Errorf("purged %d waiting deliveries before error: %w", count, err)
		}
	}
	return fmt.Sprintf("Purged %d waiting deliveries\n", count), nil
}
