package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gonn/internal/spool"
)

// The history ID was allocated inside the original filing transaction,
// even before the group index existed. Backfill uses that order as live
// numbering does. Receipt time can precede a slow write or held promotion.
const groupNumberMigration = `
ALTER TABLE article_groups ADD COLUMN article_number INTEGER
	CHECK (article_number IS NULL OR (filed = 1 AND article_number > 0));

CREATE TABLE group_number_high_water (
	name        TEXT PRIMARY KEY COLLATE BINARY,
	last_number INTEGER NOT NULL CHECK (typeof(last_number) = 'integer' AND last_number > 0)
) WITHOUT ROWID;

WITH numbered AS (
	SELECT g.history_id, g.ordinal,
	       ROW_NUMBER() OVER (PARTITION BY g.name ORDER BY g.history_id) AS number
	FROM article_groups AS g
	JOIN articles AS a ON a.history_id = g.history_id
	WHERE g.filed = 1 AND a.unavailable = 0
)
UPDATE article_groups AS g SET article_number = numbered.number
FROM numbered WHERE g.history_id = numbered.history_id AND g.ordinal = numbered.ordinal;

CREATE UNIQUE INDEX article_groups_by_number ON article_groups (name, article_number)
	WHERE article_number IS NOT NULL;

INSERT INTO group_number_high_water (name, last_number)
SELECT name, MAX(article_number) FROM article_groups WHERE article_number IS NOT NULL GROUP BY name;
`

// assignGroupNumbers runs within the filing transaction. The high-water rows
// survive deletion of article memberships so a number can never be reused.
func assignGroupNumbers(ctx context.Context, tx writeTx, id int64) error {
	if _, err := tx.ExecContext(ctx, `
INSERT INTO group_number_high_water (name, last_number)
SELECT name, 1 FROM article_groups WHERE history_id = ? AND filed = 1
ON CONFLICT (name) DO UPDATE SET last_number = last_number + 1`, id); err != nil {
		return fmt.Errorf("advance group article numbers: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE article_groups AS g SET article_number = water.last_number
FROM group_number_high_water AS water
WHERE g.history_id = ? AND g.filed = 1 AND g.name = water.name`, id); err != nil {
		return fmt.Errorf("assign group article numbers: %w", err)
	}
	return nil
}

// GroupArticle maps a number in one carried group to its exact Message-ID.
type GroupArticle struct {
	Number    int64
	MessageID string
}

// GroupArticles returns up to limit articles in the inclusive [first, last]
// range, ordered by number. Articles explicitly made unavailable are omitted.
// An overwritten spool token may still appear until maintenance clears it.
func (s *Store) GroupArticles(ctx context.Context, group string, first, last int64, limit int) ([]GroupArticle, error) {
	if limit <= 0 || last < first {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT g.article_number, h.message_id
FROM article_groups AS g
JOIN articles AS a ON a.history_id = g.history_id
JOIN history AS h ON h.id = g.history_id
WHERE g.name = ? AND g.article_number BETWEEN ? AND ? AND a.unavailable = 0
ORDER BY g.article_number LIMIT ?`, group, first, last, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []GroupArticle
	for rows.Next() {
		var article GroupArticle
		if err := rows.Scan(&article.Number, &article.MessageID); err != nil {
			return nil, err
		}
		result = append(result, article)
	}
	return result, rows.Err()
}

// PreviousGroupArticle returns the available article of the group with the
// highest number below before, and whether there is one.
func (s *Store) PreviousGroupArticle(ctx context.Context, group string, before int64) (GroupArticle, bool, error) {
	var article GroupArticle
	err := s.db.QueryRowContext(ctx, `
SELECT g.article_number, h.message_id
FROM article_groups AS g
JOIN articles AS a ON a.history_id = g.history_id
JOIN history AS h ON h.id = g.history_id
WHERE g.name = ? AND g.article_number < ? AND a.unavailable = 0
ORDER BY g.article_number DESC LIMIT 1`, group, before).Scan(&article.Number, &article.MessageID)
	if errors.Is(err, sql.ErrNoRows) {
		return GroupArticle{}, false, nil
	}
	return article, err == nil, err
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

const groupHighNumber = `COALESCE((SELECT last_number FROM group_number_high_water WHERE name = ?), 0)`

// GroupWatermarks reads the bounds without counting every article in the group.
func (s *Store) GroupWatermarks(ctx context.Context, group string) (GroupWatermarks, error) {
	var water GroupWatermarks
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE((
	SELECT g.article_number
	FROM article_groups AS g
	JOIN articles AS a ON a.history_id = g.history_id
	WHERE g.name = ? AND g.article_number IS NOT NULL AND a.unavailable = 0
	ORDER BY g.article_number LIMIT 1
), 0), `+groupHighNumber, group, group).Scan(&water.First, &water.High)
	return water, err
}

// GroupSummary reports the exact indexed article count and its bounds.
type GroupSummary struct {
	GroupWatermarks
	Count int64
}

func (s *Store) GroupSummary(ctx context.Context, group string) (GroupSummary, error) {
	var stats GroupSummary
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(MIN(g.article_number), 0), `+groupHighNumber+`
FROM article_groups AS g
JOIN articles AS a ON a.history_id = g.history_id
WHERE g.name = ? AND g.article_number IS NOT NULL AND a.unavailable = 0`, group, group).
		Scan(&stats.Count, &stats.First, &stats.High)
	return stats, err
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

// IndexedArticle resolves an exact Message-ID in one database snapshot.
// Memberships are in Newsgroups order. Absent or explicitly unavailable
// articles return an empty value.
func (s *Store) IndexedArticle(ctx context.Context, messageID string) (IndexedArticle, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT g.name, g.article_number, a.token_buffer, a.token_position, a.token_length
FROM history AS h
JOIN articles AS a ON a.history_id = h.id
JOIN article_groups AS g ON g.history_id = a.history_id
WHERE h.message_id = ? AND a.unavailable = 0 AND g.article_number IS NOT NULL
ORDER BY g.ordinal`, messageID)
	if err != nil {
		return IndexedArticle{}, err
	}
	defer rows.Close()

	var result IndexedArticle
	var bufferID []byte
	var position, length int64
	for rows.Next() {
		var membership GroupMembership
		if err := rows.Scan(&membership.Group, &membership.Number, &bufferID, &position, &length); err != nil {
			return IndexedArticle{}, err
		}
		result.Memberships = append(result.Memberships, membership)
	}
	if err := rows.Err(); err != nil {
		return IndexedArticle{}, err
	}
	if len(result.Memberships) != 0 {
		result.Token, err = decodeToken(bufferID, position, length)
		if err != nil {
			return IndexedArticle{}, err
		}
	}
	return result, nil
}
