package queue

import "context"

// PruneMissing discards entries with no available body. It scans only the
// entries present when cleanup begins and uses sequence-matched writes so a
// concurrent acknowledgement or new instance of the same ID stays safe.
func (s *Store) PruneMissing(ctx context.Context, available func(string) (bool, error)) (int64, error) {
	var last int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(sequence), 0) FROM entries").Scan(&last); err != nil {
		return 0, err
	}
	var previous, total int64
	for previous < last {
		entries, err := s.scanEntries(ctx, previous, last)
		if err != nil || len(entries) == 0 {
			return total, err
		}
		previous = entries[len(entries)-1].Sequence
		var missing []Entry
		for _, entry := range entries {
			present, err := available(entry.MessageID)
			if err != nil {
				return total, err
			}
			if !present {
				missing = append(missing, entry)
			}
		}
		removed, err := s.removeEntries(ctx, missing)
		total += removed
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (s *Store) scanEntries(ctx context.Context, previous, last int64) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT sequence, message_id FROM entries
WHERE sequence > ? AND sequence <= ? ORDER BY sequence LIMIT ?`, previous, last, mutationBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var entry Entry
		if err := rows.Scan(&entry.Sequence, &entry.MessageID); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) removeEntries(ctx context.Context, entries []Entry) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "DELETE FROM entries WHERE sequence = ? AND message_id = ?")
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	var total int64
	for _, entry := range entries {
		result, err := stmt.ExecContext(ctx, entry.Sequence, entry.MessageID)
		if err != nil {
			return 0, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		total += count
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// AckAll removes exactly the given delivered entries in one transaction and
// reports how many were still pending. Like Ack, a stale entry cannot remove
// a newer instance of the same Message-ID.
func (s *Store) AckAll(ctx context.Context, entries []Entry) (int64, error) {
	return s.removeEntries(ctx, entries)
}
