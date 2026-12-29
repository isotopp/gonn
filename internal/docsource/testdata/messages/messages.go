// Package messages logs in the ways that docsource has to follow.
package messages

import (
	"context"
	"log/slog"
)

func Log(ctx context.Context, name string, many bool, err error) {
	slog.Info("plain", "name", name)
	slog.ErrorContext(ctx, "made of "+name, slog.Int("count", 1), slog.Group("of", "error", err))

	level, text := slog.LevelInfo, "few"
	if many {
		level, text = slog.LevelWarn, "many"
	}
	slog.Log(ctx, level, text)

	warn("through a helper", "error", err)
	warn("through a helper again")

	logger := slog.With("peer", name)
	fields := []any{"first", 1}
	if many {
		fields = append(fields, "second", 2)
	}
	logger.Warn("with a logger", fields...)
}

func warn(text string, fields ...any) {
	slog.Warn(text, append(fields, "helper", true)...)
}
