package adminapi

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/control"
)

// The try of a rule is a job that says which form of the rule it is about, for the page
// that has to find it again.
func TestTheTryOfARule(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		text, err := os.ReadFile("examples/spam-try.json")
		if err != nil {
			t.Fatal(err)
		}
		var example struct {
			Results []json.RawMessage
			Answer  json.RawMessage
		}
		if err := json.Unmarshal(text, &example); err != nil {
			t.Fatal(err)
		}
		cookie := a.session(a.identity("kris"))
		a.setLong(func(ctx context.Context, _ control.Request) (control.Response, error) {
			report := control.ReporterOf(ctx)
			for _, hit := range example.Results {
				report.Result(hit)
			}
			report.Progress(48211, 0)
			time.Sleep(3 * time.Second)
			return control.Response{Data: example.Answer}, nil
		})
		const form = `{"rule":"casino","field":"body","pattern":"casino","groups":"local.*","days":30}`
		a.begin("spam/rules/try", form, cookie)
		synctest.Wait()
		if got := a.expect(200, "", "GET", "jobs", "", cookie).body; !strings.Contains(got, `"input":`+form) || strings.Contains(got, "example.net") {
			t.Errorf("the list of jobs: %s", got)
		}
		a.expect(422, "refused", "POST", "spam/rules/try", form, cookie, jsonType)
		time.Sleep(4 * time.Second)
		checkExample(t, "spam-try.json", []byte(a.expect(200, "", "GET", "jobs/1", "", cookie).body))

		a.setLong(untilStopped)
		a.begin("spam/rules/try", `{"field":"from","pattern":"a=b --days"}`, cookie)
		a.expect(200, "", "DELETE", "jobs/2", "", cookie)
		synctest.Wait()
		if got := parse[jobInfo](a, a.expect(200, "", "GET", "jobs/2", "", cookie)); got.State != jobStopped || got.StoppedBy != "kris" {
			t.Errorf("the stopped try: %+v", got)
		}
		var ran [][]string
		for _, each := range a.ran() {
			ran = append(ran, append([]string{each.Action}, each.Args...))
		}
		if want := [][]string{
			{"spam.rule.try", "days=30", "field=body", "pattern=casino", "groups=local.*"},
			{"spam.rule.try", "days=0", "field=from", "pattern=a=b --days", "groups="},
		}; !slices.EqualFunc(ran, want, slices.Equal[[]string]) {
			t.Errorf("ran %q; want %q", ran, want)
		}
	})
}
