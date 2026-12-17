package userdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
)

// MaxSubscriptions is the most groups an account can subscribe to.
const MaxSubscriptions = 10_000

var (
	// ErrSubscriptionsChanged refuses a list based on one that is no longer
	// the present one.
	ErrSubscriptionsChanged = errors.New("the subscriptions were changed since")
	// ErrInvalidSubscriptions refuses a list with more than MaxSubscriptions
	// groups, or with a group twice.
	ErrInvalidSubscriptions = errors.New("invalid subscriptions")
)

// Subscriptions is the list of groups an account subscribes to.
type Subscriptions struct {
	// Groups are the names in the reader's order.
	Groups []string
	// Version stands for this list and order. It is a hash of them, so a
	// list that returns to an earlier state has the earlier version again.
	Version string
}

// Subscriptions returns the account's present list.
func (d *DB) Subscriptions(ctx context.Context) (Subscriptions, error) {
	var present Subscriptions
	err := d.transact(ctx, func(tx *sql.Tx) (err error) {
		present, err = readSubscriptions(ctx, tx)
		return err
	})
	if err != nil {
		return Subscriptions{}, err
	}
	return present, nil
}

// Subscribe replaces the whole list, if version is that of the present one,
// and returns the new list. Otherwise it returns the present list with
// ErrSubscriptionsChanged. A list that equals the present one is no conflict
// whatever its version, so a request can be sent again when its answer was
// lost.
func (d *DB) Subscribe(ctx context.Context, groups []string, version string) (Subscriptions, error) {
	if len(groups) > MaxSubscriptions {
		return Subscriptions{}, fmt.Errorf("%w: %d groups, at most %d", ErrInvalidSubscriptions, len(groups), MaxSubscriptions)
	}
	seen := make(map[string]bool, len(groups))
	for _, group := range groups {
		if seen[group] {
			return Subscriptions{}, fmt.Errorf("%w: group %q is there twice", ErrInvalidSubscriptions, group)
		}
		seen[group] = true
	}
	var present Subscriptions
	err := d.transact(ctx, func(tx *sql.Tx) (err error) {
		present, err = readSubscriptions(ctx, tx)
		switch {
		case err != nil:
			return err
		case slices.Equal(present.Groups, groups):
			return nil
		case present.Version != version:
			return ErrSubscriptionsChanged
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM subscriptions"); err != nil {
			return err
		}
		put, err := tx.PrepareContext(ctx, "INSERT INTO subscriptions (name, position) VALUES (?, ?)")
		if err != nil {
			return err
		}
		defer put.Close()
		for i, group := range groups {
			if _, err := put.ExecContext(ctx, group, i); err != nil {
				return err
			}
		}
		present = NewSubscriptions(append([]string{}, groups...))
		return nil
	})
	if err != nil && !errors.Is(err, ErrSubscriptionsChanged) {
		return Subscriptions{}, err
	}
	return present, err
}

func readSubscriptions(ctx context.Context, tx *sql.Tx) (Subscriptions, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM subscriptions ORDER BY position")
	if err != nil {
		return Subscriptions{}, err
	}
	defer rows.Close()
	groups := []string{}
	for rows.Next() {
		var group string
		if err := rows.Scan(&group); err != nil {
			return Subscriptions{}, err
		}
		groups = append(groups, group)
	}
	if err := rows.Err(); err != nil {
		return Subscriptions{}, err
	}
	return NewSubscriptions(groups), nil
}

// NewSubscriptions returns a list with its version.
func NewSubscriptions(groups []string) Subscriptions {
	hash := sha256.New()
	for _, group := range groups {
		// The length keeps the names apart.
		fmt.Fprintf(hash, "%d:%s", len(group), group)
	}
	return Subscriptions{Groups: groups, Version: hex.EncodeToString(hash.Sum(nil)[:16])}
}
