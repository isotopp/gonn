package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gonn/internal/peerflow"
	"gonn/internal/peers"
)

// attachOutbound registers the named peer's delivery worker while transit is
// enabled. It reads the configuration and attaches under controlServer.mu, as
// one step, so a worker cannot attach after transit was disabled.
func (s *controlServer) attachOutbound(ctx context.Context, name string) *peerflow.OutboundLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.Transit.Enabled {
		return nil
	}
	return s.flow.AttachOutbound(ctx, name)
}

// publishPeerRegistry requires controlServer.mu. The peer flow fences the
// links of peers that next pauses or removes.
func (s *controlServer) publishPeerRegistry(next peers.Registry) {
	s.peers = next
	s.flow.Publish(next)
}

func (s *controlServer) pausePeer(args []string, pause bool) (string, error) {
	peer, err := s.flow.Pause(args, pause)
	if err != nil {
		return "", err
	}
	return s.savePeer(peer)
}

func (s *controlServer) peerStatus(ctx context.Context, args []string) (string, error) {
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
	peer, inFlight, _ := s.flow.Status(name)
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
	peer, inFlight, err := s.flow.BeginPurge(name)
	if err != nil {
		return "", err
	}
	defer s.flow.EndPurge(name)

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
