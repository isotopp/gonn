package readerapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"gonn/internal/articles"
	"gonn/internal/groups"
	"gonn/internal/userdb"
)

// list is a list of subscriptions as a client has it.
type list struct {
	Version string   `json:"version"`
	Groups  []string `json:"groups"`
}

// listed reads the list from an answer to GET /groups.
func (a *api) listed(cookie string) list {
	a.t.Helper()
	got := a.expect(http.StatusOK, "", "GET", groupsPath, "", cookie)
	var body struct {
		Version string
		Groups  []struct{ Name string }
	}
	if err := json.Unmarshal([]byte(got.body), &body); err != nil {
		a.t.Fatal(err)
	}
	present := list{Version: body.Version, Groups: []string{}}
	for _, group := range body.Groups {
		present.Groups = append(present.Groups, group.Name)
	}
	return present
}

// subscribe sends a list based on version and checks the answer. It returns
// the list in the answer, and that of the conflict for a 409.
func (a *api) subscribe(status int, cookie, version string, names ...string) list {
	a.t.Helper()
	body, err := json.Marshal(list{version, append([]string{}, names...)})
	if err != nil {
		a.t.Fatal(err)
	}
	got := a.expect(status, "", "PUT", subscriptionsPath, string(body), cookie)
	var answer struct {
		list
		Present list `json:"present"`
	}
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil {
		a.t.Fatal(err)
	}
	if status == http.StatusConflict {
		if got.code(a.t) != "changed" {
			a.t.Fatalf("a conflict has the code %s", got.code(a.t))
		}
		return answer.Present
	}
	return answer.list
}

func (a *api) check(what string, got list, want ...string) {
	a.t.Helper()
	if !slices.Equal(got.Groups, want) || got.Version == "" {
		a.t.Errorf("%s = %+v; want %v", what, got, want)
	}
}

// carryNamed carries open groups without a description.
func (a *api) carryNamed(names ...string) {
	a.t.Helper()
	var carried []groups.Group
	for _, name := range names {
		carried = append(carried, groups.Group{Name: name})
	}
	a.carry(carried...)
}

// The examples of PUT /subscriptions in docs/reference/reader-api.md.
const (
	subscriptionsExample = `{"version":"e3b0c44298fc1c149afbf4c8996fb924","groups":["local.talk","local.announce"]}`
	subscribedExample    = `{"version":"6a3932af790b41ba0d70070e9a43deef","groups":["local.talk","local.announce"]}` + "\n"
	conflictExample      = `{"error":{"code":"changed","text":"The subscriptions were changed since."},` +
		`"present":{"version":"6a3932af790b41ba0d70070e9a43deef","groups":["local.talk","local.announce"]}}` + "\n"
)

// Of two devices with the same list, the second to change it gets the
// present one. A list sent again after a lost answer is no conflict.
func TestTwoDevicesChangeTheSubscriptions(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.carryNamed("local.talk", "local.announce", "local.test")
		cookie := a.session()
		first := a.listed(cookie)
		for range 2 {
			if got := a.expect(200, "", "PUT", subscriptionsPath, subscriptionsExample, cookie); got.body != subscribedExample {
				t.Errorf("PUT /subscriptions = %s; want %s", got.body, subscribedExample)
			}
		}
		stale := `{"version":"` + first.Version + `","groups":["local.test"]}`
		conflict := a.expect(409, "changed", "PUT", subscriptionsPath, stale, cookie)
		if conflict.body != conflictExample {
			t.Errorf("a list based on an old one: %s; want %s", conflict.body, conflictExample)
		}
		present := a.listed(cookie)
		a.check("the list after a refused change", present, "local.talk", "local.announce")

		moved := a.subscribe(200, cookie, present.Version, "local.announce", "local.talk")
		a.check("the list in another order", moved, "local.announce", "local.talk")
		if listed := a.listed(cookie); moved.Version == present.Version || listed.Version != moved.Version {
			t.Errorf("versions: %s before, %s after, %s listed", present.Version, moved.Version, listed.Version)
		}
		a.check("the empty list", a.subscribe(200, cookie, moved.Version))
	})
}

func TestRefusedSubscriptions(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.see("local.*,!local.hidden")
		a.carryNamed("local.a", "local.hidden")
		a.subscribed("local.a", "local.hidden")
		cookie := a.session()
		version := a.listed(cookie).Version
		put := func(groups string) reply {
			return a.do("PUT", subscriptionsPath, `{"version":"`+version+`","groups":`+groups+`}`, cookie)
		}
		for _, bad := range []string{`null`, `"local.a"`, `[1]`, `["local.a","local.a"]`,
			"[" + strings.Repeat(`"local.a",`, userdb.MaxSubscriptions) + `"local.a"]`} {
			if got := put(bad); got.status != 400 || got.code(t) != "bad_request" {
				t.Errorf("groups %.40s: %s; want 400", bad, got.text())
			}
		}
		a.expect(400, "bad_request", "PUT", subscriptionsPath, `{"version":"`+version+`"}`, cookie)

		// One answer for a hidden group, the user's own or not, and one that
		// is not there.
		hidden, unknown := put(`["local.a","local.hidden"]`), put(`["local.a","local.unknown"]`)
		if hidden.status != 404 || hidden.code(t) != "not_found" || hidden.text() != unknown.text() {
			t.Errorf("a hidden group: %s; an unknown one: %s", hidden.text(), unknown.text())
		}
		a.check("the list after refused changes", a.listed(cookie), "local.a")
	})
}

// A group that the account may not see any more is in no answer. It stays
// behind the group it followed while the client changes the others, and is
// there again, with its read articles, when the right returns. The same holds
// for a group that the site stops and starts to carry.
func TestHiddenSubscriptionsAreKept(t *testing.T) {
	all := []string{"local.a", "local.b", "local.c", "local.new", "local.x.1", "local.x.2", "local.x.3"}
	for name, hide := range map[string]struct{ hide, show func(*api) }{
		"changed pattern": {
			func(a *api) { a.see("local.*,!local.x.*") }, func(a *api) { a.see("local.*") },
		},
		"removed group": {
			func(a *api) { a.carryNamed(all[:4]...) },
			func(a *api) { a.carryNamed(all...) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			test(t, func(t *testing.T, a *api) {
				a.carryNamed(all...)
				a.subscribed("local.x.1", "local.a", "local.x.2", "local.x.3", "local.b", "local.c")
				a.articles["local.x.2"] = articles.GroupWatermarks{First: 1, High: 10}
				a.database(func(db *userdb.DB) error {
					return db.ChangeMarks(t.Context(), []userdb.Change{{
						Group: userdb.Group{Name: "local.x.2", Low: 1, High: 10}, Read: []userdb.Range{{First: 1, Last: 7}},
					}})
				})
				cookie := a.session()
				before := a.listed(cookie)

				hide.hide(a)
				hidden := a.listed(cookie)
				a.check("the list without the hidden groups", hidden, "local.a", "local.b", "local.c")
				if hidden.Version == before.Version {
					t.Error("the version is the same though groups are missing")
				}
				// A client that has not noticed yet learns it as a conflict.
				conflict := a.do("PUT", subscriptionsPath, fmt.Sprintf(`{"version":%q,"groups":["local.x.1","local.a"]}`, before.Version), cookie)
				replies := []reply{conflict, a.do("GET", groupsPath, "", cookie), a.do("GET", groupsPath+"?all=1", "", cookie),
					a.do("PUT", subscriptionsPath, fmt.Sprintf(`{"version":%q,"groups":["local.x.1","local.a"]}`, hidden.Version), cookie)}
				if conflict.status != http.StatusConflict {
					t.Errorf("a list from before: %s", conflict.text())
				}

				// local.a moves, local.b goes, and a new group comes.
				body := fmt.Sprintf(`{"version":%q,"groups":["local.c","local.a","local.new"]}`, hidden.Version)
				changed := a.expect(200, "", "PUT", subscriptionsPath, body, cookie)
				for _, reply := range append(replies, changed) {
					if strings.Contains(reply.body, "local.x") {
						t.Errorf("a hidden group is named: %s", reply.body)
					}
				}
				stale := a.listed(cookie)

				hide.show(a)
				got := a.expect(200, "", "GET", groupsPath, "", cookie)
				a.check("the list with all groups again", a.listed(cookie),
					"local.x.1", "local.c", "local.a", "local.x.2", "local.x.3", "local.new")
				if !strings.Contains(got.body, `{"name":"local.x.2","description":"","posting":"open","unread":3}`) {
					t.Errorf("the read articles were forgotten: %s", got.body)
				}
				// A client that does not know yet cannot drop them.
				a.check("the list in the conflict", a.subscribe(409, cookie, stale.Version, "local.a"),
					"local.x.1", "local.c", "local.a", "local.x.2", "local.x.3", "local.new")
			})
		})
	}
}
