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
	"gonn/internal/spamrules"
)

// SpamFilter is what admission needs from the spam filter: *spamfilter.Filter
// implements it. It is called from many goroutines, with no lock of the Service
// held.
type SpamFilter interface {
	// Check looks at an article and counts it.
	Check(spamfilter.Article) spamfilter.Verdict
	// Look says what Check would say, and changes nothing.
	Look(spamfilter.Article) spamfilter.Verdict
	// Try says whether other rules fit the article, and changes nothing.
	Try(spamrules.Rules, spamfilter.Article) (fits, exempt bool)
	// Traits returns what a rule could go by to find articles like this one.
	Traits(spamfilter.Article) []spamfilter.Trait
	// Explain says why one rule fits the article, or does not, and changes nothing.
	Explain(spamrules.Rules, spamfilter.Article) (explained spamrules.Explained, exempt bool)
	// Undo takes the article of a verdict out of the counts.
	Undo(spamfilter.Verdict)
}

// The reasons to refuse a reader's post. They name no check and no rule.
var (
	errPostRepeated = errors.New("the same text was posted too often")
	errPostBinary   = errors.New("binaries are not accepted in one or more of the groups")
	errPostUnwanted = errors.New("this site does not accept the post")
)

// checkPostSpam asks the spam filter about a reader's post as it would be
// published. The error is the reason to refuse the post. The filter has not
// counted a post that is refused. The caller calls postSpamSettled for one that
// it files, and spamSettled for one that goes to a moderator.
//
// A cancel goes past the filter. It can only withdraw the reader's own article,
// and a rule that hits the reader must not keep that article up.
func (a *Service) checkPostSpam(request Post, parsed article.Parsed, raw []byte, arrived time.Time, moderated bool) (spamfilter.Verdict, error) {
	if len(parsed.Headers.Values("Control")) != 0 {
		return spamfilter.Verdict{}, nil
	}
	verdict := a.checkSpam(spamfilter.Article{Parsed: parsed, Raw: raw, Arrived: arrived, Moderated: moderated, Own: true})
	if !verdict.Drop {
		return verdict, nil
	}
	a.postSpamSettled(request.Account, parsed.MessageID, verdict, counters.TransferSpam)
	return verdict, refusal(verdict)
}

// refusal is what a reader is told about the first hit that drops the post.
func refusal(verdict spamfilter.Verdict) error {
	for _, hit := range verdict.Hits {
		switch {
		case hit.Action != spamfilter.Drop:
		case hit.Check == spamfilter.Body:
			return errPostRepeated
		case hit.Check == spamfilter.Binary:
			return errPostBinary
		}
	}
	return errPostUnwanted
}

// postSpamSettled ends the work of the spam filter on a reader's post, once for
// each post that it looked at, when it is known what became of it:
//
//   - TransferSpam: refused because of the filter
//   - TransferAccepted: filed
//   - TransferRejected, TransferDeferred: not filed for another reason
//
// The last two leave no hits. account is the name of the account. The hits of a
// post for a moderator are entered by RecordForwarded.
func (a *Service) postSpamSettled(account, id string, verdict spamfilter.Verdict, became counters.TransferDisposition) {
	a.spamSettled(id, verdict, decision{disposition: became})
	result, listed := map[counters.TransferDisposition]string{
		counters.TransferSpam: spamhits.Refused, counters.TransferAccepted: spamhits.Accepted,
	}[became]
	if listed {
		a.recordHits(id, a.now(), spamhits.Source{Account: account}, verdict, result)
	}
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
	a.guardSpam(candidate.Parsed.MessageID, func() {
		began := time.Now()
		verdict = a.spam.Check(candidate)
		a.inbound.SpamChecked(time.Since(began))
	})
	return verdict
}

// spamSettled ends the work of the spam filter on an article once it is known
// what became of it. One that is not here and may come again leaves no trace: it
// is checked and counted when it does.
func (a *Service) spamSettled(id string, verdict spamfilter.Verdict, decided decision) {
	if a.spam != nil && !decided.settled() {
		a.guardSpam(id, func() { a.spam.Undo(verdict) })
	}
}

// recordHits enters what the spam filter found in an article into the list of
// hits and counts it, once for each article, when it is known what became of it. source is a peer
// or an account, and result one of the constants of spamhits.
func (a *Service) recordHits(id string, arrived time.Time, source spamhits.Source, verdict spamfilter.Verdict, result string) {
	article := spamhits.Article{MessageID: id, At: arrived, Source: source, Result: result}
	if a.spamHits != nil {
		a.spamHits.Add(article, verdict.Hits)
	}
	if a.spamStats != nil {
		a.spamStats.Add(article, verdict)
	}
}

// LookForSpam says what the spam filter would do with an article if a peer sent it
// now, and changes nothing. The checks that come before the filter are not made,
// nor that of a signature. identity is the Path identity of the site, with which
// the copy of the site begins its Path.
func (a *Service) LookForSpam(raw []byte, identity string) (verdict spamfilter.Verdict, err error) {
	err = a.inspect(raw, identity, a.now(), func(candidate spamfilter.Article) { verdict = a.spam.Look(candidate) })
	return verdict, err
}

// TrySpamRules says whether one of these rules fits a stored article, or whether the
// filter leaves the article out. It changes nothing. identity is as in LookForSpam.
func (a *Service) TrySpamRules(rules spamrules.Rules, raw []byte, identity string, arrived time.Time) (fits, exempt bool, err error) {
	err = a.inspect(raw, identity, arrived, func(candidate spamfilter.Article) { fits, exempt = a.spam.Try(rules, candidate) })
	return fits, exempt, err
}

// SpamTraits returns what a rule could go by to find articles like a stored one. It
// changes nothing. identity is as in LookForSpam.
func (a *Service) SpamTraits(raw []byte, identity string) (traits []spamfilter.Trait, err error) {
	err = a.inspect(raw, identity, a.now(), func(candidate spamfilter.Article) { traits = a.spam.Traits(candidate) })
	return traits, err
}

// ExplainSpamRule says why one rule (spamrules.Alone) fits an article, or does not, and
// whether the filter leaves the article out. It is otherwise as TrySpamRules.
func (a *Service) ExplainSpamRule(rule spamrules.Rules, raw []byte, identity string) (explained spamrules.Explained, exempt bool, err error) {
	err = a.inspect(raw, identity, a.now(), func(candidate spamfilter.Article) { explained, exempt = a.spam.Explain(rule, candidate) })
	return explained, exempt, err
}

// inspect gives look an article as the filter sees it when a peer sends it. A panic
// is an error.
func (a *Service) inspect(raw []byte, identity string, arrived time.Time, look func(spamfilter.Article)) (err error) {
	parsed, err := article.Parse(raw)
	if err != nil {
		return err
	}
	parsed = article.BeforeRelay(parsed, identity)
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("the spam filter failed: %v", failure)
		}
	}()
	_, moderated, unmoderated := a.State().carried(parsed)
	look(spamfilter.Article{
		Parsed: parsed, Raw: raw, Arrived: arrived, Moderated: moderated != "" && !unmoderated,
	})
	return nil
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
