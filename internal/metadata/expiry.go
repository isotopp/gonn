package metadata

import (
	"context"
	"database/sql"
	"time"
)

func (s *Store) LastBufferReference(ctx context.Context, bufferID [16]byte) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(history_id), 0) FROM articles WHERE token_buffer = ?", bufferID[:]).Scan(&id)
	return id, err
}

// BufferReferencesAfter returns a bounded page of references in filing order.
// Each query ends before maintenance writes, so it does not retain an old WAL
// snapshot across the sweep.
func (s *Store) BufferReferencesAfter(ctx context.Context, bufferID [16]byte, after, last int64, limit int) ([]BufferReference, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT a.history_id, h.message_id, h.posted_at, h.posted_ns, a.token_position, a.token_length, a.unavailable
FROM articles AS a JOIN history AS h ON h.id = a.history_id
WHERE a.token_buffer = ? AND a.history_id > ? AND a.history_id <= ?
ORDER BY a.history_id LIMIT ?`, bufferID[:], after, last, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []BufferReference
	for rows.Next() {
		entry, err := scanBufferReference(rows, bufferID)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// ClearBodyReferences removes only the referenced incarnations and their
// group memberships. The history rows remain eligible for separate pruning.
func (s *Store) ClearBodyReferences(ctx context.Context, entries []BufferReference) (int64, error) {
	return s.clearBodyReferences(ctx, entries, nil)
}

// clearBodyReferences deletes the references in one transaction and, when
// inSameTx is set, runs it in that transaction before the commit, so its
// change lands together with the deletes or not at all.
func (s *Store) clearBodyReferences(ctx context.Context, entries []BufferReference, inSameTx func(*sql.Tx) error) (int64, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `
DELETE FROM articles
WHERE history_id = ? AND token_buffer = ? AND token_position = ? AND token_length = ?`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	var total int64
	for _, entry := range entries {
		result, err := stmt.ExecContext(ctx, entry.HistoryID, entry.Token.BufferID[:], entry.Token.Position, entry.Token.Length)
		if err != nil {
			return 0, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		total += count
	}
	if inSameTx != nil {
		if err := inSameTx(tx); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// PruneAbsentHistory removes up to limit entries without body metadata whose
// posting instant is strictly older than cutoff.
func (s *Store) PruneAbsentHistory(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
DELETE FROM history WHERE id IN (
	SELECT h.id FROM history AS h
	WHERE (h.posted_at, h.posted_ns) < (?, ?)
	  AND NOT EXISTS (SELECT 1 FROM articles AS a WHERE a.history_id = h.id)
	ORDER BY h.posted_at, h.posted_ns LIMIT ?
)`, cutoff.Unix(), cutoff.Nanosecond(), limit)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
