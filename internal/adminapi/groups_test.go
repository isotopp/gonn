package adminapi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

const reviewGroup = `{"name":"local.review","moderated":true,"submission":"wrapped","description":"Reviewed posts"}`

// What each call for groups sends to the daemon, which a daemon test runs for real.
func TestTheCallsForGroups(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "group.list" && req.Args[0] == "local.review" {
				return control.Response{Data: json.RawMessage(`{"groups":[` + reviewGroup + `]}`)}, nil
			} else if req.Action == "group.list" {
				return control.Response{Data: json.RawMessage(`{"groups":[]}`)}, nil
			}
			return control.Response{Output: "done\n"}, nil
		}
		shown := a.expect(200, "", "GET", "groups/local.review", "", cookie).body
		checkExample(t, "group.json", []byte(shown))
		var present marked
		if err := json.Unmarshal([]byte(shown), &present); err != nil {
			t.Fatal(err)
		}
		a.expect(404, "not_found", "GET", "groups/local.none", "", cookie)

		for _, c := range []struct {
			method, path, body, mark string
			want                     []string
		}{
			{"GET", "groups", "", "", []string{"group.find", "", "", "200"}},
			{"GET", "groups?filter=c%2B%2B+talk&after=comp.a&limit=7", "", "", []string{"group.find", "c++ talk", "comp.a", "7"}},
			{"GET", "groups/local.c%2B%2B/uses", "", "", []string{"group.show", "local.c++"}},
			{"GET", "groups/local.review/removal", "", "", []string{"group.remove.plan", "local.review"}},
			{"POST", "groups/local.c%2B%2B", `{}`, noMark, []string{"group.add", "local.c++", "false", ""}},
			{"POST", "groups/local.new", `{"moderated":true,"submission":"plain","description":"New"}`, noMark, []string{"group.add", "local.new", "true", "New", "plain"}},
			{"POST", "groups/local.review/description", `{"description":""}`, present.Mark, []string{"group.describe", "local.review", ""}},
			{"POST", "groups/local.review/moderation", `{"moderated":true,"submission":"plain"}`, present.Mark, []string{"group.moderate", "local.review", "true", "plain"}},
			{"POST", "groups/local.review/moderation", `{"moderated":false}`, present.Mark, []string{"group.moderate", "local.review", "false"}},
			{"DELETE", "groups/local.review", "", present.Mark, []string{"group.remove", "local.review"}},
		} {
			a.expect(200, "", c.method, c.path, c.body, cookie, jsonType, markHeader(c.mark))
			ran := a.ran()
			if last := ran[len(ran)-1]; last.Action != c.want[0] || !reflect.DeepEqual(last.Args, c.want[1:]) {
				t.Errorf("%s %s ran %v; want %q", c.method, c.path, last, c.want)
			}
		}

		// A stale view, and a group that somebody else added meanwhile.
		before := len(a.ran())
		for _, c := range []struct{ method, path, body, mark string }{
			{"POST", "groups/local.review", `{}`, noMark},
			{"POST", "groups/local.review/description", `{"description":"x"}`, "old"},
			{"POST", "groups/local.review/moderation", `{"moderated":false}`, "old"},
			{"DELETE", "groups/local.review", "", "old"},
			{"DELETE", "groups/local.none", "", present.Mark},
		} {
			got := a.expect(409, "changed", c.method, c.path, c.body, cookie, jsonType, markHeader(c.mark))
			if want := reviewGroup; !strings.Contains(c.path, "none") && !strings.Contains(got.body, want) {
				t.Errorf("%s %s: %s", c.method, c.path, got.body)
			}
		}
		for _, ran := range a.ran()[before:] {
			if ran.Action != "group.list" {
				t.Errorf("a stale view ran %v", ran)
			}
		}
	})
}
