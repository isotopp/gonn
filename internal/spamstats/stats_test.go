package spamstats

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
)

var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

const (
	report = spamfilter.Report
	drop   = spamfilter.Drop
)

func hit(check spamfilter.Check, key string, action spamfilter.Mode) spamfilter.Hit {
	return spamfilter.Hit{Check: check, Key: key, Action: action, Count: 21, Limit: 20}
}

func rule(name string, action spamfilter.Mode) spamfilter.Hit {
	return spamfilter.Hit{Check: spamfilter.ByRule, Rule: name, Action: action}
}

// verdict is that of the filter with these hits.
func verdict(hits ...spamfilter.Hit) spamfilter.Verdict {
	v := spamfilter.Verdict{Hits: hits}
	for _, hit := range hits {
		v.Drop = v.Drop || hit.Action == drop
	}
	return v
}

func from(peer string, at time.Time) spamhits.Article {
	return spamhits.Article{MessageID: "<1@x.example>", At: at, Source: spamhits.Source{Peer: peer}, Result: spamhits.Accepted}
}

func post(result string) spamhits.Article {
	return spamhits.Article{MessageID: "<2@x.example>", At: noon, Source: spamhits.Source{Account: "joe"}, Result: result}
}

// logged returns what do logs, one line for each message, without the time.
func logged(t *testing.T, do func()) []string {
	t.Helper()
	var out bytes.Buffer
	before := slog.Default()
	defer slog.SetDefault(before)
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}})))
	do()
	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
}

// An article counts once for each check, whatever number of rules hits it. A post
// has no peer, and one for a moderator counts when it comes back.
func TestCounts(t *testing.T) {
	s := New()
	s.Add(from("a", noon), verdict(hit(spamfilter.Body, "k", drop), hit(spamfilter.Sender, "l", report), rule("one", report), rule("two", drop)))
	s.Add(from("a", noon), verdict(rule("one", report), rule("two", report)))
	s.Add(from("gone", noon), verdict(hit(spamfilter.Crosspost, "", report)))
	s.Add(from("a", noon), spamfilter.Verdict{AcceptedBy: "bot"})
	s.Add(from("a", noon), spamfilter.Verdict{})
	s.Add(post(spamhits.Refused), verdict(hit(spamfilter.Body, "k", drop)))
	s.Add(post(spamhits.Accepted), verdict(hit(spamfilter.Body, "k", report)))
	s.Add(post(spamhits.Forwarded), verdict(hit(spamfilter.Body, "k", report), rule("one", report)))
	want := counters.SpamCounts{
		Reported: 2,
		Checks: []counters.SpamHits{
			{Name: "crosspost", Reported: 1}, {Name: "binary"}, {Name: "body", Reported: 1, Dropped: 2},
			{Name: "sender", Reported: 1}, {Name: "host"}, {Name: "rule", Reported: 1, Dropped: 1},
		},
		Peers: []counters.SpamHits{{Name: "a", Reported: 2, Dropped: 2}, {Name: "idle"}},
		Rules: []counters.SpamRuleHits{{Name: "one", Hits: 2}, {Name: "two", Hits: 2}, {Name: "bot", Hits: 1}, {Name: "new"}},
	}
	if got := s.Counts([]string{"a", "idle"}, []string{"one", "two", "bot", "new"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func openStore(t *testing.T) *metadata.Store {
	t.Helper()
	store, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func open(t *testing.T, store Store, now time.Time) *Stats {
	t.Helper()
	s, err := Open(t.Context(), store, now)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The hits of the last day and week survive a restart, and leave when their time has
// passed.
func TestRecentHits(t *testing.T) {
	store := openStore(t)
	s := open(t, store, noon)
	expect := func(s *Stats, at time.Time, day, week int64) {
		t.Helper()
		if got := s.Recent(at)[spamfilter.Body]; got.Day != day || got.Week != week {
			t.Errorf("at %s: %+v, want %d and %d", at, got, day, week)
		}
	}
	save := func(s *Stats, at time.Time) {
		t.Helper()
		if err := s.Save(t.Context(), at); err != nil {
			t.Fatal(err)
		}
	}
	add := func(s *Stats, at time.Time) { s.Add(from("a", at), verdict(hit(spamfilter.Body, "k", report))) }
	add(s, noon)
	add(s, noon.Add(59*time.Minute))
	add(s, noon.Add(2*time.Hour))
	expect(s, noon.Add(2*time.Hour), 3, 3)
	expect(s, noon.Add(24*time.Hour), 1, 3)
	save(s, noon.Add(2*time.Hour))
	add(s, noon.Add(2*time.Hour))
	save(s, noon.Add(2*time.Hour))

	later := noon.Add(7 * 24 * time.Hour)
	s = open(t, store, later.Add(-time.Hour))
	expect(s, later.Add(-time.Hour), 0, 4)
	expect(s, later, 0, 2)
	add(s, later) // It takes the place of the first hour.
	expect(s, later, 1, 3)
	save(s, later)
	if got, err := store.SpamHours(t.Context()); err != nil || len(got) != 2 {
		t.Errorf("stored: %v, %v", got, err)
	}
	expect(open(t, store, later), later, 1, 3)
	expect(open(t, store, noon), noon, 0, 0) // The clock was wrong.
}

// What was dropped is counted apart, also over a restart, and an hour that takes the
// place of an older one begins at zero.
func TestRecentHitsThatWereDropped(t *testing.T) {
	store := openStore(t)
	s := open(t, store, noon)
	add := func(s *Stats, at time.Time, action spamfilter.Mode) {
		s.Add(from("a", at), verdict(hit(spamfilter.Body, "k", action), rule("one", action), rule("two", report)))
	}
	add(s, noon, report)
	add(s, noon, drop)
	later := noon.Add(30 * time.Hour)
	add(s, later, drop)
	want := Recent{Day: 1, Week: 3, DroppedDay: 1, DroppedWeek: 2}
	check := func(s *Stats, at time.Time, want Recent) {
		t.Helper()
		for _, name := range []spamfilter.Check{spamfilter.Body, spamfilter.ByRule} {
			if got := s.Recent(at)[name]; got != want {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
		}
	}
	check(s, later, want)
	if err := s.Save(t.Context(), later); err != nil {
		t.Fatal(err)
	}
	s = open(t, store, later)
	check(s, later, want)
	next := noon.Add(7 * 24 * time.Hour)
	add(s, next, report)
	check(s, next, Recent{Day: 1, Week: 2, DroppedWeek: 1})
}

type brokenStore struct {
	Store
	broken bool
}

func (s *brokenStore) SpamHours(ctx context.Context) ([]metadata.SpamHour, error) {
	if s.broken {
		return nil, errors.New("no disk")
	}
	return s.Store.SpamHours(ctx)
}

func (s *brokenStore) ChangeSpamHours(ctx context.Context, changed []metadata.SpamHour, first, last int64) error {
	if s.broken {
		return errors.New("no disk")
	}
	return s.Store.ChangeSpamHours(ctx, changed, first, last)
}

// What could not be written is written the next time. What could not be read is not
// replaced.
func TestBrokenStore(t *testing.T) {
	store := &brokenStore{Store: openStore(t)}
	s := open(t, store, noon)
	s.Add(from("a", noon), verdict(hit(spamfilter.Body, "k", report)))
	store.broken = true
	if s.Save(t.Context(), noon) == nil {
		t.Error("the failure is not reported")
	}
	unread, err := Open(t.Context(), store, noon)
	if err == nil {
		t.Error("the store was read")
	}
	store.broken = false
	if err := s.Save(t.Context(), noon); err != nil {
		t.Error(err)
	}
	unread.Add(from("a", noon), verdict(hit(spamfilter.Body, "k", report)))
	unread.Add(from("a", noon), verdict(hit(spamfilter.Body, "k", report)))
	if err := unread.Save(t.Context(), noon); err != nil {
		t.Error(err)
	}
	if got := open(t, store, noon).Recent(noon)[spamfilter.Body]; got != (Recent{Day: 1, Week: 1}) {
		t.Errorf("stored: %+v", got)
	}
}

// 10,000 articles of one flood give a line at the beginning and one at the end, when
// the check was quiet for its time.
func TestFloodIsLoggedTwice(t *testing.T) {
	s := New()
	lines := logged(t, func() {
		at := noon
		for i := range 10_000 {
			h := hit(spamfilter.Sender, "k", drop)
			h.Count += i
			s.Add(from([]string{"a", "b"}[i%2], at), verdict(h))
			at = at.Add(time.Second)
			if i%60 == 0 {
				s.Tick(at)
			}
		}
		s.Tick(at.Add(29 * time.Minute))
		s.Tick(at.Add(31 * time.Minute))
		s.Tick(at.Add(32 * time.Minute))
	})
	want := []string{
		`level=WARN msg="a spam flood begins" check=sender peer=a count=21 limit=20 message-id=<1@x.example>`,
		`level=INFO msg="a spam flood ended" check=sender peer=a articles=10000 took=2h46m39s`,
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("got\n%s", strings.Join(lines, "\n"))
	}
}

// 10,000 floods at once give a few lines, take a fixed amount of memory, and leave a
// flood that goes on in its place.
func TestManyFloods(t *testing.T) {
	s := New()
	lines := logged(t, func() {
		for i := range 10_000 {
			s.Add(from("a", noon), verdict(hit(spamfilter.Body, "goes on", report)))
			s.Add(from("a", noon), verdict(hit(spamfilter.Body, fmt.Sprint(i), report)))
		}
		if n := len(s.floods.byID); n != maxFloods || s.floods.order.Len() != n {
			t.Errorf("%d floods, %d in order", n, s.floods.order.Len())
		}
		s.Tick(noon.Add(time.Minute))
		s.Tick(noon.Add(3 * time.Hour))
		s.Tick(noon.Add(3*time.Hour + time.Minute))
	})
	if len(lines) != maxLines+2 {
		t.Errorf("%d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	// The nine others that were logged lost their places.
	if want := `level=WARN msg="more spam floods began or ended than the log shows" begun=9991 ended=9`; lines[maxLines] != want {
		t.Errorf("got  %s\nwant %s", lines[maxLines], want)
	}
	if want := `level=INFO msg="a spam flood ended" check=body peer=a articles=10000 took=0s`; lines[maxLines+1] != want {
		t.Errorf("got  %s\nwant %s", lines[maxLines+1], want)
	}
	if n := len(s.floods.byID) + s.floods.order.Len(); n != 0 {
		t.Errorf("%d places are still taken", n)
	}
}

// Without a key, the hits of a check on the articles of a peer are a flood if there
// are many in an hour. A few now and then are none.
func TestFloodsWithoutAKey(t *testing.T) {
	s := New()
	lines := logged(t, func() {
		for i := range 200 { // 12 in an hour.
			at := noon.Add(time.Duration(i) * 5 * time.Minute)
			s.Add(from("slow", at), verdict(rule("one", report)))
			s.Tick(at)
		}
		later := noon.Add(24 * time.Hour)
		for i := range 10_000 {
			s.Add(from("a", later), verdict(rule(fmt.Sprint(i%50), report), rule("two", report)))
			if i < plainLimit {
				s.Add(from("b", later), verdict(rule("one", report)))
			}
		}
		for range plainLimit + 1 {
			s.Add(post(spamhits.Refused), verdict(hit(spamfilter.Binary, "", drop)))
		}
		s.Tick(later.Add(2 * time.Hour))
	})
	want := []string{
		`level=WARN msg="a spam flood begins" check=rule peer=a count=21 limit=20 message-id=<1@x.example>`,
		`level=WARN msg="a spam flood begins" check=binary user=joe count=21 limit=20 message-id=<2@x.example>`,
		`level=INFO msg="a spam flood ended" check=rule peer=a articles=10000 took=0s`,
		`level=INFO msg="a spam flood ended" check=binary user=joe articles=21 took=0s`,
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("got\n%s", strings.Join(lines, "\n"))
	}
}

// A flood that runs can be asked for from its first article over the limit until it was
// quiet for its time, whether Tick was called or not. The largest is first.
func TestRunningFloods(t *testing.T) {
	s := New()
	expect := func(when string, at time.Time, want ...Flood) {
		t.Helper()
		if got := s.Floods(at); len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v; want %+v", when, got, want)
		}
	}
	dropped := from("b", noon.Add(time.Minute))
	dropped.Result = spamhits.Dropped
	_ = logged(t, func() {
		for range plainLimit {
			s.Add(from("a", noon), verdict(hit(spamfilter.Crosspost, "", report)))
		}
		expect("too few without a key", noon)
		s.Add(from("a", noon), verdict(hit(spamfilter.Sender, "k", report)))
		sender := Flood{Check: spamfilter.Sender, Source: spamhits.Source{Peer: "a"}, First: noon, Last: noon, Articles: 1, Limit: 20}
		expect("the first hit", noon, sender)

		// Another check may be the one that drops the article.
		s.Add(dropped, verdict(hit(spamfilter.Sender, "k", report), rule("one", drop)))
		sender.Last, sender.Articles, sender.Dropped, sender.DropsNow = dropped.At, 2, 1, true
		for range plainLimit + 1 {
			s.Add(post(spamhits.Refused), verdict(hit(spamfilter.Binary, "", drop)))
		}
		binary := Flood{Check: spamfilter.Binary, Source: spamhits.Source{Account: "joe"}, First: noon, Last: noon, Articles: 21, Dropped: 21, DropsNow: true, Limit: 20}
		expect("two", dropped.At, binary, sender)
		expect("one is over", dropped.At.Add(30*time.Minute), binary, sender)
		expect("one is over", dropped.At.Add(31*time.Minute), binary)

		s.Add(from("a", dropped.At), verdict(hit(spamfilter.Sender, "k", report)))
		sender.Articles, sender.DropsNow = 3, false
		expect("it gets through again", dropped.At, binary, sender)
		expect("all are over", noon.Add(2*time.Hour))
		s.Tick(noon.Add(2 * time.Hour))
		expect("they are gone", noon)
	})
}

func BenchmarkAdd(b *testing.B) {
	b.ReportAllocs()
	s := New()
	article, found := from("a", noon), verdict(hit(spamfilter.Body, "k", report), hit(spamfilter.Sender, "l", report))
	for b.Loop() {
		s.Add(article, found)
	}
}
