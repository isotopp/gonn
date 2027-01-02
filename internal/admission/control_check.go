package admission

import (
	"errors"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// ControlChecker checks the signature of a group control message against the
// keys of the site: controlkeys.Checker implements it. It is called from many
// goroutines, and the reply to the peer waits for it.
type ControlChecker interface {
	Check(article []byte, names controlkeys.Names) controlkeys.Verdict
	// Again judges a good signature that was found before by the keys of this
	// checker.
	Again(verdict controlkeys.Verdict, names controlkeys.Names) controlkeys.Verdict
	// CanCover reports whether a message about names can be genuine by the keys
	// of this checker.
	CanCover(names controlkeys.Names) bool
}

// ControlChecks is how the Service checks group control messages.
type ControlChecks struct {
	// Checker checks them. Without one, they are listed as not checked.
	Checker ControlChecker
	// Err is why no message can be found genuine, or nil
	// (controlkeys.Checker.Ready).
	Err error
	// Keys are the keys of the site. Those that are on say for which groups
	// there are signed lists (ListUnknownGroups).
	Keys controlkeys.Set
}

// errNoControlChecker is the reason before the first PublishControlChecks.
var errNoControlChecker = errors.New("the check of signatures is not set up")

// PublishControlChecks replaces how group control messages are checked. The
// daemon calls it at start and when the keys or the setting may have changed.
// A check that runs ends with the old checker, but its message takes effect only
// if it is genuine by the new one too. So once this returns, no message takes
// effect by a key that is now off: the groups lock waits for one that does.
func (a *Service) PublishControlChecks(checks ControlChecks) {
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.controlChecks = checks
}

func (a *Service) currentControlChecks() ControlChecks {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.controlChecks
}

// signed reports whether an article has a signature to check.
func signed(parsed article.Parsed) bool {
	return parsed.Headers.Get("X-PGP-Sig") != ""
}

// checkControl checks the signature of a group control message that is about
// names, and counts what it finds. ok is false if there is no checker yet. The
// caller holds no lock.
func (a *Service) checkControl(raw []byte, names controlkeys.Names) (verdict controlkeys.Verdict, ok bool) {
	checker := a.currentControlChecks().Checker
	if checker == nil {
		return controlkeys.Verdict{}, false
	}
	verdict = checker.Check(raw, names)
	a.inbound.ControlChecked(verdict.State())
	return verdict, true
}

// checkAgain judges a genuine message by the keys as they are now, as they may
// have changed since its check. The caller holds groupsMu.
func (a *Service) checkAgain(verdict controlkeys.Verdict, names controlkeys.Names) controlkeys.Verdict {
	checker := a.currentControlChecks().Checker
	if checker == nil {
		return controlkeys.Verdict{Result: pgpcontrol.Result{Reason: errNoControlChecker.Error()}}
	}
	return checker.Again(verdict, names)
}

// describe fills in whether messages can be checked.
func (c ControlChecks) describe(into *counters.ControlChecks) {
	into.Ready = c.Err == nil
	if c.Err != nil {
		into.Reason = c.Err.Error()
	}
}
