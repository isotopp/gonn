package userdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

// SentPostLifetime is how long a SentPost is kept after its last change.
const SentPostLifetime = 30 * 24 * time.Hour

// PostState says how far a SentPost has come.
type PostState string

const (
	// PostFiling and PostMailing are for a post that has begun, and whose
	// end is not known if nobody is busy with it: one to file here, and one
	// to mail to a moderator.
	PostFiling  PostState = "filing"
	PostMailing PostState = "mailing"
	// PostFiled and PostMailed are for one that was accepted.
	PostFiled  PostState = "filed"
	PostMailed PostState = "mailed"
	// PostUnconfirmed is for one that the moderator may have got.
	PostUnconfirmed PostState = "unconfirmed"
)

// SentPost is the note of a post the account made, by which the same one is
// recognised when it is sent again. Refused posts need none.
type SentPost struct {
	MessageID string
	// Content is a hash of what the user sent.
	Content [sha256.Size]byte
	State   PostState
}

// SentPost returns the note of a post, and whether there is one.
func (d *DB) SentPost(ctx context.Context, messageID string) (post SentPost, found bool, err error) {
	err = d.transact(ctx, func(tx *sql.Tx) error {
		var content []byte
		err := tx.QueryRowContext(ctx, "SELECT content, state FROM sent_posts WHERE message_id = ?", messageID).Scan(&content, &post.State)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		post.MessageID, found = messageID, true
		copy(post.Content[:], content)
		return nil
	})
	return post, found, err
}

// KeepSentPost writes the note of a post over an older one, and deletes those
// older than SentPostLifetime.
func (d *DB) KeepSentPost(ctx context.Context, post SentPost) error {
	now := time.Now()
	return d.transact(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sent_posts WHERE changed <= ?", now.Add(-SentPostLifetime).Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO sent_posts (message_id, content, state, changed) VALUES (?, ?, ?, ?)",
			post.MessageID, post.Content[:], string(post.State), now.Unix())
		return err
	})
}

// RemoveSentPost deletes the note of a post, so that another one can have its
// Message-ID. A missing one is no error.
func (d *DB) RemoveSentPost(ctx context.Context, messageID string) error {
	return d.transact(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sent_posts WHERE message_id = ?", messageID)
		return err
	})
}
