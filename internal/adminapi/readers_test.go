package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// userList is a reply of user.list that has more than it should, so that a test sees that
// nothing of that gets out.
const userList = `{"readers":[
	{"username":"<img/src=x/onerror=boom()>","enabled":true,"groups":"*","moderates":"","verifier":"$argon2id$v=19$secret"},
	{"username":"alice","enabled":true,"groups":"comp.*,local.*,!local.staff","moderates":"","account_id":"secret-id"},
	{"username":"bob","enabled":false,"groups":"","moderates":""},
	{"username":"mona","enabled":true,"groups":"local.*","moderates":"local.review","posts_per_hour":300,"moderated_posts_per_hour":0,"verifier":"$argon2id$v=19$secret"}],
	"site_limits":{"posts_per_hour":60,"moderated_posts_per_hour":10}}`

func listsUsers(list string) func(control.Request) (control.Response, error) {
	return func(req control.Request) (control.Response, error) {
		if req.Action == "user.list" {
			return control.Response{Data: json.RawMessage(list)}, nil
		}
		return control.Response{}, nil
	}
}

func TestReaderAccounts(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.act = listsUsers(userList)
		cookie := a.session(a.identity("kris"))
		all := a.expect(200, "", "GET", "reader-accounts", "", cookie).body
		one := a.expect(200, "", "GET", "reader-accounts/mona", "", cookie).body
		changed := a.expect(409, "changed", "POST", "reader-accounts/mona/enable", "{}", jsonType, cookie, markHeader("old")).body
		checkExample(t, "reader-accounts.json", []byte(all))
		checkExample(t, "reader-account.json", []byte(one))
		for _, body := range []string{all, one, changed} {
			if strings.Contains(body, "argon2") || strings.Contains(body, "secret") || strings.Contains(body, "verifier") {
				t.Errorf("the answer has a secret: %s", body)
			}
		}
		a.expect(404, "not_found", "GET", "reader-accounts/nobody", "", cookie)
	})
}

// Each change runs its action with what the command would send. Nothing else does.
func TestChangesOfReaders(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.act = listsUsers(userList)
		cookie := a.session(a.identity("kris"))
		seen := a.expect(200, "", "GET", "reader-accounts/mona", "", cookie).body
		var mona marked
		if err := json.Unmarshal([]byte(seen), &mona); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct{ method, path, mark, body, action, args string }{
			{"POST", "new", noMark, `{"groups":"a.*","password":"pass word"}`, "user.add", "new|a.*|pass word"},
			{"POST", "a%2Fb%2F%2Fc%25", noMark, `{"groups":"","moderates":"m.*","password":"p"}`, "user.add", "a/b//c%||m.*|p"},
			{"POST", "mona/password", mona.Mark, `{"password":"p"}`, "user.rotate", "mona|p"},
			{"POST", "mona/groups", mona.Mark, `{"groups":"b.*"}`, "user.groups", "mona|b.*"},
			{"POST", "mona/moderates", mona.Mark, `{"moderates":""}`, "user.moderates", "mona|"},
			{"POST", "mona/limits", mona.Mark, `{"posts":"5","moderated_posts":"site"}`, "user.limit", "mona|5|site"},
			{"POST", "mona/limits", mona.Mark, `{"posts":"0"}`, "user.limit", "mona|0|"},
			{"POST", "mona/enable", mona.Mark, `{}`, "user.enable", "mona"},
			{"POST", "mona/disable", mona.Mark, `{}`, "user.disable", "mona"},
			{"DELETE", "mona", mona.Mark, "", "user.remove", "mona"},
		} {
			path := "reader-accounts/" + c.path
			a.expect(409, "changed", c.method, path, c.body, jsonType, cookie, markHeader("old"))
			before := len(a.ran())
			a.expect(200, "", c.method, path, c.body, jsonType, cookie, markHeader(c.mark))
			want := []ran{{"kris", control.Request{Action: "user.list"}}, {"kris", control.Request{Action: c.action, Args: strings.Split(c.args, "|")}}}
			if got := a.ran()[before:]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s ran %q; want %q", c.method, c.path, got, want)
			}
		}
		a.expect(409, "changed", "POST", "reader-accounts/mona", `{"groups":"","password":"p"}`, jsonType, cookie, markHeader(noMark))
	})
}

// A password that gonn refuses is in no error, also if the error of the action quotes it.
func TestAPasswordIsInNoError(t *testing.T) {
	testAlone(t, func(t *testing.T, a *api) {
		log := logged(t)
		cookie := a.session(a.identity("kris"))
		const password = "Kx7-very-secret"
		list := listsUsers(userList)
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "user.list" {
				return list(req)
			}
			return control.Response{}, errors.New("disk full while writing " + password)
		}
		for _, body := range []string{`{"password":"` + password + `"}`, `{"password":["` + password + `"]}`, `{"password":"` + password} {
			got, err := a.try(t.Context(), "POST", "reader-accounts/new", strings.NewReader(body), jsonType, cookie, markHeader(noMark))
			if err != nil || got.status < 400 {
				t.Fatal(got, err)
			}
			if strings.Contains(got.body, password) {
				t.Errorf("%s: the answer has the password: %s", body, got.body)
			}
		}
		if strings.Contains(log.String(), password) || !strings.Contains(log.String(), "admin request failed") {
			t.Errorf("the log: %s", log)
		}
	})
}

func manyReaders(n int) string {
	var list strings.Builder
	list.WriteString(`{"readers":[`)
	for i := range n {
		if i > 0 {
			list.WriteByte(',')
		}
		fmt.Fprintf(&list, `{"username":"reader%05d","enabled":%v,"groups":"comp.*,local.dept%d.*,!local.staff","moderates":""}`, i, i%10 != 0, i%7)
	}
	list.WriteString(`],"site_limits":{"posts_per_hour":60,"moderated_posts_per_hour":10}}`)
	return list.String()
}

func TestLookingForReaders(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.act = listsUsers(manyReaders(250))
		cookie := a.session(a.identity("kris"))
		for _, c := range []struct {
			query         string
			offset, found int
			first         string
			shown         int
		}{
			{"", 0, 250, "reader00000", 100},
			{"?offset=100", 100, 250, "reader00100", 100},
			{"?offset=250", 200, 250, "reader00200", 50},
			{"?offset=9223372036854775807", 200, 250, "reader00200", 50},
			{"?offset=130", 100, 250, "reader00100", 100},
			{"?filter=READER0004", 0, 10, "reader00040", 10},
			{"?filter=dept3+reader0001", 0, 2, "reader00010", 2},
			{"?filter=dept3&state=disabled", 0, 4, "reader00010", 4},
			{"?state=enabled&offset=200", 200, 225, "reader00223", 25},
			{"?filter=nobody&offset=100", 0, 0, "", 0},
		} {
			var got readersFound
			body := a.expect(200, "", "GET", "reader-accounts"+c.query, "", cookie).body
			if err := json.Unmarshal([]byte(body), &got); err != nil || got.Readers == nil {
				t.Fatal(body, err)
			}
			first := ""
			if len(got.Readers) > 0 {
				first = got.Readers[0].Username
			}
			if got.Offset != c.offset || got.Found != c.found || got.All != 250 || first != c.first || len(got.Readers) != c.shown {
				t.Errorf("%q: %d from %d of %d, the first is %s", c.query, len(got.Readers), got.Offset, got.Found, first)
			}
		}
		a.expect(400, "bad_request", "GET", "reader-accounts?offset=-1", "", cookie)
		a.expect(400, "bad_request", "GET", "reader-accounts?state=other", "", cookie)
	})
}

// BenchmarkReaders is what a request takes beside the action, with 10,000 accounts: the
// first page, one that a filter finds, and the state for a mark.
func BenchmarkReaders(b *testing.B) {
	list := json.RawMessage(manyReaders(10_000))
	entry := registration{actions: []string{"user.list"}}
	s := New(Options{Act: func(context.Context, string, control.Request) (control.Response, error) {
		return control.Response{Data: list}, nil
	}})
	c := &call{Request: httptest.NewRequest("GET", Prefix, nil), service: s, entry: entry}
	for name, work := range map[string]func() (any, error){
		"list":   func() (any, error) { return findReaders(c, readerSearch{}) },
		"filter": func() (any, error) { return findReaders(c, readerSearch{Filter: "dept3 reader099"}) },
		"one":    func() (any, error) { return readerAccounts.present(c, "reader05000") },
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := work(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
