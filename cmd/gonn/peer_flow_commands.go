package main

import (
	"context"
	"errors"
	"fmt"

	"gonn/internal/management"
)

func (s *daemon) pausePeer(args []string, pause bool) (string, error) {
	return s.savePeer(s.flow.Pause(args, pause))
}

func (s *daemon) peerStatus(ctx context.Context, args []string) (management.PeerStatus, error) {
	if len(args) != 1 {
		return management.PeerStatus{}, errors.New("expected a peer name")
	}
	peer, inFlight, found := s.flow.Status(args[0])
	if !found {
		return management.PeerStatus{}, fmt.Errorf("unknown peer %q", args[0])
	}
	waiting, err := s.outbound.Waiting(ctx, peer.Name)
	if err != nil {
		return management.PeerStatus{}, err
	}
	return management.PeerStatus{
		PeerDirections:       management.DirectionsOf(peer),
		OutboundQueueWaiting: waiting,
		OutboundInFlight:     int64(len(inFlight)),
	}, nil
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
