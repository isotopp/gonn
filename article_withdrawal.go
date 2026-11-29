package main

import (
	"context"
	"errors"
	"log/slog"
	"net/textproto"
	"strings"
	"time"

	"gonn/internal/article"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/spool"
	"gonn/internal/withdrawal"
)

type withdrawalSettings struct {
	Groups        string        `yaml:"groups"`
	PendingWindow time.Duration `yaml:"pending-window"`
}

func defaultWithdrawalSettings() withdrawalSettings {
	return withdrawalSettings{PendingWindow: time.Hour}
}

func (cfg withdrawalSettings) validate() error {
	if cfg.PendingWindow <= 0 {
		return errors.New("withdrawal.pending-window must be positive")
	}
	_, err := groups.Compile(cfg.Groups)
	return err
}

func controlCancelTarget(headers textproto.MIMEHeader) string {
	parts := strings.Fields(headers.Get("Control"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "cancel") && article.ValidMessageID(parts[1]) {
		return parts[1]
	}
	return ""
}

func cancelLocks(headers textproto.MIMEHeader) (string, bool) {
	values := headers.Values("Cancel-Lock")
	return strings.Join(values, " "), len(values) != 0
}

type withdrawalTargetState uint8

const (
	withdrawalUnknown withdrawalTargetState = iota
	withdrawalExpired
	withdrawalPresent
)

type withdrawalTarget struct {
	state  withdrawalTargetState
	groups []string
	locks  string
	locked bool
}

// lookupWithdrawalTarget keeps forgotten IDs distinct from accepted IDs whose
// bodies have expired. For records predating the lock cache, use the original
// article bytes. Spool reads do not acquire a buffer's writer gate.
func lookupWithdrawalTarget(filing *metadata.Filing, active activeStorage, id string) (withdrawalTarget, error) {
	target, err := filing.Lookup(id)
	if errors.Is(err, metadata.ErrUnknown) {
		return withdrawalTarget{state: withdrawalUnknown}, nil
	}
	if err != nil {
		return withdrawalTarget{}, err
	}
	if target.Body == nil || target.Body.Unavailable {
		return withdrawalTarget{state: withdrawalExpired}, nil
	}
	body := target.Body
	var buffer *storageBuffer
	for _, candidate := range active.buffers {
		if candidate.ID() == body.Token.BufferID {
			buffer = candidate
			break
		}
	}
	if body.CancelLock != nil {
		if buffer != nil {
			available, err := buffer.Available(body.Token)
			if err != nil {
				return withdrawalTarget{}, err
			}
			if !available {
				return withdrawalTarget{state: withdrawalExpired}, nil
			}
		}
		return withdrawalTarget{
			state: withdrawalPresent, groups: body.Newsgroups,
			locks: *body.CancelLock, locked: body.CancelLockPresent,
		}, nil
	}
	if buffer == nil {
		return withdrawalTarget{state: withdrawalExpired}, nil
	}
	raw, err := buffer.Read(body.Token)
	if errors.Is(err, spool.ErrUnavailable) {
		return withdrawalTarget{state: withdrawalExpired}, nil
	}
	if err != nil {
		return withdrawalTarget{}, err
	}
	parsed, err := article.Parse(raw)
	if err != nil {
		return withdrawalTarget{}, err
	}
	locks, locked := cancelLocks(parsed.Headers)
	return withdrawalTarget{state: withdrawalPresent, groups: body.Newsgroups, locks: locks, locked: locked}, nil
}

func (target withdrawalTarget) authorizes(request metadata.PendingWithdrawal) bool {
	return target.state == withdrawalPresent &&
		withdrawal.Authorized(request.Groups, request.CancelKey, target.groups, target.locks, target.locked)
}

func applyPendingWithdrawals(filing *metadata.Filing, incoming article.Parsed, arrived time.Time) (withdrew, readied bool, err error) {
	pending, err := filing.PendingForTarget(incoming.MessageID, arrived)
	if err != nil || len(pending) == 0 {
		return false, false, err
	}
	locks, locked := cancelLocks(incoming.Headers)
	target := withdrawalTarget{state: withdrawalPresent, groups: incoming.Newsgroups, locks: locks, locked: locked}
	for _, request := range pending {
		if !target.authorizes(request) {
			continue
		}
		withdrew = true
		if request.IsReplacement {
			if err := filing.ReadyReplacement(request.RequestID); err != nil {
				return false, false, err
			}
			readied = true
		}
	}
	if withdrew {
		if err := filing.Withdraw(incoming.MessageID); err != nil {
			return false, false, err
		}
	}
	return withdrew, readied, filing.ClearPendingForTarget(incoming.MessageID)
}

func applyCancel(filing *metadata.Filing, active intakeState, incoming article.Parsed, arrived time.Time) (stored, withdrewCurrent bool, err error) {
	id := controlCancelTarget(incoming.Headers)
	if id == "" {
		return false, false, nil
	}
	policy, err := groups.Compile(active.withdrawal.Groups)
	if err != nil || !policy.MatchAny(incoming.Newsgroups) {
		return false, false, err
	}
	request := metadata.PendingWithdrawal{
		RequestID: incoming.MessageID,
		TargetID:  id,
		Groups:    incoming.Newsgroups,
		CancelKey: strings.Join(incoming.Headers.Values("Cancel-Key"), " "),
		Deadline:  arrived.Add(active.withdrawal.PendingWindow),
	}
	target, err := lookupWithdrawalTarget(filing, active.storage, id)
	if err != nil {
		return false, false, err
	}
	if target.state == withdrawalUnknown {
		added, err := filing.PutPending(request)
		return added, false, err
	}
	if target.authorizes(request) {
		return false, id == incoming.MessageID, filing.Withdraw(id)
	}
	return false, false, nil
}

func (a *articleAdmission) watchWithdrawals(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			now := a.now()
			deadline, err := a.nextWithdrawalDeadline(ctx, now)
			promoteErr := a.promoteReadyReplacements(ctx)
			err = errors.Join(err, promoteErr)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Warn("process pending withdrawals", "error", err)
				retry := now.Add(time.Second)
				if deadline.IsZero() || retry.Before(deadline) {
					deadline = retry
				}
			}

			var timer *time.Timer
			var due <-chan time.Time
			if !deadline.IsZero() {
				timer = time.NewTimer(deadline.Sub(a.now()))
				due = timer.C
			}
			select {
			case <-ctx.Done():
			case <-a.withdrawalChanged:
			case <-due:
			}
			if timer != nil {
				timer.Stop()
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (a *articleAdmission) nextWithdrawalDeadline(ctx context.Context, now time.Time) (time.Time, error) {
	for {
		n, err := a.history.DropExpiredWithdrawals(ctx, now, expiryBatch)
		if err != nil {
			return time.Time{}, err
		}
		if n < expiryBatch {
			return a.history.NextWithdrawalDeadline(ctx)
		}
	}
}
