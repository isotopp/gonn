package main

import (
	"log/slog"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/controlkeys"
)

// renewControlChecks requires the daemon's mutex, or runs before the daemon
// serves. It hands admission a checker for the signatures of group control
// messages, with the keys and the setting now in use. Whether messages are
// checked is logged at the start and when it changes.
func (s *daemon) renewControlChecks() {
	checker := controlkeys.NewChecker(s.cfg.Controls.CheckSignatures, s.controlKeys)
	err := checker.Ready()
	s.admission.PublishControlChecks(admission.ControlChecks{Checker: checker, Err: err, Keys: s.controlKeys})
	answer := "checked"
	if err != nil {
		answer = err.Error()
	}
	if answer == s.controlChecks {
		return
	}
	s.controlChecks = answer
	switch {
	case err == nil:
		slog.Info("signatures of control messages are checked")
	case !s.cfg.Controls.CheckSignatures:
		slog.Info("signatures of control messages are not checked", "reason", err)
	default:
		slog.Warn("signatures of control messages are not checked", "reason", err)
	}
}
