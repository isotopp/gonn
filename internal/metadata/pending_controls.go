package metadata

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"time"

	"gonn/internal/groups"
)

// pendingControlMigration adds the control messages waiting for the
// operator's review. kind is the control command and scope what it
// applies to: the group of a newgroup or rmgroup, or the hierarchy of a
// checkgroups. One entry is pending per (kind, scope). received orders the
// list, oldest first.
const pendingControlMigration = `
CREATE TABLE pending_controls (
	id         INTEGER PRIMARY KEY,
	kind       TEXT NOT NULL COLLATE BINARY,
	scope      TEXT NOT NULL COLLATE BINARY,
	message_id TEXT NOT NULL COLLATE BINARY UNIQUE,
	moderated  INTEGER NOT NULL DEFAULT 0 CHECK (moderated IN (0, 1)),
	received   INTEGER NOT NULL,
	UNIQUE (kind, scope)
);
CREATE INDEX pending_controls_by_received ON pending_controls (received, id);
`

// checkgroupsMigration adds what a pending checkgroups proposes. groups
// is NULL for other kinds; for a checkgroups it lists one group per line,
// its name followed by " moderated" for a moderated group. serial is NULL
// without a serial number, and posted is the article's Date in Unix
// nanoseconds.
const checkgroupsMigration = `
ALTER TABLE pending_controls ADD COLUMN serial INTEGER;
ALTER TABLE pending_controls ADD COLUMN posted INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pending_controls ADD COLUMN sender TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_controls ADD COLUMN skipped INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pending_controls ADD COLUMN groups TEXT;
`

// PendingControl is a control message waiting for the operator's review.
type PendingControl struct {
	// Kind is the control command: newgroup, rmgroup or checkgroups.
	Kind string
	// Scope is what the control applies to: the group of a newgroup or
	// rmgroup, or the hierarchies of a checkgroups.
	Scope     string
	MessageID string
	// Moderated is the moderation state a newgroup asks for.
	Moderated bool
	// Received orders the list: the oldest is listed first.
	Received time.Time
	// Checkgroups is what a checkgroups proposes, and nil for other kinds.
	Checkgroups *PendingCheckgroups
}

// PendingCheckgroups is what a pending checkgroups proposes.
type PendingCheckgroups struct {
	// Serial is the serial number of the Control header, or -1 without
	// one.
	Serial int64
	// Posted is the article's Date.
	Posted time.Time
	Sender string
	// Skipped is the number of body lines not used.
	Skipped int
	// Groups are the groups it lists inside its scope. PendingControls
	// leaves them out; PendingControl returns them.
	Groups []groups.Group
}

// PendingResult says what PutPendingControl did with a control.
type PendingResult int

const (
	// PendingStored: the control is pending, as a new entry or in place
	// of the entry for its kind and scope.
	PendingStored PendingResult = iota
	// PendingFull: the limit of pending entries is reached, and the
	// control has no entry to replace, so it is not stored.
	PendingFull
	// PendingDuplicate: the Message-ID is already pending.
	PendingDuplicate
	// PendingSuperseded: a checkgroups pending for the same scope is as
	// new or newer, so the control is not stored.
	PendingSuperseded
)

// putPendingControl replaces the entry for the key unconditionally for a
// newgroup or rmgroup (groups NULL). A checkgroups replaces it only when
// newer: by serial when both have one, otherwise by Date.
const putPendingControl = `
INSERT INTO pending_controls (kind, scope, message_id, moderated, received, serial, posted, sender, skipped, groups)
SELECT ?1, ?2, ?3, ?4, ?5, ?7, ?8, ?9, ?10, ?11
WHERE EXISTS (SELECT 1 FROM pending_controls WHERE kind = ?1 AND scope = ?2)
	OR (SELECT count(*) FROM pending_controls) < ?6
ON CONFLICT (kind, scope) DO UPDATE SET
	message_id = excluded.message_id, moderated = excluded.moderated, received = excluded.received,
	serial = excluded.serial, posted = excluded.posted, sender = excluded.sender, skipped = excluded.skipped,
	groups = excluded.groups
WHERE excluded.groups IS NULL OR CASE
	WHEN excluded.serial IS NOT NULL AND pending_controls.serial IS NOT NULL
		THEN excluded.serial > pending_controls.serial
	ELSE excluded.posted > pending_controls.posted END
ON CONFLICT DO NOTHING`

func pendingControlArgs(control PendingControl, limit int64) []any {
	args := []any{control.Kind, control.Scope, control.MessageID, control.Moderated, control.Received.UnixNano(), limit,
		nil, int64(0), "", 0, nil}
	if cg := control.Checkgroups; cg != nil {
		if cg.Serial >= 0 {
			args[6] = cg.Serial
		}
		var encoded strings.Builder
		for _, group := range cg.Groups {
			encoded.WriteString(group.Name)
			if group.Moderated {
				encoded.WriteString(" moderated")
			}
			encoded.WriteByte('\n')
		}
		args[7], args[8], args[9], args[10] = cg.Posted.UnixNano(), cg.Sender, cg.Skipped, encoded.String()
	}
	return args
}

// PutPendingControl makes control pending, in place of the entry with its
// kind and scope if there is one; a checkgroups replaces it only when
// newer (a higher serial when both have one, otherwise a later Date).
// Without one, it is stored only while fewer than limit entries are
// pending. It is one statement, whatever the number pending: an indexed
// upsert, whose limit check counts the entries.
func (s *Store) PutPendingControl(ctx context.Context, control PendingControl, limit int) (PendingResult, error) {
	result, err := s.db.ExecContext(ctx, putPendingControl, pendingControlArgs(control, int64(limit))...)
	if err != nil {
		return 0, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if changed > 0 {
		return PendingStored, nil
	}
	if _, found, err := s.PendingControl(ctx, control.MessageID); err != nil || found {
		return PendingDuplicate, err
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pending_controls WHERE kind = ? AND scope = ?)",
		control.Kind, control.Scope).Scan(&exists); err != nil {
		return 0, err
	}
	if exists {
		return PendingSuperseded, nil
	}
	return PendingFull, nil
}

// ImportPendingControls makes every control pending in one transaction,
// without a limit, as PutPendingControl would one after another. Importing
// the same list again changes nothing.
func (s *Store) ImportPendingControls(ctx context.Context, controls []PendingControl) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, control := range controls {
		if _, err := tx.ExecContext(ctx, putPendingControl, pendingControlArgs(control, math.MaxInt64)...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const pendingControlColumns = "kind, scope, message_id, moderated, received, serial, posted, sender, skipped, groups IS NOT NULL"

// scanPendingControl reads the columns pendingControlColumns names, and
// then any more the caller passes in extra.
func scanPendingControl(scan func(...any) error, extra ...any) (PendingControl, error) {
	var control PendingControl
	var received, posted int64
	var serial sql.NullInt64
	var sender string
	var skipped int
	var checkgroups bool
	if err := scan(append([]any{&control.Kind, &control.Scope, &control.MessageID, &control.Moderated, &received,
		&serial, &posted, &sender, &skipped, &checkgroups}, extra...)...); err != nil {
		return PendingControl{}, err
	}
	control.Received = time.Unix(0, received)
	if checkgroups {
		control.Checkgroups = &PendingCheckgroups{Serial: -1, Posted: time.Unix(0, posted), Sender: sender, Skipped: skipped}
		if serial.Valid {
			control.Checkgroups.Serial = serial.Int64
		}
	}
	return control, nil
}

// PendingControls lists the pending controls, oldest first. A positive
// limit lists only that many.
func (s *Store) PendingControls(ctx context.Context, limit int) ([]PendingControl, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+pendingControlColumns+" FROM pending_controls ORDER BY received, id LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var controls []PendingControl
	for rows.Next() {
		control, err := scanPendingControl(rows.Scan)
		if err != nil {
			return nil, err
		}
		controls = append(controls, control)
	}
	return controls, rows.Err()
}

// CountPendingControls returns the number of pending controls.
func (s *Store) CountPendingControls(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM pending_controls").Scan(&count)
	return count, err
}

// PendingControl returns the pending control with the Message-ID id, with
// the groups of a checkgroups.
func (s *Store) PendingControl(ctx context.Context, id string) (PendingControl, bool, error) {
	var encoded sql.NullString
	control, err := scanPendingControl(s.db.QueryRowContext(ctx,
		"SELECT "+pendingControlColumns+", groups FROM pending_controls WHERE message_id = ?", id).Scan, &encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return PendingControl{}, false, nil
	}
	if err != nil {
		return PendingControl{}, false, err
	}
	if control.Checkgroups != nil {
		control.Checkgroups.Groups = []groups.Group{}
		for line := range strings.SplitSeq(strings.TrimSuffix(encoded.String, "\n"), "\n") {
			if line == "" {
				continue
			}
			name, moderated := strings.CutSuffix(line, " moderated")
			control.Checkgroups.Groups = append(control.Checkgroups.Groups, groups.Group{Name: name, Moderated: moderated})
		}
	}
	return control, true, nil
}

// DeletePendingControl removes the pending control with the Message-ID id,
// and reports whether there was one.
func (s *Store) DeletePendingControl(ctx context.Context, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, "DELETE FROM pending_controls WHERE message_id = ?", id)
	if err != nil {
		return false, err
	}
	deleted, err := result.RowsAffected()
	return deleted > 0, err
}
