package admission_test

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/pgpcontrol"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// dropAll drops what names more than one group.
func dropAll() spamfilter.Settings {
	settings := spamfilter.DefaultSettings()
	settings.Crosspost, settings.CrosspostLimit = spamfilter.Drop, 1
	return settings
}

// spamSite is a junkSite with a filter.
func spamSite(t *testing.T, filter admission.SpamFilter, change ...func(*admission.Options)) *junkSite {
	t.Helper()
	return newJunkSite(t, junkRules, append(change, func(o *admission.Options) { o.Spam = filter })...)
}

// A dropped article leaves nothing but its Message-ID: it withdraws nothing,
// changes no group and is no proposal. It counts as spam and nothing else.
func TestDroppedArticles(t *testing.T) {
	var unknown *unknowngroups.Table
	filter := spamfilter.New(dropAll())
	s := spamSite(t, filter, func(o *admission.Options) {
		var err error
		if unknown, err = unknowngroups.Open(t.Context(), o.Controls, o.Now); err != nil {
			t.Fatal(err)
		}
		o.Unknown = unknown
	})
	const spam, accepted = counters.TransferSpam, counters.TransferAccepted
	s.send(transferGroup, "<kept@x.example>", "", accepted, transferGroup)
	for i, c := range []struct{ newsgroups, header string }{
		{transferGroup + ",alt.other", ""},
		{transferGroup + ",alt.other", "Supersedes: <kept@x.example>\r\n"},
		{transferGroup + ",alt.other", "Control: cancel <kept@x.example>\r\n"},
		{transferGroup + ",alt.other", "Control: newgroup alt.new\r\n"},
		{"alt.unknown,alt.other", ""},
		{"alt.new,alt.other", "Control: newgroup alt.new\r\n"},
	} {
		id := "<spam" + string(rune('a'+i)) + "@x.example>"
		s.send(c.newsgroups, id, c.header, spam)
		if known, stored := articlestest.Lookup(t, s.history, id); !known || stored != nil {
			t.Errorf("%q: in history %t, stored %t", c.header, known, stored != nil)
		}
		if got, _, _ := s.service.OfferTransfer(t.Context(), id, false); got != counters.TransferRefused {
			t.Errorf("%q: a second offer: %v", c.header, got)
		}
	}
	if s.filedIn("<kept@x.example>") == nil {
		t.Error("a dropped article withdrew another")
	}
	if len(s.offered.newsgroups) != 1 {
		t.Errorf("peers were offered %q", s.offered.newsgroups)
	}
	if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != 0 {
		t.Errorf("messages wait for review: %+v, %v", list, err)
	}
	if list, err := s.service.ListUnknownGroups(t.Context(), true); err != nil || len(list.Groups) != 0 {
		t.Errorf("unknown groups: %+v, %v", list, err)
	}
	if got := s.service.Counters(); got.Spam != 6 || got.Accepted != 1 || got.Rejected != 0 || got.Junked != 0 || got.SpamErrors != 0 {
		t.Errorf("counters %+v", got)
	}
}

// Whatever is turned down without the filter gets the same answer with it.
func TestSpamFilterComesAfterTheOtherChecks(t *testing.T) {
	s := spamSite(t, spamfilter.New(dropAll()))
	list, _, err := (admission.State{}).JunkList.Add([]string{"alt.odd.*"})
	if err != nil {
		t.Fatal(err)
	}
	s.service.PublishJunkList(list)
	s.send(transferModeratedGroup+",alt.other", "<1@x.example>", "", counters.TransferRejected)
	s.send("alt.odd.a,alt.odd.b", "<2@x.example>", "", counters.TransferRejected)
	const id = "<3@x.example>"
	old := transferArticle(transferGroup+",alt.other", id, s.date("Date", -91*24*time.Hour))
	if got, _ := s.fileRaw(id, old); got != counters.TransferRejected {
		t.Errorf("an old article: %v", got)
	}
}

func TestModeratedGroupsAndTheSpamFilter(t *testing.T) {
	filter := spamfilter.New(dropAll())
	s := spamSite(t, filter)
	const approved = "Approved: a@example.net\r\n"
	const spam, accepted = counters.TransferSpam, counters.TransferAccepted
	s.send(transferModeratedGroup+",alt.other", "<1@x.example>", approved, accepted, transferModeratedGroup)
	s.send(transferModeratedGroup+","+transferGroup, "<2@x.example>", approved, spam)
	s.send(transferGroup+",alt.other", "<3@x.example>", approved, spam)
	s.send("alt.unknown,alt.other", "<4@x.example>", approved, spam)
	settings := dropAll()
	settings.ExemptModerated = false
	filter.Publish(settings)
	s.send(transferModeratedGroup+",alt.other", "<5@x.example>", approved, spam)
}

func TestPeerThatIsOnlyReported(t *testing.T) {
	s := spamSite(t, spamfilter.New(dropAll()))
	const id = "<1@x.example>"
	raw := transferArticle(transferGroup+",alt.other", id, s.date("Date", 0))
	transfer := admission.Transfer{Peer: "upstream", Identities: []string{"upstream.example"}, PathIdentity: "news.example", SpamReportOnly: true}
	if got, err := s.service.File(t.Context(), transfer, id, []byte(raw)); got != counters.TransferAccepted {
		t.Errorf("%v, %v", got, err)
	}
}

// A genuine control message is never dropped, for a carried group or not, and
// is checked once.
func TestGenuineControlMessagesAreNotDropped(t *testing.T) {
	bad := controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Bad, Reason: "bad"}}
	for name, c := range map[string]struct {
		newsgroups, command string
		verdict             func(s *junkSite) controlkeys.Verdict
		want                counters.TransferDisposition
		applied             bool
		pending             int
	}{
		"genuine":              {transferGroup + ",comp.new", "newgroup comp.new", func(s *junkSite) controlkeys.Verdict { return s.signedNow() }, counters.TransferAccepted, true, 0},
		"genuine, not carried": {"comp.new,comp.other", "newgroup comp.new", func(s *junkSite) controlkeys.Verdict { return s.signedNow() }, counters.TransferAccepted, true, 0},
		"forged":               {transferGroup + ",comp.new", "newgroup comp.new", func(*junkSite) controlkeys.Verdict { return bad }, counters.TransferSpam, false, 0},
		"cannot be checked":    {transferGroup + ",comp.new", "newgroup comp.new", func(*junkSite) controlkeys.Verdict { return unchecked }, counters.TransferSpam, false, 0},
	} {
		s := spamSite(t, spamfilter.New(dropAll()))
		checker := &gateChecker{verdict: c.verdict(s)}
		s.checkedBy(checker)
		if got, err := s.fileIn(c.newsgroups, "<control@x.example>", s.control(c.command)); got != c.want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, c.want)
		}
		if checker.checks() != 1 {
			t.Errorf("%s: %d checks", name, checker.checks())
		}
		if _, carried := s.service.Groups().Lookup("comp.new"); carried != c.applied {
			t.Errorf("%s: applied %t; want %t", name, carried, c.applied)
		}
		if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != c.pending {
			t.Errorf("%s: %d messages wait, %v; want %d", name, list.Count, err, c.pending)
		}
	}
}

// An article that is deferred counts once when it comes again, a dropped one counts
// too, and a second offer of the same article does not.
func TestCountsOfDeferredArticles(t *testing.T) {
	settings := spamfilter.DefaultSettings()
	settings.Sender, settings.SenderLimit = spamfilter.Drop, 2
	full := true
	s := spamSite(t, spamfilter.New(settings), func(o *admission.Options) { o.History = failingFiling{o.History, &full} })
	for range 5 {
		s.send(transferGroup, "<1@x.example>", "", counters.TransferDeferred)
	}
	full = false
	s.send(transferGroup, "<1@x.example>", "", counters.TransferAccepted, transferGroup)
	if got, _, _ := s.service.OfferTransfer(t.Context(), "<1@x.example>", false); got != counters.TransferRefused {
		t.Errorf("a second offer: %v", got)
	}
	s.send(transferGroup, "<2@x.example>", "", counters.TransferAccepted, transferGroup)
	s.send(transferGroup, "<3@x.example>", "", counters.TransferSpam)
	s.send(transferGroup, "<4@x.example>", "", counters.TransferSpam)
}

// filterFunc is a filter for a test. It asks itself about the zero Article for an
// undo.
type filterFunc func(spamfilter.Article) spamfilter.Verdict

func (f filterFunc) Undo(spamfilter.Verdict) { f(spamfilter.Article{}) }

func (f filterFunc) Look(candidate spamfilter.Article) spamfilter.Verdict { return f(candidate) }
func (f filterFunc) Try(_ spamrules.Rules, candidate spamfilter.Article) (fits, exempt bool) {
	return len(f(candidate).Hits) > 0, false
}

func (f filterFunc) Traits(candidate spamfilter.Article) []spamfilter.Trait {
	f(candidate)
	return nil
}
func (f filterFunc) Explain(spamrules.Rules, spamfilter.Article) (spamrules.Explained, bool) {
	return spamrules.Explained{}, false
}

func (f filterFunc) Check(candidate spamfilter.Article) spamfilter.Verdict { return f(candidate) }

// If the filter fails, the article is accepted. Each failure counts, and the log
// has one line a minute.
func TestSpamFilterThatFails(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	s := spamSite(t, filterFunc(func(spamfilter.Article) spamfilter.Verdict { panic("no such thing") }))
	s.send(transferGroup, "<1@x.example>", "", counters.TransferAccepted, transferGroup)
	s.send("alt.unknown", "<2@x.example>", "", counters.TransferJunked, groups.Junk)
	if got := s.service.Counters().SpamErrors; got != 2 {
		t.Errorf("%d failures counted; want 2", got)
	}
	if got := strings.Count(log.String(), "the spam filter failed"); got != 1 || !strings.Contains(log.String(), "no such thing") {
		t.Errorf("%d lines in the log:\n%s", got, log.String())
	}
}

// A reader's post counts only if it is filed. The filter does not see one that is
// refused before, and if it fails, the post goes out.
func TestPostsAndTheSpamFilter(t *testing.T) {
	checked, undone, failing, mailed := 0, 0, false, true
	hits := spamhits.New()
	s := spamSite(t, filterFunc(func(candidate spamfilter.Article) spamfilter.Verdict {
		if candidate.Raw == nil {
			undone++
			return spamfilter.Verdict{}
		}
		checked++
		if failing {
			panic("no such thing")
		}
		if !candidate.Own || !bytes.Contains(candidate.Raw, []byte("\r\nInjection-Info: news.example")) {
			t.Errorf("the filter saw %q", candidate.Raw)
		}
		return spamfilter.Verdict{Hits: []spamfilter.Hit{{Check: spamfilter.Binary, Action: spamfilter.Report}}}
	}), func(o *admission.Options) { o.SpamHits = hits })
	policy, err := groups.Compile("*")
	if err != nil {
		t.Fatal(err)
	}
	post := func(newsgroups, id string, want counters.TransferDisposition, wantChecked, wantUndone int) {
		t.Helper()
		raw := "From: a@example.net\r\nNewsgroups: " + newsgroups + "\r\nSubject: Post\r\nMessage-ID: " + id + "\r\n\r\nText\r\n"
		post, got, err := s.service.CheckPost(t.Context(), admission.Post{
			Raw: []byte(raw), AccountID: "secret", Account: "alice", Policy: policy, PathIdentity: "news.example", State: s.service.State(),
		})
		if err == nil && !post.NeedsApproval() {
			var committed admission.Committed
			_, committed, err = s.service.FilePost(t.Context(), post)
			got = committed.Result
		}
		if err == nil && mailed && post.NeedsApproval() {
			s.service.RecordForwarded(post)
		}
		if got != want || checked != wantChecked || undone != wantUndone {
			t.Errorf("%s: %v, %v, %d checked, %d undone; want %v, %d and %d", id, got, err, checked, undone, want, wantChecked, wantUndone)
		}
	}
	post(transferGroup, "<1@x.example>", counters.TransferAccepted, 1, 0)
	post(transferGroup, "<1@x.example>", counters.TransferRejected, 1, 0)
	post("alt.unknown", "<2@x.example>", counters.TransferRejected, 1, 0)
	post(transferModeratedGroup, "<3@x.example>", counters.TransferWanted, 2, 1)
	mailed = false
	post(transferModeratedGroup, "<unsent@x.example>", counters.TransferWanted, 3, 2)
	failing = true
	post(transferGroup, "<4@x.example>", counters.TransferAccepted, 4, 2)
	failing = false
	if err := s.storage.Active().Buffers["default"].Close(); err != nil {
		t.Fatal(err)
	}
	post(transferGroup, "<5@x.example>", counters.TransferDeferred, 5, 3)
	want := []string{"<1@x.example> binary report accepted alice", "<3@x.example> binary report forwarded alice"}
	if got := found(s, hits); !slices.Equal(got, want) {
		t.Errorf("the list has %q; want %q", got, want)
	}
}

// What the filter gets.
func TestWhatTheSpamFilterSees(t *testing.T) {
	var seen []spamfilter.Article
	s := spamSite(t, filterFunc(func(candidate spamfilter.Article) spamfilter.Verdict {
		seen = append(seen, candidate)
		return spamfilter.Verdict{}
	}))
	s.send(transferModeratedGroup, "<1@x.example>", "Approved: a@example.net\r\n", counters.TransferAccepted, transferModeratedGroup)
	s.send(transferGroup, "<2@x.example>", "", counters.TransferAccepted, transferGroup)
	if len(seen) != 2 {
		t.Fatalf("the filter saw %d articles", len(seen))
	}
	if !seen[0].Moderated || seen[1].Moderated || !seen[1].Arrived.Equal(s.now) || !slices.Equal(seen[1].Parsed.Newsgroups, []string{transferGroup}) ||
		!bytes.Contains(seen[1].Raw, []byte("\r\nPath: upstream.example!")) && !bytes.HasPrefix(seen[1].Raw, []byte("Path: upstream.example!")) {
		t.Errorf("the filter saw %+v", seen)
	}
}

// Only an article that can come again leaves the counts.
func TestSpamFilterUndoesWhatIsNotDecided(t *testing.T) {
	undone := 0
	s := spamSite(t, filterFunc(func(candidate spamfilter.Article) spamfilter.Verdict {
		if candidate.Raw == nil {
			undone++
		}
		return spamfilter.Verdict{Drop: len(candidate.Parsed.Newsgroups) > 1}
	}))
	s.send(transferGroup, "<1@x.example>", "", counters.TransferAccepted, transferGroup)
	s.send(transferGroup+",alt.other", "<2@x.example>", "", counters.TransferSpam)
	s.send("alt.unknown", "<3@x.example>", "", counters.TransferJunked, groups.Junk)
	if undone != 0 {
		t.Errorf("%d articles undone that were decided on", undone)
	}
	// A buffer that is closed fails as one on a broken disk does.
	if err := s.storage.Active().Buffers["default"].Close(); err != nil {
		t.Fatal(err)
	}
	s.send(transferGroup, "<4@x.example>", "", counters.TransferDeferred)
	if undone != 1 {
		t.Errorf("%d undone after a deferral; want 1", undone)
	}
}
