package metadata

import (
	"context"
	"time"
)

// SpamHit is a hit of a check or a rule of the spam filter on an article.
type SpamHit struct {
	// ID grows with each hit.
	ID        int64
	At        time.Time
	MessageID string
	// Check, Rule, Key, Count, Limit and Action are those of spamfilter.Hit.
	Check, Rule, Key string
	Count, Limit     int
	Action           string
	// Nth is the number of the hit among those with the same key, from 1.
	Nth int64
	// Result is what became of the article (spamhits.Result).
	Result string
	// Peer or Account sent the article. The other one is empty.
	Peer, Account string
}

// SpamHits returns the stored hits by their ID.
func (s *Store) SpamHits(ctx context.Context) ([]SpamHit, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, message_id, check_name, rule, key, nth, hit_count, hit_limit, action, result, peer, account
FROM spam_hits ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []SpamHit
	for rows.Next() {
		var hit SpamHit
		var at int64
		var key []byte
		if err := rows.Scan(&hit.ID, &at, &hit.MessageID, &hit.Check, &hit.Rule, &key, &hit.Nth, &hit.Count, &hit.Limit,
			&hit.Action, &hit.Result, &hit.Peer, &hit.Account); err != nil {
			return nil, err
		}
		hit.At, hit.Key = time.Unix(0, at), string(key)
		list = append(list, hit)
	}
	return list, rows.Err()
}

// ChangeSpamHits stores new hits, which all have IDs above last, and deletes those
// with the IDs in gone, in one transaction. It first deletes all above last: they
// are from a call that failed although its commit took effect.
func (s *Store) ChangeSpamHits(ctx context.Context, added []SpamHit, gone []int64, last int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM spam_hits WHERE id > ?", last); err != nil {
		return err
	}
	remove, err := tx.PrepareContext(ctx, "DELETE FROM spam_hits WHERE id = ?")
	if err != nil {
		return err
	}
	defer remove.Close()
	for _, id := range gone {
		if _, err := remove.ExecContext(ctx, id); err != nil {
			return err
		}
	}
	put, err := tx.PrepareContext(ctx, `INSERT INTO spam_hits
(id, at, message_id, check_name, rule, key, nth, hit_count, hit_limit, action, result, peer, account) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer put.Close()
	for _, hit := range added {
		if _, err := put.ExecContext(ctx, hit.ID, hit.At.UnixNano(), hit.MessageID, hit.Check, hit.Rule, []byte(hit.Key), hit.Nth,
			hit.Count, hit.Limit, hit.Action, hit.Result, hit.Peer, hit.Account); err != nil {
			return err
		}
	}
	return tx.Commit()
}
