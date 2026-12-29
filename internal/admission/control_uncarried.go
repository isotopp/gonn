package admission

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"gonn/internal/article"
	"gonn/internal/controlkeys"
	"gonn/internal/groups"
	"gonn/internal/pgpcontrol"
	"gonn/internal/storage"
)

// ErrCheckLater is in the error of a transfer that is deferred because the
// signature of a control message cannot be checked at the moment. Admission
// logs that itself, now and then.
var ErrCheckLater = errors.New("the signature cannot be checked now")

const (
	// checkRetries is for how long a peer is asked to send a message again
	// whose check fails for a reason that is not the message's. A deferral ends
	// a streaming connection, so a stranger can use such a time to cut off every
	// peer that has the message. It is long enough to replace the program, and
	// for more than one peer to come back.
	checkRetries = 5 * time.Minute
	// maxCheckFailed bounds the messages remembered for that.
	maxCheckFailed = 1000
)

// uncarried is what checkUncarried finds in an article that names no carried
// group. At most one field is set. Without any, or with newgroup, the article is
// one for fileUnknown.
type uncarried struct {
	// genuine is a genuine message, which is filed and applied.
	genuine *checkedControl
	// newgroup is one that is not genuine and not forged, for the review list.
	newgroup *checkedControl
	// later is why the article is deferred.
	later error
}

// checkUncarried looks for a group control message in an article that names no
// carried group: most hierarchies announce a new group in that group alone. The article has passed
// every check that does not depend on its groups, and its Message-ID is
// reserved, so a message is checked once however many peers offer it.
//
// Anyone can send such messages, so the program runs only for one that would
// be filed if it is genuine: it has a signature, a key that is on is good for
// all its names, and there is a buffer that can hold it. A forged one leaves a
// line at DEBUG.
//
// A rejection is final, and would lose a genuine message for good. So the
// article is deferred if too many others wait for their check, for checkRetries
// if the program cannot run, and once if it did not get to its end: that may be
// the fault of a busy machine, but also of the message. If gonn knows that it
// can check nothing, the article is rejected.
func (a *Service) checkUncarried(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte, active storage.Snapshot) uncarried {
	group, isControl := groups.ControlGroup(controlCommand(parsed))
	if !isControl || !signed(parsed) && group != "control.newgroup" {
		return uncarried{}
	}
	// A stranger's mistakes are not worth a line in the log.
	checked, ok := a.readCoveredControl(slog.New(slog.DiscardHandler), parsed, raw)
	if !ok {
		return uncarried{}
	}
	notGenuine := func(verdict controlkeys.Verdict) uncarried {
		if verdict.State() == controlkeys.BadSignature {
			slog.Debug("group control message with a bad signature for a group that is not carried, not listed", "message-id", parsed.MessageID,
				"peer", transfer.Peer, "reason", verdict.Reason)
			return uncarried{}
		}
		if checked.control.Kind != "newgroup" {
			return uncarried{} // It would change nothing.
		}
		checked.verdict, checked.checked, checked.uncarried = verdict, true, true
		return uncarried{newgroup: &checked}
	}
	checks := a.currentControlChecks()
	unchecked := func(reason string) uncarried {
		return notGenuine(controlkeys.Verdict{Result: pgpcontrol.Result{Reason: reason}})
	}
	if checks.Checker == nil {
		return unchecked(errNoControlChecker.Error())
	}
	if verdict, final := checks.Checker.Look(raw); final {
		if signed(parsed) && checks.Checker.CanCover(checked.names) {
			a.inbound.ControlChecked(verdict.State()) // As checkControl does.
		}
		return notGenuine(verdict)
	}
	if checks.Err != nil {
		return unchecked(checks.Err.Error())
	}
	if !checks.Checker.CanCover(checked.names) {
		return unchecked("no key that is on is for this group")
	}
	destination, found := groups.SelectControlDestination(active.Rules, group, parsed.Newsgroups)
	if found && destination != "trash" && !active.Fits(destination, len(raw)) {
		return unchecked("the article is too large for its buffer")
	}

	verdict, err := a.checkControl(ctx, transfer.Apart, parsed, raw, checked.names)
	switch {
	case errors.Is(err, errNoControlChecker):
		return uncarried{}
	case err != nil:
		return uncarried{later: fmt.Errorf("%w: %w", ErrCheckLater, err)}
	case verdict.Temporary && a.retryCheck(parsed.MessageID, checkRetries), verdict.Unfinished && a.retryCheck(parsed.MessageID, 0):
		a.warnUnchecked(parsed.MessageID, verdict.Reason)
		return uncarried{later: fmt.Errorf("%w: %s", ErrCheckLater, verdict.Reason)}
	case !verdict.Genuine():
		return notGenuine(verdict)
	}
	// Once more, for the log: a genuine message may have mistakes too.
	checked, _ = a.readCoveredControl(slog.Default(), parsed, raw)
	checked.verdict, checked.checked, checked.uncarried = verdict, true, true
	return uncarried{genuine: &checked}
}

// retryCheck reports whether a message whose check failed is to be sent again:
// after the first failure, and until the time within has passed since. Without
// an end, peers would send the message forever if the program always fails.
func (a *Service) retryCheck(id string, within time.Duration) bool {
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if first, seen := a.checkFailed[id]; seen {
		return now.Sub(first) < within
	}
	if len(a.checkFailed) >= maxCheckFailed {
		maps.DeleteFunc(a.checkFailed, func(_ string, first time.Time) bool { return now.Sub(first) >= checkRetries })
	}
	if len(a.checkFailed) >= maxCheckFailed {
		return false
	}
	a.checkFailed[id] = now
	return true
}
