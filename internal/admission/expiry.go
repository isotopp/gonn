package admission

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// expiryBatch history entries and ownership records are pruned per
// transaction. Storage clears references, and outbound prunes queued
// deliveries, in batches of the same size.
const expiryBatch = 128

// ExpiryResult counts what an expiry run removed.
type ExpiryResult struct {
	Bodies, History, Queues, Ownership int64
}

func (r ExpiryResult) String() string {
	return fmt.Sprintf("cleared %d body references, %d history entries, %d queued deliveries, and %d ownership records\n", r.Bodies, r.History, r.Queues, r.Ownership)
}

// Expire is the daily expiry run: it clears the body references of
// articles older than the history window, prunes absent history and expired
// post ownership, expires the delivery queues, and removes the buffers
// marked for removal. It goes on after an error and returns what it
// removed with the joined errors.
func (a *Service) Expire(ctx context.Context, now time.Time) (ExpiryResult, error) {
	end := a.storage.BeginExpiry()
	defer end()

	a.settingsMu.Lock()
	cutoff := now.Add(-a.articles.HistoryWindow)
	a.settingsMu.Unlock()

	var result ExpiryResult
	var errs []error
	cleared, err := a.storage.ExpireMembers(ctx, cutoff)
	result.Bodies += cleared
	if err != nil {
		errs = append(errs, err)
	}
	for {
		removed, err := a.history.PruneAbsentHistory(ctx, cutoff, expiryBatch)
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
		removed, err := a.history.PruneOwnedPosts(ctx, now, expiryBatch)
		result.Ownership += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("prune post ownership: %w", err))
			break
		}
		if removed < expiryBatch {
			break
		}
	}

	removed, err := a.delivery.ExpireQueues(ctx, now)
	result.Queues += removed
	if err != nil {
		errs = append(errs, err)
	}
	a.storage.RemoveMarkedBuffers(ctx)
	return result, errors.Join(errs...)
}
