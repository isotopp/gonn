// Package articles records what gonn knows about articles: their history,
// body locators, group numbers and ownership. Store keeps it on Pebble. Each
// caller names the operations it needs in an interface of its own.
package articles

import (
	"errors"
	"time"

	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/spool"
)

// ErrKnown means an article with the exact Message-ID already has history or live post ownership.
var ErrKnown = errors.New("message ID already in history")

// History records the exact Message-ID, validated posting time and the receipt
// time, which can precede filing. Numbering follows successful filing order.
type History struct {
	MessageID string
	PostedAt  time.Time
	ArrivedAt time.Time
}

// BodyMetadata identifies a spool record and the groups associated with it.
// Newsgroups is the full parsed set. FiledGroups are the local groups in which
// the article gets a number: the carried ones of Newsgroups, or for a control
// message its control group, which Newsgroups need not name. The token may
// have become stale since filing.
type BodyMetadata struct {
	Token       spool.Token
	Newsgroups  []string
	FiledGroups []string
}

// Article combines known history with any retained body metadata. A
// history-only article has a nil Body.
type Article struct {
	History
	Body *BodyMetadata
}

// PostOwnership holds the private withdrawal key and independent deadline of
// an injected article. Only local reader filing supplies this metadata.
type PostOwnership struct {
	AccountID string
	Key       [32]byte
	ExpiresAt time.Time
}

// Filing is the transaction for an article and its associated withdrawals,
// as the callback of Record sees it. It is valid only during the callback.
type Filing interface {
	// Token looks up an available body locator within the filing transaction.
	Token(id string) (spool.Token, error)
	// Withdraw makes the complete body unavailable while retaining its
	// history and all references for ordinary expiry.
	Withdraw(id string) error
	// RecordOwner saves ownership in the article's filing transaction. A
	// still owned Message-ID cannot be reused even if its ordinary history
	// has expired.
	RecordOwner(history History, owner PostOwnership) error
	// OwnedPostKey rechecks the owner and key inside an article filing
	// transaction.
	OwnedPostKey(id, accountID string, now time.Time) ([32]byte, bool, error)
}

// FilingStats reports the batches of filings since the store was opened, the
// filings they held, and the time spent running them. Busy close to the
// elapsed time means the writer is saturated. Durations holds the time of
// each batch.
type FilingStats struct {
	Batches, Items int64
	Busy           time.Duration
	Durations      latency.Snapshot
}

// Arrival is an article that can still be retrieved as far as the metadata
// tells, with the groups it is filed in, in Newsgroups order. The spool
// may have overwritten its record since.
type Arrival struct {
	HistoryID int64
	MessageID string
	Token     spool.Token
	ArrivedAt time.Time
	Groups    []string
}

// FiledArticle is an article that can still be retrieved as far as the
// metadata tells, with its numbers, in Newsgroups order. The spool may have
// overwritten its record since.
type FiledArticle struct {
	HistoryID   int64
	MessageID   string
	Token       spool.Token
	ArrivedAt   time.Time
	Memberships []GroupMembership
}

// FiledPage is a page of the articles in filing order.
type FiledPage struct {
	Articles []FiledArticle
	// Through is the history ID after which the next page begins. Last is the
	// newest one there is. They are the same after the last page.
	Through, Last int64
}

// GroupArticle maps a number in one carried group to its exact Message-ID.
type GroupArticle struct {
	Number    int64
	MessageID string
}

// GroupWatermarks describe the article-number bounds of a selected group.
// High remains unchanged when an article expires. An empty group has Low one
// greater than High, and First is zero when there is no current article.
type GroupWatermarks struct {
	First int64
	High  int64
}

func (w GroupWatermarks) Low() uint64 {
	if w.First == 0 {
		return uint64(w.High) + 1
	}
	return uint64(w.First)
}

// GroupSummary reports the exact indexed article count and its bounds.
type GroupSummary struct {
	GroupWatermarks
	Count int64
}

// GroupMembership maps an article's filed group to its number in that group.
type GroupMembership struct {
	Group  string
	Number int64
}

// IndexedArticle binds a spool token to its numbered group memberships.
type IndexedArticle struct {
	Token       spool.Token
	Memberships []GroupMembership
}

// BufferReference is metadata that still refers to a cycbuff record, even
// when the article has been overwritten or explicitly marked unavailable.
type BufferReference struct {
	HistoryID   int64
	MessageID   string
	PostedAt    time.Time
	Token       spool.Token
	Unavailable bool
}

// BufferArticle is a reference to a cycbuff record with its history times.
type BufferArticle struct {
	HistoryID int64
	Token     spool.Token
	PostedAt  time.Time
	ArrivedAt time.Time
}

// MetabufTurn names a metabuf's current member and the member write
// position at which its turn ends.
type MetabufTurn struct {
	Member string
	End    int64
}
