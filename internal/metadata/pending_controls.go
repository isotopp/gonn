package metadata

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"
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

// PendingControl is a control message waiting for the operator's review.
type PendingControl struct {
	// Kind is the control command: newgroup or rmgroup.
	Kind string
	// Scope is what the control applies to: the group of a newgroup or
	// rmgroup.
	Scope     string
	MessageID string
	// Moderated is the moderation state a newgroup asks for.
	Moderated bool
	// Received orders the list: the oldest is listed first.
	Received time.Time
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
)

const putPendingControl = `
INSERT INTO pending_controls (kind, scope, message_id, moderated, received)
SELECT ?1, ?2, ?3, ?4, ?5
WHERE EXISTS (SELECT 1 FROM pending_controls WHERE kind = ?1 AND scope = ?2)
	OR (SELECT count(*) FROM pending_controls) < ?6
ON CONFLICT (kind, scope) DO UPDATE SET
	message_id = excluded.message_id, moderated = excluded.moderated, received = excluded.received
ON CONFLICT DO NOTHING`

// PutPendingControl makes control pending, in place of the entry with its
// kind and scope if there is one. Without one, it is stored only while
// fewer than limit entries are pending. It is one statement, whatever the
// number pending: an indexed upsert, whose limit check counts the entries.
func (s *Store) PutPendingControl(ctx context.Context, control PendingControl, limit int) (PendingResult, error) {
	result, err := s.db.ExecContext(ctx, putPendingControl,
		control.Kind, control.Scope, control.MessageID, control.Moderated, control.Received.UnixNano(), limit)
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
		if _, err := tx.ExecContext(ctx, putPendingControl, control.Kind, control.Scope, control.MessageID,
			control.Moderated, control.Received.UnixNano(), int64(math.MaxInt64)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const selectPendingControl = "SELECT kind, scope, message_id, moderated, received FROM pending_controls"

func scanPendingControl(scan func(...any) error) (PendingControl, error) {
	var control PendingControl
	var received int64
	if err := scan(&control.Kind, &control.Scope, &control.MessageID, &control.Moderated, &received); err != nil {
		return PendingControl{}, err
	}
	control.Received = time.Unix(0, received)
	return control, nil
}

// PendingControls lists the pending controls, oldest first. A positive
// limit lists only that many.
func (s *Store) PendingControls(ctx context.Context, limit int) ([]PendingControl, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := s.db.QueryContext(ctx, selectPendingControl+" ORDER BY received, id LIMIT ?", limit)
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

// PendingControl returns the pending control with the Message-ID id.
func (s *Store) PendingControl(ctx context.Context, id string) (PendingControl, bool, error) {
	control, err := scanPendingControl(s.db.QueryRowContext(ctx, selectPendingControl+" WHERE message_id = ?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return PendingControl{}, false, nil
	}
	if err != nil {
		return PendingControl{}, false, err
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
