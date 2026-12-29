package metadata

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// AppliedControl is a control message that was applied, by gonn or by the
// operator.
type AppliedControl struct {
	// Checkgroups reports whether it was a checkgroups. Scope is then its
	// scope, and otherwise the group of a newgroup or rmgroup.
	Checkgroups bool
	Scope       string
	// Serial is the serial of a checkgroups, empty without one.
	Serial string
	// Signed is when the message was signed, and the zero time if nobody
	// checked that.
	Signed time.Time
}

// RecordAppliedControl remembers, in one transaction, that a control message
// was applied, and removes the pending controls with the Message-IDs
// dismissed. A serial replaces the one recorded for the scope, but a time
// never replaces a later one. Without a serial and a time there is nothing to
// remember.
//
// covers says which groups are in the scope of a checkgroups. The times of
// their own newgroup and rmgroup messages are forgotten, unless they are later
// than Signed: the time of the scope now says the same. It is nil for other
// messages.
func (s *Store) RecordAppliedControl(ctx context.Context, applied AppliedControl, covers func(group string) bool, dismissed []string) error {
	ids, err := jsonNames(dismissed)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The first statement writes, so that the transaction need not turn from
	// a reader into the writer.
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM pending_controls WHERE message_id IN (SELECT value FROM json_each(?))", ids); err != nil {
		return err
	}
	signed := unixNano(applied.Signed)
	switch {
	case applied.Checkgroups && (applied.Serial != "" || signed != 0):
		if _, err := tx.ExecContext(ctx, `
INSERT INTO applied_checkgroups (scope, serial, signed) VALUES (?, ?, ?)
ON CONFLICT (scope) DO UPDATE SET
	serial = CASE WHEN excluded.serial = '' THEN serial ELSE excluded.serial END,
	signed = max(signed, excluded.signed)`, applied.Scope, applied.Serial, signed); err != nil {
			return err
		}
		if err := forgetCovered(ctx, tx, signed, covers); err != nil {
			return err
		}
	case !applied.Checkgroups && signed != 0:
		if _, err := tx.ExecContext(ctx, `
INSERT INTO applied_group_controls (name, signed) VALUES (?, ?)
ON CONFLICT (name) DO UPDATE SET signed = max(signed, excluded.signed)`, applied.Scope, signed); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// forgetCovered removes the times of the groups that covers names, up to
// signed.
func forgetCovered(ctx context.Context, tx *sql.Tx, signed int64, covers func(string) bool) error {
	names, err := queryNames(ctx, tx, "SELECT name FROM applied_group_controls WHERE signed <= ?", signed)
	if err != nil {
		return err
	}
	var covered []string
	for _, name := range names {
		if covers(name) {
			covered = append(covered, name)
		}
	}
	encoded, err := jsonNames(covered)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM applied_group_controls WHERE name IN (SELECT value FROM json_each(?))", encoded)
	return err
}

// ControlsNotBefore returns the groups whose last applied newgroup or rmgroup,
// and the scopes whose last applied checkgroups, was signed at the time given
// or later. A message signed at that time is not news for them.
func (s *Store) ControlsNotBefore(ctx context.Context, signed time.Time) (names, scopes []string, err error) {
	if names, err = queryNames(ctx, s.db, "SELECT name FROM applied_group_controls WHERE signed >= ?", signed.UnixNano()); err != nil {
		return nil, nil, err
	}
	scopes, err = queryNames(ctx, s.db, "SELECT scope FROM applied_checkgroups WHERE signed >= ?", signed.UnixNano())
	return names, scopes, err
}

func queryNames(ctx context.Context, db interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, query string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// AppliedCheckgroups is what gonn remembers of the checkgroups applied for a
// scope.
type AppliedCheckgroups struct {
	Scope string
	// Serial is that of the last one that had one, and else empty.
	Serial string
	// Signed is when the newest one was signed, and the zero time if none had
	// a signature that counts.
	Signed time.Time
}

// AppliedCheckgroupsSerial returns the serial of the last checkgroups
// applied for exactly scope, empty without one.
func (s *Store) AppliedCheckgroupsSerial(ctx context.Context, scope string) (string, error) {
	var serial string
	err := s.db.QueryRowContext(ctx, "SELECT serial FROM applied_checkgroups WHERE scope = ?", scope).Scan(&serial)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return serial, err
}

// AppliedCheckgroups lists what is remembered, by scope.
func (s *Store) AppliedCheckgroups(ctx context.Context) ([]AppliedCheckgroups, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT scope, serial, signed FROM applied_checkgroups ORDER BY scope")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var applied []AppliedCheckgroups
	for rows.Next() {
		var entry AppliedCheckgroups
		var signed int64
		if err := rows.Scan(&entry.Scope, &entry.Serial, &signed); err != nil {
			return nil, err
		}
		entry.Signed = fromUnixNano(signed)
		applied = append(applied, entry)
	}
	return applied, rows.Err()
}

// ForgetAppliedCheckgroups removes what is remembered for exactly scope and
// returns it. found is false if there was nothing.
func (s *Store) ForgetAppliedCheckgroups(ctx context.Context, scope string) (forgotten AppliedCheckgroups, found bool, err error) {
	var signed int64
	forgotten.Scope = scope
	err = s.db.QueryRowContext(ctx, "DELETE FROM applied_checkgroups WHERE scope = ? RETURNING serial, signed", scope).
		Scan(&forgotten.Serial, &signed)
	if errors.Is(err, sql.ErrNoRows) {
		return AppliedCheckgroups{}, false, nil
	}
	forgotten.Signed = fromUnixNano(signed)
	return forgotten, err == nil, err
}
