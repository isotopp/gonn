package admission

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/withdrawal"
)

// OwnsPost reports whether the account may still withdraw an article as its
// own post. FilePost checks the same for the withdrawal itself.
func (a *Service) OwnsPost(ctx context.Context, messageID, accountID string) (bool, error) {
	_, owned, err := a.history.OwnedPostKey(ctx, messageID, accountID, a.now())
	return owned, err
}

func withdrawalTarget(incoming article.Parsed) string {
	if len(incoming.Headers.Values("Supersedes")) != 0 {
		return strings.TrimSpace(incoming.Headers.Get("Supersedes"))
	}
	return withdrawal.CancelTarget(incoming.Headers.Get("Control"))
}

// applyWithdrawal evaluates local withdrawal within the incoming article's
// filing transaction. A target with unavailable headers cannot be withdrawn. An
// incoming article in junk withdraws only what is in junk too: for the rest of
// the site it counts as rejected. A dropped one withdraws nothing. An article
// without a lock can be withdrawn by anybody, unless StrictCancels is set. own is the own
// group that the incoming article is in, or empty.
func applyWithdrawal(filing articles.Filing, active State, incoming article.Parsed, own string) error {
	if own == groups.Spam {
		return nil
	}
	id := withdrawalTarget(incoming)
	if !article.ValidMessageID(id) || id == incoming.MessageID {
		return nil
	}
	token, err := filing.Token(id)
	if errors.Is(err, spool.ErrUnavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	for name, buffer := range active.Storage.Buffers {
		if buffer.ID() != token.BufferID {
			continue
		}
		if own != "" && !active.Storage.HoldsOnly(name, own) {
			return nil
		}
		raw, err := buffer.Read(token)
		if errors.Is(err, spool.ErrUnavailable) {
			return nil
		}
		if err != nil {
			slog.Warn("read withdrawal target", "message-id", id, "error", err)
			return nil
		}
		target, err := article.Parse(raw)
		if err != nil {
			slog.Warn("parse withdrawal target", "message-id", id, "error", err)
			return nil
		}
		locks := target.Headers.Values("Cancel-Lock")
		keys := incoming.Headers.Values("Cancel-Key")
		if len(locks) == 0 && active.Articles.StrictCancels {
			return nil
		}
		if len(locks) == 0 || withdrawal.Matches(keys, locks) {
			return filing.Withdraw(id)
		}
		return nil
	}
	return nil
}
