package metadata

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gonn/internal/spool"
)

// BufferArticle is a reference to a cycbuff record with its history times.
type BufferArticle struct {
	HistoryID int64
	Token     spool.Token
	PostedAt  time.Time
	ArrivedAt time.Time
}

// CountBufferReferences counts the references to a cycbuff, including
// withdrawn and overwritten articles that are still referenced. SQLite
// answers it from the articles_by_buffer index.
func (s *Store) CountBufferReferences(ctx context.Context, bufferID [16]byte) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM articles WHERE token_buffer = ?", bufferID[:]).Scan(&count)
	return count, err
}

const bufferArticleColumns = `
SELECT a.history_id, a.token_position, a.token_length, h.posted_at, h.posted_ns, h.arrived_at, h.arrived_ns
FROM articles AS a JOIN history AS h ON h.id = a.history_id
WHERE a.token_buffer = ?`

// BufferArticlesAfter returns up to limit references to a cycbuff in filing
// order, starting after the given history ID. Each call is a short index
// seek, so callers can step through a buffer without holding a snapshot.
func (s *Store) BufferArticlesAfter(ctx context.Context, bufferID [16]byte, after int64, limit int) ([]BufferArticle, error) {
	rows, err := s.db.QueryContext(ctx, bufferArticleColumns+" AND a.history_id > ? ORDER BY a.history_id LIMIT ?", bufferID[:], after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var articles []BufferArticle
	for rows.Next() {
		article, err := scanBufferArticle(rows, bufferID)
		if err != nil {
			return nil, err
		}
		articles = append(articles, article)
	}
	return articles, rows.Err()
}

// NewestBufferArticle returns the most recently filed reference to a
// cycbuff, and false if the cycbuff has none.
func (s *Store) NewestBufferArticle(ctx context.Context, bufferID [16]byte) (BufferArticle, bool, error) {
	row := s.db.QueryRowContext(ctx, bufferArticleColumns+" ORDER BY a.history_id DESC LIMIT 1", bufferID[:])
	article, err := scanBufferArticle(row, bufferID)
	if errors.Is(err, sql.ErrNoRows) {
		return BufferArticle{}, false, nil
	}
	return article, err == nil, err
}

func scanBufferArticle(row interface{ Scan(...any) error }, bufferID [16]byte) (BufferArticle, error) {
	article := BufferArticle{Token: spool.Token{BufferID: bufferID}}
	var posted, postedNanos, arrived, arrivedNanos int64
	err := row.Scan(&article.HistoryID, &article.Token.Position, &article.Token.Length, &posted, &postedNanos, &arrived, &arrivedNanos)
	article.PostedAt = time.Unix(posted, postedNanos).UTC()
	article.ArrivedAt = time.Unix(arrived, arrivedNanos).UTC()
	return article, err
}

// HistoryArrival returns when the article with the given history ID
// arrived, and false once its history row has expired.
func (s *Store) HistoryArrival(ctx context.Context, historyID int64) (time.Time, bool, error) {
	var arrived, arrivedNanos int64
	err := s.db.QueryRowContext(ctx, "SELECT arrived_at, arrived_ns FROM history WHERE id = ?", historyID).Scan(&arrived, &arrivedNanos)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return time.Unix(arrived, arrivedNanos).UTC(), true, nil
}
