package main

import (
	"context"
	"errors"
	"fmt"

	"gonn/internal/outbound"
	"gonn/internal/peers"
)

// publishPeerRegistry requires controlServer.mu. The peer flow fences the
// links of peers that next pauses or removes, and outbound delivery and the
// NNTP sessions read the registry from then on.
func (s *controlServer) publishPeerRegistry(next peers.Registry) {
	s.peers = next
	s.flow.Publish(next)
	s.publishOutboundSettings()
	s.publishSessionSettings()
}

// publishOutboundSettings requires controlServer.mu. It hands outbound
// delivery the registry and configuration it reads.
func (s *controlServer) publishOutboundSettings() {
	s.outbound.Publish(s.outboundSettings())
}

// outboundSettings requires controlServer.mu.
func (s *controlServer) outboundSettings() outbound.Settings {
	return outbound.Settings{Registry: s.peers, TransitEnabled: s.cfg.Transit.Enabled, PathIdentity: s.cfg.PathIdentity}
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

func (s *controlServer) purgePeer(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	count, err := s.outbound.Purge(ctx, args[0])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Purged %d waiting deliveries\n", count), nil
}
