package admission

import (
	"context"
	"errors"

	"gonn/internal/controlkeys"
	"gonn/internal/counters"
)

// ControlChecker checks the signature of a group control message against the
// keys of the site: controlkeys.Checker implements it. It must end in
// reasonable time by itself, since the reply to the peer waits for it, and is
// called from many goroutines.
type ControlChecker interface {
	Check(ctx context.Context, article []byte, names controlkeys.Names) controlkeys.Verdict
}

// ControlChecks is how the Service checks group control messages.
type ControlChecks struct {
	// Checker checks them. Without one, they are listed as not checked.
	Checker ControlChecker
	// GnuPG is the version of the program, and Err why no message can be found
	// genuine: the answer of controlkeys.Checker.Ready when Checker was made.
	// Messages are checked in either case.
	GnuPG string
	Err   error
}

// errNoControlChecker is the reason before the first PublishControlChecks.
var errNoControlChecker = errors.New("the check of signatures is not set up")

// PublishControlChecks replaces how group control messages are checked. The
// daemon calls it at start and when the keys or the program may have changed.
// A check that runs ends with the old checker.
func (a *Service) PublishControlChecks(checks ControlChecks) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.controlChecks = checks
}

func (a *Service) currentControlChecks() ControlChecks {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.controlChecks
}

// checkControl checks the signature of a group control message that is about
// names, and counts what it finds. checked is false if there is no checker.
// All checks go through here. The caller holds no lock, as it can take as long
// as the program may run.
func (a *Service) checkControl(ctx context.Context, raw []byte, names controlkeys.Names) (verdict controlkeys.Verdict, checked bool) {
	checker := a.currentControlChecks().Checker
	if checker == nil {
		return controlkeys.Verdict{}, false
	}
	verdict = checker.Check(ctx, raw, names)
	a.inbound.ControlChecked(verdict.State())
	return verdict, true
}

// describe fills in whether messages can be checked.
func (c ControlChecks) describe(into *counters.ControlChecks) {
	into.Ready, into.GnuPG = c.Err == nil, c.GnuPG
	if c.Err != nil {
		into.Reason = c.Err.Error()
	}
}
