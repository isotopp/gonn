package storage

import (
	"context"
	"time"
)

// WrapSweepInterval is how often the daemon runs a wrap sweep pass, to
// look for references to articles that a cycbuff has overwritten since
// its last pass.
const WrapSweepInterval = 10 * time.Second

// wrapSweepBatch references are cleared per transaction. Larger pages than
// expiry's take the SQLite write lock from filings less often.
const wrapSweepBatch = 2048

// WrapSweeper clears references to overwritten articles between daily
// expiry runs, so GROUP counts and OVER stop listing them soon after a busy
// buffer wraps. It keeps a cursor per buffer incarnation and pages through
// references in filing order, which is close to spool order. It stops at
// the first reference still in the buffer. A reference filed slightly out
// of order is cleared by a later pass, or by daily expiry. One goroutine
// uses a sweeper at a time.
type WrapSweeper struct {
	manager *Manager
	cursors map[[16]byte]wrapCursor
}

type wrapCursor struct {
	after     int64 // Last history ID cleared or found overwritten.
	threshold int64 // OverwrittenBefore at the last pass.
}

// NewWrapSweeper returns a sweeper that has not swept any buffer yet.
func (m *Manager) NewWrapSweeper() *WrapSweeper {
	return &WrapSweeper{manager: m, cursors: make(map[[16]byte]wrapCursor)}
}

// Pass sweeps every buffer that has advanced since the last pass, then
// drains every retired member up to its metabuf's ring horizon. A retired
// member is swept too: it may have overwritten records while it was active
// that no pass has cleared yet. The sweeps go first, so the drain uses the
// horizon they have just raised. It returns the number of references
// cleared. The caller keeps it from running during daily expiry, which
// clears the same references, and removes the cycbuffs marked for
// automatic removal afterwards.
func (w *WrapSweeper) Pass(ctx context.Context) (int64, error) {
	active := w.manager.Active()

	var total int64
	seen := make(map[[16]byte]bool, len(active.Buffers))
	for _, settings := range active.Config.Buffers {
		buffer := active.Buffers[settings.Name]
		if buffer == nil {
			continue
		}
		seen[buffer.ID()] = true
		cleared, err := w.sweep(ctx, buffer, active.MetabufOf(settings.Name))
		total += cleared
		if err != nil {
			return total, err
		}
	}
	for id := range w.cursors {
		if !seen[id] {
			delete(w.cursors, id)
		}
	}
	for _, settings := range active.Config.Buffers {
		buffer := active.Buffers[settings.Name]
		if buffer == nil || !settings.Retired {
			continue
		}
		cleared, err := w.drain(ctx, buffer, active.MetabufOf(settings.Name))
		total += cleared
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// sweep clears the references to records the buffer has overwritten and
// raises the ring horizon of its metabuf with them. A retired buffer stops
// advancing, so it is swept once after its last overwrite.
func (w *WrapSweeper) sweep(ctx context.Context, buffer *Buffer, metabuf string) (int64, error) {
	history := w.manager.history
	cursor := w.cursors[buffer.ID()]
	threshold := buffer.OverwrittenBefore()
	if threshold <= cursor.threshold {
		return 0, nil
	}
	last, err := history.LastBufferReference(ctx, buffer.ID())
	if err != nil {
		return 0, err
	}
	var total int64
	for cursor.after < last {
		refs, err := history.BufferReferencesAfter(ctx, buffer.ID(), cursor.after, last, wrapSweepBatch)
		if err != nil || len(refs) == 0 {
			break
		}
		overwritten := refs
		for i, ref := range refs {
			if ref.Token.Position >= threshold {
				overwritten = refs[:i]
				break
			}
		}
		cleared, err := ClearOverwritten(ctx, history, metabuf, overwritten)
		total += cleared
		if err != nil {
			w.cursors[buffer.ID()] = cursor
			return total, err
		}
		if len(overwritten) == 0 {
			break
		}
		cursor.after = overwritten[len(overwritten)-1].HistoryID
		if len(overwritten) < len(refs) {
			break
		}
	}
	cursor.threshold = threshold
	w.cursors[buffer.ID()] = cursor
	return total, nil
}

// drain clears the references of a retired member that were filed before
// its metabuf's ring horizon: the ring would have overwritten them by now if
// the member were still in the rotation. References are ordered by history
// ID, so this pages through a prefix that is gone once cleared. The clears
// move no horizon.
func (w *WrapSweeper) drain(ctx context.Context, buffer *Buffer, metabuf string) (int64, error) {
	if metabuf == "" {
		return 0, nil
	}
	history := w.manager.history
	horizon, err := history.MetabufHorizon(ctx, metabuf)
	if err != nil || horizon <= 1 {
		return 0, err
	}
	var total int64
	for {
		refs, err := history.BufferReferencesAfter(ctx, buffer.ID(), 0, horizon-1, wrapSweepBatch)
		if err != nil || len(refs) == 0 {
			return total, err
		}
		cleared, err := history.ClearBodyReferences(ctx, refs)
		total += cleared
		if err != nil || cleared == 0 || len(refs) < wrapSweepBatch {
			return total, err
		}
	}
}
