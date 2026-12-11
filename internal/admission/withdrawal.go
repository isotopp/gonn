package admission

import (
	"errors"
	"log/slog"
	"strings"

	"gonn/internal/article"
	"gonn/internal/metadata"
	"gonn/internal/spool"
	"gonn/internal/storage"
	"gonn/internal/withdrawal"
)

func withdrawalTarget(incoming article.Parsed) string {
	if len(incoming.Headers.Values("Supersedes")) != 0 {
		return strings.TrimSpace(incoming.Headers.Get("Supersedes"))
	}
	return withdrawal.CancelTarget(incoming.Headers.Get("Control"))
}

// applyWithdrawal evaluates local withdrawal within the incoming article's
// filing transaction. A target with unavailable headers cannot be withdrawn.
func applyWithdrawal(filing *metadata.Filing, active storage.Snapshot, incoming article.Parsed) error {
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
	for _, buffer := range active.Buffers {
		if buffer.ID() != token.BufferID {
			continue
		}
		raw, err := buffer.Read(token)
		if errors.Is(err, spool.ErrUnavailable) {
			return nil
		}
		if err != nil {
			slog.Warn("read withdrawal target", "message_id", id, "error", err)
			return nil
		}
		target, err := article.Parse(raw)
		if err != nil {
			slog.Warn("parse withdrawal target", "message_id", id, "error", err)
			return nil
		}
		locks := target.Headers.Values("Cancel-Lock")
		keys := incoming.Headers.Values("Cancel-Key")
		if len(locks) == 0 || withdrawal.Matches(strings.Join(keys, " "), strings.Join(locks, " ")) {
			return filing.Withdraw(id)
		}
		return nil
	}
	return nil
}
