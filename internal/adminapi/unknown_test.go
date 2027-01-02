package adminapi

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/proposals"
)

// unknownSite answers the actions for unknown groups as a daemon that has these.
type unknownSite struct {
	groups  []admission.UnknownGroup
	settled map[string]string
	notKept string
}

func newUnknownSite() *unknownSite {
	at := func(day, hour int) *time.Time {
		t := time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC)
		return &t
	}
	return &unknownSite{groups: []admission.UnknownGroup{
		{Name: "alt.approved", Proposal: true, Articles: 3, Approved: 3, Authors: 16, ManyAuthors: true, First: at(27, 8), Last: at(28, 9),
			Peers: []string{"upstream"}, MessageID: "<o3@example.net>", Subject: "Odd", Default: proposals.Create, Reason: "the site carries groups in alt",
			Hierarchy: "alt", MaybeModerated: true},
		{Name: "alt.example.new", Proposal: true, Articles: 4, Authors: 3, First: at(20, 9), Last: at(28, 17), Peers: []string{"upstream", "<b>other</b>"},
			MessageID: "<a1@example.net>", Subject: "<img src=x onerror=boom()>", Default: proposals.Create, Reason: "a newgroup waits for review", Hierarchy: "alt", Moderated: true,
			Newgroup: &admission.WaitingNewgroup{MessageID: "<ng@example.org>", Received: *at(21, 10), Moderated: true, Description: "An example",
				Signature: admission.ListedSignature{State: "unsigned"}}},
		{Name: "de.comp.mis", Proposal: true, Articles: 3, Authors: 2, First: at(20, 9), Last: at(28, 17), Peers: []string{"upstream"}, MessageID: "<d1@example.net>",
			Default: proposals.Junk, Reason: "the key for de.* is on, and its signed list says which groups exist", Hierarchy: "de.*", Key: true, Similar: "de.comp.misc"},
		{Name: "odd.group", Proposal: true, Articles: 3, Authors: 2, First: at(20, 9), Last: at(28, 17), Peers: []string{"upstream"}, MessageID: "<g1@example.net>",
			Default: proposals.JunkHierarchy, Reason: "the site carries no group in odd", Hierarchy: "odd"},
	}, settled: map[string]string{"alt.carried": "the site carries the group"}, notKept: "articles.junk is false"}
}

func (s *unknownSite) group(name string) *admission.UnknownGroup {
	at := slices.IndexFunc(s.groups, func(group admission.UnknownGroup) bool { return group.Name == name })
	return &s.groups[at]
}

func (s *unknownSite) act(req control.Request) (control.Response, error) {
	reply := func(value any) (control.Response, error) {
		data, err := json.Marshal(value)
		return control.Response{Data: data}, err
	}
	switch req.Action {
	case "group.junk.list":
		return reply(map[string]any{"patterns": []string{"alt.example.*", "sci.odd"}, "subscription": "!alt.example.*,!sci.odd", "not_kept": s.notKept})
	case "group.unknown.list":
		return reply(admission.UnknownGroups{Proposals: len(s.groups), Groups: s.groups})
	case "group.unknown.show":
		if why := s.settled[req.Args[0]]; why != "" {
			return reply(admission.UnknownAnswer{Settled: why})
		}
		group := *s.group(req.Args[0])
		return reply(admission.UnknownAnswer{Group: &group, Shown: admission.ChoiceOf([]admission.UnknownGroup{group})})
	case "group.unknown.like":
		if why := s.settled[req.Args[0]]; why != "" {
			return control.Response{}, &control.Refusal{Words: req.Args[0] + ": " + why, Cause: errors.New(why)}
		}
		var like []admission.UnknownGroup
		for _, group := range s.groups {
			if group.Hierarchy == s.group(req.Args[0]).Hierarchy {
				like = append(like, group)
			}
		}
		return reply(admission.UnknownGroups{Groups: like, Shown: admission.ChoiceOf(like)})
	}
	return control.Response{Output: "done\n"}, nil
}

func TestTheCallsForUnknownGroups(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie, site := a.session(a.identity("kris")), newUnknownSite()
		a.act = site.act
		get := func(path string, to any) string {
			t.Helper()
			body := a.expect(200, "", "GET", path, "", cookie).body
			if err := json.Unmarshal([]byte(body), to); err != nil {
				t.Fatal(err)
			}
			return body
		}
		type answer struct{ Mark, Shown string }
		var nothing any
		checkExample(t, "unknown.json", []byte(get("unknown", &nothing)))
		checkExample(t, "junk-list.json", []byte(get("junk-list", &nothing)))
		var examples []string
		shown := map[string]answer{}
		for _, name := range []string{"alt.approved", "alt.example.new", "de.comp.mis", "odd.group", "alt.carried"} {
			var present answer
			examples = append(examples, get("unknown/"+name, &present))
			shown[name] = present
		}
		checkExample(t, "unknown-proposals.json", []byte("["+strings.Join(examples, ",")+"]"))
		var like answer
		checkExample(t, "unknown-like.json", []byte(get("unknown/alt.approved/like", &like)))
		approved, waits := shown["alt.approved"], shown["alt.example.new"]

		for _, c := range []struct {
			path, body, mark string
			want             []string
		}{
			{"unknown/alt.example.new/create", `{"shown":"` + waits.Shown + `"}`, waits.Mark, []string{"group.unknown.create", waits.Shown, "alt.example.new"}},
			{"unknown/alt.approved/create", `{"shown":"x","moderated":true}`, approved.Mark, []string{"group.unknown.create", "x", "alt.approved moderated"}},
			{"unknown/alt.approved/create", `{"shown":"x","moderated":false}`, approved.Mark, []string{"group.unknown.create", "x", "alt.approved unmoderated"}},
			{"unknown/alt.approved/create-like", `{"shown":"` + like.Shown + `"}`, "", []string{"group.unknown.create-like", like.Shown, "alt.approved"}},
			{"unknown/alt.approved/junk", "", approved.Mark, []string{"group.unknown.junk", "group", "alt.approved"}},
			{"unknown/alt.approved/junk-hierarchy", "", like.Mark, []string{"group.unknown.junk", "hierarchy", "alt.approved"}},
			{"junk-list/add", `{"patterns":"alt.x,!alt.x.y"}`, "", []string{"group.junk.add", "alt.x,!alt.x.y"}},
			{"junk-list/remove", `{"patterns":"sci.odd"}`, "", []string{"group.junk.remove", "sci.odd"}},
		} {
			a.expect(200, "", "POST", c.path, c.body, cookie, jsonType, markHeader(c.mark))
			ran := a.ran()
			if last := ran[len(ran)-1]; last.Action != c.want[0] || !reflect.DeepEqual(last.Args, c.want[1:]) {
				t.Errorf("%s ran %v; want %q", c.path, last, c.want)
			}
		}
		// Without what was shown, the action would take it for a command without a question.
		before := len(a.ran())
		a.expect(400, "bad_request", "POST", "unknown/alt.approved/create", `{}`, cookie, jsonType, markHeader(approved.Mark))
		a.expect(400, "bad_request", "POST", "unknown/alt.approved/create-like", `{}`, cookie, jsonType)
		wantNoDecision(t, a, before)
	})
}

func wantNoDecision(t *testing.T, a *api, before int) {
	t.Helper()
	for _, ran := range a.ran()[before:] {
		if action, _ := control.ActionOf(ran.Action); action.Effect != control.Reads {
			t.Errorf("this ran: %v", ran)
		}
	}
}

// More articles are no reason to ask again. All else that somebody decides by is one.
func TestADecisionOnWhatThePageShowed(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie, site := a.session(a.identity("kris")), newUnknownSite()
		a.act = site.act
		look := func(path string) (present struct{ Mark, Shown string }) {
			t.Helper()
			if err := json.Unmarshal([]byte(a.expect(200, "", "GET", path, "", cookie).body), &present); err != nil {
				t.Fatal(err)
			}
			return present
		}
		one, like := look("unknown/alt.approved"), look("unknown/alt.approved/like")
		decide := func(status int, code, call, mark string) string {
			t.Helper()
			body := ""
			if call == "create" {
				body = `{"shown":"x"}`
			}
			return a.expect(status, code, "POST", "unknown/alt.approved/"+call, body, cookie, jsonType, markHeader(mark)).body
		}
		group := site.group("alt.approved")
		group.Articles, group.Approved, group.Peers, group.Subject = 9, 9, []string{"other"}, "New"
		later := time.Now()
		group.Last = &later
		if look("unknown/alt.approved") != one || look("unknown/alt.approved/like") != like {
			t.Error("more articles changed the mark")
		}
		decide(200, "", "junk", one.Mark)

		before := len(a.ran())
		group.Newgroup = &admission.WaitingNewgroup{MessageID: "<late@example.org>"}
		for _, call := range []string{"create", "junk"} {
			if got := decide(409, "changed", call, one.Mark); !strings.Contains(got, "late@example.org") {
				t.Errorf("%s: %s", call, got)
			}
		}
		site.groups = append(site.groups, admission.UnknownGroup{Name: "alt.late", Hierarchy: "alt", Proposal: true})
		if got := decide(409, "changed", "junk-hierarchy", like.Mark); !strings.Contains(got, "alt.late") {
			t.Errorf("a proposal that came: %s", got)
		}
		site.settled["alt.approved"] = "the junk list has the group"
		decide(409, "changed", "junk", one.Mark)
		if got := decide(422, "refused", "junk-hierarchy", like.Mark); !strings.Contains(got, "the junk list has the group") {
			t.Errorf("a group that is settled: %s", got)
		}
		wantNoDecision(t, a, before)
	})
}
