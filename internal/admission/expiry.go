package admission

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gonn/internal/site"
)

// errMetadataFailed is the error of an expiry run after the metadata
// database failed.
var errMetadataFailed = errors.New("metadata database failed: expiry skips its writes until a restart")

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
//
// After the metadata database failed, expiry skips every step that writes
// it, and expires only the delivery queues, which are stores of their own.
// A write to it that fails permanently during the run fails the database,
// as a filing's commit does: expiry runs daily without an operator to see
// its error.
func (a *Service) Expire(ctx context.Context, now time.Time) (ExpiryResult, error) {
	end := a.storage.BeginExpiry()
	defer end()

	if !a.state.WritesMetadata() {
		var result ExpiryResult
		removed, err := a.delivery.ExpireQueues(ctx, now)
		result.Queues += removed
		return result, errors.Join(errMetadataFailed, err)
	}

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
		removed, err := a.history.PruneAbsentHistory(ctx, cutoff, site.ExpiryBatch)
		result.History += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("prune article history: %w", err))
			break
		}
		if removed < site.ExpiryBatch {
			break
		}
	}

	for {
		removed, err := a.history.PruneOwnedPosts(ctx, now, site.ExpiryBatch)
		result.Ownership += removed
		if err != nil {
			errs = append(errs, fmt.Errorf("prune post ownership: %w", err))
			break
		}
		if removed < site.ExpiryBatch {
			break
		}
	}

	// The errors so far are the metadata database's and the cycbuffs';
	// the queues are stores of their own.
	a.state.ExpiryWrite(errors.Join(errs...))

	removed, err := a.delivery.ExpireQueues(ctx, now)
	result.Queues += removed
	if err != nil {
		errs = append(errs, err)
	}
	a.storage.RemoveMarkedBuffers(ctx)
	return result, errors.Join(errs...)
}
