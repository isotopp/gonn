package articles

import (
	"context"
	"encoding/binary"
	"math"
	"time"
)

// referencePage is how many references VisitBufferReferences reads at once.
const referencePage = 1000

// referencesTo is the range of the references to a buffer with history IDs
// above after, up to last.
func referencesTo(buffer [16]byte, after, last int64) keyRange {
	after, last = max(after, 0), max(last, 0)
	return keyRange{referenceKey(buffer, after+1), binary.BigEndian.AppendUint64(referenceKey(buffer, 0)[:17], uint64(last)+1)}
}

// references calls visit for up to limit references to a buffer, in filing
// order.
func (s *Store) references(ctx context.Context, buffer [16]byte, after, last int64, limit int, visit func(id int64, row articleRow)) error {
	lowest := s.lowest.of(referencePrefix, string(buffer[:]))
	fromStart := after < max(lowest, 1)
	after = max(after, lowest-1)
	if limit <= 0 || last <= after {
		return nil
	}
	return s.read(ctx, func(v view) error {
		var ids []int64
		err := v.walk(referencesTo(buffer, after, last), false, func(key, _ []byte) (bool, error) {
			id, err := decodeNumber(key[17:])
			ids = append(ids, id)
			return len(ids) < limit, err
		})
		if err != nil {
			return err
		}
		if fromStart && len(ids) > 0 && ids[0] != lowest {
			s.lowest.set(referencePrefix, string(buffer[:]), ids[0])
		}
		v.it.SetBounds(nil, nil)
		for _, id := range ids {
			value, found, err := v.get(articleKey(id))
			if err != nil {
				return err
			}
			if !found {
				return errCorrupt
			}
			row, err := decodeArticle(value)
			if err != nil {
				return err
			}
			visit(id, row)
		}
		return nil
	})
}

// CountBufferReferences counts the references to a cycbuff.
func (s *Store) CountBufferReferences(ctx context.Context, buffer [16]byte) (count int64, err error) {
	err = s.read(ctx, func(v view) error {
		return v.walk(referencesTo(buffer, 0, math.MaxInt64), false, func(_, _ []byte) (bool, error) {
			count++
			return true, nil
		})
	})
	return count, err
}

// LastBufferReference returns the history ID of the newest reference to a
// cycbuff, or 0 if there is none.
func (s *Store) LastBufferReference(ctx context.Context, buffer [16]byte) (last int64, err error) {
	err = s.read(ctx, func(v view) error {
		return v.walk(referencesTo(buffer, 0, math.MaxInt64), true, func(key, _ []byte) (bool, error) {
			last, err = decodeNumber(key[17:])
			return false, err
		})
	})
	return last, err
}

// BufferReferencesAfter returns up to limit references to a cycbuff with
// history IDs above after, up to last, in filing order.
func (s *Store) BufferReferencesAfter(ctx context.Context, buffer [16]byte, after, last int64, limit int) ([]BufferReference, error) {
	var entries []BufferReference
	err := s.references(ctx, buffer, after, last, limit, func(id int64, row articleRow) {
		entries = append(entries, BufferReference{
			HistoryID: id, MessageID: row.messageID, PostedAt: row.posted, Token: row.token, Unavailable: row.withdrawn,
		})
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// VisitBufferReferences calls visit for every reference to a cycbuff, in
// filing order, until it returns an error. It reads them in pages, so visit
// may use the store, and changes made meanwhile can show. References filed
// after the start are left out.
func (s *Store) VisitBufferReferences(ctx context.Context, buffer [16]byte, visit func(BufferReference) error) error {
	last, err := s.LastBufferReference(ctx, buffer)
	if err != nil {
		return err
	}
	for after := int64(0); after < last; {
		page, err := s.BufferReferencesAfter(ctx, buffer, after, last, referencePage)
		if err != nil || len(page) == 0 {
			return err
		}
		for _, entry := range page {
			if err := visit(entry); err != nil {
				return err
			}
		}
		after = page[len(page)-1].HistoryID
	}
	return nil
}

// BufferArticlesAfter returns up to limit references to a cycbuff in filing
// order, starting after the given history ID.
func (s *Store) BufferArticlesAfter(ctx context.Context, buffer [16]byte, after int64, limit int) ([]BufferArticle, error) {
	var found []BufferArticle
	err := s.references(ctx, buffer, after, math.MaxInt64, limit, func(id int64, row articleRow) {
		found = append(found, BufferArticle{HistoryID: id, Token: row.token, PostedAt: row.posted, ArrivedAt: row.arrived})
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// NewestBufferArticle returns the most recently filed reference to a cycbuff,
// and false if the cycbuff has none.
func (s *Store) NewestBufferArticle(ctx context.Context, buffer [16]byte) (BufferArticle, bool, error) {
	for {
		last, err := s.LastBufferReference(ctx, buffer)
		if err != nil || last == 0 {
			return BufferArticle{}, false, err
		}
		page, err := s.BufferArticlesAfter(ctx, buffer, last-1, 1)
		if err != nil || len(page) > 0 {
			return append(page, BufferArticle{})[0], err == nil, err
		}
		// It was cleared in between.
	}
}

// ClearBodyReferences deletes the articles of these references with their
// group numbers, and returns how many there were. A reference that is gone
// or whose token differs is left out. The history stays until it expires.
func (s *Store) ClearBodyReferences(ctx context.Context, entries []BufferReference) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	var cleared int64
	err := s.maintain(ctx, func(b *batch) error {
		var err error
		cleared, _, err = b.clear(entries)
		return err
	})
	if err != nil {
		return 0, err
	}
	return cleared, nil
}

// ClearOverwrittenReferences clears references, as ClearBodyReferences does,
// to articles that a member of metabuf has overwritten. In the same commit
// it raises the metabuf's ring horizon to the newest of them. The horizon
// never falls. Without a recorded turn the raise is dropped, as a lost
// horizon starts again at zero, and a state without a member would be one
// that the recovery of the turn has to reject.
func (s *Store) ClearOverwrittenReferences(ctx context.Context, metabuf string, entries []BufferReference) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	var cleared int64
	err := s.maintain(ctx, func(b *batch) error {
		var arrivals map[int64]time.Time
		var err error
		if cleared, arrivals, err = b.clear(entries); err != nil {
			return err
		}
		state, found, err := b.metabuf(metabuf)
		if err != nil || !found {
			return err
		}
		newest := int64(0)
		for _, entry := range entries {
			newest = max(newest, entry.HistoryID)
		}
		if newest > state.horizon {
			state.horizon, state.arrived = newest, arrivals[newest]
			b.setRow(stringKey(metabufPrefix, metabuf), state.encode())
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return cleared, nil
}

// clear deletes articles. It returns their number, and when they arrived.
func (b *batch) clear(entries []BufferReference) (cleared int64, arrivals map[int64]time.Time, err error) {
	arrivals = make(map[int64]time.Time, len(entries))
	for _, entry := range entries {
		key := articleKey(entry.HistoryID)
		value, found, err := b.row(key)
		if err != nil {
			return 0, nil, err
		}
		if !found {
			continue
		}
		row, err := decodeArticle(value)
		if err != nil {
			return 0, nil, err
		}
		arrivals[entry.HistoryID] = row.arrived
		if row.token != entry.Token {
			continue
		}
		if !row.withdrawn {
			b.removeNumbers(row)
		}
		b.setRow(key, nil)
		b.delete(referenceKey(row.token.BufferID, entry.HistoryID))
		if w := weekOf(row.arrived); w <= b.s.forgotten {
			// The entry may be in week 0, or there as well while expiry is
			// at work. In its own week the next expiry finds it.
			h := hashOf(row.messageID)
			b.useWeek(w)
			b.set(historyKey(w, h), number(entry.HistoryID))
			b.setRow(historyKey(outlived, h), nil)
		}
		cleared++
	}
	return cleared, arrivals, nil
}

// MarkBufferUnavailable withdraws every article in a cycbuff that was filed
// before the call. Their history and references stay for expiry. It commits a
// page at a time: after an error, or the end of the process, some are
// withdrawn, and calling it again does the rest.
func (s *Store) MarkBufferUnavailable(ctx context.Context, buffer [16]byte) error {
	last, err := s.LastBufferReference(ctx, buffer)
	if err != nil {
		return err
	}
	for after := int64(0); after < last; {
		page, err := s.BufferReferencesAfter(ctx, buffer, after, last, maintenancePage)
		if err != nil || len(page) == 0 {
			return err
		}
		after = page[len(page)-1].HistoryID
		err = s.maintain(ctx, func(b *batch) error {
			for _, entry := range page {
				value, found, err := b.row(articleKey(entry.HistoryID))
				if err != nil {
					return err
				}
				if !found {
					continue // It was cleared since.
				}
				row, err := decodeArticle(value)
				if err != nil {
					return err
				}
				if !row.withdrawn {
					b.withdraw(entry.HistoryID, row)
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

// metabuf returns what is recorded about a metabuf.
func (b *batch) metabuf(name string) (metabufRow, bool, error) {
	value, found, err := b.row(stringKey(metabufPrefix, name))
	if err != nil || !found {
		return metabufRow{}, false, err
	}
	row, err := decodeMetabuf(value)
	return row, err == nil, err
}

func (s *Store) metabuf(ctx context.Context, name string) (row metabufRow, found bool, err error) {
	err = s.read(ctx, func(v view) error {
		value, ok, err := v.get(stringKey(metabufPrefix, name))
		if err != nil || !ok {
			return err
		}
		row, err = decodeMetabuf(value)
		found = err == nil
		return err
	})
	return row, found, err
}

// MetabufTurn returns the recorded turn of a metabuf, and false if there is
// none.
func (s *Store) MetabufTurn(ctx context.Context, metabuf string) (turn MetabufTurn, found bool, err error) {
	row, found, err := s.metabuf(ctx, metabuf)
	return row.turn, found, err
}

// SetMetabufTurn records a metabuf's current member and turn end. It keeps
// the metabuf's ring horizon.
func (s *Store) SetMetabufTurn(ctx context.Context, metabuf string, turn MetabufTurn) error {
	return s.maintain(ctx, func(b *batch) error {
		row, _, err := b.metabuf(metabuf)
		if err != nil {
			return err
		}
		row.turn = turn
		b.setRow(stringKey(metabufPrefix, metabuf), row.encode())
		return nil
	})
}

// DeleteMetabufState forgets a metabuf's turn and its ring horizon.
func (s *Store) DeleteMetabufState(ctx context.Context, metabuf string) error {
	return s.maintain(ctx, func(b *batch) error {
		b.setRow(stringKey(metabufPrefix, metabuf), nil)
		return nil
	})
}

// MetabufHorizon returns the history ID of the newest article that a member
// of the metabuf has overwritten, or 0 if none is recorded.
func (s *Store) MetabufHorizon(ctx context.Context, metabuf string) (int64, error) {
	row, _, err := s.metabuf(ctx, metabuf)
	return row.horizon, err
}

// HistoryArrival returns when an article arrived that has a body or is the
// ring horizon of a metabuf, and false for any other.
func (s *Store) HistoryArrival(ctx context.Context, historyID int64) (arrived time.Time, found bool, err error) {
	err = s.read(ctx, func(v view) error {
		value, ok, err := v.get(articleKey(historyID))
		if err != nil {
			return err
		}
		if ok {
			row, err := decodeArticle(value)
			arrived, found = row.arrived, err == nil
			return err
		}
		return v.walk(prefixRange([]byte{metabufPrefix}), false, func(_, value []byte) (bool, error) {
			row, err := decodeMetabuf(value)
			if err == nil && row.horizon == historyID && !row.arrived.IsZero() {
				arrived, found = row.arrived, true
			}
			return !found, err
		})
	})
	return arrived, found, err
}
