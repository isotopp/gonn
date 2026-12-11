package main

import (
	"context"
	"slices"

	"gonn/internal/metadata"
)

// metabufOf names the metabuf that member belongs to in this snapshot, or
// returns "" when no metabuf lists it.
func (s activeStorage) metabufOf(member string) string {
	for _, metabuf := range s.config.Metabufs {
		if slices.Contains(metabuf.Members, member) {
			return metabuf.Name
		}
	}
	return ""
}

// clearOverwritten clears references whose records an active member of
// metabuf has overwritten, and raises the metabuf's ring horizon with them.
// Withdrawn references are cleared without moving the horizon: they were
// cleared for the withdrawal, whatever happened to their records later. An
// empty metabuf, for a retired member, moves no horizon.
func clearOverwritten(ctx context.Context, history *metadata.Store, metabuf string, refs []metadata.BufferReference) (int64, error) {
	if metabuf == "" {
		return history.ClearBodyReferences(ctx, refs)
	}
	var withdrawn, overwritten []metadata.BufferReference
	for _, ref := range refs {
		if ref.Unavailable {
			withdrawn = append(withdrawn, ref)
		} else {
			overwritten = append(overwritten, ref)
		}
	}
	cleared, err := history.ClearBodyReferences(ctx, withdrawn)
	if err != nil {
		return cleared, err
	}
	more, err := history.ClearOverwrittenReferences(ctx, metabuf, overwritten)
	return cleared + more, err
}
