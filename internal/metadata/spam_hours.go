package metadata

import "context"

// SpamHour is how many articles a check of the spam filter hit in an hour.
type SpamHour struct {
	Check string
	// Hour is counted from the beginning of 1970.
	Hour int64
	Hits int64
	// Dropped is how many of the hits drop the article.
	Dropped int64
}

// SpamHours returns the stored hours.
func (s *Store) SpamHours(ctx context.Context) ([]SpamHour, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT check_name, hour, hits, dropped FROM spam_hours ORDER BY check_name, hour")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []SpamHour
	for rows.Next() {
		var hour SpamHour
		if err := rows.Scan(&hour.Check, &hour.Hour, &hour.Hits, &hour.Dropped); err != nil {
			return nil, err
		}
		list = append(list, hour)
	}
	return list, rows.Err()
}

// ChangeSpamHours stores the hours in changed, and deletes those that are not from
// first to last, in one transaction.
func (s *Store) ChangeSpamHours(ctx context.Context, changed []SpamHour, first, last int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM spam_hours WHERE hour < ? OR hour > ?", first, last); err != nil {
		return err
	}
	for _, hour := range changed {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO spam_hours (check_name, hour, hits, dropped) VALUES (?, ?, ?, ?)",
			hour.Check, hour.Hour, hour.Hits, hour.Dropped); err != nil {
			return err
		}
	}
	return tx.Commit()
}
