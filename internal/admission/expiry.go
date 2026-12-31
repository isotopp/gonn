package admission

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ExpiryResult counts what an expiry run removed. Weeks is the weeks of
// history it forgot: the history entries of a week go together and are not
// counted.
type ExpiryResult struct {
	Bodies, Weeks, Queues, Ownership int64
}

func (r ExpiryResult) String() string {
	return fmt.Sprintf("cleared %d body references, %d weeks of history, %d queued deliveries, and %d ownership records", r.Bodies, r.Weeks, r.Queues, r.Ownership)
}

// Expire is the daily expiry run: it clears the body references of
// articles older than the history window, forgets the weeks of history that
// are older than it and expired post ownership, expires the delivery queues
// and the old logins in the journal, and removes the buffers marked for removal. It goes on after an error and
// returns what it removed with the joined errors.
//
// After the article store or the metadata database failed, expiry skips every
// step that writes the article store, and expires only the delivery queues,
// which are stores of their own. A write to it that fails permanently during
// the run fails the store, which the admission state follows: expiry runs
// daily without an operator to see its error.
func (a *Service) Expire(ctx context.Context, now time.Time) (ExpiryResult, error) {
	end := a.storage.BeginExpiry()
	defer end()

	if !a.state.WritesStores() {
		var result ExpiryResult
		removed, err := a.delivery.ExpireQueues(now)
		result.Queues = int64(removed)
		failed := fmt.Errorf("%s: expiry skips its writes until a restart", a.state.Snapshot().Reason)
		return result, errors.Join(failed, err)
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
	weeks, err := a.history.PruneHistory(ctx, cutoff)
	result.Weeks = int64(weeks)
	if err != nil {
		errs = append(errs, fmt.Errorf("prune article history: %w", err))
	}
	result.Ownership, err = a.history.PruneOwnedPosts(ctx, now)
	if err != nil {
		errs = append(errs, fmt.Errorf("prune post ownership: %w", err))
	}

	removed, err := a.delivery.ExpireQueues(now)
	result.Queues = int64(removed)
	if err != nil {
		errs = append(errs, err)
	}
	err = a.controls.ExpireJournal(ctx, now)
	a.state.ControlWrite(err)
	if err != nil {
		errs = append(errs, fmt.Errorf("expire logins in the journal: %w", err))
	}
	a.storage.RemoveMarkedBuffers(ctx)
	err = errors.Join(errs...)
	if err == nil {
		a.inbound.ExpiryWorked()
	}
	return result, err
}
