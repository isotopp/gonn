package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"time"

	"gonn/internal/spool"
)

// ErrKnown means an article with the same exact Message-ID is already in history.
var ErrKnown = errors.New("message ID already in history")

// ErrUnknown means the requested Message-ID is absent from history.
var ErrUnknown = errors.New("message ID not in history")

// History records the exact Message-ID, validated posting time and the receipt
// time, which can precede filing. Numbering follows successful filing order.
type History struct {
	MessageID string
	PostedAt  time.Time
	ArrivedAt time.Time
}

// Headers holds the values used for display and lookup. File preserves the
// first 512 bytes of each value without interpreting its encoding.
type Headers struct {
	From       string
	Date       string
	Subject    string
	Newsgroups string
}

// BodyMetadata identifies a spool record and the groups associated with it.
// Newsgroups is the full parsed set and FiledGroups is the locally filed subset.
// The token may have become stale since filing. Unavailable marks an explicit
// expiry while the record still has metadata references.
type BodyMetadata struct {
	Token       spool.Token
	Newsgroups  []string
	FiledGroups []string
	Headers     Headers
	ExpiresAt   *time.Time
	Unavailable bool
	// A nil CancelLock means the article was filed before locks were cached.
	CancelLock        *string
	CancelLockPresent bool
}

// Article combines known history with any retained body metadata. A
// history-only article has a nil Body.
type Article struct {
	History
	Body *BodyMetadata
}

const insertHistorySQL = `
INSERT INTO history (message_id, posted_at, posted_ns, arrived_at, arrived_ns)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (message_id) DO NOTHING
RETURNING id
`

type historyWriter interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func insertHistory(ctx context.Context, writer historyWriter, entry History) (int64, error) {
	if entry.MessageID == "" || entry.PostedAt.IsZero() || entry.ArrivedAt.IsZero() {
		return 0, errors.New("history requires a Message-ID, posting time, and arrival time")
	}
	var id int64
	err := writer.QueryRowContext(ctx, insertHistorySQL,
		entry.MessageID, entry.PostedAt.Unix(), entry.PostedAt.Nanosecond(),
		entry.ArrivedAt.Unix(), entry.ArrivedAt.Nanosecond(),
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrKnown
	}
	return id, err
}

// Remember adds a history entry without a body or filed group memberships.
func (s *Store) Remember(ctx context.Context, entry History) error {
	_, err := insertHistory(ctx, s.db, entry)
	return err
}

// File records history, the body locator, cached headers, and numbered group
// memberships atomically. ExpiresAt is derived from expiresHeader. Invalid dates
// leave it unset.
func (s *Store) File(ctx context.Context, article Article, expiresHeader string) error {
	if article.Body == nil {
		return errors.New("filing requires body metadata")
	}
	return s.Record(ctx, article, expiresHeader, nil)
}

// Record files an article or history-only entry and applies associated
// withdrawals in the same transaction. The callback must finish before the
// caller publishes delivery work.
func (s *Store) Record(ctx context.Context, article Article, expiresHeader string, apply func(*Filing) error) error {
	return s.WithFiling(ctx, func(filing *Filing) error {
		if err := filing.Record(article, expiresHeader); err != nil {
			return err
		}
		if apply != nil {
			return apply(filing)
		}
		return nil
	})
}

// WithFiling commits article and withdrawal state changes together.
func (s *Store) WithFiling(ctx context.Context, work func(*Filing) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(&Filing{ctx: ctx, tx: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

func (f *Filing) Record(article Article, expiresHeader string) error {
	id, err := insertHistory(f.ctx, f.tx, article.History)
	if err != nil || article.Body == nil {
		return err
	}
	return writeArticleBody(f.ctx, f.tx, id, article.Body, expiresHeader)
}

func writeArticleBody(ctx context.Context, tx *sql.Tx, id int64, body *BodyMetadata, expiresHeader string) error {
	filed, err := filingGroups(body)
	if err != nil {
		return err
	}
	var expires any
	if parsed, err := mail.ParseDate(expiresHeader); err == nil {
		expires = parsed.Unix()
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO articles (
	history_id, token_buffer, token_position, token_length, expires_at,
	from_cache, date_cache, subject_cache, newsgroups_cache, cancel_lock, cancel_lock_present
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, body.Token.BufferID[:], body.Token.Position, body.Token.Length, expires,
		headerPrefix(body.Headers.From), headerPrefix(body.Headers.Date),
		headerPrefix(body.Headers.Subject), headerPrefix(body.Headers.Newsgroups), body.CancelLock, body.CancelLockPresent,
	)
	if err != nil {
		return fmt.Errorf("file article metadata: %w", err)
	}

	groupInsert, err := tx.PrepareContext(ctx, `
INSERT INTO article_groups (history_id, ordinal, name, filed) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer groupInsert.Close()
	for ordinal, group := range body.Newsgroups {
		if _, err := groupInsert.ExecContext(ctx, id, ordinal, group, filed[group]); err != nil {
			return fmt.Errorf("file group membership: %w", err)
		}
	}
	return assignGroupNumbers(ctx, tx, id)
}

func filingGroups(body *BodyMetadata) (map[string]bool, error) {
	if len(body.FiledGroups) == 0 {
		return nil, errors.New("filing requires at least one filed group")
	}
	filed := make(map[string]bool, len(body.Newsgroups))
	for _, group := range body.Newsgroups {
		if _, exists := filed[group]; exists || group == "" {
			return nil, fmt.Errorf("invalid or duplicate newsgroup %q", group)
		}
		filed[group] = false
	}
	for _, group := range body.FiledGroups {
		prior, exists := filed[group]
		if !exists || prior {
			return nil, fmt.Errorf("invalid or duplicate filed group %q", group)
		}
		filed[group] = true
	}
	return filed, nil
}

func headerPrefix(value string) []byte {
	return []byte(value[:min(len(value), 512)])
}

// Known queries history without checking body availability.
func (s *Store) Known(ctx context.Context, messageID string) (bool, error) {
	var known bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM history WHERE message_id = ?)", messageID).Scan(&known)
	return known, err
}

// Token looks up a stored body locator and rejects explicitly expired bodies.
// A caller must resolve the locator through the spool to detect overwrite.
func (s *Store) Token(ctx context.Context, messageID string) (spool.Token, error) {
	var bufferID []byte
	var pos, length int64
	err := s.db.QueryRowContext(ctx, `
SELECT a.token_buffer, a.token_position, a.token_length
FROM history AS h JOIN articles AS a ON a.history_id = h.id
WHERE h.message_id = ? AND a.unavailable = 0`, messageID).Scan(&bufferID, &pos, &length)
	if errors.Is(err, sql.ErrNoRows) {
		return spool.Token{}, spool.ErrUnavailable
	}
	if err != nil {
		return spool.Token{}, err
	}
	return decodeToken(bufferID, pos, length)
}

// Lookup returns the history and article metadata in one consistent database
// snapshot. Missing history returns ErrUnknown.
func (s *Store) Lookup(ctx context.Context, messageID string) (Article, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Article{}, err
	}
	defer tx.Rollback()

	article, err := lookupArticle(ctx, tx, messageID)
	if err != nil {
		return Article{}, err
	}
	if err := tx.Commit(); err != nil {
		return Article{}, err
	}
	return article, nil
}

func lookupArticle(ctx context.Context, tx *sql.Tx, messageID string) (Article, error) {
	article := Article{History: History{MessageID: messageID}}
	var id, posted, postedNS, arrived, arrivedNS int64
	var bufferID, from, date, subject, newsgroups []byte
	var position, length, expires sql.NullInt64
	var unavailable, cancelLockPresent sql.NullBool
	var cancelLock sql.NullString
	err := tx.QueryRowContext(ctx, `
SELECT h.id, h.posted_at, h.posted_ns, h.arrived_at, h.arrived_ns,
       a.token_buffer, a.token_position, a.token_length, a.expires_at,
       a.from_cache, a.date_cache, a.subject_cache, a.newsgroups_cache, a.unavailable, a.cancel_lock, a.cancel_lock_present
FROM history AS h LEFT JOIN articles AS a ON a.history_id = h.id
WHERE h.message_id = ?`, messageID).Scan(
		&id, &posted, &postedNS, &arrived, &arrivedNS, &bufferID, &position, &length, &expires,
		&from, &date, &subject, &newsgroups, &unavailable, &cancelLock, &cancelLockPresent,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Article{}, ErrUnknown
	}
	if err != nil {
		return Article{}, err
	}
	article.PostedAt = time.Unix(posted, postedNS).UTC()
	article.ArrivedAt = time.Unix(arrived, arrivedNS).UTC()
	if bufferID != nil {
		token, err := decodeToken(bufferID, position.Int64, length.Int64)
		if err != nil {
			return Article{}, err
		}
		article.Body = &BodyMetadata{
			Token:             token,
			Headers:           Headers{From: string(from), Date: string(date), Subject: string(subject), Newsgroups: string(newsgroups)},
			Unavailable:       unavailable.Bool,
			CancelLockPresent: cancelLockPresent.Bool,
		}
		if cancelLock.Valid {
			article.Body.CancelLock = &cancelLock.String
		}
		if expires.Valid {
			t := time.Unix(expires.Int64, 0).UTC()
			article.Body.ExpiresAt = &t
		}
		if err := lookupGroups(ctx, tx, id, article.Body); err != nil {
			return Article{}, err
		}
	}
	return article, nil
}

func decodeToken(bufferID []byte, position, length int64) (spool.Token, error) {
	if len(bufferID) != 16 || position < 0 || length <= 0 {
		return spool.Token{}, errors.New("invalid token in article metadata")
	}
	return spool.Token{BufferID: [16]byte(bufferID), Position: position, Length: length}, nil
}

func lookupGroups(ctx context.Context, tx *sql.Tx, id int64, body *BodyMetadata) error {
	rows, err := tx.QueryContext(ctx, `
SELECT name, filed FROM article_groups WHERE history_id = ? ORDER BY ordinal`, id)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var filed bool
		if err := rows.Scan(&name, &filed); err != nil {
			return err
		}
		body.Newsgroups = append(body.Newsgroups, name)
		if filed {
			body.FiledGroups = append(body.FiledGroups, name)
		}
	}
	return rows.Err()
}
