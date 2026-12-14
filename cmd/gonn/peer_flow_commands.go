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

// peerRemovalWait bounds how long removePeer waits for the peer's delivery
// worker to stop after its context is cancelled.
const peerRemovalWait = 10 * time.Second

// outboundWork counts a peer's queued articles waiting for delivery and
// those in transfer, as peer status shows them. It only reads.
func (s *daemon) outboundWork(ctx context.Context, name string) (waiting int64, inTransfer int, err error) {
	_, inFlight, _ := s.flow.Status(name)
	waiting, err = s.outbound.Waiting(ctx, name)
	return waiting, len(inFlight), err
}

// removePeer removes a peer and discards its outbound work. In order: it
// publishes the registry without the peer, so nothing more is queued for
// it and its logins are refused; ends its sessions and its delivery
// worker, transfers in progress included; deletes its queue; and moves its
// directory to peers/.removed/ as a backup. A failure before the move
// publishes the previous registry again. It holds the daemon's mutex
// throughout, so no other change of the registry comes in between.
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
	// Counted while the peer is registered, so the queue's retention
	// applies as in peer status.
	waiting, inTransfer, err := s.outboundWork(ctx, name)
	if err != nil {
		return "", err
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
	select {
	case <-s.flow.Remove(name):
	case <-time.After(peerRemovalWait):
		return restore(fmt.Errorf("the delivery worker of peer %q did not stop within %s", name, peerRemovalWait))
	case <-ctx.Done():
		return restore(ctx.Err())
	}
	// The queue stays discarded until the directory has moved, so an
	// append that read the old registry cannot open it again in between.
	defer s.outbound.ForgetQueue(name)
	if err := s.outbound.DiscardQueue(name); err != nil {
		return restore(fmt.Errorf("discard the outbound queue of peer %q: %w", name, err))
	}
	moved, err := management.MovePeerAside(s.peerRoot(), name, time.Now())
	if moved == "" && err != nil {
		return restore(err)
	}
	if err != nil {
		// Moved, but the move may not survive a crash.
		return "", fmt.Errorf("removed peer %q to %s: %w", name, moved, err)
	}
	return fmt.Sprintf("removed peer %s: discarded %d waiting articles and %d in transfer; its directory is now %s\n",
		name, waiting, inTransfer, moved), nil
}
