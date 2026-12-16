package readerapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/reader"
	"gonn/internal/readerapi"
	"gonn/internal/site"
	"gonn/internal/spool"
	"gonn/internal/storage"
	"gonn/internal/userdb"
)

const laterPath = readerapi.Prefix + "later"

// undelivered stands in for outbound delivery.
type undelivered struct{}

func (undelivered) Enqueue(context.Context, string, article.Parsed, time.Time) {}
func (undelivered) ExpireQueues(context.Context, time.Time) (int64, error)     { return 0, nil }

// testLater runs a test with a real article store on 2026-12-16. file files
// an article with the given header lines, and cancels one when they say so.
func testLater(t *testing.T, run func(t *testing.T, a *api, file func(newsgroups, id, header string), cookie string)) {
	t.Helper()
	test(t, func(t *testing.T, a *api) {
		time.Sleep(time.Until(time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)))
		dir := filepath.Join(a.dir, "storage")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		history, err := metadata.Open(t.Context(), filepath.Join(dir, metadata.Filename))
		if err != nil {
			t.Fatal(err)
		}
		defer history.Close()
		if err := spool.Create(filepath.Join(dir, "default.cycbuff"), 1<<20); err != nil {
			t.Fatal(err)
		}
		manager, err := storage.Open(a.dir, dir, spool.Options{}, history)
		if err != nil {
			t.Fatal(err)
		}
		defer manager.Close()
		a.settings.PathIdentity = "news.example"
		a.carry(groups.Group{Name: "local.talk"}, groups.Group{Name: "local.other"}, groups.Group{Name: "secret.talk"})
		filing := admission.New(admission.Options{
			Site: a.dir, History: history, Controls: history, Storage: manager, Delivery: undelivered{},
			Articles: site.DefaultArticleSettings(), Groups: a.settings.Catalogue,
		})
		a.serve(reader.Options{Admission: filing, Articles: history, Storage: manager})
		run(t, a, func(newsgroups, id, header string) {
			t.Helper()
			raw := "Path: upstream.example!not-for-mail\nNewsgroups: " + newsgroups + "\nMessage-ID: " + id + "\n" + header + "\n\nText\n"
			transfer := admission.Transfer{Peer: "upstream", Identities: []string{"upstream.example"}, PathIdentity: "news.example"}
			if got, err := filing.File(t.Context(), transfer, id, []byte(strings.ReplaceAll(raw, "\n", "\r\n"))); got != counters.TransferAccepted {
				t.Fatalf("filing %s: %v, %v", id, got, err)
			}
		}, a.session())
	})
}

// The example of GET /later in docs/reference/reader-api.md.
const laterExample = `{"articles":[` +
	`{"group":"local.other","number":1,"subject":"Grüße","from":"Jürgen","date":"2026-12-16T07:10:00Z","since":"2026-12-16T08:05:00Z"},` +
	`{"group":"local.talk","number":2,"subject":"Go 1.28 release candidate","from":"sample@example.net","date":"2026-12-16T06:55:00Z","since":"2026-12-16T08:00:00Z"}],` +
	`"more":false}` + "\n"

// The articles kept for later come with the last one marked first, and
// without those that are gone or hidden.
func TestLater(t *testing.T) {
	testLater(t, func(t *testing.T, a *api, file func(newsgroups, id, header string), cookie string) {
		if got := a.expect(200, "", "GET", laterPath, "", cookie); got.body != `{"articles":[],"more":false}`+"\n" {
			t.Errorf("with nothing kept: %s", got.body)
		}
		file("local.talk", "<gone@example.net>", "From: a@example.net\nDate: Wed, 16 Dec 2026 07:00:00 +0000\nSubject: Gone")
		file("local.talk", "<go@example.net>", "From: sample@example.net\nDate: Wed, 16 Dec 2026 07:55:00 +0100\nSubject: Go 1.28\n release candidate")
		file("local.other", "<greeting@example.net>", "From: =?iso-8859-1?Q?J=FCrgen?= <juergen@example.net>\nDate: Wed, 16 Dec 2026 07:10:00 GMT\nSubject: =?utf-8?Q?Gr=C3=BC=C3=9Fe?=")
		file("secret.talk", "<secret@example.net>", "From: b@example.net\nDate: Wed, 16 Dec 2026 07:10:00 GMT\nSubject: Secret")
		a.expect(200, "", "POST", marksPath, `{"group":"local.talk","later":[1,2]}`, cookie)
		time.Sleep(5 * time.Minute)
		a.see("*")
		for _, group := range []string{"local.other", "secret.talk"} {
			a.expect(200, "", "POST", marksPath, `{"group":"`+group+`","later":[1]}`, cookie)
		}
		a.see("local.*")
		file("local.talk", "<cancel@example.net>", "From: a@example.net\nDate: Wed, 16 Dec 2026 08:00:00 +0000\nSubject: cmsg\nControl: cancel <gone@example.net>")

		if got := a.expect(200, "", "GET", laterPath, "", cookie); got.body != laterExample {
			t.Errorf("GET /later = %s; want %s", got.body, laterExample)
		}
		a.expect(401, "no_session", "GET", laterPath, "")
	})
}

// Headers come from strangers: the answer cuts long ones and says when one
// turns the direction of writing.
func TestLaterWithOddHeaders(t *testing.T) {
	testLater(t, func(t *testing.T, a *api, file func(newsgroups, id, header string), cookie string) {
		file("local.talk", "<long@example.net>", "From: \"Long, \\\"Name\\\"\" <b@example.net>\nDate: Wed, 16 Dec 2026 07:00:00 +0000\nSubject: "+strings.Repeat("ä", 400)+" ‮end")
		file("local.talk", "<turned@example.net>", "From: \"‮A\" <a@example.net>\nDate: Wed, 16 Dec 2026 07:00:00 +0000\nSubject: \"<b>\"")
		a.expect(200, "", "POST", marksPath, `{"group":"local.talk","later":[[1,2]]}`, cookie)
		var got struct {
			Articles []struct {
				Subject, From string
				Bidi          bool
			}
		}
		body := a.expect(200, "", "GET", laterPath, "", cookie).body
		if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Articles) != 2 {
			t.Fatalf("%s: %v", body, err)
		}
		long, turned := got.Articles[0], got.Articles[1]
		if long.Subject != strings.Repeat("ä", 250) || long.From != `Long, "Name"` {
			t.Errorf("long subject of %d bytes, from %q", len(long.Subject), long.From)
		}
		if turned.Subject != `"<b>"` || turned.From != "‮A" || !turned.Bidi {
			t.Errorf("article with a turned name: %+v", turned)
		}
	})
}

// The answer has at most 500 articles, the last ones marked. Those that are
// gone do not count.
func TestLaterIsLimited(t *testing.T) {
	testLater(t, func(t *testing.T, a *api, file func(newsgroups, id, header string), cookie string) {
		const count = 251
		for i := range count {
			file("local.talk,local.other", fmt.Sprintf("<%d@example.net>", i), "From: a@example.net\nDate: Wed, 16 Dec 2026 07:00:00 +0000\nSubject: x")
		}
		keep := func(group string, high int64) {
			a.database(func(db *userdb.DB) error {
				return db.ChangeMarks(t.Context(), []userdb.Change{{
					Group: userdb.Group{Name: group, Low: 1, High: high}, Later: []userdb.Range{{First: 1, Last: high}},
				}})
			})
			time.Sleep(time.Second)
		}
		expect := func(talk, other int, more bool) {
			t.Helper()
			got := a.expect(200, "", "GET", laterPath, "", cookie).body
			if strings.Count(got, `"local.talk"`) != talk || strings.Count(got, `"local.other"`) != other ||
				!strings.HasSuffix(got, fmt.Sprintf(`"more":%v}`, more)+"\n") {
				t.Errorf("%d articles of talk and %d of other, ending with %q; want %d, %d and more %v",
					strings.Count(got, `"local.talk"`), strings.Count(got, `"local.other"`), got[len(got)-20:], talk, other, more)
			}
		}
		keep("local.other", count)
		keep("local.talk", count+1000) // The last 1,000 do not exist.
		expect(count, 500-count, true)
		a.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":[1]}`, cookie)
		expect(count-1, count-1, false)
	})
}
