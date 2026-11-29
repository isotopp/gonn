package metadata

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Filing is the transaction for an article and its associated withdrawals.
type Filing struct {
	ctx context.Context
	tx  *sql.Tx
}

// Lookup distinguishes an unknown target from history without a body.
func (f *Filing) Lookup(id string) (Article, error) {
	return lookupArticle(f.ctx, f.tx, id)
}

// Withdraw makes the complete body unavailable while retaining its history and
// all references for ordinary expiry.
func (f *Filing) Withdraw(id string) error {
	_, err := f.tx.ExecContext(f.ctx, `
UPDATE articles SET unavailable = 1 WHERE history_id = (
	SELECT id FROM history WHERE message_id = ?
)`, id)
	return err
}

// PendingWithdrawal records the evidence needed to validate an unknown target
// if it arrives before the original deadline.
type PendingWithdrawal struct {
	RequestID     string
	TargetID      string
	Groups        []string
	CancelKey     string
	Deadline      time.Time
	IsReplacement bool
}

// HeldReplacement retains the original unframed article until promotion.
type HeldReplacement struct {
	RequestID   string
	Source      string
	ArrivedAt   time.Time
	FiledGroups []string
	Destination string
	Raw         []byte
}

func (f *Filing) PutPending(request PendingWithdrawal) (bool, error) {
	result, err := f.tx.ExecContext(f.ctx, `
INSERT INTO pending_withdrawals (request_id, target_id, newsgroups, cancel_key, deadline, deadline_ns)
VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(request_id) DO NOTHING`,
		request.RequestID, request.TargetID, strings.Join(request.Groups, ","), request.CancelKey,
		request.Deadline.Unix(), request.Deadline.Nanosecond())
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count != 0, err
}

func (f *Filing) PendingForTarget(target string, now time.Time) ([]PendingWithdrawal, error) {
	rows, err := f.tx.QueryContext(f.ctx, `
SELECT request_id, newsgroups, cancel_key, deadline, deadline_ns, replacement IS NOT NULL
FROM pending_withdrawals
WHERE target_id = ? AND ready = 0 AND (deadline, deadline_ns) > (?, ?) ORDER BY request_id`,
		target, now.Unix(), now.Nanosecond())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var requests []PendingWithdrawal
	for rows.Next() {
		request := PendingWithdrawal{TargetID: target}
		var groups string
		var seconds, nanos int64
		if err := rows.Scan(&request.RequestID, &groups, &request.CancelKey, &seconds, &nanos, &request.IsReplacement); err != nil {
			return nil, err
		}
		request.Groups = strings.Split(groups, ",")
		request.Deadline = time.Unix(seconds, nanos)
		requests = append(requests, request)
	}
	return requests, rows.Err()
}

func (f *Filing) ClearPendingForTarget(target string) error {
	_, err := f.tx.ExecContext(f.ctx, "DELETE FROM pending_withdrawals WHERE target_id = ? AND ready = 0", target)
	return err
}

func (s *Store) NextWithdrawalDeadline(ctx context.Context) (time.Time, error) {
	var seconds, nanos int64
	err := s.db.QueryRowContext(ctx, `
SELECT deadline, deadline_ns FROM pending_withdrawals WHERE ready = 0 ORDER BY deadline, deadline_ns LIMIT 1`).Scan(&seconds, &nanos)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(seconds, nanos), nil
}

func (s *Store) DropExpiredWithdrawals(ctx context.Context, now time.Time, limit int) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
DELETE FROM pending_withdrawals WHERE request_id IN (
	SELECT request_id FROM pending_withdrawals
	WHERE ready = 0 AND (deadline, deadline_ns) <= (?, ?)
	ORDER BY deadline, deadline_ns LIMIT ?
)`, now.Unix(), now.Nanosecond(), limit)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
