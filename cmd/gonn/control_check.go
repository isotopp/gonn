package main

import (
	"context"
	"log/slog"
	"time"

	"gonn/internal/admission"
	"gonn/internal/controlkeys"
	"gonn/internal/pgpcontrol"
)

// controlCheckLimit is how long GnuPG may take for one check, and for the
// question whether it works. A check takes a few milliseconds. The reply to the
// peer waits for it, and a command that changes the keys or the settings must
// be done within control.Timeout.
const controlCheckLimit = 3 * time.Second

// controlCheckRetry is how often GnuPG is asked again while it does not work.
const controlCheckRetry = time.Minute

// retryControlChecks calls renewControlChecks if nothing could be checked when
// it was last called. GnuPG may only have been slow, or somebody has installed it
// since. Until it works, genuine messages for new groups are rejected.
func (s *daemon) retryControlChecks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.controlChecksReady {
		s.renewControlChecks()
	}
}

// renewControlChecks requires the daemon's mutex, or runs before the daemon
// serves. It hands admission a checker for the signatures of group control
// messages, with the keys and the program now set. It asks the program once
// whether it works; gonn stats and the metrics show that answer until the next
// call. The answer is logged at the start and when it differs from the last.
func (s *daemon) renewControlChecks() {
	checker := controlkeys.Checker{
		Program: pgpcontrol.Program{Path: s.cfg.Controls.Program(s.site), TimeLimit: controlCheckLimit},
		Site:    s.site, Keys: s.controlKeys,
	}
	version, err := checker.Ready(context.Background())
	s.admission.PublishControlChecks(admission.ControlChecks{Checker: checker, GnuPG: version, Err: err})
	s.controlChecksReady = err == nil
	answer := "GnuPG " + version
	if err != nil {
		answer = err.Error()
	}
	if answer == s.controlCheckAnswer {
		return
	}
	s.controlCheckAnswer = answer
	switch {
	case err == nil:
		slog.Info("signatures of control messages are checked", "gnupg", version)
	case checker.Program.Path == "":
		slog.Info("signatures of control messages are not checked", "reason", err)
	default:
		slog.Warn("signatures of control messages are not checked", "reason", err)
	}
}
