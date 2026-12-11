package outbound

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

// expiryBatch queued deliveries are pruned per transaction, as the daily
// expiry prunes history and storage references.
const expiryBatch = 128

// ExpireQueues prunes the queue of every peer in the published registry:
// entries older than the peer's queue window at now, and entries whose
// article is no longer available. It returns how many entries it removed
// and the joined errors of the peers whose queue failed; the other peers
// are still pruned.
func (s *Service) ExpireQueues(ctx context.Context, now time.Time) (int64, error) {
	registry := s.current().Registry
	available := func(id string) (bool, error) {
		_, err := s.history.Token(ctx, id)
		if errors.Is(err, spool.ErrUnavailable) {
			return false, nil
		}
		return err == nil, err
	}
	var total int64
	var errs []error
	for _, peer := range registry.Entries() {
		removed, err := s.expirePeerQueue(ctx, peer, now, available)
		total += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("expire outbound queue for %s: %w", peer.Name, err))
		}
	}
	return total, errors.Join(errs...)
}

func (s *Service) expirePeerQueue(ctx context.Context, peer peers.Peer, now time.Time, available func(string) (bool, error)) (int64, error) {
	store, err := s.queues.existingForPeer(ctx, peer.Name)
	if err != nil || store == nil {
		return 0, err
	}
	window := peers.DefaultQueueWindow
	if peer.Outbound != nil {
		window = peer.Outbound.QueueRetention()
	}
	removed, err := expireQueueAge(ctx, store, now.Add(-window))
	if err != nil {
		return removed, err
	}
	stale, err := store.PruneMissing(ctx, available)
	return removed + stale, err
}

func expireQueueAge(ctx context.Context, store *queue.Store, cutoff time.Time) (int64, error) {
	var total int64
	for {
		removed, err := store.Expire(ctx, cutoff, expiryBatch)
		total += removed
		if err != nil || removed < expiryBatch {
			return total, err
		}
	}
}
