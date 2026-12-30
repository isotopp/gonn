package metadata

import "context"

// SpamCountsKey returns the secret in the keys of the spam filter's counts. The
// first call makes it.
func (s *Store) SpamCountsKey(ctx context.Context) ([]byte, error) {
	return s.secret(ctx, "spam_counts_key")
}

// SpamCounts calls add for each stored part of the counts of a check.
func (s *Store) SpamCounts(ctx context.Context, check string, add func(counts []byte)) error {
	rows, err := s.db.QueryContext(ctx, "SELECT counts FROM spam_counts WHERE check_name = ?", check)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var counts []byte
		if err := rows.Scan(&counts); err != nil {
			return err
		}
		add(counts)
	}
	return rows.Err()
}

// ChangeSpamCounts stores the changed parts of the counts of a check by their
// number, and deletes those that are empty, in one transaction.
func (s *Store) ChangeSpamCounts(ctx context.Context, check string, changed map[int][]byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	put, err := tx.PrepareContext(ctx, "INSERT OR REPLACE INTO spam_counts (check_name, part, counts) VALUES (?, ?, ?)")
	if err != nil {
		return err
	}
	defer put.Close()
	remove, err := tx.PrepareContext(ctx, "DELETE FROM spam_counts WHERE check_name = ? AND part = ?")
	if err != nil {
		return err
	}
	defer remove.Close()
	for part, counts := range changed {
		if len(counts) == 0 {
			_, err = remove.ExecContext(ctx, check, part)
		} else {
			_, err = put.ExecContext(ctx, check, part, counts)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
