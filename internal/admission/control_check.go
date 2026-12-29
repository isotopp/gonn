package admission

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"gonn/internal/article"
	"gonn/internal/controlkeys"
	"gonn/internal/counters"
	"gonn/internal/pgpcontrol"
)

// ControlChecker checks the signature of a group control message against the
// keys of the site: controlkeys.Checker implements it. It must end in
// reasonable time by itself, since the reply to the peer waits for it, and is
// called from many goroutines.
type ControlChecker interface {
	Check(ctx context.Context, article []byte, names controlkeys.Names) controlkeys.Verdict
	// Again judges a good signature that was found before by the keys of this
	// checker. It takes no time.
	Again(verdict controlkeys.Verdict, names controlkeys.Names) controlkeys.Verdict
	// CanCover reports whether a message about names can be genuine by the keys
	// of this checker. It takes no time.
	CanCover(names controlkeys.Names) bool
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

const (
	// checksAtOnce is how many checks run at a time, and so how many processes
	// of the program there are. Two get through some hundred messages a second,
	// far more than there are, and leave the other processors to the articles.
	checksAtOnce = 2
	// checksWaiting is how many more may wait for their turn. A session has one
	// message here at a time (Transfer.Apart), so it takes many sessions to fill
	// the queue. If the program hangs, the last one waits for five times its
	// time limit.
	checksWaiting = 8
)

// errChecksBusy is the error for a message that finds the queue full.
var errChecksBusy = errors.New("too many control messages wait for the check of their signature")

// checkQueue bounds the checks of signatures.
type checkQueue struct {
	places chan struct{} // Held by the checks that run or wait.
	turns  chan struct{} // Held by those that run.
}

func newCheckQueue() checkQueue {
	return checkQueue{places: make(chan struct{}, checksAtOnce+checksWaiting), turns: make(chan struct{}, checksAtOnce)}
}

// enter waits for a turn, and returns what ends it. It fails at once if the
// queue is full, and if ctx ends before the turn begins.
func (q checkQueue) enter(ctx context.Context) (leave func(), err error) {
	select {
	case q.places <- struct{}{}:
	default:
		return nil, errChecksBusy
	}
	select {
	case q.turns <- struct{}{}:
	case <-ctx.Done():
		<-q.places
		return nil, ctx.Err()
	}
	leave = func() { <-q.turns; <-q.places }
	if err := ctx.Err(); err != nil {
		leave()
		return nil, err
	}
	return leave, nil
}

// signed reports whether an article has a signature to check. Without one, a
// check does not run the program.
func signed(parsed article.Parsed) bool {
	return parsed.Headers.Get("X-PGP-Sig") != ""
}

// checkControl checks the signature of a group control message that is about
// names, and counts what it finds. All checks go through here. One of a signed
// message runs inside apart (Transfer.Apart) and waits for its turn. The error
// is errNoControlChecker, errChecksBusy or that of ctx, which ends the wait but
// not a check that runs: that has a time limit of its own. The caller holds no lock, as
// this can take several times that limit.
func (a *Service) checkControl(ctx context.Context, apart func(check func()), parsed article.Parsed, raw []byte, names controlkeys.Names) (verdict controlkeys.Verdict, err error) {
	checker := a.currentControlChecks().Checker
	if checker == nil {
		return controlkeys.Verdict{}, errNoControlChecker
	}
	check := func() { verdict = checker.Check(context.WithoutCancel(ctx), raw, names) }
	if !signed(parsed) {
		check()
	} else {
		if apart == nil {
			apart = func(check func()) { check() }
		}
		apart(func() {
			var leave func()
			if leave, err = a.checks.enter(ctx); err != nil {
				return
			}
			defer leave()
			check()
		})
	}
	if errors.Is(err, errChecksBusy) {
		a.inbound.ControlQueueFull()
		a.warnUnchecked(parsed.MessageID, err.Error())
	}
	if err != nil {
		return controlkeys.Verdict{}, err
	}
	a.inbound.ControlChecked(verdict.State())
	return verdict, nil
}

// warnUnchecked logs, at most once a minute, that a message was not checked
// although gonn can check: a flood must not fill the log.
func (a *Service) warnUnchecked(id, reason string) {
	now := a.now()
	a.mu.Lock()
	due := a.uncheckedWarned.IsZero() || now.Sub(a.uncheckedWarned) >= time.Minute
	if due {
		a.uncheckedWarned = now
	}
	a.mu.Unlock()
	if due {
		slog.Warn("signatures of control messages cannot be checked at the moment", "message-id", id, "reason", reason)
	}
}

// checkAgain judges a genuine message by the keys as they are now, as they may
// have changed while the program ran. The caller holds groupsMu.
func (a *Service) checkAgain(verdict controlkeys.Verdict, names controlkeys.Names) controlkeys.Verdict {
	checker := a.currentControlChecks().Checker
	if checker == nil {
		return controlkeys.Verdict{Result: pgpcontrol.Result{Reason: errNoControlChecker.Error()}}
	}
	return checker.Again(verdict, names)
}

// describe fills in whether messages can be checked.
func (c ControlChecks) describe(into *counters.ControlChecks) {
	into.Ready, into.GnuPG = c.Err == nil, c.GnuPG
	if c.Err != nil {
		into.Reason = c.Err.Error()
	}
}
