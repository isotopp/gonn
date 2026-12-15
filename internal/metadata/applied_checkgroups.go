package metadata

import (
	"context"
	"database/sql"
	"errors"
)

// appliedCheckgroupsMigration adds the serial of the last checkgroups
// the operator applied for each scope (RFC 5537 §5.2.3), in decimal
// digits, as many as it has. scope is written as in pending_controls.
const appliedCheckgroupsMigration = `
CREATE TABLE applied_checkgroups (
	scope  TEXT PRIMARY KEY COLLATE BINARY,
	serial TEXT NOT NULL
) WITHOUT ROWID;
`

// AppliedCheckgroups is the serial of the last checkgroups applied for a
// scope.
type AppliedCheckgroups struct {
	Scope  string
	Serial string
}

// ApplyPendingCheckgroups removes the pending checkgroups with the
// Message-ID id and, in the same transaction, records its serial for its
// scope, in place of the one recorded before. Without a serial it records
// nothing. It reports whether there was such a checkgroups.
func (s *Store) ApplyPendingCheckgroups(ctx context.Context, id string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO applied_checkgroups (scope, serial)
SELECT scope, serial FROM pending_controls WHERE message_id = ? AND kind = 'checkgroups' AND serial IS NOT NULL
ON CONFLICT (scope) DO UPDATE SET serial = excluded.serial`, id); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM pending_controls WHERE message_id = ? AND kind = 'checkgroups'", id)
	if err != nil {
		return false, err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return deleted > 0, tx.Commit()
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

// AppliedCheckgroups lists the serials recorded, by scope.
func (s *Store) AppliedCheckgroups(ctx context.Context) ([]AppliedCheckgroups, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT scope, serial FROM applied_checkgroups ORDER BY scope")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var applied []AppliedCheckgroups
	for rows.Next() {
		var entry AppliedCheckgroups
		if err := rows.Scan(&entry.Scope, &entry.Serial); err != nil {
			return nil, err
		}
		applied = append(applied, entry)
	}
	return applied, rows.Err()
}

// ForgetAppliedCheckgroups removes the serial recorded for exactly scope
// and returns it, empty without one.
func (s *Store) ForgetAppliedCheckgroups(ctx context.Context, scope string) (string, error) {
	var serial string
	err := s.db.QueryRowContext(ctx, "DELETE FROM applied_checkgroups WHERE scope = ? RETURNING serial", scope).Scan(&serial)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return serial, err
}
