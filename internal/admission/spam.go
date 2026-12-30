package admission

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gonn/internal/article"
	"gonn/internal/controlkeys"
	"gonn/internal/counters"
	"gonn/internal/groups"
	"gonn/internal/pgpcontrol"
	"gonn/internal/spamfilter"
	"gonn/internal/spamhits"
)

// SpamFilter is what admission needs from the spam filter: *spamfilter.Filter
// implements it. It is called from many goroutines, with no lock of the Service
// held.
type SpamFilter interface {
	// Check looks at an article and counts it.
	Check(spamfilter.Article) spamfilter.Verdict
	// Look says what Check would say, and changes nothing.
	Look(spamfilter.Article) spamfilter.Verdict
	// Undo takes the article of a verdict out of the counts.
	Undo(spamfilter.Verdict)
}

// drop carries out the decision of the spam filter against an article. The peer
// gets the reply to an accepted one, whatever happens here. History gets the
// Message-ID, so that no other peer sends the article.
//
// The operator finds a copy in groups.Spam, if that has room. The copy withdraws
// nothing (applyWithdrawal). Without one, the decision is final, which enters the
// Message-ID alone.
func (a *Service) drop(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte, active State) decision {
	dropped := decision{disposition: counters.TransferSpam, final: true}
	if _, carried := active.Groups.Lookup(groups.Spam); carried {
		return dropped // The site has no copies, and the operator knows.
	}
	err := NoRoomFor(groups.Spam, active.Groups, active.Storage)
	if err == nil {
		_, err = a.fileOwn(ctx, groups.Spam, transfer, parsed, raw, active)
	}
	if err == nil {
		dropped.final = false // History has the Message-ID, with the copy.
	} else if ctx.Err() == nil && a.copyWarned.due(a.now()) {
		slog.Warn("no copy of a dropped article is kept in the group spam", "message-id", parsed.MessageID, "error", err)
	}
	return dropped
}

// settled reports whether the article does not come again: it is here, or it was
// decided against for good.
func (d decision) settled() bool {
	switch d.disposition {
	case counters.TransferAccepted, counters.TransferJunked, counters.TransferSpam:
		return true
	}
	return d.final
}

// checkSpam asks the spam filter about an article. If the filter fails, the
// article has no hit.
func (a *Service) checkSpam(candidate spamfilter.Article) (verdict spamfilter.Verdict) {
	if a.spam == nil {
		return spamfilter.Verdict{}
	}
	a.guardSpam(candidate.Parsed.MessageID, func() { verdict = a.spam.Check(candidate) })
	return verdict
}

// spamSettled ends the work of the spam filter on an article of a peer once it is
// known what became of it. One that may come again leaves no trace: it is checked
// and counted when it does.
func (a *Service) spamSettled(id string, arrived time.Time, peer string, verdict spamfilter.Verdict, decided decision) {
	if a.spam == nil {
		return
	}
	if !decided.settled() {
		a.guardSpam(id, func() { a.spam.Undo(verdict) })
		return
	}
	result := spamhits.Rejected
	switch decided.disposition {
	case counters.TransferAccepted:
		result = spamhits.Accepted
	case counters.TransferJunked:
		result = spamhits.Junk
	}
	a.recordHits(id, arrived, spamhits.Source{Peer: peer}, verdict, result)
}

// recordHits enters what the spam filter found in an article into the list of
// hits, once it is known what became of it. source is a peer or an account, and
// result one of the constants of spamhits.
func (a *Service) recordHits(id string, arrived time.Time, source spamhits.Source, verdict spamfilter.Verdict, result string) {
	if a.spamHits != nil {
		a.spamHits.Add(spamhits.Article{MessageID: id, At: arrived, Source: source, Result: result}, verdict.Hits)
	}
}

// LookForSpam says what the spam filter would do with an article if a peer sent it
// now, and changes nothing. The checks that come before the filter are not made,
// nor that of a signature. identity is the Path identity of the site, with which
// the copy of the site begins its Path.
func (a *Service) LookForSpam(raw []byte, identity string) (verdict spamfilter.Verdict, err error) {
	parsed, err := article.Parse(raw)
	if err != nil {
		return spamfilter.Verdict{}, err
	}
	parsed = article.BeforeRelay(parsed, identity)
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("the spam filter failed: %v", failure)
		}
	}()
	_, moderated, unmoderated := a.State().carried(parsed)
	return a.spam.Look(spamfilter.Article{
		Parsed: parsed, Raw: raw, Arrived: a.now(), Moderated: moderated != "" && !unmoderated,
	}), nil
}

// guardSpam runs a part of the spam filter, and recovers from a panic in it: an
// error in the filter must not cost an article, let alone stop the daemon.
func (a *Service) guardSpam(id string, run func()) {
	defer func() {
		if failure := recover(); failure != nil {
			a.inbound.SpamError()
			if a.spamWarned.due(a.now()) {
				slog.Error("the spam filter failed, the article goes past it", "message-id", id, "error", fmt.Sprint(failure))
			}
		}
	}()
	run()
}

// keepControl looks at an article for carried groups that the spam filter would
// drop. It returns the group control message in it if that is genuine, or if its
// signature cannot be checked at the moment: a drop is final, and would lose a
// genuine message for good. The message is checked then, and Finish does not check
// it again. For any other article it returns nil.
//
// Only what would be dropped comes here, so no other article waits for the check
// of a signature before it is filed.
func (a *Service) keepControl(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte) *checkedControl {
	if _, isControl := groups.ControlGroup(controlCommand(parsed)); !isControl || !signed(parsed) {
		return nil
	}
	checked, ok := a.readCoveredControl(slog.New(slog.DiscardHandler), parsed, raw)
	if !ok {
		return nil
	}
	verdict, err := a.checkControl(ctx, transfer.Apart, parsed, raw, checked.names)
	switch {
	case errors.Is(err, errNoControlChecker):
		return nil
	case err != nil:
		verdict = controlkeys.Verdict{Result: pgpcontrol.Result{Reason: err.Error()}}
	case !verdict.Genuine() && !verdict.Temporary && !verdict.Unfinished:
		return nil
	}
	checked.verdict, checked.checked = verdict, true
	return &checked
}
