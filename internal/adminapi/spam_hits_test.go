package adminapi

import (
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// What the browser sends stays the value of its field, and an article goes out as JSON
// that no browser takes for anything else.
func TestTheHitsOfTheSpamFilter(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		kris, zoe := a.session(a.identity("kris")), a.session(a.identity("zoe"))
		article, err := os.ReadFile("examples/spam-article.json")
		if err != nil {
			t.Fatal(err)
		}
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "spam.view" {
				return control.Response{Data: article}, nil
			}
			return control.Response{Data: []byte(`{}`)}, nil
		}
		id := "<a/../'$x?b=c&d@example.net>"
		a.expect(200, "", "GET", "spam/hits", "", kris)
		a.expect(200, "", "GET", "spam/hits?"+url.Values{"check": {"rule"}, "rule": {"limit=0"}, "peer": {"--all"}, "account": {"a\nb"}, "action": {"drop"}, "until": {"9"}, "next": {"5"}, "open": {"4"}}.Encode(), "", kris)
		got := a.expect(200, "", "GET", "spam/article?id="+url.QueryEscape(id), "", kris)
		checkExample(t, "spam-article.json", []byte(got.body))
		for name, want := range map[string]string{
			"Content-Type": "application/json", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
			"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'", "Cross-Origin-Resource-Policy": "same-origin",
		} {
			if got.header.Get(name) != want {
				t.Errorf("%s: %q; want %q", name, got.header.Get(name), want)
			}
		}
		if strings.ContainsAny(got.body, "<>\u202E") {
			t.Errorf("the answer has markup in it: %s", got.body)
		}
		want := []ran{
			{"kris", control.Request{Action: "spam.find", Args: []string{}}},
			{"kris", control.Request{Action: "spam.find", Args: []string{"check=rule", "rule=limit=0", "peer=--all", "account=a\nb", "action=drop", "until=9", "next=5", "open=4"}}},
			{"kris", control.Request{Action: "spam.view", Args: []string{id}}},
		}
		if got := a.ran(); !reflect.DeepEqual(got, want) {
			t.Errorf("ran %q; want %q", got, want)
		}
		a.expect(400, "bad_request", "GET", "spam/hits?until=x", "", kris)
		a.expect(400, "bad_request", "GET", "spam/hits?limit=0", "", kris)
		a.expect(403, "read_only", "GET", "spam/hits", "", zoe)
		a.expect(403, "read_only", "GET", "spam/article?id=x", "", zoe)
	})
}
