// Package unknown logs in ways that docsource cannot follow.
package unknown

import (
	"log"
	"log/slog"
)

func Log(text string, fields map[string][]any) {
	slog.Info(text)
	slog.Info("fields", fields["some"]...)
	log.Print("without a level")
	slog.SetLogLoggerLevel(slog.LevelDebug)
}
