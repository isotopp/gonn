package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/metadata"
	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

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
	s.expiryMu.Lock()
	defer s.expiryMu.Unlock()

	s.mu.Lock()
	cutoff := now.Add(-s.cfg.Articles.HistoryWindow)
	active := s.storage.active
	registry := s.peers
	s.mu.Unlock()

	var result expiryResult
	var errs []error
	for _, settings := range active.config.Buffers {
		buffer := active.buffers[settings.Name]
		var metabuf string // A retired member moves no ring horizon.
		if !settings.Retired {
			metabuf = active.metabufOf(settings.Name)
		}
		cleared, err := s.expireBuffer(ctx, buffer, metabuf, settings.Retired, cutoff)
		result.Bodies += cleared
		if err != nil {
			errs = append(errs, fmt.Errorf("expire cycbuff %s: %w", settings.Name, err))
		}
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
	// Lock order: expiryMu, then s.mu, as the wrap sweep takes them.
	s.mu.Lock()
	s.removeMarkedBuffers(ctx)
	s.mu.Unlock()
	return result, errors.Join(errs...)
}

func (s *controlServer) expireBuffer(ctx context.Context, buffer *storageBuffer, metabuf string, retired bool, cutoff time.Time) (int64, error) {
	history := s.admission.history
	last, err := history.LastBufferReference(ctx, buffer.ID())
	if err != nil {
		return 0, err
	}
	var previous, total int64
	for previous < last {
		refs, err := history.BufferReferencesAfter(ctx, buffer.ID(), previous, last, expiryBatch)
		if err != nil || len(refs) == 0 {
			return total, err
		}
		previous = refs[len(refs)-1].HistoryID
		removed, err := expireBufferPage(ctx, history, buffer, metabuf, retired, cutoff, refs)
		total += removed
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// expireBufferPage clears the references of one page that are withdrawn,
// past the posting cutoff in a retired member, or overwritten. Only the
// overwritten ones raise the ring horizon of metabuf.
func expireBufferPage(ctx context.Context, history *metadata.Store, buffer *storageBuffer, metabuf string, retired bool, cutoff time.Time, refs []metadata.BufferReference) (int64, error) {
	expired, overwritten, err := unavailableReferences(buffer, retired, cutoff, refs)
	if err != nil {
		return 0, err
	}
	cleared, err := history.ClearBodyReferences(ctx, expired)
	if err != nil {
		return cleared, err
	}
	more, err := clearOverwritten(ctx, history, metabuf, overwritten)
	return cleared + more, err
}

// unavailableReferences checks one page against the spool. A record only
// ever goes from available to overwritten, so a concurrent filing cannot
// make the answer wrong: the shared lock only keeps the buffer from being
// retired and closed while it is read, and filings continue meanwhile.
// overwritten holds the references whose records the spool no longer has;
// expired holds those cleared for a withdrawal or the posting cutoff.
func unavailableReferences(buffer *storageBuffer, retired bool, cutoff time.Time, refs []metadata.BufferReference) (expired, overwritten []metadata.BufferReference, err error) {
	buffer.writers.RLock()
	defer buffer.writers.RUnlock()
	for _, ref := range refs {
		if ref.Unavailable || retired && !ref.PostedAt.After(cutoff) {
			expired = append(expired, ref)
			continue
		}
		available, err := buffer.Available(ref.Token)
		if err != nil {
			return nil, nil, err
		}
		if !available {
			overwritten = append(overwritten, ref)
		}
	}
	return expired, overwritten, nil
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
