package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/attention"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/controlkeys"
)

var update = flag.Bool("update", false, "rewrite the example answers about control messages")

// waitingMessages are the control messages of a stand-in for the daemon, which decides on them
// as the real one does.
type waitingMessages struct {
	messages []admission.ListedControl
	// fails has the error of a decision by Message-ID.
	fails map[string]error
}

func (w *waitingMessages) act(req control.Request) (control.Response, error) {
	at := -1
	if len(req.Args) == 1 {
		at = slices.IndexFunc(w.messages, func(m admission.ListedControl) bool { return m.MessageID == req.Args[0] })
	}
	answer := func(value any) (control.Response, error) {
		data, err := json.Marshal(value)
		return control.Response{Data: data}, err
	}
	switch req.Action {
	case "controlmsg.list":
		return answer(admission.ControlList{Count: len(w.messages) + 7, Limit: 10000, Pending: w.messages, Applied: []admission.ListedSerial{
			{Scope: "comp", Signed: new(time.Date(2026, 12, 1, 20, 0, 2, 0, time.UTC))}, {Scope: "!de.alt de", Serial: "2026120101"},
		}})
	case "controlmsg.find":
		if at < 0 {
			return answer(admission.FoundControl{})
		}
		return answer(admission.FoundControl{Message: &w.messages[at]})
	case "controlmsg.show":
		details := admission.ControlDetails{Message: w.messages[at]}
		if details.Message.ScopeCount > 0 { // Only the list is cut.
			details.Message.Scope, details.Message.ScopeCount = wholeScope, 0
		}
		if details.Message.Command == "checkgroups" {
			details.Checkgroups = &admission.CheckgroupsSummary{Listed: 232, Skipped: 2, Add: 3, Remove: 41, Moderate: 1, Describe: 12}
			details.ArticleError = "gonn does not have the article: it was not kept because it names no carried group, or it was overwritten since"
		} else {
			details.Article = &admission.ControlArticle{
				Headers: []articletext.Header{{Name: "From", Value: details.Message.Sender}, {Name: "Control", Value: details.Message.Command + " " + details.Message.Scope}},
				Text:    "For your newsgroups file:\ncomp.lang.zig\tThe Zig programming language.",
			}
		}
		return answer(details)
	case "controlmsg.approve", "controlmsg.ignore":
		if err := w.fails[req.Args[0]]; err != nil {
			return control.Response{}, err
		}
		w.messages = slices.Delete(w.messages, at, at+1)
		return control.Response{Output: req.Args[0] + "\n"}, nil
	}
	return control.Response{}, errors.New("unexpected " + req.Action)
}

// wholeScope is what the stand-in shows of a message whose scope the list cuts.
const wholeScope = "de fr nl"

// examples has a message with each state that a listed one can have.
func exampleMessages() []admission.ListedControl {
	at := func(text string) *time.Time {
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			panic(err)
		}
		return &at
	}
	const key = "5BB05288BF55194F667DC2AE16262825"
	zig := admission.ListedGroup{Name: "comp.lang.zig", Description: "The Zig programming language."}
	old := admission.ListedGroup{Name: "alt.old", Description: "Old things."}
	talk := admission.ListedGroup{Name: "de.talk", Moderated: true, Submission: "wrapped"}
	talkOpen := admission.ListedGroup{Name: "de.talk"}
	messages := []admission.ListedControl{
		{MessageID: "<good@example.org>", Command: "newgroup", Scope: "de.talk", Moderated: true,
			Signature: admission.ListedSignature{State: string(controlkeys.GoodSignature), Key: key, Reason: "key " + key + ", but not applied: groups.yaml has changes that are not loaded yet; run gonn reload, or undo them"},
			Signed:    at("2026-12-20T09:14:00Z"), Effect: &admission.ControlEffect{Kind: "change", Before: &talkOpen, After: &talk}},
		{MessageID: "<off@example.org>", Command: "rmgroup", Scope: "alt.old",
			Signature: admission.ListedSignature{State: string(controlkeys.KeySwitchedOff), Reason: "key " + key + " is switched off"},
			Effect:    &admission.ControlEffect{Kind: "remove", Before: &old}},
		{MessageID: "<cg@example.org>", Command: "checkgroups", Scope: "de", Serial: "2026121401", NewHierarchies: []string{"de"},
			Signature: admission.ListedSignature{State: string(controlkeys.WrongHierarchy), Reason: "key " + key + " is only for de.comp.*"}},
		{MessageID: "<unknown/key?@example.org>", Command: "newgroup", Scope: "comp.lang.zig", Description: zig.Description,
			Signature: admission.ListedSignature{State: string(controlkeys.UnknownKey), Reason: "no key C25D3AD3B88DA9C1"},
			Effect:    &admission.ControlEffect{Kind: "add", After: &zig}},
		{MessageID: "<unchecked@example.org>", Command: "newgroup", Scope: "alt.old", Description: old.Description,
			Signature: admission.ListedSignature{State: string(controlkeys.CannotBeChecked), Reason: "the key has only 512 bits"},
			Effect:    &admission.ControlEffect{Kind: "none", Before: &old, After: &old}},
		{MessageID: "<unsigned@example.org>", Command: "newgroup", Scope: "alt.flood",
			Signature: admission.ListedSignature{State: string(controlkeys.Unsigned)},
			Effect:    &admission.ControlEffect{Kind: "add", After: &admission.ListedGroup{Name: "alt.flood"}}},
		{MessageID: "<before@example.org>", Command: "newgroup", Scope: "junk",
			Signature: admission.ListedSignature{State: controlkeys.State("").String()},
			Effect:    &admission.ControlEffect{Kind: "refused", Refused: "junk is the group for articles that name no carried group; it cannot be added"}},
	}
	for i := range messages {
		messages[i].Received = at(fmt.Sprintf("2026-12-2%dT10:00:00Z", i))
		if i < len(messages)-1 { // The last one is of an older gonn, which kept neither.
			messages[i].Sender, messages[i].Posted = "Group Admin <admin@example.org>", at(fmt.Sprintf("2026-12-2%dT09:58:12Z", i))
		}
	}
	return messages
}

// checkControlExample is checkExample, or writes the example with -update.
func checkControlExample(t *testing.T, name, answer string) {
	t.Helper()
	if *update {
		var value any
		if err := json.Unmarshal([]byte(answer), &value); err != nil {
			t.Fatal(err)
		}
		text, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join("examples", name), append(text, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	checkExample(t, name, []byte(answer))
}

func (a *api) marksOf(cookie string) map[string]string {
	a.t.Helper()
	var list struct {
		Messages []struct {
			Mark  string
			State struct {
				MessageID string `json:"message_id"`
			}
		}
	}
	if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "control-messages", "", cookie).body), &list); err != nil {
		a.t.Fatal(err)
	}
	marks := map[string]string{}
	for _, message := range list.Messages {
		marks[message.State.MessageID] = message.Mark
	}
	return marks
}

func decisionsOn(marks map[string]string, ids ...string) string {
	messages := []map[string]string{}
	for _, id := range ids {
		messages = append(messages, map[string]string{"message_id": id, "mark": marks[id]})
	}
	body, _ := json.Marshal(map[string]any{"messages": messages})
	return string(body)
}

func TestTheExamplesOfControlMessages(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		daemon := &waitingMessages{messages: exampleMessages(), fails: map[string]error{
			"<cg@example.org>": &control.Refusal{Words: "approving a checkgroups changes no group"},
		}}
		// The app has words for each state, which it takes from the example.
		for _, state := range append(controlkeys.States[:], "") {
			listed := slices.ContainsFunc(daemon.messages, func(m admission.ListedControl) bool { return m.Signature.State == state.String() })
			if listed == (state == controlkeys.BadSignature) { // That one is never listed.
				t.Errorf("the example has the state %q: %v", state, listed)
			}
		}
		a.act = daemon.act
		cookie := a.session(a.identity("kris"))
		checkControlExample(t, "control-messages.json", a.expect(200, "", "GET", "control-messages", "", cookie).body)
		marks := a.marksOf(cookie)
		for name, id := range map[string]string{"control-message.json": "<unknown/key?@example.org>", "control-checkgroups.json": "<cg@example.org>"} {
			body := a.expect(200, "", "GET", "control-messages/"+url.PathEscape(id), "", cookie).body
			checkControlExample(t, name, body)
			if !strings.Contains(body, `"mark":"`+marks[id]+`"`) {
				t.Errorf("%s has another mark in the list, %s", id, marks[id])
			}
		}
		a.expect(404, "not_found", "GET", "control-messages/%3Cnone@example.org%3E", "", cookie)

		// Somebody else ignored one, and changed the group of another.
		body := decisionsOn(marks, "<unsigned@example.org>", "<off@example.org>", "<unknown/key?@example.org>", "<cg@example.org>")
		if _, err := daemon.act(control.Request{Action: "controlmsg.ignore", Args: []string{"<off@example.org>"}}); err != nil {
			t.Fatal(err)
		}
		changed := &daemon.messages[slices.IndexFunc(daemon.messages, func(m admission.ListedControl) bool { return m.Scope == "comp.lang.zig" })]
		before := *changed.Effect.After
		before.Moderated, before.Submission = true, "wrapped"
		changed.Effect = &admission.ControlEffect{Kind: "change", Before: &before, After: changed.Effect.After}
		checkControlExample(t, "control-results.json", a.expect(200, "", "POST", "control-messages/approve", body, jsonType, cookie).body)
	})
}

// The page of a message has all of a scope that the list cuts. What it shows is decided on
// as from the list.
func TestAMessageWithAScopeThatTheListCuts(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		daemon := &waitingMessages{messages: exampleMessages()}
		const id = "<cg@example.org>"
		cg := &daemon.messages[slices.IndexFunc(daemon.messages, func(m admission.ListedControl) bool { return m.MessageID == id })]
		cg.Scope, cg.ScopeCount = "de fr", 3
		a.act = daemon.act
		cookie := a.session(a.identity("kris"))
		var page struct {
			Mark  string
			State admission.ListedControl
		}
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "control-messages/"+url.PathEscape(id), "", cookie).body), &page); err != nil {
			t.Fatal(err)
		}
		if page.State.Scope != wholeScope || page.State.ScopeCount != 0 {
			t.Errorf("the page has %+v", page.State)
		}
		if marks := a.marksOf(cookie); page.Mark != marks[id] {
			t.Errorf("the page has the mark %s, and the list %s", page.Mark, marks[id])
		}
		if got := a.decide("ignore", decisionsOn(map[string]string{id: page.Mark}, id), cookie); got.codes() != "done" {
			t.Errorf("ignoring: %+v", got)
		}
	})
}

type results struct {
	Results []struct {
		MessageID string `json:"message_id"`
		Result    string
		Text      string
		Present   *marked
	}
}

func (r results) codes() string {
	var codes []string
	for _, result := range r.Results {
		codes = append(codes, result.Result)
	}
	return strings.Join(codes, " ")
}

func (a *api) decide(what, body, cookie string) (got results) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(a.expect(200, "", "POST", "control-messages/"+what, body, jsonType, cookie).body), &got); err != nil {
		a.t.Fatal(err)
	}
	return got
}

// Each message is decided by itself, by the state that the page showed.
func TestDecisionsStandAlone(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		daemon := &waitingMessages{messages: exampleMessages(), fails: map[string]error{"<good@example.org>": errors.New("disk full at /secret")}}
		a.act = daemon.act
		cookie := a.session(a.identity("kris"))
		marks := a.marksOf(cookie)
		marks["<unsigned@example.org>"] = marks["<off@example.org>"]
		delete(marks, "<cg@example.org>")
		got := a.decide("approve", decisionsOn(marks, "<good@example.org>", "<unsigned@example.org>", "<cg@example.org>", "<off@example.org>", "<off@example.org>"), cookie)
		if got.codes() != "internal changed bad_request done changed" {
			t.Errorf("results %+v", got)
		}
		if text := got.Results[0].Text; text != errInternal.text {
			t.Errorf("a fault says %q", text)
		}
		if last := got.Results[4].Present; last == nil || last.Mark != noMark || string(last.State) != "null" {
			t.Errorf("what is gone: %+v", last)
		}
		if got := a.decide("ignore", decisionsOn(a.marksOf(cookie), "<cg@example.org>", "<unsigned@example.org>"), cookie); got.codes() != "done done" {
			t.Errorf("ignoring: %+v", got)
		}
		if len(daemon.messages) != 4 {
			t.Errorf("%d are left", len(daemon.messages))
		}
		a.expect(400, "bad_request", "POST", "control-messages/ignore", `{"messages":[]}`, jsonType, cookie)
		a.expect(400, "bad_request", "POST", "control-messages/ignore", decisionsOn(marks, make([]string, maxDecided+1)...), jsonType, cookie)
	})
}

// When the time of a request is over, the action at work goes on, and the messages after
// it are not touched. The answer says so.
func TestDecisionsThatTakeTooLong(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		daemon := &waitingMessages{messages: exampleMessages()}
		release := make(chan struct{})
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "controlmsg.ignore" && req.Args[0] == "<off@example.org>" {
				<-release
			}
			return daemon.act(req)
		}
		cookie := a.session(a.identity("kris"))
		marks := a.marksOf(cookie)
		got := a.decide("ignore", decisionsOn(marks, "<good@example.org>", "<off@example.org>", "<cg@example.org>"), cookie)
		close(release)
		synctest.Wait()
		if got.codes() != "done still_running not_begun" || len(daemon.messages) != 5 {
			t.Errorf("results %+v, and %d are left", got, len(daemon.messages))
		}
	})
}

// A read-only account may see that messages wait, but not open their page.
func TestTheWayToControlMessages(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.service.options.Attention = func(context.Context) (attention.List, error) {
			return attention.List{Items: []attention.Item{{Name: attention.ControlsWait, Page: "control-messages"}, {Name: attention.LongQueue, Page: "peers"}}}, nil
		}
		for account, want := range map[string]int{"kris": 2, "zoe": 1} {
			got := a.expect(200, "", "GET", "attention", "", a.session(a.identity(account))).body
			if strings.Count(got, `"page"`) != want || !strings.Contains(got, attention.ControlsWait) {
				t.Errorf("%s gets %s", account, got)
			}
		}
	})
}
