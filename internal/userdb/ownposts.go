package userdb

import (
	"context"
	"database/sql"
)

// MaxOwnPosts is how many of an account's posts are noted, the newest ones.
const MaxOwnPosts = 2000

// AddOwnPost notes the Message-ID of a post of the account, so that replies
// to it can be found. Noting one again changes nothing.
func (d *DB) AddOwnPost(ctx context.Context, messageID string) error {
	return d.transact(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "INSERT INTO own_posts (message_id) VALUES (?) ON CONFLICT DO NOTHING", messageID)
		if err != nil {
			return err
		}
		if added, err := result.RowsAffected(); err != nil || added == 0 {
			return err
		}
		// Positions have no gaps, as only the oldest posts are deleted.
		_, err = tx.ExecContext(ctx, "DELETE FROM own_posts WHERE position <= (SELECT max(position) FROM own_posts) - ?", MaxOwnPosts)
		return err
	})
}

// OwnPosts returns the Message-IDs of the account's noted posts.
func (d *DB) OwnPosts(ctx context.Context) (map[string]bool, error) {
	own := make(map[string]bool)
	err := d.transact(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT message_id FROM own_posts")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			own[id] = true
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return own, nil
}
