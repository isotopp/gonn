package metadata

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gonn/internal/spool"
)

// BufferReference is metadata that still refers to a cycbuff record, even
// when the article has been overwritten or explicitly marked unavailable.
type BufferReference struct {
	HistoryID   int64
	MessageID   string
	PostedAt    time.Time
	Token       spool.Token
	Unavailable bool
}

func (s *Store) VisitBufferReferences(ctx context.Context, bufferID [16]byte, visit func(BufferReference) error) error {
	rows, err := s.db.QueryContext(ctx, `
SELECT a.history_id, h.message_id, h.posted_at, h.posted_ns, a.token_position, a.token_length, a.unavailable
FROM articles AS a JOIN history AS h ON h.id = a.history_id
WHERE a.token_buffer = ? ORDER BY a.history_id`, bufferID[:])
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		entry, err := scanBufferReference(rows, bufferID)
		if err != nil {
			return err
		}
		if err := visit(entry); err != nil {
			return err
		}
	}
	return rows.Err()
}

// MarkBufferUnavailable expires every body pointing to a buffer. History,
// memberships, and tokens remain available to maintenance.
func (s *Store) MarkBufferUnavailable(ctx context.Context, bufferID [16]byte) error {
	_, err := s.db.ExecContext(ctx, "UPDATE articles SET unavailable = 1 WHERE token_buffer = ? AND unavailable = 0", bufferID[:])
	if err != nil {
		return fmt.Errorf("drain cycbuff metadata: %w", err)
	}
	return nil
}

func (s *Store) HasBufferReferences(ctx context.Context, bufferID [16]byte) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM articles WHERE token_buffer = ?)", bufferID[:]).Scan(&found)
	return found, err
}

func scanBufferReference(row *sql.Rows, bufferID [16]byte) (BufferReference, error) {
	entry := BufferReference{Token: spool.Token{BufferID: bufferID}}
	var seconds, nanos int64
	err := row.Scan(&entry.HistoryID, &entry.MessageID, &seconds, &nanos, &entry.Token.Position, &entry.Token.Length, &entry.Unavailable)
	entry.PostedAt = time.Unix(seconds, nanos).UTC()
	return entry, err
}
