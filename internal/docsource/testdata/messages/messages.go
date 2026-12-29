// Package messages keeps the rule for log calls.
package messages

import (
	"context"
	"log/slog"
)

const setting = "a.setting"

func Log(ctx context.Context, name string, bad bool, err error, more []any) {
	slog.Info("set "+setting, "name", name)
	slog.ErrorContext(ctx, "in a group", "error", err, describe(bad))
	slog.Log(ctx, level(bad), "at a level")
	slog.Default().Warn("listed", more...)

	log := slog.With("peer", name)
	log.Warn("with a logger", "first", 1)
}

func level(bad bool) slog.Level {
	if bad {
		return slog.LevelWarn
	}
	return slog.LevelDebug
}

func describe(bad bool) slog.Attr {
	if bad {
		return slog.Group("", "scope", 1)
	}
	return slog.Group("", "group", 2)
}
