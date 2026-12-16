package readerapi_test

import (
	"cmp"
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/articles"
	"gonn/internal/groups"
	"gonn/internal/reader"
	"gonn/internal/readerapi"
	"gonn/internal/userdb"
)

const marksPath = readerapi.Prefix + "marks"

// crosspostStore is an article store in memory that knows the numbers of articles in
// their groups. It panics when asked for anything else.
type crosspostStore struct {
	watermarks
	groups map[string][]articles.GroupArticle
	posted map[string][]articles.GroupMembership
	// lookups counts the articles whose groups were looked up. The function
	// looked, when set, runs before each.
	lookups int
	looked  func()
}

// file files an article in the groups and gives it their next numbers.
func (s *crosspostStore) file(names ...string) {
	id := fmt.Sprintf("<%d@example.net>", len(s.posted))
	for _, name := range names {
		marks := s.watermarks[name]
		marks.First, marks.High = 1, marks.High+1
		s.watermarks[name] = marks
		s.groups[name] = append(s.groups[name], articles.GroupArticle{Number: marks.High, MessageID: id})
		s.posted[id] = append(s.posted[id], articles.GroupMembership{Group: name, Number: marks.High})
	}
}

// skip leaves out numbers of a group, as if their articles were cancelled.
func (s *crosspostStore) skip(group string, count int64) {
	marks := s.watermarks[group]
	marks.High += count
	s.watermarks[group] = marks
}

func (s *crosspostStore) GroupArticles(_ context.Context, group string, first, last int64, limit int) ([]articles.GroupArticle, error) {
	list := s.groups[group]
	start, _ := slices.BinarySearchFunc(list, first, func(a articles.GroupArticle, number int64) int { return cmp.Compare(a.Number, number) })
	list = list[start:]
	list = list[:min(len(list), limit)]
	if end := slices.IndexFunc(list, func(a articles.GroupArticle) bool { return a.Number > last }); end >= 0 {
		list = list[:end]
	}
	return list, nil
}

func (s *crosspostStore) IndexedArticle(_ context.Context, id string) (articles.IndexedArticle, error) {
	if s.looked != nil {
		s.looked()
	}
	s.lookups++
	return articles.IndexedArticle{Memberships: slices.Clone(s.posted[id])}, nil
}

// serve replaces the reader core by one with these articles, and the server
// by one for it.
func (a *api) serve(options reader.Options) {
	a.core = reader.New(options, a.settings)
	server := httptest.NewTestServer(a.t, readerapi.New(readerapi.Options{Readers: a.core, Users: a.users, Logins: a.logins}))
	a.t.Cleanup(server.Close)
	a.client = server.Client()
}

// testMarks runs a test with a crosspostStore for four groups, of which alice sees
// the three below local.
func testMarks(t *testing.T, run func(t *testing.T, a *api, s *crosspostStore, cookie string)) {
	t.Helper()
	test(t, func(t *testing.T, a *api) {
		a.carry(groups.Group{Name: "local.talk"}, groups.Group{Name: "local.other"}, groups.Group{Name: "local.third"}, groups.Group{Name: "secret.talk"})
		s := &crosspostStore{watermarks: a.articles, groups: make(map[string][]articles.GroupArticle), posted: make(map[string][]articles.GroupMembership)}
		a.serve(reader.Options{Articles: s})
		run(t, a, s, a.session())
	})
}

// marks shows what is stored for a group, such as "read 1-3 5; later 4".
func (a *api) marks(group string) string {
	a.t.Helper()
	var words []string
	a.database(func(db *userdb.DB) error {
		marks, err := db.Marks(a.t.Context(), group)
		for _, r := range marks.Read {
			words = append(words, fmt.Sprintf("%d-%d", r.First, r.Last))
		}
		for _, mark := range marks.Marked {
			words = append(words, fmt.Sprintf("%s %d", mark.State, mark.Number))
		}
		return err
	})
	return strings.Join(words, ", ")
}

// The example of POST /marks in docs/reference/reader-api.md.
const (
	marksRequest = `{"group":"local.talk","read":[[1,2],[4,5]],"later":[3]}`
	marksExample = `{"groups":[{"name":"local.talk","unread":2},{"name":"local.other","unread":1}]}` + "\n"
)

// Read articles are read in the other groups they are in. What is kept is
// kept in its own group only. A hidden group is neither changed nor named,
// and the same call again changes nothing.
func TestMarksReachCrossposts(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		s.file("local.talk")
		s.file("local.other", "secret.talk", "local.talk") // 1, 1, 2
		s.file("local.talk", "local.other")                // 3, 2
		s.file("local.talk", "secret.talk")                // 4, 2
		s.file("local.talk")
		s.file("local.talk", "local.third") // 6, 1
		if got := a.expect(200, "", "POST", marksPath, marksRequest, cookie); got.body != marksExample {
			t.Errorf("POST /marks = %s; want %s", got.body, marksExample)
		}
		for range 2 {
			for group, want := range map[string]string{
				"local.talk": "1-2, 4-5, later 3", "local.other": "1-1", "local.third": "", "secret.talk": "",
			} {
				if got := a.marks(group); got != want {
					t.Errorf("%s has %q; want %q", group, got, want)
				}
			}
			again := a.expect(200, "", "POST", marksPath, marksRequest, cookie)
			if want := `{"groups":[{"name":"local.talk","unread":2}]}` + "\n"; again.body != want {
				t.Errorf("the same again = %s; want %s", again.body, want)
			}
		}
	})
}

// Undo sends the opposite: unread, with the old selection. What becomes
// unread does so in the other groups too, also when it gets a mark.
func TestMarksUndo(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		for range 4 {
			s.file("local.talk", "local.other")
		}
		do := func(body, want string) {
			t.Helper()
			a.expect(200, "", "POST", marksPath, `{"group":"local.talk",`+body+`}`, cookie)
			if got := a.marks("local.talk") + " / " + a.marks("local.other"); got != want {
				t.Errorf("after %s: %s; want %s", body, got, want)
			}
		}
		do(`"selected":[2]`, "selected 2 / ")
		do(`"read":[[1,4]]`, "1-4 / 1-4")
		do(`"unread":[[1,3]],"selected":[2]`, "4-4, selected 2 / 4-4")
		do(`"later":[4]`, "selected 2, later 4 / ")

		// An article that was unread all the time keeps its mark elsewhere.
		a.expect(200, "", "POST", marksPath, `{"group":"local.other","later":[1]}`, cookie)
		do(`"unread":[1]`, "selected 2, later 4 / later 1")
	})
}

// Nothing is read before it arrived: not beyond the newest article, and not
// what arrives during the call. Nor does a lookup hold the database.
func TestMarksEndAtTheNewestArticle(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		s.file("local.talk", "local.other")
		s.file("local.talk", "local.other")
		s.looked = func() {
			s.looked = nil
			s.file("local.talk", "local.other")
			// Nobody uses the database now, so it is closed after a while.
			time.Sleep(11 * time.Minute)
			if files := a.files(); len(files) != 1 {
				t.Errorf("the database is open during a lookup: %q", files)
			}
		}
		got := a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[[1,9223372036854775807]]}`, cookie)
		if want := `{"groups":[{"name":"local.talk","unread":1},{"name":"local.other","unread":1}]}` + "\n"; got.body != want {
			t.Errorf("answer %s; want %s", got.body, want)
		}
		s.file("local.talk")
		if got := a.marks("local.talk") + " / " + a.marks("local.other"); got != "1-2 / 1-2" {
			t.Errorf("marks %s", got)
		}
	})
}

// Two devices that mark at the same time leave a crosspost in the same state
// in all groups, as if one had come after the other.
func TestMarksOfTwoDevicesTakeTurns(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		s.file("local.talk", "local.other")
		s.file("local.talk", "local.other")
		a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[1]}`, cookie)
		second := make(chan int)
		s.looked = func() {
			s.looked = nil
			go func() { second <- a.do("POST", marksPath, `{"group":"local.talk","read":[2]}`, cookie).status }()
			synctest.Wait()
		}
		a.expect(200, "", "POST", marksPath, `{"group":"local.talk","unread":[1,2]}`, cookie)
		if status := <-second; status != 200 {
			t.Errorf("status %d for the second device", status)
		}
		if got := a.marks("local.talk") + " / " + a.marks("local.other"); got != "2-2 / 2-2" {
			t.Errorf("marks %s; want article 2 read in both groups", got)
		}
	})
}

// One call finishes a large group. Articles that are read already are not
// looked up again.
func TestMarksOfManyArticles(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		for number := range 5000 {
			if number%2 == 0 {
				s.file("local.talk", "local.other")
			} else {
				s.file("local.talk")
				s.file("local.other")
			}
		}
		var scattered []string
		for number := 1; number <= 5000; number += 2 {
			scattered = append(scattered, fmt.Sprint(number))
		}
		got := a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[`+strings.Join(scattered, ",")+`]}`, cookie)
		want := `{"groups":[{"name":"local.talk","unread":2500},{"name":"local.other","unread":2500}]}` + "\n"
		if got.body != want {
			t.Errorf("2,500 scattered articles: %s; want %s", got.body, want)
		}
		s.lookups = 0
		got = a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[[1,5000]]}`, cookie)
		if want := `{"groups":[{"name":"local.talk","unread":0}]}` + "\n"; got.body != want {
			t.Errorf("all 5,000: %s; want %s", got.body, want)
		}
		if s.lookups > 2500 {
			t.Errorf("%d lookups for 2,500 unread articles", s.lookups)
		}
	})
}

// Of very many articles, only the newest 100,000 numbers are looked up for
// crossposts. The group itself changes as a whole.
func TestMarksLookUpTheNewestOnly(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		s.file("local.talk", "local.other")
		s.file("local.talk", "local.other")
		s.skip("local.talk", 99_998)
		s.file("local.talk", "local.other") // Number 100,001.
		a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[[1,100001]]}`, cookie)
		if got := a.marks("local.talk") + " / " + a.marks("local.other"); got != "1-100001 / 2-3" {
			t.Errorf("marks %s", got)
		}
	})
}

// Crossposts that need more ranges than one change of the database takes
// are all marked.
func TestMarksSplitManyCrossposts(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		const count = 100
		for range count {
			s.file("local.talk", "local.other", "local.third")
			s.file("local.other")
			s.file("local.third")
		}
		// The group's own ranges leave room for a few others only.
		own := strings.Repeat("1,", userdb.MaxRanges-31) + fmt.Sprintf("[1,%d]", count)
		got := a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[`+own+`]}`, cookie)
		want := `{"groups":[{"name":"local.talk","unread":0},{"name":"local.other","unread":100},{"name":"local.third","unread":100}]}` + "\n"
		if got.body != want {
			t.Errorf("answer %s; want %s", got.body, want)
		}
	})
}

func TestMarksRefused(t *testing.T) {
	testMarks(t, func(t *testing.T, a *api, s *crosspostStore, cookie string) {
		for range userdb.MaxMarked + 1 {
			s.file("local.talk")
		}
		unknown := a.expect(404, "not_found", "POST", marksPath, `{"group":"local.unknown","read":[1]}`, cookie)
		if hidden := a.expect(404, "not_found", "POST", marksPath, `{"group":"secret.talk","read":[1]}`, cookie); hidden.text() != unknown.text() {
			t.Errorf("a hidden group gets %s, an unknown one %s", hidden.text(), unknown.text())
		}
		for _, wrong := range []string{"0", "-1", "1.5", `"1"`, "null", "[]", "[1]", "[1,2,3]", "[2,1]", "[0,1]", "[null,2]", "9223372036854775808"} {
			got := a.expect(400, "bad_request", "POST", marksPath, `{"group":"local.talk","read":[1],"later":[2,`+wrong+`]}`, cookie)
			if !strings.Contains(got.body, "later") {
				t.Errorf("the error for %s does not name the list: %s", wrong, got.body)
			}
		}
		a.expect(400, "bad_request", "POST", marksPath, `{"group":"local.talk","read":5}`, cookie)
		a.expect(400, "bad_request", "POST", marksPath, `{"group":"local.talk","seen":[5]}`, cookie)
		a.expect(413, "too_large", "POST", marksPath, `{"group":"local.talk","read":[1],"later":[[1,`+fmt.Sprint(userdb.MaxMarked+1)+`]]}`, cookie)
		a.expect(413, "too_large", "POST", marksPath, `{"group":"local.talk","read":[`+strings.Repeat("1,", userdb.MaxRanges)+`1]}`, cookie)
		a.expect(401, "no_session", "POST", marksPath, marksRequest)
		if got := a.marks("local.talk"); got != "" {
			t.Errorf("refused calls left %q", got)
		}
		if s.lookups > 0 {
			t.Errorf("%d lookups for refused calls", s.lookups)
		}
	})
}
