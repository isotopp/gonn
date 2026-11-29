package metadata

import (
	"context"
	"strings"
	"time"
)

// KnownForOffer includes live held replacements without adding those IDs to
// ordinary article history.
func (s *Store) KnownForOffer(ctx context.Context, id string, now time.Time) (bool, error) {
	var known bool
	err := s.db.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM history WHERE message_id = ?)
	OR EXISTS(SELECT 1 FROM pending_withdrawals
	          WHERE request_id = ? AND replacement IS NOT NULL
	            AND (ready = 1 OR (deadline, deadline_ns) > (?, ?)))`,
		id, id, now.Unix(), now.Nanosecond()).Scan(&known)
	return known, err
}

// HoldReplacement reserves an offered ID and persists its original bytes.
// Its write precedes target lookup so competing target filings are serialized.
func (f *Filing) HoldReplacement(request PendingWithdrawal, held HeldReplacement) error {
	if _, err := f.tx.ExecContext(f.ctx, `
DELETE FROM pending_withdrawals WHERE request_id = ? AND ready = 0 AND (deadline, deadline_ns) <= (?, ?)`,
		request.RequestID, held.ArrivedAt.Unix(), held.ArrivedAt.Nanosecond()); err != nil {
		return err
	}
	result, err := f.tx.ExecContext(f.ctx, `
INSERT INTO pending_withdrawals (
	request_id, target_id, newsgroups, cancel_key, deadline, deadline_ns,
	replacement, source_peer, arrived, arrived_ns, filed_groups, destination
)
SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
WHERE NOT EXISTS(SELECT 1 FROM history WHERE message_id = ?)
ON CONFLICT(request_id) DO NOTHING`,
		request.RequestID, request.TargetID, strings.Join(request.Groups, ","), request.CancelKey,
		request.Deadline.Unix(), request.Deadline.Nanosecond(), held.Raw, held.Source,
		held.ArrivedAt.Unix(), held.ArrivedAt.Nanosecond(), strings.Join(held.FiledGroups, ","), held.Destination, request.RequestID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrKnown
	}
	return err
}

// ReadyReplacement makes an authorized replacement eligible for publication.
// This transition is committed together with the target's withdrawal.
func (f *Filing) ReadyReplacement(id string) error {
	_, err := f.tx.ExecContext(f.ctx, "UPDATE pending_withdrawals SET ready = 1 WHERE request_id = ? AND replacement IS NOT NULL", id)
	return err
}

// ConsumeReplacement removes a held replacement in its article filing
// transaction so a failed filing leaves the durable work ready for retry.
func (f *Filing) ConsumeReplacement(id string) error {
	result, err := f.tx.ExecContext(f.ctx, "DELETE FROM pending_withdrawals WHERE request_id = ? AND ready = 1", id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrUnknown
	}
	return err
}

func (s *Store) ReadyReplacements(ctx context.Context, after string, limit int) ([]HeldReplacement, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT request_id, source_peer, arrived, arrived_ns, filed_groups, destination, replacement
FROM pending_withdrawals WHERE ready = 1 AND request_id > ? ORDER BY request_id LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []HeldReplacement
	for rows.Next() {
		var held HeldReplacement
		var seconds, nanos int64
		var groups string
		if err := rows.Scan(&held.RequestID, &held.Source, &seconds, &nanos, &groups, &held.Destination, &held.Raw); err != nil {
			return nil, err
		}
		held.ArrivedAt = time.Unix(seconds, nanos)
		held.FiledGroups = strings.Split(groups, ",")
		result = append(result, held)
	}
	return result, rows.Err()
}
