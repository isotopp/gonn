package main

import (
	"context"
	"log/slog"
	"time"
)

// wrapSweepInterval is how often the sweeper looks for references to
// articles that a cycbuff has overwritten since its last pass.
const wrapSweepInterval = 10 * time.Second

// wrapSweepBatch references are cleared per transaction. Larger pages than
// expiry's take the SQLite write lock from filings less often.
const wrapSweepBatch = 2048

// wrapSweeper clears references to overwritten articles between daily
// expiry runs, so GROUP counts and OVER stop listing them soon after a busy
// buffer wraps. It keeps a cursor per buffer incarnation and pages through
// references in filing order, which is close to spool order. It stops at
// the first reference still in the buffer. A reference filed slightly out
// of order is cleared by a later pass, or by daily expiry.
type wrapSweeper struct {
	server  *controlServer
	cursors map[[16]byte]wrapCursor
}

type wrapCursor struct {
	after     int64 // Last history ID cleared or found overwritten.
	threshold int64 // OverwrittenBefore at the last pass.
}

func (s *controlServer) watchWrappedBuffers(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		sweeper := &wrapSweeper{server: s, cursors: make(map[[16]byte]wrapCursor)}
		ticker := time.NewTicker(wrapSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if cleared, err := sweeper.pass(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("sweep overwritten articles", "cleared", cleared, "error", err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// pass sweeps every buffer that has advanced since the last pass, then
// drains every retired member up to its metabuf's ring horizon, then
// removes the cycbuffs marked for automatic removal that have become ready.
// A retired member is swept too: it may have overwritten records while it
// was active that no pass has cleared yet. The sweeps go first, so the
// drain uses the horizon they have just raised. It skips a pass while daily
// expiry runs, since that clears the same references.
func (w *wrapSweeper) pass(ctx context.Context) (int64, error) {
	s := w.server
	if !s.expiryMu.TryLock() {
		return 0, nil
	}
	defer s.expiryMu.Unlock()
	s.mu.Lock()
	active := s.storage.active
	s.mu.Unlock()

	var total int64
	seen := make(map[[16]byte]bool, len(active.buffers))
	for _, settings := range active.config.Buffers {
		buffer := active.buffers[settings.Name]
		if buffer == nil {
			continue
		}
		seen[buffer.ID()] = true
		cleared, err := w.sweep(ctx, buffer, active.metabufOf(settings.Name))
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
	for _, settings := range active.config.Buffers {
		buffer := active.buffers[settings.Name]
		if buffer == nil || !settings.Retired {
			continue
		}
		cleared, err := w.drain(ctx, buffer, active.metabufOf(settings.Name))
		total += cleared
		if err != nil {
			return total, err
		}
	}
	s.mu.Lock()
	s.removeMarkedBuffers(ctx)
	s.mu.Unlock()
	return total, nil
}

// sweep clears the references to records the buffer has overwritten and
// raises the ring horizon of its metabuf with them. A retired buffer stops
// advancing, so it is swept once after its last overwrite.
func (w *wrapSweeper) sweep(ctx context.Context, buffer *storageBuffer, metabuf string) (int64, error) {
	history := w.server.admission.history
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
		cleared, err := clearOverwritten(ctx, history, metabuf, overwritten)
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
func (w *wrapSweeper) drain(ctx context.Context, buffer *storageBuffer, metabuf string) (int64, error) {
	if metabuf == "" {
		return 0, nil
	}
	history := w.server.admission.history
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
