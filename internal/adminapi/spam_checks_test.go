package adminapi

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"gonn/internal/control"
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
		for _, other := range []string{"web.admin", "controls.gpg", "spam", "spam.", "body", "spam.new", "--site"} {
			a.expect(404, "not_found", "POST", "spam/settings/"+other, `{"value":"x"}`, jsonType, cookie, mark)
			a.expect(404, "not_found", "GET", "spam/settings/"+other+"/limit?value=5", "", cookie)
			a.expect(404, "not_found", "GET", "spam/checks/"+other+"x/latest", "", cookie)
			a.expect(404, "not_found", "POST", "spam/checks/"+other+"x/drop", "", jsonType, cookie, mark)
		}

		a.expect(200, "", "GET", "spam/settings/spam.body-limit/limit?value=12", "", cookie)
		last(control.Request{Action: "spam.limit", Args: []string{"spam.body-limit", "12"}})
		a.expect(400, "bad_request", "GET", "spam/settings/spam.body-limit/limit?value=many", "", cookie)
		a.expect(200, "", "GET", "spam/checks/body/latest", "", cookie)
		last(control.Request{Action: "spam.list", Args: []string{"check=body", "limit=5"}})
		a.expect(200, "", "GET", "spam/drop", "", cookie)
		last(control.Request{Action: "spam.drop.plan"})
	})
}

// The yes to the question about the buffer starts a job.
func TestADropThatMakesTheBuffer(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.spamDaemon()
		cookie := a.session(a.identity("kris"))
		var settings marked
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "spam/settings", "", cookie).body), &settings); err != nil {
			t.Fatal(err)
		}
		a.expect(409, "changed", "POST", "spam/checks/body/drop", "", jsonType, cookie, markHeader("old"))
		var job jobInfo
		if err := json.Unmarshal([]byte(a.expect(200, "", "POST", "spam/checks/body/drop", "", jsonType, cookie, markHeader(settings.Mark)).body), &job); err != nil {
			t.Fatal(err)
		}
		if job.Kind != "spam.drop" || job.CanStop || !reflect.DeepEqual(job.About, []string{"spam.body"}) {
			t.Errorf("the job: %+v", job)
		}
		a.service.Wait()
		ran := a.ran()
		if got, want := ran[len(ran)-1].Request, (control.Request{Action: "spam.drop", Args: []string{"config.set", "spam.body", "drop"}}); !reflect.DeepEqual(got, want) {
			t.Errorf("ran %v; want %v", got, want)
		}
	})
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
