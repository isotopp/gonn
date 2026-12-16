package userdb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// MaxSettingsSize is the most bytes the names and values of one account's
// settings may have together.
const MaxSettingsSize = 64 << 10

// ErrSettingsTooLarge refuses a change after which the settings would be
// larger than MaxSettingsSize.
var ErrSettingsTooLarge = errors.New("settings are too large")

// Settings returns the account's settings by name, each a JSON value.
func (d *DB) Settings(ctx context.Context) (map[string]json.RawMessage, error) {
	settings := make(map[string]json.RawMessage)
	err := d.transact(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT name, value FROM settings")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, value string
			if err := rows.Scan(&name, &value); err != nil {
				return err
			}
			settings[name] = json.RawMessage(value)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return settings, nil
}

// ChangeSettings sets the settings in changes and keeps the others. A value
// of null, or an empty one, removes the setting. On an error, such as
// ErrSettingsTooLarge, nothing is changed.
func (d *DB) ChangeSettings(ctx context.Context, changes map[string]json.RawMessage) error {
	for name, value := range changes {
		if len(value) > 0 && !json.Valid(value) {
			return fmt.Errorf("setting %q is not a JSON value", name)
		}
	}
	return d.transact(ctx, func(tx *sql.Tx) error {
		for name, value := range changes {
			var err error
			if value = bytes.TrimSpace(value); len(value) == 0 || string(value) == "null" {
				_, err = tx.ExecContext(ctx, "DELETE FROM settings WHERE name = ?", name)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO settings (name, value) VALUES (?, ?)
					ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, string(value))
			}
			if err != nil {
				return err
			}
		}
		var size int
		if err := tx.QueryRowContext(ctx,
			"SELECT coalesce(sum(octet_length(name) + octet_length(value)), 0) FROM settings").Scan(&size); err != nil {
			return err
		}
		if size > MaxSettingsSize {
			return ErrSettingsTooLarge
		}
		return nil
	})
}
