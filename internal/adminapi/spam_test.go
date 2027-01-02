package adminapi

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metrichistory"
)

// spam-read-only.json is spam.json without the names of rules, the reader who sends a
// flood, and the pattern of groups. A field that is added to the action stays hidden.
func TestTheSpamFilterForBothKindsOfAccounts(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		text, err := os.ReadFile("examples/spam.json")
		if err != nil {
			t.Fatal(err)
		}
		var status map[string]any
		if err := json.Unmarshal(text, &status); err != nil {
			t.Fatal(err)
		}
		status["added_later"] = "secret"
		changed, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		a.act = func(control.Request) (control.Response, error) { return control.Response{Data: text}, nil }
		checkExample(t, "spam.json", []byte(a.expect(200, "", "GET", "spam", "", a.session(a.identity("kris"))).body))
		a.act = func(control.Request) (control.Response, error) { return control.Response{Data: changed}, nil }
		checkExample(t, "spam-read-only.json", []byte(a.expect(200, "", "GET", "spam", "", a.session(a.identity("zoe"))).body))
		if ran := a.ran(); len(ran) != 2 || ran[0].Action != "spam.status" {
			t.Errorf("ran %v", ran)
		}
	})
}

// The history has the names of rules too.
func TestTheHistoryOfARuleIsForFullAccess(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.history = func(metrichistory.Query) (metrichistory.Answer, error) {
			return metrichistory.Answer{Step: time.Minute}, nil
		}
		const all, one = `metrics/history?from=-60&series=gonn_spam_hits_total{check="rule",action="drop"}`, `&series=gonn_spam_rule_hits_total{rule="casino"}`
		a.expect(200, "", "GET", all, "", a.session(a.identity("zoe")))
		a.expect(403, "read_only", "GET", all+one, "", a.session(a.identity("zoe")))
		a.expect(200, "", "GET", all+one, "", a.session(a.identity("kris")))
	})
}
