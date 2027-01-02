package readerapi_test

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/userdb"
)

// Threads with decoded names and subjects, the beginning of one read, and the
// state of each article. Rules select and hide. Asking changes nothing.
func TestMenu(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.file("<tea@example.net>", "local.talk", "Wed, 16 Dec 2026 08:00:00 +0000",
			"From: =?utf-8?Q?J=C3=BCrgen?= <juergen@example.net>\nSubject: Tee =?iso-8859-1?Q?f=FCr?= alle\n\nWhich?\n")
		m.file("<yes@example.net>", "local.talk", "Wed, 16 Dec 2026 09:10:00 +0100",
			"From: t.person@example.net (T. Person)\nSubject: Re: Tee =?utf-8?B?ZsO8cg==?=\n alle\nReferences: <tea@example.net>\n\nGreen.\n")
		m.file("<spam@example.net>", "local.talk", "Wed, 16 Dec 2026 08:20:00 +0000", "From: s@example.net\nSubject: Buy\n\nNow.\n")
		m.file("<thanks@example.net>", "local.talk", "Wed, 16 Dec 2026 09:00:00 +0000",
			"From: =?utf-8?Q?J=C3=BCrgen?= <juergen@example.net>\nSubject: Thanks (was: Tee)\nReferences: <tea@example.net>\n <yes@example.net>\n\nThank\nyou.\n")
		m.file("<go@example.net>", "local.talk", "Wed, 16 Dec 2026 08:30:00 +0000", "From: r.sample@example.net\nSubject: Go 1.28\n\na\nb\nc\n")
		m.file("<money@example.net>", "local.talk", "Wed, 16 Dec 2026 08:40:00 +0000", "From: s@example.net\nSubject: Make money fast\n\nNow.\n")
		m.cancel("<spam@example.net>")
		m.rule("select", "thread", "<tea@example.net>", "local.talk")
		m.rule("hide", "subject", "Make money fast", "*")
		m.mark(userdb.Change{Read: []userdb.Range{{First: 1, Last: 1}},
			Selected: []userdb.Range{{First: 2, Last: 2}}, Later: []userdb.Range{{First: 5, Last: 5}}})

		for range 2 {
			m.expect(200, "", "GET", menuPath("local.talk", ""), "", m.cookie).isExample(t, "menu.json")
		}
		all := m.menu("local.talk", "?all=1")
		if got := all.outline(); got != "1R .2S ..4S1 | 5L" {
			t.Errorf("with all=1: %s", got)
		}
		if first := all.Threads[0]; first.Subject != "Tee für alle" || first.StartMissing || first.Older != 0 {
			t.Errorf("the whole thread: %+v", first)
		}
		if got := m.expect(200, "", "GET", menuPath("local.other", ""), "", m.cookie); got.body != `{"group":"local.other","through":0,"olderUnread":0,"hidden":0,"hiddenArticles":[],"threads":[]}`+"\n" {
			t.Errorf("an empty group: %s", got.body)
		}
	})
}

// talk files an article in local.talk at a minute after eight.
func (m *menuReader) talk(id string, minute int, subject string, references ...string) {
	m.api.t.Helper()
	rest := "From: a@example.net\nSubject: " + subject + "\n"
	if len(references) > 0 {
		rest += "References: " + strings.Join(references, " ") + "\n"
	}
	m.file(id, "local.talk", fmt.Sprintf("Wed, 16 Dec 2026 08:%02d:00 +0000", minute), rest+"\ntext\n")
}

// Nothing above through appears, and what goes while the menu is made is
// left out of it, or in it as a whole.
func TestMenuWhileArticlesComeAndGo(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.talk("<gone@x>", 1, "Gone")
		for i := range 20 {
			m.talk(fmt.Sprintf("<%d@x>", i), 10+i, fmt.Sprintf("Subject %d", i))
		}
		// It answers an article that arrives later.
		m.talk("<early@x>", 40, "Re: Late", "<late@x>")
		var once sync.Once
		m.reading = func(string) {
			once.Do(func() {
				m.talk("<late@x>", 39, "Late")
				m.cancel("<gone@x>", "<19@x>")
			})
		}
		got := m.menu("local.talk", "")
		if got.Through != 22 || len(got.Threads) < 20 || slices.Max(got.numbers()) != 22 {
			t.Errorf("the menu goes to %d with %d threads: %s", got.Through, len(got.Threads), got.outline())
		}
		if last := got.Threads[len(got.Threads)-1]; last.Subject != "Re: Late" || !last.StartMissing || last.Older != 0 {
			t.Errorf("the answer to the late article: %+v", last)
		}
		got = m.menu("local.talk", "")
		if numbers := sorted(got.numbers()); got.Through != 23 || len(numbers) != 21 || numbers[0] != 2 || slices.Contains(numbers, 21) {
			t.Errorf("the next menu goes to %d: %v", got.Through, numbers)
		}
	})
}

// Each group has its own numbers and marks. Only what is in this group counts
// as older, and a hidden group is like an unknown one.
func TestMenuOfCrosspostsAndHiddenGroups(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		const text = "From: a@example.net\nSubject: Both\n\ntext\n"
		m.talk("<first@x>", 0, "First")
		m.file("<hidden@x>", "other.hidden", "Wed, 16 Dec 2026 08:01:00 +0000", text)
		m.file("<both@x>", "other.hidden,local.other,local.talk", "Wed, 16 Dec 2026 08:02:00 +0000", text)
		m.talk("<answer@x>", 3, "Re: Both", "<hidden@x>", "<both@x>")
		m.mark(userdb.Change{Read: []userdb.Range{{First: 2, Last: 2}}})

		got := m.menu("local.talk", "")
		if got.outline() != "1 | 3" || !got.Threads[1].StartMissing || got.Threads[1].Older != 1 {
			t.Errorf("the menu of local.talk: %+v", got)
		}
		if got := m.menu("local.other", ""); got.outline() != "1" || got.Threads[0].Subject != "Both" {
			t.Errorf("the menu of local.other: %+v", got)
		}
		hidden := m.expect(http.StatusNotFound, "not_found", "GET", menuPath("other.hidden", ""), "", m.cookie)
		if unknown := m.do("GET", menuPath("local.unknown", ""), "", m.cookie); unknown.text() != hidden.text() {
			t.Errorf("a hidden group gets %s, an unknown one %s", hidden.text(), unknown.text())
		}
		m.expect(http.StatusUnauthorized, "no_session", "GET", menuPath("local.talk", ""), "")
	})
}

// The options choose among the unread articles, and olderUnread counts those
// they leave out.
func TestMenuOptions(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		for i := 1; i <= 9; i++ {
			m.talk(fmt.Sprintf("<%d@x>", i), i, fmt.Sprintf("Subject %d", i))
		}
		m.cancel("<8@x>")
		m.mark(userdb.Change{Read: []userdb.Range{{First: 3, Last: 5}}})
		for _, c := range []struct {
			query, want string
			older       int64
		}{
			{"", "1 | 2 | 6 | 7 | 9", 0},
			{"?newest=5", "1 | 2 | 6 | 7 | 9", 0},
			{"?newest=4", "2 | 6 | 7 | 9", 1},
			{"?newest=1", "9", 5}, // 8 was cancelled, but the count goes by the numbers.
			{"?newest=4&all=1", "5R | 6 | 7 | 9", 2},
			{"?since=2026-12-16T08:07:00Z", "7 | 9", 3},
			{"?since=2026-12-16T09:02:00%2B01:00&all=1", "2 | 3R | 4R | 5R | 6 | 7 | 9", 1},
			{"?since=2026-12-16T08:07:00Z&newest=3", "7 | 9", 3},
			{"?since=2027-01-01T00:00:00Z", "", 5},
		} {
			if got := m.menu("local.talk", c.query); got.outline() != c.want || got.OlderUnread != c.older || got.Through != 9 {
				t.Errorf("menu%s = %s, %d older unread, through %d; want %s, %d, 9", c.query, got.outline(), got.OlderUnread, got.Through, c.want, c.older)
			}
		}
		for _, query := range []string{"newest=0", "newest=-1", "newest=5001", "newest=many", "newest=", "newest=1&newest=2",
			"since=yesterday", "since=2026-12-16", "since=2026-12-16T09:02:00+01:00", "all=yes", "all=", "sicne=x", "newest=%zz"} {
			m.expect(http.StatusBadRequest, "bad_request", "GET", menuPath("local.talk", "?"+query), "", m.cookie)
		}
	})
}

// A menu has the newest 5,000 articles.
func TestMenuOfOneArticleTooMany(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		token := m.store("Path: x\nFrom: a@example.net\nSubject: Same\nDate: Wed, 16 Dec 2026 08:00:00 +0000\n\ntext\n")
		var filing sync.WaitGroup
		for i := range 5001 {
			filing.Go(func() { m.record(fmt.Sprintf("<%d@x>", i), token, []string{"local.talk"}, nil) })
		}
		filing.Wait()
		got := m.menu("local.talk", "")
		if numbers := sorted(got.numbers()); len(numbers) != 5000 || numbers[0] != 2 || got.OlderUnread != 1 {
			t.Errorf("%d articles from %d, %d older unread", len(numbers), numbers[0], got.OlderUnread)
		}
		// With one gone, the next older one takes its place.
		m.record("<cancel@x>", token, []string{"control.cancel"}, func(f articles.Filing) error { return f.Withdraw("<17@x>") })
		if got := m.menu("local.talk", ""); len(got.numbers()) != 5000 || got.OlderUnread != 0 {
			t.Errorf("with one cancelled: %d articles, %d older unread", len(got.numbers()), got.OlderUnread)
		}
	})
}

// What strangers write into a header is text of a limited length, and dates
// that cannot be are replaced by that of the injection.
func TestMenuOfHostileHeaders(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		for i, c := range []struct{ date, header, subject, from, want string }{
			{"Wed, 16 Dec 2026 08:00:00 +0000", "From: a@example.net\nSubject: =?utf-8?Q?a=0Ab=1B[1m<b>?=\n", "a b[1m<b>", "a@example.net", "2026-12-16T08:00:00Z"},
			{"Wed, 16 Dec 2026 08:01:00 +0000", "From: a@example.net\nSubject: " + strings.Repeat("=?utf-8?B?w7zDvMO8w7zDvA==?= x ", 3000) + "\n",
				"üüüüü x üüüüü x ", "a@example.net", "2026-12-16T08:01:00Z"},
			{"Fri, 31 Dec 9999 23:59:00 -1200", "From: \"Doe, J. \\\"Jo\\\"\" <a@example.net>\nInjection-Date: Wed, 16 Dec 2026 08:02:00 +0000\nSubject: Future\n", "Future", `Doe, J. "Jo"`, "2026-12-16T08:02:00Z"},
			{"Sat, 1 Jan 0000 00:00:00 +1200", "From: <a@example.net> (The (first) A), B <b@example.net>\nInjection-Date: Wed, 16 Dec 2026 08:03:00 +0000\nSubject: Past\n", "Past", "The (first) A", "2026-12-16T08:03:00Z"},
			{"Wed, 16 Dec 2026 08:04:00 +0000", "From: =?utf-8?Q?boss=40example.com?= <a@example.net>\nSubject: Name\n", "Name", `"boss@example.com" <a@example.net>`, "2026-12-16T08:04:00Z"},
		} {
			m.file(fmt.Sprintf("<%d@x>", i), "local.talk", c.date, c.header+"\ntext\n")
			thread := m.menu("local.talk", "?newest=1").Threads[0]
			article := thread.Articles[0]
			if i == 1 {
				if n := utf8.RuneCountInString(thread.Subject); n != 200 || !strings.HasPrefix(thread.Subject, c.subject) || !strings.HasSuffix(thread.Subject, "…") {
					t.Errorf("a long subject has %d characters: %q", n, thread.Subject)
				}
			} else if thread.Subject != c.subject {
				t.Errorf("subject %q; want %q", thread.Subject, c.subject)
			}
			if date := article.Date.Format("2006-01-02T15:04:05Z07:00"); article.From != c.from || date != c.want {
				t.Errorf("%s: from %q at %s; want %q at %s", thread.Subject, article.From, date, c.from, c.want)
			}
		}
	})
}

// The reader's other devices need not wait for the articles, and nobody reads
// on for a client that has gone.
func TestMenuHoldsNothingWhileItReads(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.talk("<0@x>", 0, "Subject 0")
		m.reading = func(string) {
			// An unused database is closed after ten minutes.
			time.Sleep(11 * time.Minute)
			if files := m.files(); len(files) != 1 {
				t.Errorf("the database is open while an article is read: %v", files)
			}
		}
		m.menu("local.talk", "")

		for i := 1; i < 100; i++ {
			m.talk(fmt.Sprintf("<%d@x>", i), i%60, "Subject")
		}
		ctx, leave := context.WithCancel(t.Context())
		var reads atomic.Int32
		m.reading = func(string) {
			reads.Add(1)
			leave()
			time.Sleep(time.Second)
		}
		r, err := http.NewRequestWithContext(ctx, "GET", "https://news.example"+menuPath("local.talk", ""), nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Cookie", strings.TrimPrefix(m.cookie, "Cookie: "))
		if resp, err := m.client.Do(r); err == nil {
			resp.Body.Close()
			t.Error("the request was answered")
		}
		time.Sleep(time.Minute)
		if n := reads.Load(); n == 0 || n > 10 {
			t.Errorf("%d articles were read for a client that left", n)
		}
	})
}

// Half of the processors stay free for the feeds, however many menus are
// asked for at once.
func TestMenusTogetherUseHalfOfTheProcessors(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		for i := range 40 {
			m.talk(fmt.Sprintf("<%d@x>", i), i, fmt.Sprintf("Subject %d", i))
		}
		var now, most atomic.Int32
		m.reading = func(string) {
			count := now.Add(1)
			for old := most.Load(); count > old && !most.CompareAndSwap(old, count); old = most.Load() {
			}
			time.Sleep(time.Second)
			now.Add(-1)
		}
		const menus, readers = 8, 4 // Those of one menu at once.
		var asked sync.WaitGroup
		for range menus {
			asked.Go(func() {
				if got := m.menu("local.talk", ""); len(got.Threads) != 40 {
					t.Errorf("%d threads; want 40", len(got.Threads))
				}
			})
		}
		asked.Wait()
		if want := int32(min(max(1, runtime.GOMAXPROCS(0)/2), menus*readers)); most.Load() != want {
			t.Errorf("%d articles were read at once; want %d", most.Load(), want)
		}
	})
}
