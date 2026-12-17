package userdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

const (
	// MaxRanges is the most ranges one call of ChangeMarks may have, where
	// each group counts as one more. It leaves room for 5,000 scattered
	// articles that are in several groups each.
	MaxRanges = 100_000
	// MaxMarked is the most articles one call may mark selected or later.
	// Each is stored by itself, unlike those of a range of read articles.
	MaxMarked = 10_000
)

var (
	// ErrTooManyMarks refuses a change larger than MaxRanges or MaxMarked.
	ErrTooManyMarks = errors.New("too many articles in one change of marks")
	// ErrInvalidMarks refuses a change with a range that ends before it
	// begins, or with two entries for one group.
	ErrInvalidMarks = errors.New("invalid change of marks")
)

// State is what a reader marked an unread article as.
type State string

const (
	// Selected articles were chosen in the menu, to be read next.
	Selected State = "selected"
	// Later articles are kept until the reader comes back to them.
	Later State = "later"
)

// Group names a group with its present article numbers. In an empty group
// Low is one greater than High.
type Group struct {
	Name      string
	Low, High int64
}

// Change is what becomes of articles in one group. The ranges of a list can
// be in any order and overlap. An article in several lists gets the last of
// these states: read, unread, selected, later. So a change can finish a group
// except for what it keeps, and Undo can make articles unread and select some
// of them again; when in doubt, an article is shown once too often.
type Change struct {
	Group
	Read, Unread, Selected, Later []Range
}

// Marks is what is stored for a group. Articles not in Read are unread.
type Marks struct {
	// Read are the read articles in order. The ranges neither overlap nor
	// touch.
	Read []Range
	// Marked are the unread articles with a mark, by number.
	Marked []Mark
}

// Mark is the mark of one article.
type Mark struct {
	Number int64
	State  State
	// Since is when the article got its present state, in whole seconds.
	Since time.Time
}

// ChangeMarks applies the changes, at most one for each group, as a whole or
// not at all. Applying them again changes nothing.
//
// A read article has no mark, and one marked selected or later is unread.
// Unread takes a mark away too. Only articles from Low to High change: those
// above did not arrive yet, and all those below are gone. The latter become
// read, so that they need one range only, and lose their marks, in each group
// that has an entry, even an empty one.
func (d *DB) ChangeMarks(ctx context.Context, changes []Change) error {
	prepared, err := prepareAll(changes)
	if err != nil {
		return err
	}
	now := time.Now()
	return d.transact(ctx, func(tx *sql.Tx) error {
		for _, change := range prepared {
			if err := change.apply(ctx, tx, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// prepareAll checks changes and prepares them.
func prepareAll(changes []Change) ([]preparedChange, error) {
	if err := checkChanges(changes); err != nil {
		return nil, err
	}
	prepared := make([]preparedChange, len(changes))
	var marked int64
	for i, change := range changes {
		prepared[i] = prepare(change)
		for _, r := range prepared[i].marked {
			// Checked after each range, as the sum of all could overflow.
			if marked += r.Last - r.First + 1; marked > MaxMarked {
				return nil, fmt.Errorf("%w: more than %d are selected or kept for later", ErrTooManyMarks, MaxMarked)
			}
		}
	}
	return prepared, nil
}

// checkChanges refuses changes that are invalid or have too many ranges.
func checkChanges(changes []Change) error {
	count := len(changes)
	groups := make(map[string]bool)
	for _, change := range changes {
		if groups[change.Name] {
			return fmt.Errorf("%w: two entries for group %q", ErrInvalidMarks, change.Name)
		}
		groups[change.Name] = true
		for _, ranges := range [][]Range{change.Read, change.Unread, change.Selected, change.Later} {
			count += len(ranges)
			for _, r := range ranges {
				if r.Last < r.First {
					return fmt.Errorf("%w: range %d-%d in group %q", ErrInvalidMarks, r.First, r.Last, change.Name)
				}
			}
		}
	}
	if count > MaxRanges {
		return fmt.Errorf("%w: %d ranges, at most %d", ErrTooManyMarks, count, MaxRanges)
	}
	return nil
}

// preparedChange is a Change with each article in one list only, apart from
// marked, which has those of selected and later.
type preparedChange struct {
	Group
	read, unread, selected, later, marked []Range
}

func prepare(change Change) preparedChange {
	p := preparedChange{Group: change.Group}
	p.Low = max(p.Low, 1)
	p.later = cut(change.Later, p.Low, p.High)
	p.selected = without(cut(change.Selected, p.Low, p.High), p.later)
	p.marked = join(p.selected, p.later)
	p.unread = without(cut(change.Unread, p.Low, p.High), p.marked)
	p.read = without(without(cut(change.Read, p.Low, p.High), p.unread), p.marked)
	return p
}

func (p *preparedChange) apply(ctx context.Context, tx *sql.Tx, now time.Time) error {
	// What is gone goes first and apart, so that a change among the newest
	// articles does not have to read the ranges below it.
	if gone := min(p.Low-1, p.High); gone > 0 {
		if err := changeRead(ctx, tx, p.Name, []Range{{1, gone}}, nil); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM marks WHERE name = ? AND number <= ?", p.Name, gone); err != nil {
			return err
		}
	}
	if err := changeRead(ctx, tx, p.Name, p.read, join(p.unread, p.marked)); err != nil {
		return err
	}
	return p.changeMarked(ctx, tx, now)
}

// changeMarked stores and removes the marks of single articles. An article
// that has its mark already keeps it with its time.
func (p *preparedChange) changeMarked(ctx context.Context, tx *sql.Tx, now time.Time) error {
	touched := join(p.read, p.unread, p.marked)
	if len(touched) == 0 {
		return nil
	}
	old, err := readMarked(ctx, tx, p.Name, touched[0].First, touched[len(touched)-1].Last)
	if err != nil {
		return err
	}
	states := make(map[int64]State, len(old))
	for _, mark := range old {
		states[mark.Number] = mark.State
		if !contains(touched, mark.Number) || contains(p.marked, mark.Number) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM marks WHERE name = ? AND number = ?", p.Name, mark.Number); err != nil {
			return err
		}
	}
	if len(p.marked) == 0 {
		return nil
	}
	put, err := tx.PrepareContext(ctx, `INSERT INTO marks (name, number, state, since) VALUES (?, ?, ?, ?)
		ON CONFLICT (name, number) DO UPDATE SET state = excluded.state, since = excluded.since`)
	if err != nil {
		return err
	}
	defer put.Close()
	for _, list := range []struct {
		state  State
		ranges []Range
	}{{Selected, p.selected}, {Later, p.later}} {
		for _, r := range list.ranges {
			for number := r.First; number <= r.Last; number++ {
				if states[number] == list.state {
					continue
				}
				if _, err := put.ExecContext(ctx, p.Name, number, string(list.state), now.Unix()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// changeRead adds and removes read articles of a group. It writes only the
// ranges that change, and reads only those between the first and the last
// article given.
func changeRead(ctx context.Context, tx *sql.Tx, group string, added, removed []Range) error {
	touched := join(added, removed)
	if len(touched) == 0 {
		return nil
	}
	// Ranges that only touch the new ones are joined with them.
	old, err := readRanges(ctx, tx, group, touched[0].First-1, touched[len(touched)-1].Last+1)
	if err != nil {
		return err
	}
	ranges := without(join(old, added), removed)
	if slices.Equal(old, ranges) {
		return nil
	}

	remove, err := tx.PrepareContext(ctx, "DELETE FROM read_ranges WHERE name = ? AND first = ?")
	if err != nil {
		return err
	}
	defer remove.Close()
	put, err := tx.PrepareContext(ctx, `INSERT INTO read_ranges (name, first, last) VALUES (?, ?, ?)
		ON CONFLICT (name, first) DO UPDATE SET last = excluded.last`)
	if err != nil {
		return err
	}
	defer put.Close()
	for len(old) > 0 || len(ranges) > 0 {
		switch {
		case len(ranges) == 0 || len(old) > 0 && old[0].First < ranges[0].First:
			if _, err := remove.ExecContext(ctx, group, old[0].First); err != nil {
				return err
			}
			old = old[1:]
		case len(old) > 0 && old[0] == ranges[0]:
			old, ranges = old[1:], ranges[1:]
		default:
			if _, err := put.ExecContext(ctx, group, ranges[0].First, ranges[0].Last); err != nil {
				return err
			}
			if len(old) > 0 && old[0].First == ranges[0].First {
				old = old[1:]
			}
			ranges = ranges[1:]
		}
	}
	return nil
}

// readRanges returns the ranges of a group that have an article from low to
// high, whole.
func readRanges(ctx context.Context, tx *sql.Tx, group string, low, high int64) ([]Range, error) {
	rows, err := tx.QueryContext(ctx, `SELECT first, last FROM read_ranges
		WHERE name = ?1 AND first <= ?3 AND last >= ?2
			-- Only one range that begins below low can reach it.
			AND first >= coalesce((SELECT max(first) FROM read_ranges WHERE name = ?1 AND first <= ?2), ?2)
		ORDER BY first`, group, low, high)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ranges []Range
	for rows.Next() {
		var r Range
		if err := rows.Scan(&r.First, &r.Last); err != nil {
			return nil, err
		}
		ranges = append(ranges, r)
	}
	return ranges, rows.Err()
}

// Marks returns the read ranges and the marks of a group, both of the same
// moment.
func (d *DB) Marks(ctx context.Context, group string) (Marks, error) {
	var marks Marks
	err := d.transact(ctx, func(tx *sql.Tx) (err error) {
		if marks.Read, err = readRanges(ctx, tx, group, 0, math.MaxInt64); err != nil {
			return err
		}
		marks.Marked, err = readMarked(ctx, tx, group, 0, math.MaxInt64)
		return err
	})
	if err != nil {
		return Marks{}, err
	}
	return marks, nil
}

// readMarked returns the marks of a group's articles from low to high.
func readMarked(ctx context.Context, tx *sql.Tx, group string, low, high int64) ([]Mark, error) {
	rows, err := tx.QueryContext(ctx, `SELECT number, state, since FROM marks
		WHERE name = ? AND number BETWEEN ? AND ? ORDER BY number`, group, low, high)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var marks []Mark
	for rows.Next() {
		var mark Mark
		var since int64
		if err := rows.Scan(&mark.Number, &mark.State, &since); err != nil {
			return nil, err
		}
		mark.Since = time.Unix(since, 0)
		marks = append(marks, mark)
	}
	return marks, rows.Err()
}

// UnreadCounts returns how many articles of each group are unread, in the
// order of groups. It knows only the numbers, so articles that are missing
// between Low and High count too, unless they are in a range of read ones.
// An unread article always counts.
func (d *DB) UnreadCounts(ctx context.Context, groups []Group) ([]int64, error) {
	counts := make([]int64, len(groups))
	err := d.transact(ctx, func(tx *sql.Tx) error {
		read, err := tx.PrepareContext(ctx, `SELECT coalesce(sum(min(last, ?3) - max(first, ?2) + 1), 0)
			FROM read_ranges WHERE name = ?1 AND first <= ?3 AND last >= ?2`)
		if err != nil {
			return err
		}
		defer read.Close()
		for i, group := range groups {
			low := max(group.Low, 1)
			if low > group.High {
				continue
			}
			var count int64
			if err := read.QueryRowContext(ctx, group.Name, low, group.High).Scan(&count); err != nil {
				return err
			}
			counts[i] = group.High - low + 1 - count
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}

// LaterArticle is an article kept for later.
type LaterArticle struct {
	Group  string
	Number int64
	// Since is when it was marked, in whole seconds.
	Since time.Time
}

// Later returns the articles kept for later in all groups, the last one
// marked first. Some may be gone: their marks stay until the next change in
// their group.
func (d *DB) Later(ctx context.Context) ([]LaterArticle, error) {
	var articles []LaterArticle
	err := d.transact(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT name, number, since FROM marks
			WHERE state = ? ORDER BY since DESC, name, number`, string(Later))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var article LaterArticle
			var since int64
			if err := rows.Scan(&article.Group, &article.Number, &since); err != nil {
				return err
			}
			article.Since = time.Unix(since, 0)
			articles = append(articles, article)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return articles, nil
}
