// Package badmessages breaks the rule for log calls in each line with a want.
package badmessages

import (
	"log"
	"log/slog"
)

type speaker interface{ Warn(string, ...any) }

type holder struct {
	log    *slog.Logger
	report func(...any)
}

type embedded struct{ *slog.Logger }

func Log(text string, some []any, on speaker, kept *slog.Logger, at slog.Level) {
	warn := slog.Warn // want as a value
	warn("x")
	helper(slog.Warn)                                             // want as a value
	(*slog.Logger).Warn(kept, "x")                                // want write it where it logs
	on.Warn("x")                                                  // want behind an interface
	slog.Info(text)                                               // want the text
	slog.Info("fields", some...)                                  // want the fields
	slog.Info("a name", text, 1)                                  // want the fields
	slog.Info("nested", wrap(wrap("a", 1), 2)...)                 // want the fields
	slog.Info("naked", naked())                                   // want the fields
	slog.Info("attr", slog.String("a", "b"))                      // want slog.String
	slog.Log(nil, at, "level")                                    // want the level
	log.Print("x")                                                // want package log
	slog.SetDefault(kept)                                         // want slog.SetDefault
	_ = holder{log: slog.With("a", 1)}                            // want a logger with fields
	_ = embedded{slog.With("a", 1)}                               // want a logger with fields
	_ = holder{report: func(f ...any) { slog.Info("lit", f...) }} // want the fields
	with := slog.With("a", 1)
	_ = holder{log: with} // want a logger with fields
	args := []any{"a", 1}
	args[0] = "b"
	slog.Info("element", args...) // want the fields
	slog.Info("listed twice", some...)
	slog.Info("listed twice", some...)
}

func helper(func(string, ...any)) {}

func wrap(args ...any) []any { return args }

func naked() (attr slog.Attr) {
	return
}
