package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gonn/internal/management"
)

func (s *daemon) pausePeer(args []string, pause bool) (string, error) {
	return s.savePeer(s.flow.Pause(args, pause))
}

func (s *daemon) peerStatus(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	peer, inFlight, found := s.flow.Status(args[0])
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
	waiting, err := s.outbound.Waiting(ctx, peer.Name)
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

func (s *daemon) purgePeer(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	count, err := s.outbound.Purge(ctx, args[0])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Purged %d waiting deliveries\n", count), nil
}

// removePeer removes a peer that has no outbound work waiting or in
// transfer: it publishes the registry without the peer, which ends the
// peer's sessions and stops queuing for it, closes its queue, and moves its
// directory to peers/.removed/. A failure after the publish restores the
// registry. It holds the daemon's mutex throughout, so no other change of
// the registry comes between the check and the move.
func (s *daemon) removePeer(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	name := args[0]
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.peers.Lookup(name); !found {
		return "", fmt.Errorf("unknown peer %q", name)
	}
	waiting, err := s.outbound.Waiting(ctx, name)
	if err != nil {
		return "", err
	}
	_, inFlight, _ := s.flow.Status(name)
	if waiting > 0 || len(inFlight) > 0 {
		return "", fmt.Errorf("peer %q has outbound work: %d waiting, %d in transfer; run gonn peer purge %s first, and wait for transfers to end",
			name, waiting, len(inFlight), name)
	}
	previous := s.peers
	next, err := previous.WithoutPeer(name)
	if err != nil {
		return "", err
	}
	s.publishPeerRegistry(next)
	restore := func(err error) (string, error) {
		s.publishPeerRegistry(previous)
		return "", err
	}
	if err := s.outbound.RemoveQueue(ctx, name); err != nil {
		return restore(fmt.Errorf("close the outbound queue of peer %q: %w", name, err))
	}
	moved, err := management.MovePeerAside(s.peerRoot(), name, time.Now())
	if moved == "" && err != nil {
		return restore(err)
	}
	if err != nil {
		// Moved, but the move may not survive a crash.
		return "", fmt.Errorf("removed peer %q to %s: %w", name, moved, err)
	}
	return fmt.Sprintf("removed peer %s; its directory is now %s\n", name, moved), nil
}
