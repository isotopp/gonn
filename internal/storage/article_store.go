package storage

import (
	"context"
	"time"

	"github.com/isotopp/gonn/internal/articles"
)

// ArticleStore is what storage needs from the article store: the references
// to each cycbuff, the state of the metabufs, and the arrival times for the
// storage metrics.
type ArticleStore interface {
	// State says whether the store takes articles, with the reason if not.
	State() (articles.State, error)

	VisitBufferReferences(ctx context.Context, bufferID [16]byte, visit func(articles.BufferReference) error) error
	BufferReferencesAfter(ctx context.Context, bufferID [16]byte, after, last int64, limit int) ([]articles.BufferReference, error)
	LastBufferReference(ctx context.Context, bufferID [16]byte) (int64, error)
	// LastID returns the newest history ID, or 0 if there is none.
	LastID(ctx context.Context) (int64, error)
	CountBufferReferences(ctx context.Context, bufferID [16]byte) (int64, error)
	// ClearBodyReferences removes references and returns how many it
	// removed. ClearOverwrittenReferences also raises the metabuf's ring
	// horizon to the newest of them, in the same transaction.
	ClearBodyReferences(ctx context.Context, entries []articles.BufferReference) (int64, error)
	ClearOverwrittenReferences(ctx context.Context, metabuf string, entries []articles.BufferReference) (int64, error)
	MarkBufferUnavailable(ctx context.Context, bufferID [16]byte) error

	MetabufTurn(ctx context.Context, metabuf string) (turn articles.MetabufTurn, found bool, err error)
	SetMetabufTurn(ctx context.Context, metabuf string, turn articles.MetabufTurn) error
	MetabufHorizon(ctx context.Context, metabuf string) (int64, error)
	DeleteMetabufState(ctx context.Context, metabuf string) error

	BufferArticlesAfter(ctx context.Context, bufferID [16]byte, after int64, limit int) ([]articles.BufferArticle, error)
	NewestBufferArticle(ctx context.Context, bufferID [16]byte) (articles.BufferArticle, bool, error)
	HistoryArrival(ctx context.Context, historyID int64) (time.Time, bool, error)
}

var _ ArticleStore = (*articles.Store)(nil)
