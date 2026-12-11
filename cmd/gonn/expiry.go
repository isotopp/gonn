package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

// expiryBatch history entries and ownership records are pruned per
// transaction. Storage clears references, and outbound prunes queued
// deliveries, in batches of the same size.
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

	removed, err := s.outbound.ExpireQueues(ctx, registry, now)
	result.Queues += removed
	if err != nil {
		errs = append(errs, err)
	}
	s.storage.RemoveMarkedBuffers(ctx)
	return result, errors.Join(errs...)
}
