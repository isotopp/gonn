package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gonn/internal/metadata"
)

// expiryBatch references are cleared per transaction by daily expiry and
// by drain.
const expiryBatch = 128

// BeginExpiry marks daily expiry as running: it waits for a wrap sweep pass
// in progress to end, and no pass starts until the returned function is
// called, since expiry clears the same references. The daemon holds it for
// its whole daily run, which also expires history and queues.
func (m *Manager) BeginExpiry() (end func()) {
	m.expiry.Lock()
	return m.expiry.Unlock
}

// ExpireMembers clears the expired references of every cycbuff: those of
// withdrawn articles and of overwritten or damaged records, and for a
// retired member also those posted at or before cutoff or filed before its
// metabuf's ring horizon. Active members go first, so the retired ones
// drain at the ring horizons this run has just raised. It returns the
// number of references cleared and an error for each cycbuff that failed.
// The caller holds BeginExpiry.
func (m *Manager) ExpireMembers(ctx context.Context, cutoff time.Time) (int64, error) {
	active := m.Active()
	var cleared int64
	var errs []error
	for _, retired := range []bool{false, true} {
		for _, settings := range active.Config.Buffers {
			if settings.Retired != retired {
				continue
			}
			count, err := m.expireMember(ctx, active, settings, cutoff)
			cleared += count
			if err != nil {
				errs = append(errs, fmt.Errorf("expire cycbuff %s: %w", settings.Name, err))
			}
		}
	}
	return cleared, errors.Join(errs...)
}

// expireMember clears the expired references of one member. Every member
// raises its metabuf's ring horizon with the references it has overwritten:
// a retired member receives no writes, so it overwrote them while it was
// active. A retired member also drains: its references filed before the
// horizon go, and so do those past the posting cutoff, and these clears
// move no horizon. A stored horizon keeps applying when the metabuf has no
// active member left. It only records overwrites that really happened, and
// from then on the posting cutoff is the only bound that still moves.
func (m *Manager) expireMember(ctx context.Context, active Snapshot, settings BufferSettings, cutoff time.Time) (int64, error) {
	buffer := active.Buffers[settings.Name]
	metabuf := active.metabufOf(settings.Name)
	if !settings.Retired {
		return m.expireBuffer(ctx, settings.Name, buffer, metabuf, retention{}, cutoff)
	}
	var horizon int64
	if metabuf != "" {
		var err error
		if horizon, err = m.history.MetabufHorizon(ctx, metabuf); err != nil {
			return 0, err
		}
	}
	return m.expireBuffer(ctx, settings.Name, buffer, metabuf, retention{retired: true, horizon: horizon}, cutoff)
}

// retention says which references of a member expire before the spool
// drops them. Only a retired member has any: those past the posting cutoff
// and those filed before its metabuf's ring horizon.
type retention struct {
	retired bool
	horizon int64
}

// expires reports whether a reference expires by retention.
func (r retention) expires(ref metadata.BufferReference, cutoff time.Time) bool {
	return r.retired && (!ref.PostedAt.After(cutoff) || ref.HistoryID < r.horizon)
}

func (m *Manager) expireBuffer(ctx context.Context, name string, buffer *Buffer, metabuf string, limits retention, cutoff time.Time) (int64, error) {
	history := m.history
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
		removed, err := expireBufferPage(ctx, history, name, buffer, metabuf, limits, cutoff, refs)
		total += removed
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// expireBufferPage clears the references of one page that are withdrawn,
// expired by retention, overwritten or damaged. Only the overwritten ones
// raise the ring horizon of metabuf.
func expireBufferPage(ctx context.Context, history *metadata.Store, name string, buffer *Buffer, metabuf string, limits retention, cutoff time.Time, refs []metadata.BufferReference) (int64, error) {
	expired, overwritten, damaged, err := unavailableReferences(buffer, limits, cutoff, refs)
	if err != nil {
		return 0, err
	}
	cleared, err := history.ClearBodyReferences(ctx, append(expired, damaged...))
	if err != nil {
		return cleared, err
	}
	if len(damaged) > 0 {
		slog.Warn("cleared references to damaged cycbuff records", "cycbuff", name,
			"references", len(damaged), "first-message-id", damaged[0].MessageID)
	}
	more, err := clearOverwritten(ctx, history, metabuf, overwritten)
	return cleared + more, err
}

// unavailableReferences checks one page against the spool. A record only
// ever goes from available to overwritten or damaged, so a concurrent
// filing cannot make the answer wrong: the shared lock only keeps the
// buffer from being retired and closed while it is read, and filings
// continue meanwhile. overwritten holds the references below the buffer's
// overwrite boundary, which the ring has written over; damaged holds those
// above it whose records failed their checks, as a crash can leave them.
// expired holds those cleared for a withdrawal or by retention.
func unavailableReferences(buffer *Buffer, limits retention, cutoff time.Time, refs []metadata.BufferReference) (expired, overwritten, damaged []metadata.BufferReference, err error) {
	buffer.writers.RLock()
	defer buffer.writers.RUnlock()
	boundary := buffer.OverwrittenBefore()
	for _, ref := range refs {
		if ref.Unavailable || limits.expires(ref, cutoff) {
			expired = append(expired, ref)
			continue
		}
		available, err := buffer.Available(ref.Token)
		if err != nil {
			return nil, nil, nil, err
		}
		switch {
		case available:
		case ref.Token.Position < boundary:
			overwritten = append(overwritten, ref)
		default:
			damaged = append(damaged, ref)
		}
	}
	return expired, overwritten, damaged, nil
}
