package articles

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/cockroachdb/pebble/v2"

	"github.com/isotopp/gonn/internal/pebblefs"
	"github.com/isotopp/gonn/internal/spool"
)

// view reads one consistent state of the database, however much is filed
// meanwhile. It is an iterator and not a snapshot of Pebble's, because
// closing a snapshot waits while a write of the manifest does.
type view struct {
	it    *pebble.Iterator
	weeks []week
}

// read calls fn with a view of the database as it is now. fn must not use
// another view, or Close could block both.
func (s *Store) read(ctx context.Context, fn func(view) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.reading.RLock()
	defer s.reading.RUnlock()
	if s.closed.Load() {
		return ErrClosed
	}
	// Without UseL6Filters Pebble does not use the Bloom filters of its last
	// level. Nearly all history is there, and a search for an unknown ID
	// would read a block of it for each week.
	options := pebble.IterOptions{UseL6Filters: true}
	weeks := s.weeks.Load()
	it, err := s.db.NewIter(&options)
	if err != nil {
		return damaged(err)
	}
	for now := s.weeks.Load(); now != weeks; now = s.weeks.Load() {
		// The list must fit what the iterator sees. If a week was added
		// meanwhile, an entry may have moved there from week 0, and the old
		// list would miss it.
		weeks = now
		if err := it.Close(); err != nil {
			return damaged(err)
		}
		if it, err = s.db.NewIter(&options); err != nil {
			return damaged(err)
		}
	}
	err = fn(view{it, *weeks})
	return damaged(errors.Join(err, it.Close()))
}

// damaged marks the error of a damaged block as what it is for the store: a
// failure that lasts until a restart. See State.
func damaged(err error) error {
	if pebble.IsCorruptionError(err) {
		return &pebblefs.Failure{Err: err}
	}
	return err
}

// get returns the value of a key. It is valid until the view is used again.
func (v view) get(key []byte) (value []byte, found bool, err error) {
	if !v.it.SeekPrefixGE(key) {
		return nil, false, v.it.Error()
	}
	value, err = v.it.ValueAndErr()
	return value, err == nil, err
}

// keyRange is the keys from the first one to before the end.
type keyRange struct{ first, end []byte }

// prefixRange is every key that begins with prefix, which must not be all
// 0xff.
func prefixRange(prefix []byte) keyRange {
	end := slices.Clone(prefix)
	for i := len(end) - 1; ; i-- {
		if end[i]++; end[i] != 0 {
			return keyRange{prefix, end[:i+1]}
		}
	}
}

// walk calls visit for the entries of a range in order, or in reverse order
// if backward is set, until it returns false or an error. The view must not be
// used meanwhile, and get not afterwards.
func (v view) walk(keys keyRange, backward bool, visit func(key, value []byte) (more bool, err error)) error {
	v.it.SetBounds(keys.first, keys.end)
	start, next := v.it.First, v.it.Next
	if backward {
		start, next = v.it.Last, v.it.Prev
	}
	for ok := start(); ok; ok = next() {
		value, err := v.it.ValueAndErr()
		if err != nil {
			return err
		}
		if more, err := visit(v.it.Key(), value); err != nil || !more {
			return err
		}
	}
	return v.it.Error()
}

// history returns the history ID of an article that arrived in the week
// from or later, or that has outlived its week.
func (v view) history(h hash, from week) (id int64, found bool, err error) {
	key := historyKey(outlived, h)
	for i := range len(v.weeks) + 1 {
		w := week(outlived)
		// Newest first: most repeated offers are for new articles.
		if i < len(v.weeks) {
			if w = v.weeks[i]; w < from {
				continue
			}
		}
		binary.BigEndian.PutUint16(key[1:], uint16(w))
		value, found, err := v.get(key)
		if err != nil {
			return 0, false, err
		}
		if found {
			id, err := decodeNumber(value)
			return id, err == nil, err
		}
	}
	return 0, false, nil
}

// known reports whether an ID is in history since the week from, or owned at
// now. An owner can keep an ID for longer than history does.
func (v view) known(messageID string, h hash, from week, now time.Time) (bool, error) {
	if _, found, err := v.history(h, from); err != nil || found {
		return found, err
	}
	_, owned, err := v.owner(messageID, now)
	return owned, err
}

// owner returns the owner of a post at now.
func (v view) owner(messageID string, now time.Time) (ownerRow, bool, error) {
	return ownerAt(v.get, messageID, now)
}

// A getter reads a row: view.get, or batch.row, which knows the changes of the
// batch.
type getter func(key []byte) (value []byte, found bool, err error)

// ownerAt returns the owner of a post, unless it has expired by now.
func ownerAt(get getter, messageID string, now time.Time) (ownerRow, bool, error) {
	value, found, err := get(stringKey(ownerPrefix, messageID))
	if err != nil || !found {
		return ownerRow{}, false, err
	}
	row, err := decodeOwner(value)
	return row, err == nil && row.expires.After(now), err
}

// availableRow returns the row of an article, unless it has no body or is
// withdrawn.
func availableRow(get getter, id int64) (articleRow, bool, error) {
	value, found, err := get(articleKey(id))
	if err != nil || !found {
		return articleRow{}, false, err
	}
	row, err := decodeArticle(value)
	return row, err == nil && !row.withdrawn, err
}

// available returns the row of an article whose body can be read, as far as
// the metadata tells.
func (v view) available(messageID string) (articleRow, bool, error) {
	id, found, err := v.history(hashOf(messageID), 0)
	if err != nil || !found {
		return articleRow{}, false, err
	}
	return availableRow(v.get, id)
}

// Known queries all of history without checking body availability.
func (s *Store) Known(ctx context.Context, messageID string) (known bool, err error) {
	err = s.read(ctx, func(v view) error {
		_, known, err = v.history(hashOf(messageID), 0)
		return err
	})
	return known, err
}

// KnownForOffer checks both history and live post ownership, since history
// can expire before an independent ownership deadline. An offer has no date,
// so it is checked against all weeks.
func (s *Store) KnownForOffer(ctx context.Context, messageID string, now time.Time) (known bool, err error) {
	err = s.read(ctx, func(v view) error {
		known, err = v.known(messageID, hashOf(messageID), 0, now)
		return err
	})
	return known, err
}

// Token looks up a stored body locator and rejects withdrawn bodies. A caller
// must resolve the locator through the spool to detect overwrite.
func (s *Store) Token(ctx context.Context, messageID string) (spool.Token, error) {
	var row articleRow
	var found bool
	err := s.read(ctx, func(v view) (err error) {
		row, found, err = v.available(messageID)
		return err
	})
	if err == nil && !found {
		err = spool.ErrUnavailable
	}
	if err != nil {
		return spool.Token{}, err
	}
	return row.token, nil
}

// IndexedArticle resolves an exact Message-ID. Memberships are in Newsgroups
// order. Absent or withdrawn articles return an empty value.
func (s *Store) IndexedArticle(ctx context.Context, messageID string) (IndexedArticle, error) {
	var result IndexedArticle
	err := s.read(ctx, func(v view) error {
		row, found, err := v.available(messageID)
		if found {
			result = IndexedArticle{Token: row.token, Memberships: row.groups}
		}
		return err
	})
	return result, err
}

// OwnedPostKey looks up a private key only for the matching account during the
// ownership window. An absent, expired, or differently owned post has no key.
func (s *Store) OwnedPostKey(ctx context.Context, messageID, accountID string, now time.Time) (key [32]byte, found bool, err error) {
	err = s.read(ctx, func(v view) error {
		row, owned, err := v.owner(messageID, now)
		if owned && row.account == accountID {
			key, found = row.key, true
		}
		return err
	})
	return key, found, err
}

// lowest knows, for the groups and buffers that were read before, a number
// that none of their entries is below. What expiry deletes stays in the tables
// for a while, marked as deleted. It is nearly always the oldest of a group or
// a buffer, so every reader that starts at the beginning would step over all
// of it: after two days of overwriting, that took 5 ms in a busy group.
//
// Numbers and history IDs only rise. So what is the lowest in one view of the
// database is so in all later ones, or too low, which does no harm. Readers
// therefore ask for it before they make their view.
type lowest struct{ known sync.Map }

func (l *lowest) of(prefix byte, name string) int64 {
	n, _ := l.known.Load(string(prefix) + name)
	number, _ := n.(int64)
	return number
}

func (l *lowest) set(prefix byte, name string, number int64) {
	l.known.Store(string(prefix)+name, number)
}

// numbers is the range of the article numbers first to last of a group.
func numbers(group string, first, last int64) keyRange {
	return keyRange{groupKey(group, uint64(max(first, 0))), groupKey(group, uint64(max(last, 0))+1)}
}

func groupArticle(key, value []byte) (GroupArticle, error) {
	if len(key) < 8 {
		return GroupArticle{}, errCorrupt
	}
	return GroupArticle{
		Number: int64(binary.BigEndian.Uint64(key[len(key)-8:])), MessageID: string(value),
	}, nil
}

// GroupArticles returns up to limit articles in the inclusive [first, last]
// range, ordered by number. Withdrawn articles are omitted. An overwritten
// spool token may still appear until maintenance clears it.
func (s *Store) GroupArticles(ctx context.Context, group string, first, last int64, limit int) ([]GroupArticle, error) {
	first = max(first, s.lowest.of(groupPrefix, group))
	if limit <= 0 || last < first {
		return nil, nil
	}
	var result []GroupArticle
	err := s.read(ctx, func(v view) error {
		return v.walk(numbers(group, first, last), false, func(key, value []byte) (bool, error) {
			article, err := groupArticle(key, value)
			result = append(result, article)
			return len(result) < limit, err
		})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// PreviousGroupArticle returns the available article of the group with the
// highest number below before, and whether there is one.
func (s *Store) PreviousGroupArticle(ctx context.Context, group string, before int64) (article GroupArticle, found bool, err error) {
	if before <= 0 {
		return GroupArticle{}, false, nil
	}
	lowest := s.lowest.of(groupPrefix, group)
	if before <= lowest {
		return GroupArticle{}, false, nil
	}
	err = s.read(ctx, func(v view) error {
		return v.walk(numbers(group, lowest, before-1), true, func(key, value []byte) (bool, error) {
			article, err = groupArticle(key, value)
			found = err == nil
			return false, err
		})
	})
	return article, found, err
}

// GroupWatermarks reads the bounds without counting every article in the
// group.
func (s *Store) GroupWatermarks(ctx context.Context, group string) (GroupWatermarks, error) {
	summary, err := s.groupSummary(ctx, group, 1)
	return summary.GroupWatermarks, err
}

// GroupSummary counts the available articles of a group.
func (s *Store) GroupSummary(ctx context.Context, group string) (GroupSummary, error) {
	return s.groupSummary(ctx, group, math.MaxInt64)
}

// groupSummary reads the bounds of a group, and counts its articles up to
// limit.
func (s *Store) groupSummary(ctx context.Context, group string, limit int64) (GroupSummary, error) {
	var summary GroupSummary
	lowest := s.lowest.of(groupPrefix, group)
	err := s.read(ctx, func(v view) error {
		value, found, err := v.get(stringKey(markPrefix, group))
		if err != nil || !found {
			return err
		}
		if summary.High, err = decodeNumber(value); err != nil {
			return err
		}
		next := summary.High + 1 // the lowest number if the group is empty
		err = v.walk(numbers(group, lowest, summary.High), false, func(key, value []byte) (bool, error) {
			if summary.Count++; summary.Count == 1 {
				article, err := groupArticle(key, nil)
				summary.First, next = article.Number, article.Number
				return limit > 1, err
			}
			return summary.Count < limit, nil
		})
		if err == nil && next != lowest {
			s.lowest.set(groupPrefix, group, next)
		}
		return err
	})
	if err != nil {
		return GroupSummary{}, err
	}
	return summary, nil
}

// arrivalMargin is how much earlier than the asked time the walk of
// ArrivalsSince goes on. Articles are in filing order, and an article is
// filed some time after it arrived: the write to its buffer can be slow,
// and an article that arrived later can overtake it. So an article that
// arrived before the asked time can have one below it that arrived after
// it, but only if it took longer to file than the two arrivals are apart.
// Ten minutes is far more than a filing takes, also on a stalled disk, and
// covers a small step of the clock. A larger step back hides the articles
// filed just before it.
const arrivalMargin = 10 * time.Minute

// ArrivalsSince returns one page of the articles that arrived at or after
// since, newest filing first. It reads up to limit articles below the history
// ID before, or the newest ones if before is 0, and returns the before of the
// next page, or 0 after the last one. So a page can be empty although more
// follow. A caller that stops within a page goes on below the HistoryID of the
// last article it took.
//
// It walks the articles in filing order because there is no index on the
// arrival time, which every filing would pay for. The walk ends at a page
// without an article that arrived after since less arrivalMargin. An article
// filed during the walk is not part of it.
func (s *Store) ArrivalsSince(ctx context.Context, since time.Time, before int64, limit int) (arrivals []Arrival, next int64, err error) {
	if limit <= 0 {
		return nil, 0, nil
	}
	if before == 0 {
		before = math.MaxInt64
	}
	read, anyRecent, last := 0, false, int64(0)
	err = s.read(ctx, func(v view) error {
		return v.walk(keyRange{articleKey(0), articleKey(before)}, true, func(key, value []byte) (bool, error) {
			row, err := decodeArticle(value)
			if err != nil {
				return false, err
			}
			if last, err = articleID(key); err != nil {
				return false, err
			}
			anyRecent = anyRecent || !row.arrived.Before(since.Add(-arrivalMargin))
			if !row.withdrawn && !row.arrived.Before(since) {
				arrival := Arrival{HistoryID: last, MessageID: row.messageID, Token: row.token, ArrivedAt: row.arrived}
				for _, group := range row.groups {
					arrival.Groups = append(arrival.Groups, group.Group)
				}
				arrivals = append(arrivals, arrival)
			}
			read++
			return read < limit, nil
		})
	})
	if err != nil {
		return nil, 0, err
	}
	if read == limit && anyRecent {
		next = last
	}
	return arrivals, next, nil
}

// lastID returns the newest history ID, or 0 if there is none.
func (v view) lastID() (int64, error) {
	value, found, err := v.get([]byte(lastIDKey))
	if err != nil || !found {
		return 0, err
	}
	return decodeNumber(value)
}

// LastID returns the newest history ID, or 0 if there is none. Rejected
// articles have one too.
func (s *Store) LastID(ctx context.Context) (last int64, err error) {
	err = s.read(ctx, func(v view) error {
		last, err = v.lastID()
		return err
	})
	return last, err
}

// FiledAfter returns a page of the articles with a history ID above after, in
// filing order. It reads up to limit of them and leaves out those that are
// withdrawn, so a page can be empty although more follow.
//
// Who goes on at FiledPage.Through misses no article, because history IDs become
// visible in rising order: only the writer gives them out, it commits one batch
// before it begins the next, and a batch becomes visible as a whole. An ID whose
// filing failed is never used. After a commit that the writer has left behind,
// because the disk failed or gonn stops, it commits no other.
//
// A power loss can take back the articles of the last moments. Their IDs are
// then given out again.
func (s *Store) FiledAfter(ctx context.Context, after int64, limit int) (page FiledPage, err error) {
	after = max(after, 0)
	page.Through = after
	if limit <= 0 {
		return page, nil
	}
	first := max(after+1, s.lowest.of(articlePrefix, ""))
	err = s.read(ctx, func(v view) error {
		if page.Last, err = v.lastID(); err != nil {
			return err
		}
		read := 0
		if first <= page.Last {
			err = v.walk(keyRange{articleKey(first), articleKey(page.Last + 1)}, false, func(key, value []byte) (bool, error) {
				row, err := decodeArticle(value)
				if err != nil {
					return false, err
				}
				if page.Through, err = articleID(key); err != nil {
					return false, err
				}
				if !row.withdrawn {
					page.Articles = append(page.Articles, FiledArticle{
						HistoryID: page.Through, MessageID: row.messageID, Token: row.token,
						ArrivedAt: row.arrived, Memberships: row.groups,
					})
				}
				read++
				return read < limit, nil
			})
		}
		if err == nil && read < limit {
			page.Through = max(after, page.Last)
		}
		return err
	})
	if err != nil {
		return FiledPage{}, err
	}
	return page, nil
}

// OldestArticle returns a history ID that no article with a body is below: that
// of the oldest one, or if there is none, the one that the next article gets at
// the earliest. The oldest can be withdrawn, or overwritten a moment ago: the wrap
// sweep and expiry remove it later.
func (s *Store) OldestArticle(ctx context.Context) (oldest int64, err error) {
	lowest := s.lowest.of(articlePrefix, "")
	err = s.read(ctx, func(v view) error {
		last, err := v.lastID()
		if err != nil {
			return err
		}
		oldest = last + 1
		return v.walk(keyRange{articleKey(lowest), articleKey(last + 1)}, false, func(key, _ []byte) (bool, error) {
			oldest, err = articleID(key)
			return false, err
		})
	})
	if err != nil {
		return 0, err
	}
	s.lowest.set(articlePrefix, "", oldest)
	return oldest, nil
}
