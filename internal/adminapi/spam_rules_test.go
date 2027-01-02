package adminapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/control"
)

// The rules as the daemon lists them. The comment of the last one is hostile.
const listedRules = `{"rules":[
	{"name":"faq","field":"from","pattern":"faq@example\\.org","action":"accept","groups":"local.*","comment":"monthly FAQ","until":"","over":false,"hits":0,"last_hit":null},
	{"name":"casino","field":"url","pattern":"casino\\.example","action":"report","groups":"","comment":"since December","until":"2027-03-31","over":false,"hits":1204,"last_hit":"2026-12-30T11:25:01Z"},
	{"name":"check","field":"body","pattern":"\\d{30}","action":"drop","groups":"","comment":"<img src=x onerror=boom()>\u202egnp","until":"2026-01-31","over":true,"hits":3,"last_hit":"2026-01-02T08:00:00Z"}
],"articles_cut":7}`

const askedBuffer = `{"buffer_bytes":67108864,"question":"Make a buffer of 64 MiB on the disk for copies of dropped articles","no_copies":false}`

func TestTheCallsForSpamRules(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		a.act = func(req control.Request) (control.Response, error) {
			switch req.Action {
			case "spam.rule.list":
				return control.Response{Data: json.RawMessage(listedRules)}, nil
			case "spam.drop.plan":
				return control.Response{Data: json.RawMessage(askedBuffer)}, nil
			}
			return control.Response{Output: "done\n"}, nil
		}
		checkExample(t, "spam-rules.json", []byte(a.expect(200, "", "GET", "spam/rules", "", cookie).body))
		shown := a.expect(200, "", "GET", "spam/rules/casino", "", cookie).body
		checkExample(t, "spam-rule.json", []byte(shown))
		a.expect(404, "not_found", "GET", "spam/rules/other", "", cookie)
		marks := map[string]string{"new": noMark}
		for _, name := range []string{"casino", "check"} {
			var present marked
			if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "spam/rules/"+name, "", cookie).body), &present); err != nil {
				t.Fatal(err)
			}
			marks[name] = present.Mark
		}
		const casino = `"field":"url","pattern":"casino\\.example","comment":"since December","until":"2027-03-31"`
		const old = `"field":"body","pattern":"\\d{30}","action":"drop","comment":"<img src=x onerror=boom()>\u202egnp"`
		last := func(want ...string) {
			t.Helper()
			ran := a.ran()
			if got := ran[len(ran)-1]; got.account != "kris" || got.Action != want[0] || !slices.Equal(got.Args, want[1:]) {
				t.Errorf("ran %q; want %q", got, want)
			}
		}
		for _, c := range []struct {
			method, name, body string
			want               []string
		}{
			{"PUT", "new", `{"field":"body","pattern":"a=b --action","action":"report"}`, []string{"spam.rule.add", "new", "field=body", "pattern=a=b --action", "action=report"}},
			{"PUT", "new", `{"field":"from","pattern":"x","action":"drop"}`, []string{"spam.drop", "0", "spam.rule.add", "new", "field=from", "pattern=x", "action=drop"}},
			// Only what is different, also if that is taken away.
			{"PUT", "casino", `{"field":"url","pattern":"casino\\.example","action":"accept","until":"2027-03-31"}`, []string{"spam.rule.set", "casino", "action=accept", "comment="}},
			{"PUT", "casino", `{` + casino + `,"action":"drop"}`, []string{"spam.drop", "0", "spam.rule.set", "casino", "action=drop"}},
			// A rule with the name of the call is one like the others.
			{"PUT", "check", `{` + old + `,"until":""}`, []string{"spam.drop", "0", "spam.rule.set", "check", "until=", "action=drop"}},
			{"DELETE", "check", "", []string{"spam.rule.remove", "check"}},
		} {
			a.expect(200, "", c.method, "spam/rules/"+c.name, c.body, cookie, jsonType, markHeader(marks[c.name]))
			last(c.want...)
		}
		if got := a.expect(422, "refused", "PUT", "spam/rules/casino", `{`+casino+`,"action":"report"}`, cookie, jsonType, markHeader(marks["casino"])); !strings.Contains(got.body, "like that already") {
			t.Error(got.body)
		}

		// The daemon gets what somebody said yes to, and refuses to make another buffer.
		checkExample(t, "spam-drop.json", []byte(a.expect(200, "", "GET", "spam/drop", "", cookie).body))
		a.expect(200, "", "PUT", "spam/rules/casino", `{`+casino+`,"action":"drop","buffer_bytes":67108864}`, cookie, jsonType, markHeader(marks["casino"]))
		last("spam.drop", "67108864", "spam.rule.set", "casino", "action=drop")

		// A stale view changes nothing. More hits do not make one stale.
		before := len(a.ran())
		a.expect(409, "changed", "PUT", "spam/rules/casino", `{`+casino+`,"action":"accept"}`, cookie, jsonType, markHeader(noMark))
		a.expect(409, "changed", "PUT", "spam/rules/other", `{}`, cookie, jsonType, markHeader(marks["casino"]))
		a.expect(409, "changed", "DELETE", "spam/rules/casino", "", cookie, markHeader(marks["check"]))
		for _, ran := range a.ran()[before:] {
			if ran.Action != "spam.rule.list" {
				t.Errorf("a stale view ran %v", ran)
			}
		}
		if strings.Contains(shown, `"state":{"over"`) || strings.Contains(strings.Split(shown, `"now"`)[0], "hits") {
			t.Errorf("the state has the hits: %s", shown)
		}

		for body, want := range map[string][]string{
			`{}`: {"name="},
			`{"name":"a","field":"body","pattern":"(","action":"drop","groups":"a.*","comment":"c","until":"d"}`: {
				"name=a", "field=body", "pattern=(", "action=drop", "groups=a.*", "comment=c", "until=d"},
			`{"pattern":"x","message_id":"<a=b@x>"}`:       {"name=", "pattern=x", "id=<a=b@x>"},
			`{"message_id":"","article":"From: a\n\nid="}`: {"name=", "article=From: a\n\nid="},
		} {
			a.expect(200, "", "POST", "spam/rules/check", body, cookie, jsonType)
			last(append([]string{"spam.rule.check"}, want...)...)
		}
	})
}

// Two checks of rules run at once, and the others wait for a while. One whose browser gave
// up meanwhile never runs.
func TestFewChecksOfRulesAtOnce(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		release := make(chan struct{})
		a.act = func(control.Request) (control.Response, error) {
			<-release
			return control.Response{Output: "done\n"}, nil
		}
		send := func(ctx context.Context, codes chan<- string) {
			got, err := a.try(ctx, "POST", "spam/rules/check", strings.NewReader(`{"pattern":"x"}`), jsonType, cookie)
			if err != nil {
				codes <- "gone"
				return
			}
			codes <- got.code()
		}
		running, left := make(chan string, 2), make(chan string, 1)
		ctx, leave := context.WithCancel(t.Context())
		// The browsers of the first two leave, and their checks go on.
		go send(ctx, running)
		go send(ctx, running)
		synctest.Wait()
		go send(ctx, left)
		synctest.Wait()
		leave()
		synctest.Wait()
		if got := []string{<-running, <-running, <-left}; !slices.Equal(got, []string{"gone", "gone", "gone"}) {
			t.Errorf("those that left: %q", got)
		}
		began := time.Now()
		a.expect(503, "busy", "POST", "spam/rules/check", `{"pattern":"x"}`, cookie, jsonType)
		if waited := time.Since(began); waited != turnWait {
			t.Errorf("busy after %s", waited)
		}
		go send(t.Context(), left)
		synctest.Wait()
		close(release)
		if code := <-left; code != "" {
			t.Errorf("the one that waited: %q", code)
		}
		if n := len(a.ran()); n != 3 {
			t.Errorf("%d checks ran", n)
		}
	})
}
