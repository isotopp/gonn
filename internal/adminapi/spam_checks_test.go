package adminapi

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// spamDaemon stands in for a daemon with the settings of spam-settings.json.
func (a *api) spamDaemon() {
	a.t.Helper()
	settings, err := os.ReadFile("examples/spam-settings.json")
	if err != nil {
		a.t.Fatal(err)
	}
	peers, err := os.ReadFile("examples/peer-list.json")
	if err != nil {
		a.t.Fatal(err)
	}
	a.act = func(req control.Request) (control.Response, error) {
		switch req.Action {
		case "spam.settings":
			return control.Response{Data: settings}, nil
		case "peer.list":
			return control.Response{Data: peers}, nil
		}
		return control.Response{Output: "done\n"}, nil
	}
}

// Each setting of the filter, and no other, is changed as gonn config set does it.
func TestTheSettingsOfTheSpamFilter(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.spamDaemon()
		cookie := a.session(a.identity("kris"))
		var settings struct {
			Mark  string
			State struct{ Defaults map[string]string }
		}
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "spam/settings", "", cookie).body), &settings); err != nil {
			t.Fatal(err)
		}
		mark := markHeader(settings.Mark)
		last := func(want control.Request) {
			t.Helper()
			ran := a.ran()
			if got := ran[len(ran)-1]; got.account != "kris" || !reflect.DeepEqual(got.Request, want) {
				t.Errorf("ran %v; want %v", got, want)
			}
		}
		// The example has all that the table of settings has, so a new one is missed here.
		if len(settings.State.Defaults) != len(spamSettingNames) {
			t.Errorf("the calls take %d of %d settings", len(spamSettingNames), len(settings.State.Defaults))
		}
		for name, value := range settings.State.Defaults {
			body := `{"value":"` + value + `"}`
			a.expect(409, "changed", "POST", "spam/settings/"+name, body, jsonType, cookie, markHeader("old"))
			last(control.Request{Action: "spam.settings"})
			a.expect(200, "", "POST", "spam/settings/"+name, body, jsonType, cookie, mark)
			last(control.Request{Action: "config.set", Args: []string{name, value}})
		}
		a.expect(400, "bad_request", "POST", "spam/settings/spam.body", `{}`, jsonType, cookie, mark)
		for _, other := range []string{"web.admin", "mail.ca-file", "spam", "spam.", "body", "spam.new", "--site"} {
			a.expect(404, "not_found", "POST", "spam/settings/"+other, `{"value":"x"}`, jsonType, cookie, mark)
			a.expect(404, "not_found", "GET", "spam/settings/"+other+"/limit?value=5", "", cookie)
			a.expect(404, "not_found", "POST", "spam/checks/"+other+"x/drop", `{}`, jsonType, cookie, mark)
		}

		a.expect(200, "", "GET", "spam/settings/spam.body-limit/limit?value=12", "", cookie)
		last(control.Request{Action: "spam.limit", Args: []string{"spam.body-limit", "12"}})
		a.expect(400, "bad_request", "GET", "spam/settings/spam.body-limit/limit?value=many", "", cookie)
		a.expect(200, "", "GET", "spam/drop", "", cookie)
		last(control.Request{Action: "spam.drop.plan"})
	})
}

// The yes to the question about the buffer goes to the daemon, which has the last word.
// The buffer is made for what drops already, if that is all that is missing.
func TestADropThatMakesTheBuffer(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.spamDaemon()
		cookie := a.session(a.identity("kris"))
		reply := a.expect(200, "", "GET", "spam/settings", "", cookie)
		loaded, settings := reply.body, parse[marked](a, reply)
		if !strings.Contains(loaded, `"without_copies":{"check":"sender"`) || strings.Contains(string(settings.State), "copies") {
			t.Errorf("the settings: %s", loaded)
		}
		mark := markHeader(settings.Mark)
		for _, path := range []string{"spam/checks/body/drop", "spam/buffer"} {
			a.expect(409, "changed", "POST", path, `{"buffer_bytes":5}`, jsonType, cookie, markHeader("old"))
		}
		drops := func(path, body string, want ...string) {
			t.Helper()
			a.expect(200, "", "POST", path, body, jsonType, cookie, mark)
			ran := a.ran()
			if got := ran[len(ran)-1].Request; got.Action != "spam.drop" || !slices.Equal(got.Args, want) {
				t.Errorf("%s ran %v; want %q", path, got, want)
			}
		}
		drops("spam/checks/body/drop", `{}`, "0", "config.set", "spam.body", "drop")
		drops("spam/checks/body/drop", `{"buffer_bytes":67108864}`, "67108864", "config.set", "spam.body", "drop")
		drops("spam/buffer", `{"buffer_bytes":67108864}`, "67108864", "config.set", "spam.sender", "drop")
		before := a.act
		instead := func(now string) {
			a.act = func(req control.Request) (control.Response, error) {
				reply, err := before(req)
				if req.Action == "spam.settings" {
					reply.Data = json.RawMessage(strings.Replace(string(reply.Data), `"check": "sender", "rule": ""`, now, 1))
				}
				return reply, err
			}
		}
		instead(`"check": "", "rule": "casino"`)
		drops("spam/buffer", `{"buffer_bytes":67108864}`, "67108864", "spam.rule.set", "casino", "action=drop")
		a.act = func(req control.Request) (control.Response, error) {
			reply, err := before(req)
			if req.Action == "spam.settings" {
				head, _, _ := strings.Cut(string(reply.Data), `"without_copies"`)
				reply.Data = json.RawMessage(head + `"without_copies": null}`)
			}
			return reply, err
		}
		a.expect(422, "refused", "POST", "spam/buffer", `{}`, jsonType, cookie, mark)
	})
}

// The checks here are those that the daemon has: it makes the example.
func TestTheChecksOfTheCalls(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("examples/spam.json")
	if err != nil {
		t.Fatal(err)
	}
	var status struct{ Checks []struct{ Check string } }
	if err := json.Unmarshal(text, &status); err != nil {
		t.Fatal(err)
	}
	var checks []string
	for _, each := range status.Checks {
		checks = append(checks, each.Check)
	}
	if !slices.Equal(checks, spamChecks) {
		t.Errorf("the calls take the checks %q; gonn has %q", spamChecks, checks)
	}
}

func TestTheSpamFilterForOnePeer(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.spamDaemon()
		cookie := a.session(a.identity("kris"))
		entry := a.expect(200, "", "GET", "peers/both.example", "", cookie).body
		var peer marked
		if err := json.Unmarshal([]byte(entry), &peer); err != nil {
			t.Fatal(err)
		}
		for body, mode := range map[string]string{`{"report_only":true}`: "report", `{"report_only":false}`: "check"} {
			a.expect(409, "changed", "POST", "peers/both.example/spam", body, jsonType, cookie, markHeader("old"))
			a.expect(200, "", "POST", "peers/both.example/spam", body, jsonType, cookie, markHeader(peer.Mark))
			ran := a.ran()
			if got, want := ran[len(ran)-1].Request, (control.Request{Action: "peer.spam", Args: []string{"both.example", mode}}); !reflect.DeepEqual(got, want) {
				t.Errorf("ran %v; want %v", got, want)
			}
		}
		a.expect(400, "bad_request", "POST", "peers/both.example/spam", `{}`, jsonType, cookie, markHeader(peer.Mark))
	})
}
