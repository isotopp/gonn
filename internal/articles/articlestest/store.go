// Package articlestest compares two article stores. It runs the same random
// series of operations against both and compares every answer, so one store
// defines what the other must do.
//
// It exists for the move of the article metadata from SQLite to Pebble: the
// SQLite store is the model for the new one. It can stay only as long as the
// SQLite code does.
//
// Only tests import it; the layer table in tests/layering_test.go puts it
// above the daemon, so an import from there fails the layering test.
package articlestest

import (
	"context"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

// The types and errors that the stores share. They are named here once, so
// that only this block changes when they move to another package.
type (
	Article         = metadata.Article
	Arrival         = metadata.Arrival
	BodyMetadata    = metadata.BodyMetadata
	BufferArticle   = metadata.BufferArticle
	BufferReference = metadata.BufferReference
	GroupArticle    = metadata.GroupArticle
	GroupSummary    = metadata.GroupSummary
	GroupWatermarks = metadata.GroupWatermarks
	History         = metadata.History
	IndexedArticle  = metadata.IndexedArticle
	MetabufTurn     = metadata.MetabufTurn
	PostOwnership   = metadata.PostOwnership
)

var errKnown = metadata.ErrKnown

// Store has the operations of an article store. Their meaning is that of the
// methods of metadata.Store with the same names. Where a signature differs,
// the comment says why.
//
// A history ID is a store's own: the stores may number their articles
// differently, as long as the IDs rise in filing order. The comparison
// matches IDs through the articles they stand for.
type Store interface {
	// Record takes the callback as a function of the interface Filing and
	// no Expires header, because nothing reads the date stored from it.
	// The store may call apply more than once.
	Record(ctx context.Context, article Article, apply func(Filing) error) error

	Known(ctx context.Context, messageID string) (bool, error)
	KnownForOffer(ctx context.Context, messageID string, now time.Time) (bool, error)
	Token(ctx context.Context, messageID string) (spool.Token, error)
	IndexedArticle(ctx context.Context, messageID string) (IndexedArticle, error)
	OwnedPostKey(ctx context.Context, messageID, accountID string, now time.Time) ([32]byte, bool, error)
	ArrivalsSince(ctx context.Context, since time.Time, before int64, limit int) (arrivals []Arrival, next int64, err error)

	GroupArticles(ctx context.Context, group string, first, last int64, limit int) ([]GroupArticle, error)
	PreviousGroupArticle(ctx context.Context, group string, before int64) (GroupArticle, bool, error)
	GroupWatermarks(ctx context.Context, group string) (GroupWatermarks, error)
	GroupSummary(ctx context.Context, group string) (GroupSummary, error)

	CountBufferReferences(ctx context.Context, buffer [16]byte) (int64, error)
	LastBufferReference(ctx context.Context, buffer [16]byte) (int64, error)
	BufferReferencesAfter(ctx context.Context, buffer [16]byte, after, last int64, limit int) ([]BufferReference, error)
	VisitBufferReferences(ctx context.Context, buffer [16]byte, visit func(BufferReference) error) error
	BufferArticlesAfter(ctx context.Context, buffer [16]byte, after int64, limit int) ([]BufferArticle, error)
	NewestBufferArticle(ctx context.Context, buffer [16]byte) (BufferArticle, bool, error)
	ClearBodyReferences(ctx context.Context, entries []BufferReference) (int64, error)
	ClearOverwrittenReferences(ctx context.Context, metabuf string, entries []BufferReference) (int64, error)
	// MarkBufferUnavailable need not be atomic: the comparison looks only
	// at the result of the whole call.
	MarkBufferUnavailable(ctx context.Context, buffer [16]byte) error

	MetabufTurn(ctx context.Context, metabuf string) (turn MetabufTurn, found bool, err error)
	SetMetabufTurn(ctx context.Context, metabuf string, turn MetabufTurn) error
	DeleteMetabufState(ctx context.Context, metabuf string) error
	MetabufHorizon(ctx context.Context, metabuf string) (int64, error)
	// HistoryArrival is asked only for the ring horizon of a metabuf, its
	// one use in gonn, and only while the model has that article's history.
	HistoryArrival(ctx context.Context, historyID int64) (time.Time, bool, error)

	// PruneHistory runs to the end, where metadata.Store works in batches:
	// it forgets every article without a body that is older than cutoff, as
	// far as the store's rules allow. It returns no number, because a store
	// that forgets whole weeks does not count entries.
	PruneHistory(ctx context.Context, cutoff time.Time) error
	// PruneOwnedPosts also runs to the end, and returns the total.
	PruneOwnedPosts(ctx context.Context, now time.Time) (int64, error)

	Close() error
}

// Filing has the operations a callback of Record can use. They are part of
// the filing: if it fails, none of them has happened.
type Filing interface {
	Token(messageID string) (spool.Token, error)
	Withdraw(messageID string) error
	RecordOwner(history History, owner PostOwnership) error
	OwnedPostKey(messageID, accountID string, now time.Time) ([32]byte, bool, error)
}

// Side is one of the two stores of a comparison.
type Side struct {
	// Name stands for the store in the report of a difference.
	Name string
	// Open opens the store: an empty one at first, and the same one again
	// each time after the comparison has closed it.
	Open func(context.Context) (Store, error)
}
