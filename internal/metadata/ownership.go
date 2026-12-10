package metadata

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const ownershipMigration = `
CREATE TABLE owned_posts (
	message_id TEXT PRIMARY KEY COLLATE BINARY,
	account_id TEXT NOT NULL,
	key        BLOB NOT NULL CHECK (length(key) = 32),
	expires_at INTEGER NOT NULL,
	expires_ns INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX owned_posts_by_expiry ON owned_posts (expires_at, expires_ns);
`

// PostOwnership holds the private withdrawal key and independent deadline of
// an injected article. Only local reader filing supplies this metadata.
type PostOwnership struct {
	AccountID string
	Key       [32]byte
	ExpiresAt time.Time
}

// RecordOwner saves ownership in the article's filing transaction. A still
// owned Message-ID cannot be reused even if its ordinary history has expired.
func (f *Filing) RecordOwner(history History, owner PostOwnership) error {
	if owner.AccountID == "" || !owner.ExpiresAt.After(history.ArrivedAt) {
		return errors.New("post ownership requires an account and a future expiry")
	}
	result, err := f.tx.ExecContext(f.ctx, `
INSERT INTO owned_posts (message_id, account_id, key, expires_at, expires_ns)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(message_id) DO UPDATE SET
	account_id = excluded.account_id, key = excluded.key,
	expires_at = excluded.expires_at, expires_ns = excluded.expires_ns
WHERE (owned_posts.expires_at, owned_posts.expires_ns) <= (?, ?)`,
		history.MessageID, owner.AccountID, owner.Key[:],
		owner.ExpiresAt.Unix(), owner.ExpiresAt.Nanosecond(),
		history.ArrivedAt.Unix(), history.ArrivedAt.Nanosecond())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrKnown
	}
	return err
}

const livePostOwnership = "message_id = ? AND (expires_at, expires_ns) > (?, ?)"

// KnownForOffer checks both ordinary history and live post ownership, since
// history can expire before an independent ownership deadline.
func (s *Store) KnownForOffer(ctx context.Context, id string, now time.Time) (bool, error) {
	var exists bool
	err := s.statements.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM history WHERE message_id = ?)
	OR EXISTS(SELECT 1 FROM owned_posts WHERE `+livePostOwnership+`)`,
		id, id, now.Unix(), now.Nanosecond()).Scan(&exists)
	return exists, err
}

// OwnedPostKey looks up a private key only for the matching account during the
// ownership window. An absent, expired, or differently owned post has no key.
func (s *Store) OwnedPostKey(ctx context.Context, id, accountID string, now time.Time) ([32]byte, bool, error) {
	return ownedPostKey(ctx, s.db, id, accountID, now)
}

// OwnedPostKey rechecks the owner and key inside an article filing transaction.
func (f *Filing) OwnedPostKey(id, accountID string, now time.Time) ([32]byte, bool, error) {
	return ownedPostKey(f.ctx, f.tx, id, accountID, now)
}

func ownedPostKey(ctx context.Context, db rowQueryer, id, accountID string, now time.Time) ([32]byte, bool, error) {
	var key []byte
	err := db.QueryRowContext(ctx, "SELECT key FROM owned_posts WHERE "+livePostOwnership+" AND account_id = ?",
		id, now.Unix(), now.Nanosecond(), accountID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return [32]byte{}, false, nil
	}
	if err != nil {
		return [32]byte{}, false, err
	}
	if len(key) != 32 {
		return [32]byte{}, false, errors.New("invalid stored post ownership key")
	}
	return [32]byte(key), true, nil
}

// PruneOwnedPosts removes one bounded batch of records due at or before now.
func (s *Store) PruneOwnedPosts(ctx context.Context, now time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	result, err := s.db.ExecContext(ctx, `
DELETE FROM owned_posts WHERE message_id IN (
	SELECT message_id FROM owned_posts WHERE (expires_at, expires_ns) <= (?, ?)
	ORDER BY expires_at, expires_ns LIMIT ?
)`, now.Unix(), now.Nanosecond(), limit)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
