package storage

import (
	"context"

	"github.com/isotopp/gonn/internal/articles"
)

// clearOverwritten clears references whose records a member of metabuf has
// overwritten, and raises the metabuf's ring horizon with them. A retired
// member counts too: it receives no writes, so it overwrote them while it
// was active. Withdrawn references are cleared without moving the horizon:
// they were cleared for the withdrawal, whatever happened to their records
// later. An empty metabuf, for a buffer outside every metabuf, moves no
// horizon.
func clearOverwritten(ctx context.Context, history ArticleStore, metabuf string, refs []articles.BufferReference) (int64, error) {
	if metabuf == "" {
		return history.ClearBodyReferences(ctx, refs)
	}
	var withdrawn, overwritten []articles.BufferReference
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
