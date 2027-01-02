package readerapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/userdb"
)

// shelf is a spool and the metadata of its articles, filed without the
// checks of admission.
type shelf struct {
	t     testing.TB
	index *articles.Store
	spool *spool.Buffer
	path  string // of spool
	// reading, when set, runs before an article is looked up.
	reading func(messageID string)
}

func newShelf(t testing.TB, size int64) (*shelf, *storage.Manager) {
	t.Helper()
	dir := t.TempDir()
	s := &shelf{t: t, index: articlestest.Open(t, dir, articles.Options{})}
	var err error
	path := filepath.Join(dir, "default.cycbuff")
	s.path = path
	if err := spool.Create(path, size); err != nil {
		t.Fatal(err)
	}
	if s.spool, err = spool.Open(path); err != nil {
		t.Fatal(err)
	}
	// The buffer counts as that of junk, for the tests that switch that on.
	config := storage.Configuration{
		Buffers: []storage.BufferSettings{{Name: "default"}}, Metabufs: []storage.MetabufSettings{
			{Name: groups.Junk, Members: []string{"default"}}, {Name: groups.Spam, Members: []string{"default"}},
		},
	}
	return s, storage.Fixed(config, map[string]*spool.Buffer{"default": s.spool}, s.index)
}

func (s *shelf) close() {
	_ = s.index.Close(context.Background())
	_ = s.spool.Close()
}

// The shelf is the article store of the reader core.
func (s *shelf) GroupArticles(ctx context.Context, group string, first, last int64, limit int) ([]articles.GroupArticle, error) {
	return s.index.GroupArticles(ctx, group, first, last, limit)
}
func (s *shelf) PreviousGroupArticle(ctx context.Context, group string, before int64) (articles.GroupArticle, bool, error) {
	return s.index.PreviousGroupArticle(ctx, group, before)
}
func (s *shelf) GroupWatermarks(ctx context.Context, group string) (articles.GroupWatermarks, error) {
	return s.index.GroupWatermarks(ctx, group)
}
func (s *shelf) GroupSummary(ctx context.Context, group string) (articles.GroupSummary, error) {
	return s.index.GroupSummary(ctx, group)
}
func (s *shelf) IndexedArticle(ctx context.Context, messageID string) (articles.IndexedArticle, error) {
	if s.reading != nil {
		s.reading(messageID)
	}
	return s.index.IndexedArticle(ctx, messageID)
}

// store puts an article on the spool. Its lines end in bare line feeds.
func (s *shelf) store(raw string) spool.Token {
	s.t.Helper()
	token, err := s.spool.Store([]byte(strings.ReplaceAll(raw, "\n", "\r\n")))
	if err != nil {
		s.t.Fatal(err)
	}
	return token
}

// breakFrom makes the disk fail for the article with a text, and for all that
// were stored after it.
func (s *shelf) breakFrom(text string) {
	s.t.Helper()
	raw, err := os.ReadFile(s.path)
	if err != nil {
		s.t.Fatal(err)
	}
	at := bytes.Index(raw, []byte(text))
	if at < 0 {
		s.t.Fatalf("%q is not stored", text)
	}
	if err := os.Truncate(s.path, int64(at)); err != nil {
		s.t.Fatal(err)
	}
}

// record gives a stored article its numbers in the groups.
func (s *shelf) record(id string, token spool.Token, names []string, apply func(articles.Filing) error) {
	now := time.Now()
	err := s.index.Record(context.Background(), articles.Article{
		History: articles.History{MessageID: id, PostedAt: now, ArrivedAt: now},
		Body:    &articles.BodyMetadata{Token: token, Newsgroups: names, FiledGroups: names},
	}, apply)
	if err != nil {
		s.t.Error(err)
	}
}

// file files an article in groups that commas separate. rest is the further
// header lines, such as the subject, an empty line and the body.
func (s *shelf) file(id, newsgroups, date, rest string) {
	s.t.Helper()
	s.record(id, s.store("Path: upstream.example!not-for-mail\nNewsgroups: "+newsgroups+"\nMessage-ID: "+id+"\nDate: "+date+"\n"+rest),
		strings.Split(newsgroups, ","), nil)
}

// cancel takes articles away, as a cancel does.
func (s *shelf) cancel(ids ...string) {
	s.t.Helper()
	s.record("<cancel."+ids[0][1:], s.store("\n\n"), []string{"control.cancel"}, func(f articles.Filing) error {
		for _, id := range ids {
			if err := f.Withdraw(id); err != nil {
				return err
			}
		}
		return nil
	})
}

// menuReader is alice with a session, at a shelf with the groups local.talk,
// local.other and other.hidden, of which she sees the first two.
type menuReader struct {
	*api
	*shelf
	cookie string
}

func testMenu(t *testing.T, run func(*testing.T, *menuReader)) {
	t.Helper()
	test(t, func(t *testing.T, a *api) {
		s, manager := newShelf(t, 1<<20)
		defer s.close()
		a.core = reader.New(reader.Options{Articles: s, Storage: manager}, a.settings)
		a.carry(groups.Group{Name: "local.talk"}, groups.Group{Name: "local.other"}, groups.Group{Name: "other.hidden"})
		server := httptest.NewTestServer(t, withPatience(readerapi.New(readerapi.Options{Readers: a.core, Users: a.users, Logins: a.logins})))
		defer server.Close()
		a.client = server.Client()
		run(t, &menuReader{api: a, shelf: s, cookie: a.session()})
	})
}

func menuPath(group, query string) string {
	return readerapi.Prefix + "groups/" + group + "/menu" + query
}

// menuAnswer is what a client reads of a menu.
type menuAnswer struct {
	Group       string
	Through     int64
	OlderUnread int64
	// Hidden counts threads.
	Hidden         int
	HiddenArticles [][2]int64
	Threads        []struct {
		Root         string
		Subject      string
		StartMissing bool
		Older        int
		Why          reason
		Articles     []struct {
			Number int64
			From   string
			Date   time.Time
			Lines  int
			Depth  int
			State  string
			Hidden bool
			Why    reason
		}
	}
}

type reason struct {
	Rule       int64
	AnswersOwn bool
}

// String is the number of the rule, and "me" for an answer to alice.
func (r reason) String() string {
	var text string
	if r.Rule != 0 {
		text = fmt.Sprint(r.Rule)
	}
	if r.AnswersOwn {
		text += "me"
	}
	return text
}

// numbers are the numbers of all articles in the answer, in their order.
func (m menuAnswer) numbers() []int64 {
	var numbers []int64
	for _, thread := range m.Threads {
		for _, article := range thread.Articles {
			numbers = append(numbers, article.Number)
		}
	}
	return numbers
}

// outline is the threads in short: the number of each article, after a dot
// for each step of its depth, then "S" or "L" or "R" for its state, "H" if it
// is hidden, and why.
func (m menuAnswer) outline() string {
	var threads []string
	for _, thread := range m.Threads {
		var words []string
		for _, article := range thread.Articles {
			state := map[string]string{"unread": "", "selected": "S", "later": "L", "read": "R"}
			mark, known := state[article.State]
			if !known {
				mark = "?" + article.State
			}
			if article.Hidden {
				mark += "H"
			}
			words = append(words, strings.Repeat(".", article.Depth)+fmt.Sprint(article.Number)+mark+article.Why.String())
		}
		threads = append(threads, strings.Join(words, " "))
	}
	return strings.Join(threads, " | ")
}

// menu gets a menu. query is empty or begins with a question mark.
func (m *menuReader) menu(group, query string) menuAnswer {
	m.api.t.Helper()
	var answer menuAnswer
	got := m.expect(200, "", "GET", menuPath(group, query), "", m.cookie)
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil {
		m.api.t.Fatal(err)
	}
	return answer
}

// mark changes alice's marks in local.talk.
func (m *menuReader) mark(change userdb.Change) {
	m.api.t.Helper()
	m.database(func(db *userdb.DB) error {
		water, err := m.index.GroupWatermarks(m.api.t.Context(), "local.talk")
		if err != nil {
			return err
		}
		change.Group = userdb.Group{Name: "local.talk", Low: int64(water.Low()), High: water.High}
		return db.ChangeMarks(m.api.t.Context(), []userdb.Change{change})
	})
}

func sorted(numbers []int64) []int64 {
	slices.Sort(numbers)
	return numbers
}
