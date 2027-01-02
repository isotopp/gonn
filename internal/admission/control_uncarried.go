package admission

import (
	"log/slog"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/pgpcontrol"
	"github.com/isotopp/gonn/internal/storage"
)

// uncarried is what checkUncarried finds in an article that names no carried
// group. At most one field is set. Without any, or with newgroup, the article is
// one for fileUnknown.
type uncarried struct {
	// genuine is a genuine message, which is filed and applied.
	genuine *checkedControl
	// newgroup is one that is not genuine and not forged, for the review list.
	newgroup *checkedControl
}

// checkUncarried looks for a group control message in an article that names no
// carried group: most hierarchies announce a new group in that group alone. The article has passed
// every check that does not depend on its groups, and its Message-ID is
// reserved, so a message is checked once however many peers offer it.
//
// Anyone can send such messages, so a signature is checked only if the message
// would be filed if it is genuine: a key that is on is good for all its names,
// and there is a buffer that can hold it. A forged one leaves a line at DEBUG.
func (a *Service) checkUncarried(transfer Transfer, parsed article.Parsed, raw []byte, active storage.Snapshot) uncarried {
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
	switch {
	case !signed(parsed):
		return notGenuine(controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Unsigned}})
	case checks.Err != nil:
		return unchecked(checks.Err.Error())
	case checks.Checker == nil:
		return unchecked("gonn has just started")
	case !checks.Checker.CanCover(checked.names):
		return unchecked("no key that is on is for this group")
	}
	destination, found := groups.SelectControlDestination(active.Rules, group, parsed.Newsgroups)
	if found && destination != "trash" && !active.Fits(destination, len(raw)) {
		return unchecked("the article is too large for its buffer")
	}

	verdict, ok := a.checkControl(raw, checked.names)
	if !ok {
		return uncarried{}
	}
	if !verdict.Genuine() {
		return notGenuine(verdict)
	}
	// Once more, for the log: a genuine message may have mistakes too.
	checked, _ = a.readCoveredControl(slog.Default(), parsed, raw)
	checked.verdict, checked.checked, checked.uncarried = verdict, true, true
	return uncarried{genuine: &checked}
}
