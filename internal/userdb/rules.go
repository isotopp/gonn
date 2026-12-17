package userdb

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const (
	// MaxRules is the most rules an account can have.
	MaxRules = 1000
	// expiredRuleLifetime is how long an expired rule is kept, so that its
	// owner can still see and renew it.
	expiredRuleLifetime = 30 * 24 * time.Hour
)

var (
	// ErrNoRule means that the account has no rule with an ID.
	ErrNoRule = errors.New("no such rule")
	// ErrTooManyRules refuses a rule beyond MaxRules.
	ErrTooManyRules = errors.New("too many rules")
)

// Effect is what a rule does with the articles it matches.
type Effect string

const (
	Select Effect = "select"
	Hide   Effect = "hide"
)

// Field is what of an article a rule compares.
type Field string

const (
	ByThread  Field = "thread"
	BySubject Field = "subject"
	ByAuthor  Field = "author"
)

// Rule selects or hides articles. The database checks only Effect and Field;
// what Value and Groups mean is the caller's matter.
type Rule struct {
	// ID identifies the rule. No later rule of the account gets it.
	ID     int64
	Effect Effect
	Field  Field
	Value  string
	// Groups is a pattern of group names.
	Groups string
	// Expires is when the rule ends, in whole seconds. The zero Time is
	// never.
	Expires time.Time
}

// Expired reports whether the rule has no effect any more.
func (r Rule) Expired(now time.Time) bool { return !r.Expires.IsZero() && !now.Before(r.Expires) }

// Rules returns the account's rules by ID, with those that expired up to 30
// days ago.
func (d *DB) Rules(ctx context.Context) ([]Rule, error) {
	var rules []Rule
	err := d.transact(ctx, func(tx *sql.Tx) (err error) {
		rules, err = readRules(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rules, nil
}

// AddRule adds a rule and returns it with its ID. If there is one that
// differs only in Expires, that one gets the new Expires instead, so a
// request can be sent again when its answer was lost.
func (d *DB) AddRule(ctx context.Context, rule Rule) (Rule, error) {
	err := d.transact(ctx, func(tx *sql.Tx) error {
		if err := deleteOldRules(ctx, tx); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `UPDATE rules SET expires = ? WHERE effect = ? AND field = ? AND value = ? AND groups = ?
			RETURNING id`, expiry(rule), string(rule.Effect), string(rule.Field), rule.Value, rule.Groups).Scan(&rule.ID)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM rules").Scan(&count); err != nil {
			return err
		}
		if count >= MaxRules {
			return ErrTooManyRules
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO rules (effect, field, value, groups, expires) VALUES (?, ?, ?, ?, ?)",
			string(rule.Effect), string(rule.Field), rule.Value, rule.Groups, expiry(rule))
		if err != nil {
			return err
		}
		rule.ID, err = result.LastInsertId()
		return err
	})
	if err != nil {
		return Rule{}, err
	}
	return rule, nil
}

// ChangeRule replaces the rule with the ID of rule, or returns ErrNoRule.
func (d *DB) ChangeRule(ctx context.Context, rule Rule) error {
	return d.changeRule(ctx, "UPDATE rules SET effect = ?, field = ?, value = ?, groups = ?, expires = ? WHERE id = ?",
		string(rule.Effect), string(rule.Field), rule.Value, rule.Groups, expiry(rule), rule.ID)
}

// RemoveRule deletes a rule, or returns ErrNoRule.
func (d *DB) RemoveRule(ctx context.Context, id int64) error {
	return d.changeRule(ctx, "DELETE FROM rules WHERE id = ?", id)
}

func (d *DB) changeRule(ctx context.Context, statement string, values ...any) error {
	return d.transact(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, statement, values...)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed > 0 {
			return err
		}
		return ErrNoRule
	})
}

// expiry is the value of a rule's column expires.
func expiry(rule Rule) any {
	if rule.Expires.IsZero() {
		return nil
	}
	return rule.Expires.Unix()
}

// deleteOldRules deletes the rules that expired long ago.
func deleteOldRules(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM rules WHERE expires <= ?", time.Now().Add(-expiredRuleLifetime).Unix())
	return err
}

// readRules returns the rules by ID, without those that expired long ago. It
// does not delete them, so that it works on a full disk.
func readRules(ctx context.Context, tx *sql.Tx) ([]Rule, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id, effect, field, value, groups, expires FROM rules WHERE expires IS NULL OR expires > ? ORDER BY id",
		time.Now().Add(-expiredRuleLifetime).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rules []Rule
	for rows.Next() {
		var rule Rule
		var expires sql.NullInt64
		if err := rows.Scan(&rule.ID, &rule.Effect, &rule.Field, &rule.Value, &rule.Groups, &expires); err != nil {
			return nil, err
		}
		if expires.Valid {
			rule.Expires = time.Unix(expires.Int64, 0)
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}
