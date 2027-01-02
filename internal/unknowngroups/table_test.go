package unknowngroups_test

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// site is a table on a database, with a clock that the test sets.
type site struct {
	t     testing.TB
	path  string
	store *metadata.Store
	table *unknowngroups.Table
	now   time.Time
	sent  int
}

func newSite(t testing.TB, options metadata.Options) *site {
	t.Helper()
	s := &site{t: t, path: filepath.Join(t.TempDir(), metadata.Filename), now: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)}
	s.open(options)
	t.Cleanup(func() { _ = s.store.Close() })
	return s
}

func (s *site) open(options metadata.Options) {
	s.t.Helper()
	var err error
	if s.store, err = metadata.OpenWithOptions(s.t.Context(), s.path, options); err != nil {
		s.t.Fatal(err)
	}
	if s.table, err = unknowngroups.Open(s.t.Context(), s.store, func() time.Time { return s.now }); err != nil {
		s.t.Fatal(err)
	}
}

// restart saves the table and reads it again.
func (s *site) restart() {
	s.t.Helper()
	s.save()
	if err := s.store.Close(); err != nil {
		s.t.Fatal(err)
	}
	s.open(metadata.Options{})
}

func (s *site) save() {
	s.t.Helper()
	if err := s.table.Save(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
}

func parse(t testing.TB, newsgroups, id, from, headers string) article.Parsed {
	t.Helper()
	if !strings.Contains(headers, "Subject:") {
		headers += "Subject: Test\r\n"
	}
	parsed, err := article.Parse([]byte("Path: a.example!not-for-mail\r\nFrom: " + from + "\r\nNewsgroups: " + newsgroups +
		"\r\nMessage-ID: " + id + "\r\nDate: Tue, 29 Dec 2026 12:00:00 +0000\r\n" + headers + "\r\nbody\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// count counts an article of this author, a second after the last one.
func (s *site) count(newsgroups, from, headers string) {
	s.t.Helper()
	s.sent++
	s.now = s.now.Add(time.Second)
	s.table.Count(parse(s.t, newsgroups, fmt.Sprintf("<%d@x.example>", s.sent), from, headers), "peer")
}

func (s *site) names() []string {
	var names []string
	for _, group := range s.table.Groups() {
		names = append(names, group.Name)
	}
	return names
}

func (s *site) group(name string) unknowngroups.Group {
	s.t.Helper()
	for _, group := range s.table.Groups() {
		if group.Name == name {
			return group
		}
	}
	s.t.Fatalf("no group %s", name)
	return unknowngroups.Group{}
}

func TestAGroupIsCounted(t *testing.T) {
	s := newSite(t, metadata.Options{})
	start := s.now
	s.table.Count(parse(t, "alt.a,alt.b", "<1@x.example>", "Jane <Jane@Example.net>", ""), "one")
	s.now = start.Add(time.Minute)
	s.table.Count(parse(t, "alt.a", "<2@x.example>", "jane@example.net (J.)", "Approved: a@example.net\r\n"), "two")
	if s.group("alt.a").Proposal {
		t.Error("two articles of one author are a proposal")
	}
	s.table.Count(parse(t, "alt.a", "<3@x.example>", "jane@example.net", ""), "one")
	if s.group("alt.a").Proposal {
		t.Error("three articles of one author are a proposal")
	}
	s.table.Count(parse(t, "alt.a", "<4@x.example>", "joe@example.net", "Subject: =?utf-8?Q?Gr=C3=BC=C3=9Fe?=\r\n"), "two")
	want := unknowngroups.Group{
		Name: "alt.a", Articles: 4, Approved: 1, Authors: 2, First: start, Last: s.now, Peers: []string{"one", "two"},
		Subject: "Grüße", MessageID: "<4@x.example>", Proposal: true,
	}
	if got := s.group("alt.a"); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got := s.group("alt.b"); got.Articles != 1 || got.Authors != 1 || got.Proposal {
		t.Errorf("the other group: %+v", got)
	}

	// The same after a restart, and the authors are still known.
	s.restart()
	got := s.group("alt.a")
	got.First, got.Last = got.First.UTC(), got.Last.UTC()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("after a restart\ngot  %+v\nwant %+v", got, want)
	}
	s.count("alt.a", "JOE@example.net", "")
	if got := s.group("alt.a"); got.Authors != 2 || got.Articles != 5 {
		t.Errorf("after an article of a known author: %+v", got)
	}
}

func TestWhatDoesNotCount(t *testing.T) {
	s := newSite(t, metadata.Options{})
	const from = "a@example.net"
	s.count("alt.a", from, "Control: cancel <0@x.example>\r\n")
	s.count("alt.a", from, "Control: newgroup alt.a\r\n")
	s.count("alt.a", from, "Supersedes: <0@x.example>\r\n")
	s.count("junk,control.cancel", from, "")
	s.count("alt."+strings.Repeat("x", 494), from, "")
	if got := s.names(); len(got) != 0 {
		t.Errorf("counted %q", got)
	}
	names := []string{"junk"}
	for i := range 30 {
		names = append(names, fmt.Sprintf("alt.g%02d", i))
	}
	s.count(strings.Join(names, ","), from, "")
	if got := s.names(); !slices.Equal(got, names[1:21]) {
		t.Errorf("of one article counted %q; want the first 20", got)
	}
}

func TestAuthorsAndPeersAreLimited(t *testing.T) {
	s := newSite(t, metadata.Options{})
	for i := range 40 {
		s.table.Count(parse(t, "alt.a", fmt.Sprintf("<%d@x.example>", i), fmt.Sprintf("a%d@example.net", i), ""), fmt.Sprintf("peer%d", i))
	}
	if got := s.group("alt.a"); got.Articles != 40 || got.Authors != unknowngroups.MaxAuthors || len(got.Peers) != 16 {
		t.Errorf("%+v", got)
	}
}

// The files have no trace of the authors, and the hashes of one in two groups
// differ.
func TestNoAuthorIsStored(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.count("alt.a,alt.b", "Jane Doe <jane.doe@mail.example>", "Approved: chief@moderators.example\r\n")
	s.save()
	list, err := s.store.UnknownGroups(t.Context())
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v, %v", list, err)
	}
	if list[0].Authors[0] == list[1].Authors[0] {
		t.Error("an author has the same hash in two groups")
	}
	for _, suffix := range []string{"", "-wal"} {
		data, err := os.ReadFile(s.path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		for _, trace := range []string{"jane", "doe", "mail.example", "chief", "moderators.example"} {
			if bytes.Contains(bytes.ToLower(data), []byte(trace)) {
				t.Errorf("%s%s contains %q", metadata.Filename, suffix, trace)
			}
		}
	}
	other := newSite(t, metadata.Options{})
	other.count("alt.a", "jane.doe@mail.example", "")
	other.save()
	if foreign, err := other.store.UnknownGroups(t.Context()); err != nil || foreign[0].Authors[0] == list[0].Authors[0] {
		t.Errorf("two sites have the same hash: %v", err)
	}
}

func TestSubjectsAreSafeToShow(t *testing.T) {
	s := newSite(t, metadata.Options{})
	for _, c := range []struct{ subject, want string }{
		{"=?utf-8?Q?=1B[31mred=07?=", "[31mred"},
		{"=?utf-8?Q?a=1B]0;x=07=E2=80=AEb=0D=0Ac?=", "a]0;xb c"},
		{"tab\there", "tab here"},
	} {
		s.count("alt.a", "a@example.net", "Subject: "+c.subject+"\r\n")
		if got := s.group("alt.a").Subject; got != c.want {
			t.Errorf("%q is shown as %q; want %q", c.subject, got, c.want)
		}
	}
	s.count("alt.a", "a@example.net", "Subject: "+strings.Repeat("ü", 5000)+"\r\n")
	if got := s.group("alt.a").Subject; len(got) != 200 || !utf8.ValidString(got) {
		t.Errorf("a long subject has %d bytes: %q", len(got), got)
	}
	// Also if the database has something else.
	if err := s.store.ChangeUnknownGroups(t.Context(), []metadata.UnknownGroup{{Name: "alt.b", Subject: "x\x1b[2J\ny", Last: s.now}}, nil); err != nil {
		t.Fatal(err)
	}
	s.restart()
	if got := s.group("alt.b").Subject; got != "x[2J y" {
		t.Errorf("a stored subject is shown as %q", got)
	}
}

// propose makes a group a proposal.
func (s *site) propose(name string) {
	s.t.Helper()
	for i := range 3 {
		s.count(name, fmt.Sprintf("a%d@example.net", i%2), "")
	}
}

// However many names are invented, the table stays small, and a flood pushes
// out neither a proposal nor a group with more articles.
func TestAFloodOfInventedNames(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.propose("real.proposal")
	s.count("real.twice", "a@example.net", "")
	s.count("real.twice", "a@example.net", "")
	s.count("real.once", "a@example.net", "")
	for i := range 100_000 {
		s.count(fmt.Sprintf("spam.g%d", i), "a@example.net", "")
		if i%30_000 == 0 {
			s.save()
		}
	}
	check := func(when string) {
		t.Helper()
		names := s.names()
		if len(names) != unknowngroups.MaxGroups {
			t.Errorf("%s: %d groups; want %d", when, len(names), unknowngroups.MaxGroups)
		}
		for name, want := range map[string]bool{
			"real.proposal": true, "real.twice": true, "real.once": false,
			"spam.g0": false, "spam.g90001": false, "spam.g90002": true, "spam.g99999": true,
		} {
			if got := slices.Contains(names, name); got != want {
				t.Errorf("%s: %s is there: %v; want %v", when, name, got, want)
			}
		}
	}
	check("after the flood")
	s.restart()
	check("after a restart")
	if rows, err := s.store.UnknownGroups(t.Context()); err != nil || len(rows) != unknowngroups.MaxGroups {
		t.Errorf("%d rows, %v", len(rows), err)
	}
}

// A table full of names that each came twice does not keep a new group out.
func TestANewGroupGetsIntoAFullTable(t *testing.T) {
	s := newSite(t, metadata.Options{})
	const each = 20 // groups of one article
	for i := 0; i < unknowngroups.MaxGroups; i += each {
		names := make([]string, each)
		for j := range names {
			names[j] = fmt.Sprintf("spam.g%d", i+j)
		}
		for range 2 {
			s.count(strings.Join(names, ","), "a@example.net", "")
		}
	}
	s.propose("real.new")
	if !s.group("real.new").Proposal {
		t.Error("the new group is no proposal")
	}
}

// proposals makes this many proposals, each with some articles.
func (s *site) proposals(prefix string, number, articles int) {
	s.t.Helper()
	const each = 20 // groups of one article
	for i := 0; i < number; i += each {
		names := make([]string, each)
		for j := range names {
			names[j] = fmt.Sprintf("%s.g%d", prefix, i+j)
		}
		for a := range articles {
			s.count(strings.Join(names, ","), fmt.Sprintf("a%d@example.net", a%2), "")
		}
	}
}

// However many proposals a flood makes, a new group can still become one. It
// takes the place of the proposal with the fewest articles, and of these the one
// that is quiet for longest. Other names push out no proposal.
func TestProposalsDoNotFillTheTable(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.proposals("real", 20, 4)
	s.proposals("spam", unknowngroups.MaxGroups+unknowngroups.MaxProposals, 3)
	// The flood came 20 at a time. The oldest that are left are the block first.
	const first = unknowngroups.MaxGroups + 20
	check := func(when string, oldest int, more ...string) {
		t.Helper()
		proposed := map[string]bool{}
		for _, name := range s.table.Proposals() {
			proposed[name] = true
		}
		count := func(prefix string, from int) (n int) {
			for i := range 20 {
				if proposed[fmt.Sprintf("%s.g%d", prefix, from+i)] {
					n++
				}
			}
			return n
		}
		got := []int{len(proposed), count("real", 0), count("spam", first-20), count("spam", first), count("spam", first+20)}
		if want := []int{unknowngroups.MaxProposals, 20, 0, oldest, 20}; !slices.Equal(got, want) {
			t.Errorf("%s: %d proposals, with %d, %d, %d and %d of some blocks; want %d", when, got[0], got[1], got[2], got[3], got[4], want)
		}
		for _, name := range more {
			if !proposed[name] {
				t.Errorf("%s: %s is no proposal", when, name)
			}
		}
	}
	check("after the flood", 20)
	for i := range 2 * unknowngroups.MaxGroups {
		s.count(fmt.Sprintf("other.g%d", i), "a@example.net", "")
	}
	check("after other names", 20)
	s.propose("real.new")
	check("after a new proposal", 19, "real.new")
	s.restart()
	check("after a restart", 19, "real.new")
}

// Also if every proposal of the flood has more articles than a new one.
func TestANewGroupBecomesAProposalAmongLargerOnes(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.proposals("spam", unknowngroups.MaxProposals, 4)
	s.propose("real.new")
	if !s.group("real.new").Proposal {
		t.Error("the new group is no proposal")
	}
}

func TestQuietGroupsGo(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.propose("alt.old")
	s.now = s.now.Add(24 * time.Hour)
	s.count("alt.new", "a@example.net", "")
	s.save()
	s.now = s.now.Add(90*24*time.Hour - time.Second)
	s.restart()
	s.save()
	if got := s.names(); !slices.Equal(got, []string{"alt.new"}) {
		t.Errorf("after 90 days: %q", got)
	}
	s.restart()
	if got := s.names(); !slices.Equal(got, []string{"alt.new"}) {
		t.Errorf("after 90 days and a restart: %q", got)
	}
}

func TestGroupsAreRemoved(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.count("alt.a,alt.b,sci.a,sci.b", "a@example.net", "")
	s.save()
	s.table.Remove("alt.a", "alt.unknown")
	if got := s.table.RemoveMatching(func(name string) bool { return strings.HasPrefix(name, "sci.") }); got != 2 {
		t.Errorf("removed %d groups; want 2", got)
	}
	s.restart()
	if got := s.names(); !slices.Equal(got, []string{"alt.b"}) {
		t.Errorf("groups %q", got)
	}
	s.table.Remove("alt.b")
	s.count("alt.b", "b@example.net", "")
	s.restart()
	if got := s.group("alt.b"); got.Articles != 1 || got.Authors != 1 {
		t.Errorf("a group that came back: %+v", got)
	}
}

// failing fails each new connection to the database, once it is switched on.
type failing struct {
	driver.Connector
	on *bool
}

type failingConn struct {
	driver.Conn
	on *bool
}

var errDisk = errors.New("the disk is gone")

func (f failing) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := f.Connector.Connect(ctx)
	return failingConn{conn, f.on}, err
}

func (c failingConn) Begin() (driver.Tx, error) {
	if *c.on {
		return nil, errDisk
	}
	return c.Conn.Begin() //nolint:staticcheck
}

func TestAFailedSaveIsMadeUpFor(t *testing.T) {
	broken := false
	s := newSite(t, metadata.Options{Connector: func(c driver.Connector) driver.Connector { return failing{c, &broken} }})
	s.count("alt.a,alt.b", "a@example.net", "")
	s.save()
	broken = true
	s.count("alt.a,alt.c", "b@example.net", "")
	s.table.Remove("alt.b")
	if err := s.table.Save(t.Context()); !errors.Is(err, errDisk) {
		t.Fatalf("Save = %v", err)
	}
	broken = false
	s.restart()
	if got := s.names(); !slices.Equal(got, []string{"alt.a", "alt.c"}) || s.group("alt.a").Articles != 2 {
		t.Errorf("groups %q", got)
	}
}

func TestAnUnchangedTableIsNotWritten(t *testing.T) {
	s := newSite(t, metadata.Options{})
	s.count("alt.a", "a@example.net", "")
	s.save()
	if err := s.store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.save()
	if s.store.Changed() {
		t.Error("an unchanged table was written")
	}
}

func TestConcurrentUse(t *testing.T) {
	s := newSite(t, metadata.Options{})
	var parsed []article.Parsed
	for i := range 200 {
		parsed = append(parsed, parse(t, "alt.a,alt.b", "<x@x.example>", fmt.Sprintf("a%d@example.net", i), ""))
	}
	var work sync.WaitGroup
	for worker := range 4 {
		work.Go(func() {
			for i, p := range parsed {
				s.table.Count(p, fmt.Sprintf("peer%d", (worker+i)%20))
			}
		})
	}
	work.Go(func() {
		for range 20 {
			s.table.Groups()
			if err := s.table.Save(t.Context()); err != nil {
				t.Error(err)
			}
		}
	})
	work.Wait()
	s.restart()
	if got := s.group("alt.a"); got.Articles != 800 {
		t.Errorf("%d articles; want 800", got.Articles)
	}
}

// flooded returns a site whose table is full, and articles with new names.
func flooded(b *testing.B, articles int) (*site, []article.Parsed) {
	s := newSite(b, metadata.Options{})
	for i := range unknowngroups.MaxGroups {
		s.count(fmt.Sprintf("alt.full.g%d", i), "a@example.net", "")
	}
	fresh := make([]article.Parsed, articles)
	for i := range fresh {
		fresh[i] = parse(b, fmt.Sprintf("spam.g%d", i), "<1@x.example>", "Jane <jane@example.net>", "")
	}
	return s, fresh
}

// Each article invents a name, and the table is full.
func BenchmarkCountInventedNames(b *testing.B) {
	s, fresh := flooded(b, 50_000)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		s.table.Count(fresh[i%len(fresh)], "peer")
		i++
	}
}

// Each article makes a proposal, and the table has as many as it can.
func BenchmarkCountNewProposals(b *testing.B) {
	s := newSite(b, metadata.Options{})
	s.proposals("alt.full", unknowngroups.MaxProposals, 3)
	fresh := make([]article.Parsed, 60_000)
	for i := range fresh {
		fresh[i] = parse(b, fmt.Sprintf("spam.g%d", i/3), "<1@x.example>", fmt.Sprintf("a%d@example.net", i%2), "")
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		s.table.Count(fresh[i%len(fresh)], "peer")
		i++
	}
}

// Every row of a full table has changed.
func BenchmarkSaveAll(b *testing.B) {
	s, _ := flooded(b, 0)
	names := s.names()
	for b.Loop() {
		b.StopTimer()
		for part := range slices.Chunk(names, 20) {
			s.count(strings.Join(part, ","), "a@example.net", "")
		}
		b.StartTimer()
		s.save()
	}
}
