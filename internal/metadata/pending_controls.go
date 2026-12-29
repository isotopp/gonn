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

// DefaultMaxPendingCheckgroupsBytes is the default bound on the stored
// group lists of all pending checkgroups together,
// GONN_MAX_PENDING_CHECKGROUPS_BYTES. The bound keeps a feed from growing
// the metadata database without bound through checkgroups with distinct
// scopes.
const DefaultMaxPendingCheckgroupsBytes = 64 << 20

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
	// Description is the group description a newgroup brings, checked,
	// or empty without one.
	Description string
	// Sender is the article's Sender, else its From. An approved newgroup
	// records it as the group's creator.
	Sender string
	// Received orders the list: the oldest is listed first.
	Received time.Time
	// Posted is the article's Date. It is the zero time in an entry that an
	// older gonn listed, unless it is a checkgroups.
	Posted time.Time
	// Signed is when the message was signed, if the signature is good, and
	// else the zero time.
	Signed time.Time
	// Checkgroups is what a checkgroups proposes, and nil for other kinds.
	Checkgroups *PendingCheckgroups
	// Signature is what the check of the message found. It is the zero
	// Signature for one that was not checked.
	Signature Signature
}

// Signature is the result of the check of a control message's signature.
type Signature struct {
	// State names the result, and is empty without a check.
	State string
	// Rank is the worth of the state. A control never replaces a pending one
	// with a higher rank, and always one with a lower rank.
	Rank int
	// Key is the fingerprint of the key of a good signature.
	Key string
	// Reason is what else the operator should know, on one line.
	Reason string
}

// PendingCheckgroups is what a pending checkgroups proposes.
type PendingCheckgroups struct {
	// Serial is the serial number of the Control header, decimal digits
	// of any length, or empty without one.
	Serial string
	// Skipped is the number of body lines not used.
	Skipped int
	// Groups are the groups it lists inside its scope, with their
	// descriptions. PendingControls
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
	// PendingOutranked: the control pending for the same kind and scope has
	// a signature of a higher rank, so the new one is not stored.
	PendingOutranked
	// PendingSizeFull: storing the checkgroups would take the group lists
	// of all pending checkgroups past their cap, so it is not stored, even
	// in place of an entry.
	PendingSizeFull
)

// putPendingControl replaces an entry with a lower signature rank, and never
// one with a higher rank. With the same rank, a newgroup or rmgroup (groups
// NULL) replaces it, and a checkgroups only when newer: by serial when both have one, compared as decimal numbers of any
// length; never without a serial over one with a serial; otherwise by
// Date. A checkgroups is stored only while the group lists of the other
// entries and its own stay within the size cap (?13), so a replacement
// counts its own size in place of the old one's.
const putPendingControl = `
INSERT INTO pending_controls (kind, scope, message_id, moderated, received, serial, posted, sender, skipped, groups, groups_size, description,
	signature, signature_rank, signature_key, signature_reason, signed)
SELECT ?1, ?2, ?3, ?4, ?5, ?7, ?8, ?9, ?10, ?11, ?12, ?14, ?15, ?16, ?17, ?18, ?19
WHERE (EXISTS (SELECT 1 FROM pending_controls WHERE kind = ?1 AND scope = ?2)
		OR (SELECT count(*) FROM pending_controls) < ?6)
	AND (?11 IS NULL OR ?12 + (SELECT coalesce(sum(groups_size), 0) FROM pending_controls
		WHERE groups_size > 0 AND NOT (kind = ?1 AND scope = ?2)) <= ?13)
ON CONFLICT (kind, scope) DO UPDATE SET
	message_id = excluded.message_id, moderated = excluded.moderated, received = excluded.received,
	serial = excluded.serial, posted = excluded.posted, sender = excluded.sender, skipped = excluded.skipped,
	groups = excluded.groups, groups_size = excluded.groups_size, description = excluded.description,
	signature = excluded.signature, signature_rank = excluded.signature_rank,
	signature_key = excluded.signature_key, signature_reason = excluded.signature_reason, signed = excluded.signed
WHERE excluded.signature_rank > pending_controls.signature_rank
	OR excluded.signature_rank = pending_controls.signature_rank AND (excluded.groups IS NULL OR CASE
	WHEN excluded.serial IS NOT NULL AND pending_controls.serial IS NOT NULL THEN
		length(ltrim(excluded.serial, '0')) > length(ltrim(pending_controls.serial, '0'))
		OR length(ltrim(excluded.serial, '0')) = length(ltrim(pending_controls.serial, '0'))
			AND ltrim(excluded.serial, '0') > ltrim(pending_controls.serial, '0')
	WHEN pending_controls.serial IS NOT NULL THEN 0
	ELSE excluded.posted > pending_controls.posted END)
ON CONFLICT DO NOTHING`

// unixNano is the column value of a time, 0 for the zero time.
func unixNano(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.UnixNano()
}

// fromUnixNano is the time of a column value.
func fromUnixNano(column int64) time.Time {
	if column == 0 {
		return time.Time{}
	}
	return time.Unix(0, column)
}

func pendingControlArgs(control PendingControl, limit, maxCheckgroupsBytes int64) []any {
	args := []any{control.Kind, control.Scope, control.MessageID, control.Moderated, control.Received.UnixNano(), limit,
		nil, unixNano(control.Posted), control.Sender, 0, nil, 0, maxCheckgroupsBytes, control.Description,
		control.Signature.State, control.Signature.Rank, control.Signature.Key, control.Signature.Reason,
		unixNano(control.Signed)}
	if cg := control.Checkgroups; cg != nil {
		if cg.Serial != "" {
			args[6] = cg.Serial
		}
		var encoded strings.Builder
		for _, group := range cg.Groups {
			encoded.WriteString(group.Name)
			if group.Moderated {
				encoded.WriteString(" moderated")
			}
			if group.Description != "" {
				encoded.WriteString("\t" + group.Description)
			}
			encoded.WriteByte('\n')
		}
		args[9], args[10], args[11] = cg.Skipped, encoded.String(), encoded.Len()
	}
	return args
}

// PutPendingControl makes control pending, in place of the entry with its
// kind and scope if there is one. An entry with a higher signature rank
// stays, and one with a lower rank is always replaced. With the same rank, a
// checkgroups replaces it only when newer (a higher serial when both have one, never without a serial over
// one with a serial, otherwise a later Date).
// Without one, it is stored only while fewer than limit entries are
// pending. A checkgroups is stored only while the group lists of all
// pending checkgroups stay within maxCheckgroupsBytes. It is one
// statement, whatever the number pending: an indexed upsert, whose limit
// checks count the entries and sum their list sizes.
func (s *Store) PutPendingControl(ctx context.Context, control PendingControl, limit int, maxCheckgroupsBytes int64) (PendingResult, error) {
	args := pendingControlArgs(control, int64(limit), maxCheckgroupsBytes)
	result, err := s.db.ExecContext(ctx, putPendingControl, args...)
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
	var rank int
	err = s.db.QueryRowContext(ctx, "SELECT signature_rank FROM pending_controls WHERE kind = ? AND scope = ?",
		control.Kind, control.Scope).Scan(&rank)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if exists && rank > control.Signature.Rank {
		return PendingOutranked, nil
	}
	if control.Checkgroups != nil {
		var others int64
		if err := s.db.QueryRowContext(ctx, "SELECT coalesce(sum(groups_size), 0) FROM pending_controls "+
			"WHERE groups_size > 0 AND NOT (kind = ? AND scope = ?)", control.Kind, control.Scope).Scan(&others); err != nil {
			return 0, err
		}
		if others+int64(args[11].(int)) > maxCheckgroupsBytes {
			return PendingSizeFull, nil
		}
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
		if _, err := tx.ExecContext(ctx, putPendingControl, pendingControlArgs(control, math.MaxInt64, math.MaxInt64)...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const pendingControlColumns = "kind, scope, message_id, moderated, received, serial, posted, sender, skipped, " +
	"description, signature, signature_rank, signature_key, signature_reason, signed, groups IS NOT NULL"

// scanPendingControl reads the columns pendingControlColumns names, and
// then any more the caller passes in extra.
func scanPendingControl(scan func(...any) error, extra ...any) (PendingControl, error) {
	var control PendingControl
	var received, posted, signed int64
	var serial sql.NullString
	var skipped int
	var checkgroups bool
	if err := scan(append([]any{&control.Kind, &control.Scope, &control.MessageID, &control.Moderated, &received,
		&serial, &posted, &control.Sender, &skipped, &control.Description,
		&control.Signature.State, &control.Signature.Rank, &control.Signature.Key, &control.Signature.Reason, &signed, &checkgroups}, extra...)...); err != nil {
		return PendingControl{}, err
	}
	control.Received, control.Posted, control.Signed = time.Unix(0, received), fromUnixNano(posted), fromUnixNano(signed)
	if checkgroups {
		control.Checkgroups = &PendingCheckgroups{Serial: serial.String, Skipped: skipped}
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
			head, description, _ := strings.Cut(line, "\t")
			name, moderated := strings.CutSuffix(head, " moderated")
			control.Checkgroups.Groups = append(control.Checkgroups.Groups,
				groups.Group{Name: name, Moderated: moderated, Description: description})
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
