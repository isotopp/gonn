package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"gonn/internal/article"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/spool"
)

var errSupersedeDenied = errors.New("supersede is not authorized")

func (a *articleAdmission) acceptSupersede(ctx context.Context, active intakeState, incoming admittedArticle) (transferDisposition, error) {
	parsed := incoming.parsed
	targetID := strings.TrimSpace(parsed.Headers.Get("Supersedes"))
	if !article.ValidMessageID(targetID) || targetID == parsed.MessageID {
		return transferRejected, errors.New("invalid Supersedes target")
	}
	policy, err := groups.Compile(active.withdrawal.Groups)
	if err != nil {
		return transferDeferred, err
	}
	if !policy.MatchAny(parsed.Newsgroups) {
		return transferRejected, errSupersedeDenied
	}
	if incoming.destination != "trash" {
		buffer := active.storage.buffers[incoming.destination]
		if buffer == nil {
			return transferDeferred, errors.New("article storage destination is unavailable")
		}
		if !buffer.Fits(len(incoming.raw)) {
			return transferRejected, spool.ErrRecordDoesNotFit
		}
	}

	request := metadata.PendingWithdrawal{
		RequestID: parsed.MessageID,
		TargetID:  targetID,
		Groups:    parsed.Newsgroups,
		CancelKey: strings.Join(parsed.Headers.Values("Cancel-Key"), " "),
		Deadline:  incoming.arrived.Add(active.withdrawal.PendingWindow),
	}
	held := metadata.HeldReplacement{
		RequestID: parsed.MessageID, Source: incoming.source, ArrivedAt: incoming.arrived,
		FiledGroups: incoming.filed, Destination: incoming.destination, Raw: incoming.raw,
	}
	var ready bool
	err = a.history.WithFiling(ctx, func(filing *metadata.Filing) error {
		if err := filing.HoldReplacement(request, held); err != nil {
			return err
		}
		target, err := lookupWithdrawalTarget(filing, active.storage, targetID)
		if err != nil || target.state == withdrawalUnknown {
			return err
		}
		if target.state == withdrawalPresent {
			if !target.authorizes(request) {
				return errSupersedeDenied
			}
			if err := filing.Withdraw(targetID); err != nil {
				return err
			}
		}
		ready = true
		return filing.ReadyReplacement(parsed.MessageID)
	})
	if errors.Is(err, errSupersedeDenied) {
		return transferRejected, err
	}
	result, err := filingResult(err)
	if result == transferAccepted {
		if ready {
			a.releaseReplacements(ctx)
		} else {
			a.notifyWithdrawalWork()
		}
	}
	return result, err
}

func (a *articleAdmission) notifyWithdrawalWork() {
	select {
	case a.withdrawalChanged <- struct{}{}:
	default:
	}
}

func (a *articleAdmission) releaseReplacements(ctx context.Context) {
	if err := a.promoteReadyReplacements(ctx); err != nil {
		// The authorization and raw article are already durable. The
		// background worker can retry publication after this transfer ends.
		slog.Warn("publish authorized replacements", "error", err)
		a.notifyWithdrawalWork()
	}
}

func (a *articleAdmission) promoteReadyReplacements(ctx context.Context) error {
	a.promotionMu.Lock()
	defer a.promotionMu.Unlock()

	var errs []error
	var after string
	for ctx.Err() == nil {
		ready, err := a.history.ReadyReplacements(ctx, after, 1)
		if err != nil {
			return errors.Join(errors.Join(errs...), err)
		}
		if len(ready) == 0 {
			return errors.Join(errs...)
		}
		held := ready[0]
		after = held.RequestID
		readied, err := a.promoteReplacement(ctx, held)
		if err != nil {
			errs = append(errs, fmt.Errorf("replacement %s: %w", held.RequestID, err))
		} else if readied {
			// A published replacement can itself resolve earlier IDs.
			after = ""
		}
	}
	return errors.Join(errors.Join(errs...), ctx.Err())
}

func (a *articleAdmission) promoteReplacement(ctx context.Context, held metadata.HeldReplacement) (bool, error) {
	parsed, err := article.Parse(held.Raw)
	if err != nil {
		return false, err
	}
	if parsed.MessageID != held.RequestID {
		return false, errors.New("held replacement Message-ID differs from request ID")
	}
	active := a.state()
	destination := held.Destination
	if destination != "trash" {
		isWritable := false
		for _, buffer := range active.storage.config.Buffers {
			if buffer.Name == destination && !buffer.Retired {
				isWritable = true
				break
			}
		}
		if !isWritable {
			var found bool
			destination, found = groups.SelectStorageDestination(active.storage.rules, parsed.Newsgroups)
			if !found {
				return false, errors.New("replacement storage has no matching rule")
			}
		}
	}
	incoming := admittedArticle{
		source: held.Source, parsed: parsed, raw: held.Raw, arrived: held.ArrivedAt,
		filed: held.FiledGroups, destination: destination,
	}
	result, readied, err := a.publishArticle(ctx, active, incoming, a.now(), true)
	if result == transferAccepted {
		return readied, nil
	}
	return false, err
}
