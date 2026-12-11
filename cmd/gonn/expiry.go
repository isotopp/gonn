package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

// expiryBatch history entries, ownership records, and queued deliveries are
// pruned per transaction. Storage clears references in batches of the
// same size.
const expiryBatch = 128

type expiryResult struct {
	Bodies, History, Queues, Ownership int64
}

func (r expiryResult) String() string {
	return fmt.Sprintf("cleared %d body references, %d history entries, %d queued deliveries, and %d ownership records\n", r.Bodies, r.History, r.Queues, r.Ownership)
}

func expiryCommand(site *string) *cobra.Command {
	return &cobra.Command{
		Use:   "expire",
		Short: "Clear expired articles, history, and delivery work",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "operator.expire"})
		},
	}
}

func (s *controlServer) expire(ctx context.Context, now time.Time) (expiryResult, error) {
	end := s.storage.BeginExpiry()
	defer end()

	s.mu.Lock()
	cutoff := now.Add(-s.cfg.Articles.HistoryWindow)
	registry := s.peers
	s.mu.Unlock()

	var result expiryResult
	var errs []error
	cleared, err := s.storage.ExpireMembers(ctx, cutoff)
	result.Bodies += cleared
	if err != nil {
		errs = append(errs, err)
	}
	for {
		removed, err := s.admission.history.PruneAbsentHistory(ctx, cutoff, expiryBatch)
		result.History += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("prune article history: %w", err))
			break
		}
		if removed < expiryBatch {
			break
		}
	}

	for {
		removed, err := s.admission.history.PruneOwnedPosts(ctx, now, expiryBatch)
		result.Ownership += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("prune post ownership: %w", err))
			break
		}
		if removed < expiryBatch {
			break
		}
	}

	available := func(id string) (bool, error) {
		_, err := s.admission.history.Token(ctx, id)
		if errors.Is(err, spool.ErrUnavailable) {
			return false, nil
		}
		return err == nil, err
	}
	for _, peer := range registry.Entries() {
		removed, err := s.expirePeerQueue(ctx, peer, now, available)
		result.Queues += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("expire outbound queue for %s: %w", peer.Name, err))
		}
	}
	s.storage.RemoveMarkedBuffers(ctx)
	return result, errors.Join(errs...)
}

func (s *controlServer) expirePeerQueue(ctx context.Context, peer peers.Peer, now time.Time, available func(string) (bool, error)) (int64, error) {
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
