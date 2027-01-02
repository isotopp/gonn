package admission_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamstats"
)

// found lists the hits as message-id check action result peer-or-account, the oldest first.
func found(s *junkSite, list *spamhits.List) (lines []string) {
	for _, hit := range list.Latest(s.now) {
		lines = append(lines, strings.Join([]string{hit.MessageID, hit.Check, hit.Action, hit.Result, hit.Peer + hit.Account}, " "))
	}
	slices.Reverse(lines)
	return lines
}

// Each article that is decided on leaves its hits in the list, once, with what
// became of it.
func TestHitsAreListed(t *testing.T) {
	list, stats := spamhits.New(), spamstats.New()
	settings := dropAll()
	settings.Sender, settings.SenderLimit = spamfilter.Report, 1
	settings.Host = spamfilter.Off
	filter := spamfilter.New(settings)
	full := false
	s := spamSite(t, filter, func(o *admission.Options) {
		o.SpamHits, o.SpamStats, o.History = list, stats, failingFiling{o.History, &full}
	})
	const spam, accepted = counters.TransferSpam, counters.TransferAccepted
	s.send(transferGroup, "<1@x.example>", "", accepted, transferGroup)
	s.send(transferGroup+",alt.other", "<2@x.example>", "", spam)
	full = true
	s.send(transferGroup, "<3@x.example>", "", counters.TransferDeferred)
	full = false
	s.send(transferGroup, "<3@x.example>", "", accepted, transferGroup)
	s.send("alt.unknown", "<4@x.example>", "", counters.TransferJunked, "junk")
	s.checkedBy(&gateChecker{verdict: s.signedNow()})
	if got, err := s.fileIn(transferGroup+",comp.new", "<5@x.example>", s.control("newgroup comp.new")); got != accepted {
		t.Errorf("a genuine message: %v, %v", got, err)
	}
	want := []string{
		"<2@x.example> crosspost drop dropped upstream",
		"<2@x.example> sender report dropped upstream",
		"<3@x.example> sender report accepted upstream",
		"<4@x.example> sender report junk upstream",
		"<5@x.example> crosspost report accepted upstream",
	}
	if got := found(s, list); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := stats.Counts([]string{"upstream"}, nil); got.Reported != 3 || got.Peers[0].Reported != 4 || got.Peers[0].Dropped != 1 {
		t.Errorf("counted: %+v", got)
	}
	if n := s.service.Counters().SpamChecks.Count; n != 6 {
		t.Errorf("%d checks were timed", n)
	}
}

// A test of an article says what the filter would do, and leaves no trace.
func TestLookForSpam(t *testing.T) {
	list := spamhits.New()
	s := spamSite(t, spamfilter.New(dropAll()), func(o *admission.Options) { o.SpamHits = list })
	look := func(newsgroups, header string) (spamfilter.Verdict, error) {
		return s.service.LookForSpam([]byte(transferArticle(newsgroups, "<1@x.example>", s.date("Date", 0)+header)), "news.example")
	}
	if got, err := look(transferGroup+",alt.other", ""); err != nil || !got.Drop || len(got.Hits) != 1 {
		t.Errorf("a crosspost: %+v, %v", got, err)
	}
	if got, err := look(transferModeratedGroup+",alt.other", ""); err != nil || !got.Exempt || got.Drop {
		t.Errorf("a moderated group: %+v, %v", got, err)
	}
	if _, err := s.service.LookForSpam([]byte("no article"), "news.example"); err == nil {
		t.Error("what is no article was tested")
	}
	if got := s.service.Counters(); got.Spam != 0 || len(list.Latest(s.now)) != 0 {
		t.Errorf("the test left a trace: %+v", got)
	}
	broken := spamSite(t, filterFunc(func(spamfilter.Article) spamfilter.Verdict { panic("no such thing") }))
	if _, err := broken.service.LookForSpam([]byte(transferArticle(transferGroup, "<1@x.example>", s.date("Date", 0))), "news.example"); err == nil ||
		!strings.Contains(err.Error(), "no such thing") {
		t.Errorf("a filter that fails: %v", err)
	}
}
