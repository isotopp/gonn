package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/management"
)

func (s *daemon) pausePeer(args []string, pause bool) (string, error) {
	return s.savePeer(s.flow.Pause(args, pause))
}

func (s *daemon) peerStatus(args []string) (management.PeerStatus, error) {
	if len(args) != 1 {
		return management.PeerStatus{}, errors.New("expected a peer name")
	}
	peer, inFlight, found := s.flow.Status(args[0])
	if !found {
		return management.PeerStatus{}, fmt.Errorf("unknown peer %q", args[0])
	}
	waiting, err := s.outbound.Waiting(peer.Name)
	if err != nil {
		return management.PeerStatus{}, err
	}
	return management.PeerStatus{
		PeerDirections:          management.DirectionsOf(peer),
		OutboundQueueWaiting:    int64(waiting),
		OutboundInFlight:        int64(len(inFlight)),
		OutboundOpenConnections: s.outbound.OpenConnections(peer.Name),
		OutboundLastFailure:     management.DeliveryFailureOf(s.outbound.LastFailure(peer.Name)),
	}, nil
}

func (s *daemon) purgePeer(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	count, err := s.outbound.Purge(args[0])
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
func (s *daemon) outboundWork(name string) (waiting, inTransfer int, err error) {
	_, inFlight, _ := s.flow.Status(name)
	waiting, err = s.outbound.Waiting(name)
	return waiting, len(inFlight), err
}

// removePeer removes a peer and discards its outbound work. In order: it
// publishes the registry without the peer, so nothing more is queued for
// it and its logins are refused; ends its sessions and its delivery
// worker, transfers in progress included; deletes its queue; and moves its
// directory to peers/.removed/ as a backup. If the worker does not stop,
// or the directory cannot be moved, it publishes the previous registry
// again; the peer is then registered, but its sessions have ended and its
// queue may be partly discarded, as the error says. A queue that cannot be
// deleted does not stop the removal: the error names the file that is left.
// It holds the daemon's mutex throughout, so no other change of the registry
// comes in between.
func (s *daemon) removePeer(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a peer name")
	}
	name := args[0]
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, found := s.peers.Lookup(name)
	if !found {
		return "", fmt.Errorf("unknown peer %q", name)
	}
	waiting, inTransfer, err := s.outboundWork(name)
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
		return restore(fmt.Errorf("the delivery worker of peer %q did not stop within %s; the peer stays registered, but its sessions have ended", name, peerRemovalWait))
	case <-ctx.Done():
		return restore(ctx.Err())
	}
	// The queue stays discarded until the directory has moved. If that fails,
	// the peer is registered again and can open a new one.
	defer s.outbound.ForgetQueue(name)
	discardErr := s.outbound.DiscardQueue(name)
	moved, err := management.MovePeerAside(s.peerRoot(), name, time.Now())
	if moved == "" && err != nil {
		if discardErr != nil {
			err = fmt.Errorf("%w; its outbound queue is partly discarded: %w", err, discardErr)
		}
		return restore(refuseFor("the peer stays registered, but its sessions have ended", err))
	}
	control.NoteChange(ctx, "peer.remove", valuesOfPeer(peer), nil)
	if discardErr != nil {
		return "", refuseFor(fmt.Sprintf("removed peer %q to %s, but deleting its outbound queue failed", name, moved), discardErr)
	}
	if err != nil {
		// Moved, but the move may not survive a crash.
		return "", fmt.Errorf("removed peer %q to %s: %w", name, moved, err)
	}
	return fmt.Sprintf("removed peer %s: discarded %d waiting articles and %d in transfer; its directory is now %s\n",
		name, waiting, inTransfer, moved), nil
}

// discardLeftQueue requires the daemon's mutex. It deletes a queue left under
// the name of a peer about to be made. If the peer's directory was deleted by
// hand and the site reloaded, its worker may still end a transfer, so this ends
// it first.
func (s *daemon) discardLeftQueue(name string) error {
	select {
	case <-s.flow.Remove(name):
	case <-time.After(peerRemovalWait):
		return fmt.Errorf("the delivery worker of an earlier peer %q did not stop within %s", name, peerRemovalWait)
	}
	return s.outbound.DiscardLeftQueue(name)
}
