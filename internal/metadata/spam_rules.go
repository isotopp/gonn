package metadata

import (
	"context"
	"time"
)

// SpamRuleHits is how often a rule of the spam filter hit.
type SpamRuleHits struct {
	Name string
	// Finds is what the rule looks for (spamrules.Rule.Finds). The hits of
	// another rule with the same name do not count for it.
	Finds string
	Hits  int64
	Last  time.Time
}

// SpamRuleHits returns the stored hits, by the name of the rule.
func (s *Store) SpamRuleHits(ctx context.Context) ([]SpamRuleHits, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, finds, hits, last FROM spam_rule_hits ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []SpamRuleHits
	for rows.Next() {
		var rule SpamRuleHits
		var last int64
		if err := rows.Scan(&rule.Name, &rule.Finds, &rule.Hits, &last); err != nil {
			return nil, err
		}
		rule.Last = time.Unix(0, last)
		list = append(list, rule)
	}
	return list, rows.Err()
}

// ReplaceSpamRuleHits stores list in place of all that is there.
func (s *Store) ReplaceSpamRuleHits(ctx context.Context, list []SpamRuleHits) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM spam_rule_hits"); err != nil {
		return err
	}
	put, err := tx.PrepareContext(ctx, "INSERT INTO spam_rule_hits (name, finds, hits, last) VALUES (?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer put.Close()
	for _, rule := range list {
		if _, err := put.ExecContext(ctx, rule.Name, rule.Finds, rule.Hits, rule.Last.UnixNano()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
