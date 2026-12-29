package main

import (
	"context"
	"log/slog"
	"time"

	"gonn/internal/admission"
	"gonn/internal/controlkeys"
	"gonn/internal/pgpcontrol"
)

// controlCheckLimit is how long GnuPG may take for one check, and for all the
// questions of askGnuPG together. A check takes a few milliseconds. The reply to
// the peer waits for it, and a command that changes the keys or the program
// waits for the questions, which must end within control.Timeout.
const controlCheckLimit = 3 * time.Second

// controlCheckRetry is how often GnuPG is asked again while it does not work.
const controlCheckRetry = time.Minute

// controlChecks is what the daemon knows of the check of signatures.
type controlChecks struct {
	// checker has the keys and the program now set.
	checker controlkeys.Checker
	// version is that of GnuPG, and ready is whether it worked, both when it
	// was last asked. due is whether it must be asked again, and round counts
	// the checkers, so that a late answer about an old one is dropped.
	version    string
	ready, due bool
	round      int
	// answer is what was last logged.
	answer string
	// keys is what GnuPG said of the keys.
	keys controlkeys.KeyStates
}

// retryControlChecks asks GnuPG again if it did not work when it was last asked.
// It may only have been slow, or somebody has installed it since. Until it
// works, genuine messages for new groups are rejected. The caller does not hold
// the daemon's mutex.
func (s *daemon) retryControlChecks(ctx context.Context) {
	s.mu.Lock()
	s.checks.due = s.checks.due || !s.checks.ready
	s.mu.Unlock()
	s.askGnuPG(ctx)
}

// renewControlChecks requires the daemon's mutex, or runs before the daemon
// serves. It hands admission a checker for the signatures of group control
// messages, with the keys and the program now set. The caller must see to it
// that askGnuPG runs once the mutex is free, as handle does. Until then the
// program counts as good: a check that cannot run puts the message off, where a
// program known to be missing has it rejected.
func (s *daemon) renewControlChecks() {
	path := s.cfg.Controls.Program(s.site)
	if path != s.checks.checker.Program.Path {
		s.checks.version = ""
	}
	s.checks.checker = controlkeys.Checker{
		Program: pgpcontrol.Program{Path: path, TimeLimit: controlCheckLimit},
		Site:    s.site, Keys: s.controlKeys,
	}
	s.checks.due = true
	s.checks.round++
	s.admission.PublishControlChecks(admission.ControlChecks{Checker: s.checks.checker, GnuPG: s.checks.version, Err: s.checks.checker.Usable(), Keys: s.checks.checker.Keys})
}

// askGnuPG asks the program whether it works and what it says of the keys, if
// that is due. gonn stats, the metrics and the list of keys show the answer
// until the next time. It is logged at the start and when it differs from the
// last. The caller does not hold the daemon's mutex, so a program that hangs
// holds up nobody else. The end of ctx, when the daemon stops, ends it.
func (s *daemon) askGnuPG(ctx context.Context) {
	s.mu.Lock()
	checker, due, round := s.checks.checker, s.checks.due, s.checks.round
	s.checks.due = false
	s.mu.Unlock()
	if !due {
		return
	}
	asked, cancel := context.WithTimeout(ctx, controlCheckLimit)
	defer cancel()
	version, err := checker.Ready(asked)
	var keys controlkeys.KeyStates
	if err == nil {
		var listErr error
		if keys, listErr = checker.KeyStates(asked); listErr != nil && ctx.Err() == nil {
			slog.Warn("whether control message keys are revoked or expired is not known", "reason", listErr)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || round != s.checks.round {
		return
	}
	s.admission.PublishControlChecks(admission.ControlChecks{Checker: checker, GnuPG: version, Err: err, Keys: checker.Keys})
	s.checks.version, s.checks.ready, s.checks.keys = version, err == nil, keys
	answer := "GnuPG " + version
	if err != nil {
		answer = err.Error()
	}
	if answer == s.checks.answer {
		return
	}
	s.checks.answer = answer
	switch {
	case err == nil:
		slog.Info("signatures of control messages are checked", "gnupg", version)
	case checker.Program.Path == "":
		slog.Info("signatures of control messages are not checked", "reason", err)
	default:
		slog.Warn("signatures of control messages are not checked", "reason", err)
	}
}
