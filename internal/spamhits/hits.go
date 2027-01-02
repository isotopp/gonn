// Package spamhits is the list of what the spam filter found lately, for the
// operator.
//
// A flood can make any number of hits, so the list has a limit, and no kind of hit
// gets more than a few of its places. Adding changes only the list in memory. Save
// writes what has changed, so a crash loses what came since.
//
// The list has no sender and no subject. They come from the article itself, as
// long as that is here.
package spamhits

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamfilter"
)

const (
	// MaxHits is how many hits the list has at most. The oldest ones go.
	MaxHits = 10_000
	// MaxOfKey is how many of them can have the same key.
	MaxOfKey = 100
	// maxAge is how long a hit stays.
	maxAge = 30 * 24 * time.Hour
)

// What became of an article with a hit.
const (
	Accepted = "accepted"
	// Forwarded is a post of a reader that goes to a moderator.
	Forwarded = "forwarded"
	// Junk is an article for unknown groups that went to the group junk.
	Junk = "junk"
	// Dropped is an article of a peer.
	Dropped = "dropped"
	// Refused is a post of a reader that a check would drop.
	Refused = "refused"
	// Rejected is an article that was turned down after the filter had seen it.
	Rejected = "rejected"
)

// Source is who sent an article: a peer, or an account of a reader. One of them is
// empty.
type Source struct {
	Peer, Account string
}

// Article is what the list keeps of an article with a hit.
type Article struct {
	MessageID string
	// At is when it came.
	At time.Time
	Source
	// Result is what became of it.
	Result string
}

// Hit is a hit in the list.
type Hit struct {
	metadata.SpamHit
	// Earlier is set for the oldest hit of a key in the list: so many came before
	// it, and are no longer there.
	Earlier int64
}

// Store keeps the list over a restart: *metadata.Store implements it.
type Store interface {
	SpamHits(ctx context.Context) ([]metadata.SpamHit, error)
	// ChangeSpamHits stores new hits, which all have IDs above last, and deletes
	// those in gone and any others above last.
	ChangeSpamHits(ctx context.Context, added []metadata.SpamHit, gone []int64, last int64) error
}

// List holds the latest hits. It can be used concurrently.
type List struct {
	// store is nil if nothing is saved. saving lets one Save run at a time, and
	// guards stored, the IDs that the store has, and lastStored, the highest that it
	// ever had. If a Save fails, the store may have higher ones all the same.
	store      Store
	saving     sync.Mutex
	stored     map[int64]struct{}
	lastStored int64

	// mu is held only for a moment, and never while something is written.
	mu   sync.Mutex
	last int64
	// first and latest are the ends of the list, in the order in which the hits
	// came.
	first, latest *place
	size          int
	keys          map[key]*places
}

// place is a hit in the list, between those before and after it.
type place struct {
	metadata.SpamHit
	before, after *place
	// like has the hits with the same key.
	like *places
}

// places are the hits with one key, the oldest first.
type places []*place

// key is what a flood has in common: what a check has counted, or a rule. A check
// that counts no articles has a key for each source.
type key struct {
	check, rule, counted string
	source               Source
}

func keyOf(hit metadata.SpamHit) key {
	k := key{check: hit.Check, rule: hit.Rule, counted: hit.Key}
	if k.rule == "" && k.counted == "" {
		k.source = Source{Peer: hit.Peer, Account: hit.Account}
	}
	return k
}

// New makes an empty list that is not saved.
func New() *List {
	return &List{stored: map[int64]struct{}{}, keys: map[key]*places{}}
}

// Open reads the list from the store. If that fails, the list works all the same
// but is never saved, so that it does not replace what is stored. now is the time.
func Open(ctx context.Context, store Store, now time.Time) (*List, error) {
	l := New()
	stored, err := store.SpamHits(ctx)
	if err != nil {
		return l, err
	}
	l.store = store
	for _, hit := range stored {
		l.stored[hit.ID] = struct{}{}
		l.put(hit)
	}
	l.lastStored = l.last
	l.prune(now)
	return l, nil
}

// Add enters the hits on an article.
func (l *List) Add(article Article, hits []spamfilter.Hit) {
	if len(hits) == 0 {
		return
	}
	// The ID may be a part of the whole article, which must not stay in memory.
	id := strings.Clone(article.MessageID)
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, hit := range hits {
		l.put(metadata.SpamHit{
			ID: l.last + 1, At: article.At, MessageID: id, Check: string(hit.Check), Rule: hit.Rule, Key: hit.Key,
			Count: hit.Count, Limit: hit.Limit, Action: string(hit.Action),
			Result: article.Result, Peer: article.Peer, Account: article.Account,
		})
	}
}

// Latest returns all hits, the latest first. now is the time.
func (l *List) Latest(now time.Time) []Hit {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)
	list := make([]Hit, 0, l.size)
	for p := l.latest; p != nil; p = p.before {
		hit := Hit{SpamHit: p.SpamHit}
		if (*p.like)[0] == p {
			hit.Earlier = p.Nth - 1
		}
		list = append(list, hit)
	}
	return list
}

// Save writes what has changed since the last call. What it could not write it
// tries again the next time. now is the time.
func (l *List) Save(ctx context.Context, now time.Time) error {
	if l.store == nil {
		return nil
	}
	l.saving.Lock()
	defer l.saving.Unlock()
	added, gone := l.unsaved(now)
	if len(added) == 0 && len(gone) == 0 {
		return nil
	}
	if err := l.store.ChangeSpamHits(ctx, added, gone, l.lastStored); err != nil {
		return err
	}
	for _, id := range gone {
		delete(l.stored, id)
	}
	for _, hit := range added {
		l.stored[hit.ID] = struct{}{}
		l.lastStored = hit.ID
	}
	return nil
}

// unsaved returns the hits that the store does not have, and the IDs of those that
// only the store has. It requires l.saving.
func (l *List) unsaved(now time.Time) (added []metadata.SpamHit, gone []int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(now)
	here := make(map[int64]struct{}, l.size)
	for p := l.first; p != nil; p = p.after {
		here[p.ID] = struct{}{}
		if _, stored := l.stored[p.ID]; !stored {
			added = append(added, p.SpamHit)
		}
	}
	for id := range l.stored {
		if _, found := here[id]; !found {
			gone = append(gone, id)
		}
	}
	return added, gone
}

// put enters a hit as the latest one, and gives it its number if it has none. If
// its key has all its places, the oldest hit of the key goes, and if the list is
// full, the oldest of all. It requires l.mu, but not in Open.
func (l *List) put(hit metadata.SpamHit) {
	k := keyOf(hit)
	like, found := l.keys[k]
	if !found {
		like = new(places)
		l.keys[k] = like
	}
	if hit.Nth == 0 {
		hit.Nth = 1
		if found {
			hit.Nth += (*like)[len(*like)-1].Nth
		}
	}
	p := &place{SpamHit: hit, before: l.latest, like: like}
	*like = append(*like, p)
	if l.latest == nil {
		l.first = p
	} else {
		l.latest.after = p
	}
	l.latest, l.last = p, hit.ID
	l.size++
	switch {
	case len(*like) > MaxOfKey:
		l.drop((*like)[0])
	case l.size > MaxHits:
		l.drop(l.first)
	}
}

// prune drops the hits that are too old. It requires l.mu, but not in Open.
func (l *List) prune(now time.Time) {
	oldest := now.Add(-maxAge)
	for l.first != nil && l.first.At.Before(oldest) {
		l.drop(l.first)
	}
}

// drop takes the oldest hit of a key out of the list. It requires l.mu, but not in
// Open.
func (l *List) drop(p *place) {
	if p.before == nil {
		l.first = p.after
	} else {
		p.before.after = p.after
	}
	if p.after == nil {
		l.latest = p.before
	} else {
		p.after.before = p.before
	}
	l.size--
	if *p.like = slices.Delete(*p.like, 0, 1); len(*p.like) == 0 {
		delete(l.keys, keyOf(p.SpamHit))
	}
}
