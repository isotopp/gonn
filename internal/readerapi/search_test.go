package readerapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/searchlimit"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/userdb"
)

// headers is a header file that follows the shelf, as in the daemon. A test can
// stand in between.
type headers struct {
	*headerfollow.Follower
	// off lets the file look as if it was being made.
	off atomic.Bool
	// asking, when set, runs before each search, and forged changes the hits of
	// a search or thread.
	asking func(ctx context.Context) error
	forged func([]headerfile.Hit) []headerfile.Hit
	asked  int
	// slow is how long a question about a thread takes.
	slow time.Duration
}

func (h *headers) Complete() bool { return !h.off.Load() && h.Follower.Complete() }

func (h *headers) Search(ctx context.Context, query headerfile.Query) ([]headerfile.Hit, error) {
	h.asked++
	if h.asking != nil {
		if err := h.asking(ctx); err != nil {
			return nil, err
		}
	}
	return h.forge(h.Follower.Search(ctx, query))
}

func (h *headers) Thread(ctx context.Context, ids []string, limit int) ([]headerfile.Hit, error) {
	h.asked++
	time.Sleep(h.slow)
	return h.forge(h.Follower.Thread(ctx, ids, limit))
}

func (h *headers) forge(hits []headerfile.Hit, err error) ([]headerfile.Hit, error) {
	if h.forged != nil {
		hits = h.forged(hits)
	}
	return hits, err
}

// searcher is alice with a session, on 2026-12-16 at a shelf with a header
// file. She sees local.talk and local.other, and not other.hidden.
type searcher struct {
	*menuReader
	headers *headers
	manager *storage.Manager
}

// searchSpool is the size of the buffer.
const searchSpool = 1 << 20

// testSearch runs a test in parallel with the others, and testSearchAlone one
// that needs the log.
func testSearch(t *testing.T, run func(*testing.T, *searcher)) {
	t.Helper()
	t.Parallel()
	testSearchAlone(t, run)
}

func testSearchAlone(t *testing.T, run func(*testing.T, *searcher)) {
	t.Helper()
	testAlone(t, func(t *testing.T, a *api) {
		time.Sleep(time.Until(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)))
		s, manager := newShelf(t, searchSpool)
		defer s.close()
		file := &headers{Follower: headerfollow.Start(t.Context(), headerfollow.Options{
			Dir: filepath.Join(a.dir, headerfollow.Dirname), Enabled: true, Articles: s.index, Read: manager.ReadArticle,
			Paused: func() string { return "" }, Count: func() (int64, int64, bool) { return 0, 0, false },
		})}
		defer file.Stop()
		a.core = reader.New(reader.Options{
			Admission: admission.New(admission.Options{History: s.index, Storage: manager, Articles: site.DefaultArticleSettings()}),
			Articles:  s, Storage: manager, Headers: file,
		}, a.settings)
		a.carry(groups.Group{Name: "local.talk"}, groups.Group{Name: "local.other"}, groups.Group{Name: "other.hidden"})
		server := httptest.NewTestServer(t, withPatience(readerapi.New(readerapi.Options{Readers: a.core, Users: a.users, Logins: a.logins})))
		defer server.Close()
		a.client = server.Client()
		run(t, &searcher{menuReader: &menuReader{api: a, shelf: s, cookie: a.session()}, headers: file, manager: manager})
	})
}

// settle waits until the header file has all articles.
func (s *searcher) settle() { time.Sleep(3 * time.Second) }

const noon = "Wed, 16 Dec 2026 11:00:00 +0000"

// article files an article with a subject. references can be empty.
func (s *searcher) article(id, newsgroups, subject, references string) {
	s.api.t.Helper()
	rest := "From: Anna Sample <anna@example.net>\nSubject: " + subject + "\n"
	if references != "" {
		rest += "References: " + references + "\n"
	}
	s.file(id, newsgroups, noon, rest+"\ntext\n")
}

type searchAnswer struct {
	Hits []struct {
		Group  string
		Number int64
		Groups []struct {
			Group  string
			Number int64
		}
		MessageID, Subject, From string
		Date                     time.Time
		Lines                    int
		State                    string
	}
	Next      *string
	OnlyGroup string
}

// ids are the left parts of the Message-IDs of the hits.
func (a searchAnswer) ids() string {
	var ids []string
	for _, hit := range a.Hits {
		id, _, _ := strings.Cut(hit.MessageID, "@")
		ids = append(ids, id[1:])
	}
	return strings.Join(ids, " ")
}

// searchPath makes a path from the names and values of options.
func searchPath(options ...string) string {
	query := make(url.Values)
	for i := 0; i < len(options); i += 2 {
		query.Add(options[i], options[i+1])
	}
	return readerapi.Prefix + "search?" + query.Encode()
}

func (s *searcher) search(options ...string) searchAnswer {
	s.api.t.Helper()
	var answer searchAnswer
	got := s.expect(200, "", "GET", searchPath(options...), "", s.cookie)
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil || strings.Contains(got.body, "hidden") {
		s.api.t.Fatalf("%v in %s", err, got.body)
	}
	return answer
}

// pages gets all pages of a search. It returns the hits, with a bar between
// two pages.
func (s *searcher) pages(options ...string) string {
	s.api.t.Helper()
	var pages []string
	answer := s.search(options...)
	for ; answer.Next != nil && len(pages) < 100; answer = s.search(append(options, "page", *answer.Next)...) {
		pages = append(pages, answer.ids())
	}
	return strings.Join(append(pages, answer.ids()), " | ")
}

// withAndWithoutFile runs do while the header file is there and while it is not. A
// search in one group finds the same.
func (s *searcher) withAndWithoutFile(do func(name string)) {
	for _, off := range []bool{false, true} {
		s.headers.off.Store(off)
		do(fmt.Sprintf("without file: %v", off))
	}
	s.headers.off.Store(false)
}

func TestSearch(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<old@example.net>", "local.talk", "Helm", "")
		s.file("<helmet@example.net>", "local.talk", noon, "From: =?utf-8?Q?J=C3=BCrgen?= <juergen@example.net>\nSubject: Fahrradhelm =?iso-8859-1?Q?f=FCr?= Kinder\n\nWhich?\n")
		s.file("<answer@example.net>", "local.talk,other.hidden,local.other", noon,
			"From: t.person@example.net (T. Person)\nSubject: Re: Fahrradhelm =?utf-8?B?ZsO8cg==?=\n Kinder\nReferences: <helmet@example.net>\n\nA red\none.\n")
		s.file("<secret@example.net>", "other.hidden", noon, "From: t.person@example.net\nSubject: Fahrradhelm\n\nNo.\n")
		s.mark(userdb.Change{Read: []userdb.Range{{First: 1, Last: 2}}})
		s.settle()

		got := s.expect(200, "", "GET", searchPath("subject", "helm", "count", "2"), "", s.cookie)
		got.isExample(t, "search.json")
		if got.header.Get("Cache-Control") != "no-store" {
			t.Errorf("headers: %v", got.header)
		}
		// The group that is asked for comes first, then one that she reads.
		if hit := s.search("subject", "helm red", "groups", "local.other"); len(hit.Hits) != 0 {
			t.Errorf("a word of the text only: %+v", hit)
		}
		if hit := s.search("subject", "helm", "groups", "local.other").Hits[0]; hit.Group != "local.other" || hit.Number != 1 || len(hit.Groups) != 2 {
			t.Errorf("in local.other: %+v", hit)
		}
		s.subscribed("local.other")
		if hit := s.search("subject", "helm").Hits[0]; hit.Group != "local.other" {
			t.Errorf("with a subscription: %+v", hit)
		}
		s.expect(401, "no_session", "GET", searchPath("subject", "helm"), "")
	})
}

// Which articles match, the same with the header file and without it.
func TestSearchWords(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.file("<a@x>", "local.talk", noon, "From: =?utf-8?Q?J=C3=BCrgen_M=C3=BCller?= <juergen@example.net>\nSubject: Fahrradhelm =?utf-8?Q?gr=C3=B6=C3=9Fer?= als Kopf\n\nx\n")
		s.file("<b@x>", "local.talk", noon, "From: Anna <anna@example.org>\nSubject: Kopf gr\xc3\xb6\xc3\x9fer als Helm\n\nx\n")
		s.file("<c@x>", "local.talk", noon, "From: b@example.net\nSubject: "+strings.Repeat("long ", 60)+"tail\n\nx\n")
		s.settle()
		s.withAndWithoutFile(func(name string) {
			for _, test := range []struct{ subject, author, want string }{
				{"HELM", "", "b a"},
				{"helm fahrrad", "", "a"},
				{"GRÖSSER kopf", "", "b a"},
				{"grosser", "", "b a"},
				{`"als kopf"`, "", "a"},
				{`"als  Kopf`, "", "a"},
				{`helm"kopf größer"`, "", "b"},
				{"“kopf größer” helm", "", "b"},
				{"„kopf größer“ helm", "", "b"},
				{`"" helm`, "", "b a"},
				{"", "müller", "a"},
				{"", "juergen@", "a"},
				{"", "jurgen example.net", "a"},
				{"", "example", "c b a"},
				{"helm", "anna", "b"},
				{"anna", "", ""},
				{"tail", "", "c"},
				{"nothing", "", ""},
			} {
				got := s.search("subject", test.subject, "author", test.author, "groups", "local.talk", "first", "", "last", "")
				if got.ids() != test.want || got.Next != nil {
					t.Errorf("%s: subject %q, author %q: %q, want %q", name, test.subject, test.author, got.ids(), test.want)
				}
			}
		})
	})
}

func TestSearchDays(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		for id, date := range map[string]string{
			"before": "Mon, 14 Dec 2026 23:59:59 +0000", "first": "Tue, 15 Dec 2026 00:00:00 +0000",
			"last": "Wed, 16 Dec 2026 00:59:59 +0100", "after": "Wed, 16 Dec 2026 00:00:00 +0000",
		} {
			s.file("<"+id+"@x>", "local.talk", date, "From: a@x\nSubject: day\n\nx\n")
		}
		s.settle()
		s.withAndWithoutFile(func(name string) {
			for _, test := range []struct{ first, last, want string }{
				{"2026-12-15", "2026-12-15", "first last"},
				{"2026-12-15", "", "after first last"},
				{"", "2026-12-14", "before"},
				{"2026-12-16", "", "after"},
				{"2026-12-16Z", "2026-12-31", "after"},
				{"2026-12-16+01:00", "2026-12-16+01:00", "after last"}, // From 23:00 UTC on.
				{"", "2026-12-15-01:00", "after before first last"},
				{"2026-12-17", "", ""},
				{"1900-01-01", "9999-12-31", "after before first last"},
				{"", "1900-01-01", ""},
			} {
				got := strings.Fields(s.search("subject", "day", "groups", "local.talk", "first", test.first, "last", test.last).ids())
				if slices.Sort(got); strings.Join(got, " ") != test.want {
					t.Errorf("%s: from %q to %q: %q, want %q", name, test.first, test.last, got, test.want)
				}
			}
		})
	})
}

// Hidden groups show nowhere: not in hits, pages, or in what differs between a
// pattern that names one and a pattern that names nothing.
func TestSearchHidesGroups(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		for i := range 6 {
			s.article(fmt.Sprintf("<%d@x>", i), "local.talk", "tea", "")
			s.article(fmt.Sprintf("<secret%d@x>", i), "other.hidden", "tea", "")
		}
		s.article("<both@x>", "other.hidden,local.talk", "tea", "")
		s.settle()
		s.withAndWithoutFile(func(name string) {
			for groups, want := range map[string]string{
				"local.*": "both 5 4 | 3 2 1 | 0", "local.talk,other.hidden": "both 5 4 | 3 2 1 | 0",
				"other.hidden": "", "no.such.group": "", "local.other": "", "!local.talk,local.*": "",
			} {
				if name == "without file: true" && groups == "local.*" {
					continue // It has two groups.
				}
				if got := s.pages("subject", "tea", "groups", groups, "count", "3"); got != want {
					t.Errorf("%s: %s has %q, want %q", name, groups, got, want)
				}
			}
			hidden := s.expect(200, "", "GET", searchPath("subject", "tea", "groups", "other.hidden"), "", s.cookie)
			none := s.expect(200, "", "GET", searchPath("subject", "tea", "groups", "no.such.group"), "", s.cookie)
			if hidden.text() != none.text() {
				t.Errorf("%s: a hidden group got %s, and none %s", name, hidden.text(), none.text())
			}
		})
		if got := s.pages("subject", "tea", "count", "7"); got != "both 5 4 3 2 1 0" {
			t.Errorf("a full last page: %s", got)
		}

		// Access that ends between two pages counts at once.
		first := s.search("subject", "tea", "count", "3")
		s.see("local.other")
		if got := s.search("subject", "tea", "count", "3", "page", *first.Next); len(got.Hits) != 0 || got.Next != nil {
			t.Errorf("after the access was taken away: %+v", got)
		}
	})
}

// The page of a search tells nothing: two that follow each other are not alike,
// and nobody else can use it.
func TestSearchPageIsSealed(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		for i := range 4 {
			s.article(fmt.Sprintf("<%d@x>", i), "local.talk", "tea", "")
		}
		s.settle()
		first := *s.search("subject", "tea", "count", "1").Next
		second := *s.search("subject", "tea", "count", "1", "page", first).Next
		same := 0
		for i := range first {
			if first[i] == second[i] {
				same++
			}
		}
		if len(first) != 22 || same > 8 {
			t.Errorf("the pages are %s and %s", first, second)
		}
		for _, page := range []string{"", "1", first[1:], first + "A", strings.Repeat("A", 22), "?" + first[1:]} {
			s.expect(400, "bad_request", "GET", searchPath("subject", "tea", "page", page), "", s.cookie)
		}
	})
}

// Articles that are gone are not in a page, which is filled with others.
func TestSearchLooksUpItsHits(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		var gone []string
		for i := range 40 {
			id := fmt.Sprintf("<%d@x>", i)
			s.article(id, "local.talk", "tea", "")
			if i%10 != 0 {
				gone = append(gone, id)
			}
		}
		s.settle()
		s.cancel(gone...)
		if got := s.pages("subject", "tea", "count", "3"); got != "30 20 10 | 0" {
			t.Errorf("among cancelled articles: %s", got)
		}
		s.cancel("<0@x>")
		if got := s.pages("subject", "tea", "count", "3"); got != "30 20 10" {
			t.Errorf("nothing but cancelled articles after a page: %s", got)
		}
		// These are overwritten, but still in the article store.
		for i := range 5 {
			s.article(fmt.Sprintf("<large%d@x>", i), "local.talk", "large", "")
			s.store(strings.Repeat("x", searchSpool/4))
		}
		if got := s.pages("subject", "tea"); got != "" {
			t.Errorf("after the buffer wrapped: %s", got)
		}
	})
}

// An article that the disk does not give is left out of a page and of a thread.
// The log names one of them, and not each at each search.
func TestSearchLeavesOutWhatCannotBeRead(t *testing.T) {
	log := logged(t)
	testSearchAlone(t, func(t *testing.T, s *searcher) {
		s.article("<a@x>", "local.talk", "tea", "")
		s.article("<b@x>", "local.talk", "tea", "<a@x>")
		s.article("<bad1@x>", "local.talk", "tea", "<a@x>")
		s.article("<bad2@x>", "local.talk", "tea", "<a@x>")
		s.settle()
		s.breakFrom("Message-ID: <bad1@x>")
		s.withAndWithoutFile(func(name string) {
			if got := s.pages("subject", "tea", "groups", "local.talk", "count", "1"); got != "b | a" {
				t.Errorf("%s: %s", name, got)
			}
			if got := s.thread(1); got.outline() != "a .b" {
				t.Errorf("%s: the thread is %s", name, got.outline())
			}
		})
		lines := func() int { return strings.Count(log.String(), "level=WARN") }
		if lines() != 1 || !strings.Contains(log.String(), "<bad") {
			t.Errorf("the log has %s", log)
		}
		time.Sleep(time.Hour)
		s.search("subject", "tea")
		if lines() != 2 {
			t.Errorf("an hour later the log has %s", log)
		}
	})
}

// If nothing can be read, an answer without hits would be a lie.
func TestSearchFailsWithTheStore(t *testing.T) {
	for name, fail := range map[string]func(*searcher){
		"the disk fails": func(s *searcher) { s.breakFrom("Message-ID: <0@x>") },
		"the buffer is closed": func(s *searcher) {
			s.cancel("<1@x>", "<2@x>", "<3@x>", "<4@x>", "<5@x>", "<6@x>", "<7@x>", "<8@x>", "<9@x>", "<10@x>", "<11@x>")
			_ = s.spool.Close()
		},
		"the article store is closed": func(s *searcher) { _ = s.index.Close(context.Background()) },
	} {
		t.Run(name, func(t *testing.T) {
			testSearch(t, func(t *testing.T, s *searcher) {
				for i := range 12 {
					s.article(fmt.Sprintf("<%d@x>", i), "local.talk", "tea", "")
				}
				s.settle()
				fail(s)
				s.withAndWithoutFile(func(string) {
					s.expect(500, "internal", "GET", searchPath("subject", "tea", "groups", "local.talk"), "", s.cookie)
				})
			})
		})
	}
}

// If very many hits have gone, a page ends before it is full, and the next one
// goes on there.
func TestSearchEndsAtItsLimit(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<old@x>", "local.talk", "tea", "")
		s.settle()
		old, err := s.headers.Follower.Search(t.Context(), headerfile.Query{MessageID: "<old@x>", Limit: 1})
		if err != nil || len(old) != 1 {
			t.Fatal(old, err)
		}
		stand := &standIn{rows: 10_000, old: old[0]}
		s.core = reader.New(reader.Options{Articles: s.shelf, Storage: s.manager, Headers: stand}, s.settings)
		server := httptest.NewTestServer(t, withPatience(readerapi.New(readerapi.Options{Readers: s.core, Users: s.users, Logins: s.logins})))
		defer server.Close()
		s.client = server.Client()
		var sizes []int
		var page []string
		for {
			got := s.search(append([]string{"subject", "tea"}, page...)...)
			sizes = append(sizes, len(got.Hits))
			if got.Next == nil {
				if got.ids() != "old" {
					t.Errorf("the last page has %q", got.ids())
				}
				break
			}
			page = []string{"page", *got.Next}
		}
		if len(sizes) != 2 && len(sizes) != 3 || stand.most > 500 {
			t.Errorf("the pages have %v hits, and at most %d were asked for", sizes, stand.most)
		}
	})
}

// standIn is a header file whose rows are all of articles that have gone,
// except for the oldest. Their history IDs begin at 1,000,000.
type standIn struct {
	rows, most int
	old        headerfile.Hit
}

func (*standIn) Complete() bool { return true }
func (*standIn) Thread(context.Context, []string, int) ([]headerfile.Hit, error) {
	return nil, nil
}
func (s *standIn) Search(_ context.Context, query headerfile.Query) ([]headerfile.Hit, error) {
	s.most = max(s.most, query.Limit)
	var hits []headerfile.Hit
	next := int64(1_000_000 + s.rows)
	if query.Before != 0 {
		next = min(next, query.Before-1)
	}
	for ; next > 1_000_000 && len(hits) < query.Limit; next-- {
		hits = append(hits, headerfile.Hit{ID: next, Groups: []headerfile.Group{{Name: "local.talk", Number: next}}})
	}
	if len(hits) < query.Limit && next >= s.old.ID {
		hits = append(hits, s.old)
	}
	return hits, nil
}

// Articles that arrive between two pages do not move what comes next, and the
// newest are first in a new search.
func TestSearchPagesWhileArticlesArrive(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		for i := range 5 {
			s.article(fmt.Sprintf("<%d@x>", i), "local.talk", "tea", "")
		}
		s.settle()
		options := []string{"subject", "tea", "count", "2", "groups", "local.talk"}
		page := func(before searchAnswer) searchAnswer { return s.search(append(options, "page", *before.Next)...) }
		first := s.search(options...)
		s.article("<new@x>", "local.talk", "tea", "")
		s.settle()
		if got := first.ids() + " | " + page(first).ids(); got != "4 3 | 2 1" {
			t.Errorf("with the file: %s", got)
		}
		s.headers.off.Store(true)
		first = s.search(options...)
		s.article("<newer@x>", "local.talk", "tea", "")
		if got := first.ids() + " | " + page(first).ids(); got != "new 4 | 3 2" {
			t.Errorf("without the file: %s", got)
		}
		s.settle()

		// A search goes on where it was when the file goes, and when it is there again.
		s.headers.off.Store(false)
		first = s.search(options...)
		s.headers.off.Store(true)
		second := page(first)
		s.headers.off.Store(false)
		third := page(second)
		if got := first.ids() + " | " + second.ids() + " | " + third.ids(); got != "newer new | 4 3 | 2 1" {
			t.Errorf("while the file comes and goes: %s", got)
		}
		if first.OnlyGroup != "" || second.OnlyGroup != "local.talk" || third.OnlyGroup != "local.talk" {
			t.Errorf("only group: %q, %q, %q", first.OnlyGroup, second.OnlyGroup, third.OnlyGroup)
		}
	})
}

// Without a complete file a search needs one group, however the pattern says so.
func TestSearchWithoutTheFile(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<a@x>", "local.talk", "tea", "")
		s.settle()
		s.headers.asked = 0
		s.headers.off.Store(true)
		for _, groups := range []string{"", "*", "local.*"} {
			s.expect(409, "group_needed", "GET", searchPath("subject", "tea", "groups", groups), "", s.cookie)
		}
		for _, groups := range []string{"local.talk", "*,!local.other"} {
			if got := s.search("subject", "tea", "groups", groups); got.ids() != "a" || got.OnlyGroup != "local.talk" {
				t.Errorf("%s: %+v", groups, got)
			}
		}
		if s.headers.asked != 0 {
			t.Errorf("a file that is not complete was asked %d times", s.headers.asked)
		}
		// It can go while a search runs.
		s.headers.off.Store(false)
		s.headers.asking = func(context.Context) error { s.headers.off.Store(true); return nil }
		if got := s.search("subject", "tea", "groups", "local.talk"); got.ids() != "a" || got.OnlyGroup != "local.talk" {
			t.Errorf("a file that goes meanwhile: %+v", got)
		}
		// Switched off for good, by the operator.
		s.headers.asking = nil
		s.headers.off.Store(false)
		s.headers.SetEnabled(false)
		s.settle()
		s.expect(409, "group_needed", "GET", searchPath("subject", "tea"), "", s.cookie)
	})
}

// A group can have long gaps in its numbers.
func TestSearchWithoutTheFilePassesGaps(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<first@x>", "local.talk", "tea", "")
		var gone []string
		for i := range 1500 {
			id := fmt.Sprintf("<%d@x>", i)
			gone = append(gone, id)
			s.record(id, s.store("x"), []string{"local.talk"}, nil)
		}
		s.article("<last@x>", "local.talk", "tea", "")
		s.cancel(gone...)
		s.headers.off.Store(true)
		if got := s.pages("subject", "tea", "groups", "local.talk", "count", "1"); got != "last | first" {
			t.Errorf("%s", got)
		}
	})
}

func TestSearchOptions(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		long := strings.Repeat("x", 501)
		for _, options := range [][]string{
			{}, {"subject", ""}, {"subject", ` "" `}, {"groups", "local.talk"}, {"first", "2026-12-16"},
			{"subject", long}, {"author", long}, {"subject", strings.Repeat("a ", 11), "author", strings.Repeat("a ", 10)},
			{"subject", "tea \u0301"},
			{"subject", "tea", "subject", "tea"}, {"subject", "tea", "words", "x"},
			{"subject", "tea", "groups", "a.*b"}, {"subject", "tea", "groups", strings.Repeat("a,", 1000) + "a"},
			{"subject", "tea", "first", "16.12.2026"}, {"subject", "tea", "last", "2026-12-16T00:00:00Z"},
			{"subject", "tea", "first", "2026-12-17", "last", "2026-12-16"},
			{"subject", "tea", "count", "0"}, {"subject", "tea", "count", "101"}, {"subject", "tea", "count", ""},
		} {
			s.expect(400, "bad_request", "GET", searchPath(options...), "", s.cookie)
		}
		s.expect(400, "bad_request", "GET", readerapi.Prefix+"search?subject=%zz", "", s.cookie)
		s.settle() // Until then, only one group can be searched.
		s.expect(200, "", "GET", searchPath("subject", "a b c d e f g h i j", "author", "a b c d e f g h i j", "count", "100"), "", s.cookie)
	})
}

// An account searches once at a time, and waits for XPAT as well. A client that
// goes away ends its search.
func TestSearchesWait(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<a@x>", "local.talk", "tea", "")
		s.settle()
		limit := s.core.Searches()
		other, err := limit.Begin(t.Context(), searchlimit.XPAT, accountID)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		for _, path := range []string{searchPath("subject", "tea"), threadPath(1)} {
			got := s.expect(503, "busy", "GET", path, "", s.cookie)
			if got.header.Get("Retry-After") != "1" {
				t.Errorf("headers: %v", got.header)
			}
		}
		if waited := time.Since(began); waited != 2*searchlimit.Wait {
			t.Errorf("two searches gave up after %v", waited)
		}
		time.AfterFunc(5*time.Second, other.End)
		if got := s.search("subject", "tea"); got.ids() != "a" {
			t.Errorf("after waiting: %+v", got)
		}

		searching := make(chan struct{})
		var ended error
		s.headers.asking = func(ctx context.Context) error {
			close(searching)
			<-ctx.Done()
			ended = ctx.Err()
			return ended
		}
		ctx, leave := context.WithCancel(t.Context())
		r, err := http.NewRequestWithContext(ctx, "GET", "https://news.example"+searchPath("subject", "tea"), nil)
		if err != nil {
			t.Fatal(err)
		}
		_, cookie, _ := strings.Cut(s.cookie, ": ")
		r.Header.Set("Cookie", cookie)
		go func() {
			<-searching
			leave()
		}()
		if resp, err := s.client.Do(r); err == nil {
			_ = resp.Body.Close()
			t.Error("a request that was given up got an answer")
		}
		synctest.Wait()
		if ended == nil || limit.Searches() != 0 {
			t.Errorf("the search ended with %v, and %d run", ended, limit.Searches())
		}
	})
}

// A row whose Message-ID is not that of the article at its place is no hit.
func TestSearchComparesTheMessageID(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<a@x>", "local.talk", "tea", "")
		s.article("<b@x>", "local.talk", "tea", "")
		s.settle()
		s.headers.forged = func(hits []headerfile.Hit) []headerfile.Hit {
			hits[0].Message++
			return hits
		}
		if got := s.search("subject", "tea"); got.ids() != "a" {
			t.Errorf("%+v", got)
		}
	})
}

func threadPath(number int64) string {
	return fmt.Sprintf("%sgroups/local.talk/articles/%d/thread", readerapi.Prefix, number)
}

type threadAnswer struct {
	Thread struct {
		Root, Subject string
		StartMissing  bool
		Articles      []struct {
			Group     string
			Number    int64
			MessageID string
			Depth     int
			State     string
		}
	}
	More      bool
	OnlyGroup string
}

// outline has the left part of each Message-ID after a dot for each step of its
// depth.
func (a threadAnswer) outline() string {
	var words []string
	for _, article := range a.Thread.Articles {
		id, _, _ := strings.Cut(article.MessageID, "@")
		words = append(words, strings.Repeat(".", article.Depth)+id[1:])
	}
	return strings.Join(words, " ")
}

func (s *searcher) thread(number int64) threadAnswer {
	s.api.t.Helper()
	var answer threadAnswer
	got := s.expect(200, "", "GET", threadPath(number), "", s.cookie)
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil || strings.Contains(got.body, "hidden") {
		s.api.t.Fatalf("%v in %s", err, got.body)
	}
	return answer
}

// at files an article some minutes after noon, so that a thread has an order.
func (s *searcher) at(minute int, id, newsgroups, references string) {
	s.api.t.Helper()
	rest := "From: Anna Sample <anna@example.net>\nSubject: Re: Tea\n"
	if references != "" {
		rest += "References: " + references + "\n"
	}
	s.file(id, newsgroups, fmt.Sprintf("Wed, 16 Dec 2026 11:%02d:00 +0000", minute), rest+"\ntext\n")
}

func TestThread(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.at(0, "<tea@example.net>", "local.talk", "")
		s.at(1, "<other@example.net>", "local.talk", "") // The same subject makes no thread here.
		s.at(2, "<green@example.net>", "local.talk,local.other", "<tea@example.net>")
		s.at(3, "<moved@example.net>", "local.other,other.hidden", "<tea@example.net> <green@example.net>")
		s.at(4, "<black@example.net>", "local.talk", "<tea@example.net>")
		s.mark(userdb.Change{Read: []userdb.Range{{First: 1, Last: 3}}, Later: []userdb.Range{{First: 4, Last: 4}}})
		s.settle()
		got := s.expect(200, "", "GET", threadPath(3), "", s.cookie)
		got.isExample(t, "thread.json")
		if got.header.Get("Cache-Control") != "no-store" {
			t.Errorf("headers: %v", got.header)
		}
		// It is the same from each article, and the group of the path counts.
		for _, number := range []int64{1, 4} {
			if answer := s.thread(number); answer.outline() != "tea .green ..moved .black" {
				t.Errorf("the thread of %d: %+v", number, answer)
			}
		}
		if answer := s.thread(2); answer.outline() != "other" || answer.Thread.StartMissing {
			t.Errorf("an article alone: %+v", answer)
		}
		s.cancel("<black@example.net>")
		if answer := s.thread(1); answer.outline() != "tea .green ..moved" {
			t.Errorf("after a cancel: %s", answer.outline())
		}
		for _, path := range []string{threadPath(4), threadPath(99), threadPath(0), strings.Replace(threadPath(1), "local.talk", "other.hidden", 1)} {
			s.expect(404, "not_found", "GET", path, "", s.cookie)
		}
		s.expect(401, "no_session", "GET", threadPath(1), "")
	})
}

// Threads of which something is missing, or came in another order.
func TestThreadsWithGaps(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.at(5, "<early@x>", "local.talk", "<a@x> <b@x> <c@x>") // Before the article it answers.
		s.at(1, "<a@x>", "local.talk", "")
		s.at(6, "<earlier@x>", "local.talk", "<early@x>")
		s.at(3, "<c@x>", "local.talk", "<b@x>") // b was never here, and c names only it.
		s.at(4, "<d@x>", "local.talk", "<a@x> <b@x> <c@x>")
		s.at(7, "<last@x>", "local.talk", "<a@x> <none@x>") // An answer to another one that is not here.
		s.settle()
		s.withAndWithoutFile(func(name string) {
			for number, want := range map[int64]string{
				5: "a .c ..d ..early ...earlier", // d
				1: "a .c ..d ..early ...earlier", // early
				6: "a .last",                     // last
			} {
				answer := s.thread(number)
				if answer.outline() != want || answer.Thread.StartMissing || answer.OnlyGroup == "" != (name == "without file: false") {
					t.Errorf("%s: %d: %+v; want %s", name, number, answer, want)
				}
			}
			// c alone does not tell of a, and a names nobody.
			if answer := s.thread(4); answer.outline() != "c .d .early ..earlier" || !answer.Thread.StartMissing {
				t.Errorf("%s: from the middle: %+v", name, answer)
			}
		})
	})
}

// Each article arrives before the one it answers. References that are cut short
// lead to the top step by step.
func TestThreadThatArrivedBackwards(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.at(4, "<d@x>", "local.talk", "<c@x>")
		s.at(3, "<c@x>", "local.talk", "<b@x>")
		s.at(2, "<b@x>", "local.talk", "<a@x>")
		s.at(1, "<a@x>", "local.talk", "")
		s.settle()
		s.withAndWithoutFile(func(name string) {
			for number := range int64(4) {
				if got := s.thread(number + 1).outline(); got != "a .b ..c ...d" {
					t.Errorf("%s: %d: %s", name, number+1, got)
				}
			}
		})
	})
}

// However many articles in a row arrived before the one that they answer, all
// are found. If that takes too long, the answer says that there may be more.
func TestLongThreadThatArrivedBackwards(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		const last = 7
		var want []string
		for i := last; i >= 0; i-- {
			above := ""
			if i > 0 {
				above = fmt.Sprintf("<%d@x>", i-1)
			}
			s.at(i, fmt.Sprintf("<%d@x>", i), "local.talk", above)
			want = append([]string{strings.Repeat(".", i) + fmt.Sprint(i)}, want...)
		}
		s.settle()
		s.withAndWithoutFile(func(name string) {
			if got := s.thread(last + 1); got.outline() != strings.Join(want, " ") || got.More {
				t.Errorf("%s: %s, more %v", name, got.outline(), got.More)
			}
		})
		s.headers.slow = 4 * time.Second
		if got := s.thread(last + 1); got.outline() != strings.Join(want[:4], " ") || !got.More {
			t.Errorf("a slow file: %s, more %v", got.outline(), got.More)
		}
	})
}

// A hidden article is as one that is not here: also its answers do not tell.
func TestThreadHidesArticles(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		for i, middle := range []string{"other.hidden", "no.group"} {
			file := func(minute int, name, newsgroups string, references ...string) {
				for j := range references {
					references[j] = fmt.Sprintf("<%s%d@x>", references[j], i)
				}
				s.at(minute, fmt.Sprintf("<%s%d@x>", name, i), newsgroups, strings.Join(references, " "))
			}
			file(1, "a", "local.talk")
			if middle == "other.hidden" {
				file(2, "b", middle, "a")
			}
			file(3, "c", "local.talk", "a", "b")
			file(4, "d", "local.talk", "a", "b", "c")
		}
		s.settle()
		for number := range int64(3) {
			hidden, missing := s.thread(number+1).outline(), s.thread(number+4).outline()
			if hidden != strings.ReplaceAll(missing, "1", "0") {
				t.Errorf("article %d: with a hidden article %q, and without it %q", number+1, hidden, missing)
			}
		}
		if got := s.thread(3).outline(); got != "a0 .c0 ..d0" {
			t.Errorf("from below: %q", got)
		}
	})
}

// Hashes in the header file can collide. Only an article whose References really
// name the thread is part of it.
func TestThreadComparesMessageIDs(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.at(1, "<a@x>", "local.talk", "")
		s.at(2, "<b@x>", "local.talk", "<a@x>")
		s.at(3, "<alien@x>", "local.talk", "<elsewhere@x>")
		s.settle()
		alien, err := s.headers.Follower.Search(t.Context(), headerfile.Query{MessageID: "<alien@x>", Limit: 1})
		if err != nil || len(alien) != 1 {
			t.Fatal(alien, err)
		}
		s.headers.forged = func(hits []headerfile.Hit) []headerfile.Hit {
			return append(slices.Clone(alien), hits...) // As if its Parent had the hash of a.
		}
		if got := s.thread(1); got.outline() != "a .b" {
			t.Errorf("%s", got.outline())
		}
	})
}

// An answer has at most 1,000 articles: those above the one asked for, itself,
// and the nearest.
func TestThreadIsLimited(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.at(0, "<root@x>", "local.talk", "")
		for i := range 1005 {
			s.at(1, fmt.Sprintf("<%d@x>", i), "local.talk", "<root@x>")
		}
		s.at(2, "<end@x>", "local.talk", "<root@x> <1004@x>")
		s.settle()
		got := s.thread(1007)
		outline := " " + got.outline() + " "
		if len(got.Thread.Articles) != 1000 || !got.More || !strings.HasPrefix(outline, " root .") || !strings.Contains(outline, " .1004 ..end ") {
			t.Errorf("%d articles, more %v: %.60s", len(got.Thread.Articles), got.More, outline)
		}
	})
}

// References come from strangers.
func TestThreadWithHostileReferences(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.at(1, "<loop1@x>", "local.talk", "<loop2@x>")
		s.at(2, "<loop2@x>", "local.talk", "<loop1@x>")
		s.at(3, "<self@x>", "local.talk", "<self@x>")
		s.at(4, "<swap1@x>", "local.talk", "<p@x> <q@x>")
		s.at(5, "<swap2@x>", "local.talk", "<q@x> <p@x> <swap1@x>")
		// Each names 29 that are not here and the one before.
		for i := range 40 {
			var references []string
			for j := range 29 {
				references = append(references, fmt.Sprintf("<none-%d-%d@x>", i, j))
			}
			s.at(6, fmt.Sprintf("<%d@x>", i), "local.talk", strings.Join(append(references, fmt.Sprintf("<%d@x>", i-1)), "\n "))
		}
		s.settle()
		for number, want := range map[int64]int{1: 2, 2: 2, 3: 1, 4: 2, 5: 2} {
			if got := s.thread(number); len(got.Thread.Articles) != want {
				t.Errorf("article %d: %s", number, got.outline())
			}
		}
		if got := s.thread(45); len(got.Thread.Articles) < 5 {
			t.Errorf("a long chain: %s", got.outline())
		}
	})
}

func TestSearchInAnEmptyGroup(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.withAndWithoutFile(func(name string) {
			if got := s.search("subject", "tea", "groups", "local.other"); len(got.Hits) != 0 || got.Next != nil {
				t.Errorf("%s: %+v", name, got)
			}
		})
		if left := s.core.Searches().Searches(); left != 0 {
			t.Errorf("%d searches still run", left)
		}
	})
}
