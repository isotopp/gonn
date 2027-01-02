package metadata

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/groups"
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
	// Yields says how readily the entry gives way when the list is full. An
	// entry goes for any new one that yields less. One with 0 never goes.
	Yields int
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
	// of all pending checkgroups past their cap, and those that yield more are not
	// enough, so it is not stored, even in place of an entry.
	PendingSizeFull
	// PendingMadeRoom: the list was full, and the control is pending in place
	// of an entry that yields more.
	PendingMadeRoom
	// PendingMadeSpace: the group lists were at their cap, and the checkgroups is
	// pending in place of one or more that yield more.
	PendingMadeSpace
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
	signature, signature_rank, signature_key, signature_reason, signed, yields)
SELECT ?1, ?2, ?3, ?4, ?5, ?7, ?8, ?9, ?10, ?11, ?12, ?14, ?15, ?16, ?17, ?18, ?19, ?20
WHERE (EXISTS (SELECT 1 FROM pending_controls WHERE kind = ?1 AND scope = ?2)
		OR (SELECT coalesce(sum(entries), 0) FROM pending_totals) < ?6)
	AND (?11 IS NULL OR ?12 + (SELECT coalesce(sum(bytes), 0) FROM pending_totals)
		- coalesce((SELECT groups_size FROM pending_controls WHERE kind = ?1 AND scope = ?2), 0) <= ?13)
ON CONFLICT (kind, scope) DO UPDATE SET
	message_id = excluded.message_id, moderated = excluded.moderated, received = excluded.received,
	serial = excluded.serial, posted = excluded.posted, sender = excluded.sender, skipped = excluded.skipped,
	groups = excluded.groups, groups_size = excluded.groups_size, description = excluded.description,
	signature = excluded.signature, signature_rank = excluded.signature_rank,
	signature_key = excluded.signature_key, signature_reason = excluded.signature_reason, signed = excluded.signed,
	yields = excluded.yields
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
		unixNano(control.Signed), control.Yields}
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
		// A stranger can make the scope and the serial as long as the article.
		args[9], args[10], args[11] = cg.Skipped, encoded.String(), encoded.Len()+len(control.Scope)+len(cg.Serial)
	}
	return args
}

// PutPendingControl makes control pending, in place of the entry with its
// kind and scope if there is one. An entry with a higher signature rank
// stays, and one with a lower rank is always replaced. With the same rank, a
// checkgroups replaces it only when newer (a higher serial when both have one, never without a serial over
// one with a serial, otherwise a later Date).
// Without one, it is stored only while fewer than limit entries are
// pending, or if makeRoom finds an entry that yields more. A checkgroups is stored only while the group lists of all
// pending checkgroups stay within maxCheckgroupsBytes, or if makeRoom can remove enough
// that yield more. In most cases it is one indexed upsert, whose limit checks read
// pending_totals. So it costs the same for a short list and a long one.
// Reads find out why nothing was stored, and only makeRoom takes a transaction.
// A newgroup or rmgroup that a full list has no room for costs one read and no
// write, since strangers can send any number of them.
func (s *Store) PutPendingControl(ctx context.Context, control PendingControl, limit int, maxCheckgroupsBytes int64) (PendingResult, error) {
	if control.Checkgroups == nil {
		if full, err := s.fullFor(ctx, control, limit); err != nil || full {
			return PendingFull, err
		}
	}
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
	// old is the entry that the control could replace.
	var old struct {
		rank, yields int
		size         int64
	}
	err = s.db.QueryRowContext(ctx, "SELECT signature_rank, yields, groups_size FROM pending_controls WHERE kind = ? AND scope = ?",
		control.Kind, control.Scope).Scan(&old.rank, &old.yields, &old.size)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if exists && old.rank > control.Signature.Rank {
		return PendingOutranked, nil
	}
	var entries, bytes, yielding, yieldingBytes int64
	if err := s.db.QueryRowContext(ctx, `
SELECT coalesce(sum(entries), 0), coalesce(sum(bytes), 0),
	coalesce(sum(entries) FILTER (WHERE yields > ?1), 0), coalesce(sum(bytes) FILTER (WHERE yields > ?1), 0)
FROM pending_totals`, control.Yields).Scan(&entries, &bytes, &yielding, &yieldingBytes); err != nil {
		return 0, err
	}
	var over int64
	if control.Checkgroups != nil {
		over = bytes - old.size + int64(args[11].(int)) - maxCheckgroupsBytes
		if old.yields > control.Yields {
			yieldingBytes -= old.size
		}
	}
	if exists && over <= 0 {
		return PendingSuperseded, nil
	}
	made, none := PendingMadeRoom, PendingFull
	if over > 0 {
		made, none = PendingMadeSpace, PendingSizeFull
	}
	if over > yieldingBytes || !exists && entries-yielding >= int64(limit) {
		return none, nil
	}
	if makes, err := s.makeRoom(ctx, control, limit, !exists, over); err != nil || !makes {
		return none, err
	}
	return made, nil
}

// fullFor reports whether the list is full and has no entry that control could
// replace, nor one that yields to it.
func (s *Store) fullFor(ctx context.Context, control PendingControl, limit int) (full bool, err error) {
	err = s.db.QueryRowContext(ctx, `
SELECT (SELECT coalesce(sum(entries), 0) FROM pending_totals) >= ?1
	AND NOT EXISTS (SELECT 1 FROM pending_controls WHERE yields > ?2)
	AND NOT EXISTS (SELECT 1 FROM pending_controls WHERE kind = ?3 AND scope = ?4)
	AND NOT EXISTS (SELECT 1 FROM pending_controls WHERE message_id = ?5)`,
		limit, control.Yields, control.Kind, control.Scope, control.MessageID).Scan(&full)
	return full, err
}

// makeRoom stores the control in a full list, and then removes the
// entry that yields most, if that yields more than the control, and of several
// the one that came to the list last: so a flood takes its own places, and not
// those of what waited before. An entry that a newer control replaced keeps its
// place. A new entry in a list above a limit that was lowered costs more than one. In the
// same order it first removes checkgroups with over bytes together. If the control
// replaces nothing newer than itself, or those that yield are not enough, nothing changes.
//
// The control comes first, so that one that is not stored removes nothing, and each
// statement looks only at the entries that it removes.
func (s *Store) makeRoom(ctx context.Context, control PendingControl, limit int, isNew bool, over int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, putPendingControl, pendingControlArgs(control, math.MaxInt64, math.MaxInt64)...)
	if err != nil {
		return false, err
	}
	if stored, err := result.RowsAffected(); err != nil || stored == 0 {
		return false, err
	}
	for over > 0 {
		var size int64
		err := tx.QueryRowContext(ctx, `
DELETE FROM pending_controls WHERE id = (SELECT id FROM pending_controls
	WHERE groups_size > 0 AND yields > ? ORDER BY yields DESC, id DESC LIMIT 1) RETURNING groups_size`, control.Yields).Scan(&size)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		over -= size
	}
	if isNew {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM pending_controls WHERE id IN (SELECT id FROM pending_controls WHERE yields > ?1
	ORDER BY yields DESC, id DESC LIMIT max(0, (SELECT sum(entries) FROM pending_totals) - ?2))`, control.Yields, limit); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// RenewYields sets the Yields of every pending control to what yields returns for it,
// which gets no groups of a checkgroups.
func (s *Store) RenewYields(ctx context.Context, yields func(PendingControl) int) error {
	controls, err := s.PendingControls(ctx, 0)
	if err != nil {
		return err
	}
	controls = slices.DeleteFunc(controls, func(control PendingControl) bool { return yields(control) == control.Yields })
	if len(controls) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, control := range controls {
		if _, err := tx.ExecContext(ctx, "UPDATE pending_controls SET yields = ? WHERE kind = ? AND scope = ?",
			yields(control), control.Kind, control.Scope); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ImportPendingControls makes every control pending in one transaction,
// without a limit, as PutPendingControl would one after another. Importing
// the same list again changes nothing. Only tests use it, to fill a list.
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
	"description, signature, signature_rank, signature_key, signature_reason, signed, yields, groups IS NOT NULL"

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
		&control.Signature.State, &control.Signature.Rank, &control.Signature.Key, &control.Signature.Reason, &signed,
		&control.Yields, &checkgroups}, extra...)...); err != nil {
		return PendingControl{}, err
	}
	control.Received, control.Posted, control.Signed = time.Unix(0, received), fromUnixNano(posted), fromUnixNano(signed)
	if checkgroups {
		control.Checkgroups = &PendingCheckgroups{Serial: serial.String, Skipped: skipped}
	}
	return control, nil
}

// PendingControls lists the pending controls: those that yield last come first,
// and of these the oldest. A positive limit lists only that many.
func (s *Store) PendingControls(ctx context.Context, limit int) ([]PendingControl, error) {
	if limit <= 0 {
		limit = -1
	}
	return s.pendingControls(ctx, "ORDER BY yields, received, id LIMIT ?", limit)
}

// PendingNewgroups lists the pending controls that are a newgroup.
func (s *Store) PendingNewgroups(ctx context.Context) ([]PendingControl, error) {
	return s.pendingControls(ctx, "WHERE kind = 'newgroup'")
}

// PendingNewgroupsFor lists the pending controls that are a newgroup for one of
// the groups.
func (s *Store) PendingNewgroupsFor(ctx context.Context, groups []string) ([]PendingControl, error) {
	names, err := jsonNames(groups)
	if err != nil {
		return nil, err
	}
	return s.pendingControls(ctx, "WHERE kind = 'newgroup' AND scope IN (SELECT value FROM json_each(?))", names)
}

func (s *Store) pendingControls(ctx context.Context, which string, args ...any) ([]PendingControl, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+pendingControlColumns+" FROM pending_controls "+which, args...)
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

// PendingControlsFor lists the pending controls that are a newgroup or rmgroup for one of
// the groups, and the checkgroups for exactly scope, in the order of PendingControls.
func (s *Store) PendingControlsFor(ctx context.Context, groups []string, scope string) ([]PendingControl, error) {
	names, err := jsonNames(groups)
	if err != nil {
		return nil, err
	}
	return s.pendingControls(ctx, `WHERE id IN (
	SELECT id FROM pending_controls WHERE kind IN ('newgroup', 'rmgroup') AND scope IN (SELECT value FROM json_each(?))
	UNION ALL SELECT id FROM pending_controls WHERE kind = 'checkgroups' AND scope = ?) ORDER BY yields, received, id`, names, scope)
}

// PendingRmgroupNames returns the groups with a pending rmgroup.
func (s *Store) PendingRmgroupNames(ctx context.Context) ([]string, error) {
	return queryNames(ctx, s.db, "SELECT scope FROM pending_controls WHERE kind = 'rmgroup'")
}

// PendingNewgroupNames returns the groups with a pending newgroup.
func (s *Store) PendingNewgroupNames(ctx context.Context) ([]string, error) {
	return queryNames(ctx, s.db, "SELECT scope FROM pending_controls WHERE kind = 'newgroup'")
}

// DeleteYieldingNewgroups removes the pending newgroups for the groups that
// yield to other entries.
func (s *Store) DeleteYieldingNewgroups(ctx context.Context, groups []string) error {
	names, err := jsonNames(groups)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM pending_controls WHERE kind = 'newgroup' AND yields > 0 "+
		"AND scope IN (SELECT value FROM json_each(?))", names)
	return err
}

// CountPendingControls returns the number of pending controls.
func (s *Store) CountPendingControls(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT coalesce(sum(entries), 0) FROM pending_totals").Scan(&count)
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

// DeletePendingControls removes the pending controls with the Message-IDs.
func (s *Store) DeletePendingControls(ctx context.Context, ids []string) error {
	list, err := jsonNames(ids)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM pending_controls WHERE message_id IN (SELECT value FROM json_each(?))", list)
	return err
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
