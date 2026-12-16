package articles

import (
	"context"
	"slices"
	"time"

	"gonn/internal/pebblefs"
)

// maintenancePage is how many entries expiry changes in one commit, so that
// filings need not wait for more.
const maintenancePage = 256

// maintain makes a change that is not a filing, and returns when it is
// committed. It works on a disk that is full by the reserve of package
// pebblefs, because expiry can free space.
//
// While writes are held it does not wait, as a filing does, but returns an
// error that wraps ENOSPC. The change can then still be made later, when
// there is space. So apply must decide by what it finds when it runs, and
// the caller must not use what apply has set after an error.
func (s *Store) maintain(ctx context.Context, apply func(*batch) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if state, err := s.State(); state == Failed {
		return err
	}
	if s.disk.Held() > 0 {
		return pebblefs.ErrFull
	}
	done := make(chan error, 1)
	go func() { done <- s.change(ctx, &change{apply: apply}) }()
	tick := time.NewTicker(giveUpEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-tick.C:
			if s.disk.Held() > 0 {
				return pebblefs.ErrFull
			}
		}
	}
}

// PruneHistory forgets every week of history in which all articles are dated
// before cutoff, and returns how many weeks it forgot. Entries whose body is
// retained stay known until the first call after the body is cleared.
//
// Filing goes on meanwhile. After an error, or the end of the process, the
// next call goes on where this one ended.
func (s *Store) PruneHistory(ctx context.Context, cutoff time.Time) (weeks int, err error) {
	for _, w := range slices.Backward(*s.weeks.Load()) {
		if !w.datedBefore(cutoff) {
			continue
		}
		if err := s.forget(ctx, w); err != nil {
			return weeks, err
		}
		weeks++
	}
	return weeks, nil
}

// forget deletes a week of history, after it has copied the entries with a
// body to week 0. Readers with an old list of weeks find the copies, because
// they search week 0 last.
func (s *Store) forget(ctx context.Context, w week) error {
	copied := int64(0) // the last history ID that was looked at
	for {
		var filed span
		var done bool
		err := s.maintain(ctx, func(b *batch) error {
			if w > s.forgotten {
				// From now on, clearing a body looks after the copy.
				s.forgotten = w
				b.set([]byte(forgottenKey), number(int64(w)))
			}
			// An article can have been filed into this week since it was
			// copied, also in this batch.
			filed = s.spans[w]
			if done = filed.last <= copied; done {
				b.forget(w)
			}
			return nil
		})
		if err != nil || done {
			return err
		}
		if err := s.copyRetained(ctx, w, max(copied, filed.first-1), filed.last); err != nil {
			return err
		}
		copied = filed.last
	}
}

// walkPage is how many article rows one view walks over.
const walkPage = 10_000

// copyRetained copies the history entries of a week that have a body to week
// 0. It looks at the articles with IDs above after, up to last.
func (s *Store) copyRetained(ctx context.Context, w week, after, last int64) error {
	type entry struct {
		id int64
		h  hash
	}
	for after < last {
		var page []entry
		end, walked := last, 0
		err := s.read(ctx, func(v view) error {
			return v.walk(keyRange{articleKey(after + 1), articleKey(last + 1)}, false, func(key, value []byte) (bool, error) {
				row, err := decodeArticle(value)
				if err != nil {
					return false, err
				}
				id, err := decodeNumber(key[1:])
				if weekOf(row.arrived) == w {
					page = append(page, entry{id, hashOf(row.messageID)})
				}
				if walked++; walked == walkPage || len(page) == maintenancePage {
					end = id
					return false, err
				}
				return true, err
			})
		})
		if err != nil {
			return err
		}
		if after = end; len(page) == 0 {
			continue
		}
		err = s.maintain(ctx, func(b *batch) error {
			for _, e := range page {
				// Its body can have been cleared since.
				_, retained, err := b.row(articleKey(e.id))
				if err != nil {
					return err
				}
				if retained {
					b.setRow(historyKey(outlived, e.h), number(e.id))
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// PruneOwnedPosts forgets who owns the posts whose ownership has expired at
// now, and returns their number. It commits a page at a time.
func (s *Store) PruneOwnedPosts(ctx context.Context, now time.Time) (int64, error) {
	var total int64
	keys := prefixRange([]byte{ownerPrefix})
	for {
		var page [][]byte
		walked := 0
		err := s.read(ctx, func(v view) error {
			return v.walk(keys, false, func(key, value []byte) (bool, error) {
				owner, err := decodeOwner(value)
				if err == nil && !owner.expires.After(now) {
					page = append(page, slices.Clone(key))
				}
				if walked++; walked == walkPage || len(page) == maintenancePage {
					keys.first = append(slices.Clone(key), 0) // The next possible key.
					return false, err
				}
				return true, err
			})
		})
		if err != nil {
			return total, err
		}
		more := walked == walkPage || len(page) == maintenancePage
		if len(page) > 0 {
			removed := int64(0)
			err := s.maintain(ctx, func(b *batch) error {
				removed = 0
				for _, key := range page {
					// The post can have been filed again since, with a new owner.
					_, owned, err := b.owner(string(key[1:]), now)
					if err != nil {
						return err
					}
					if !owned {
						b.setRow(key, nil)
						removed++
					}
				}
				return nil
			})
			if err != nil {
				return total, err
			}
			total += removed
		}
		if !more {
			return total, nil
		}
	}
}
