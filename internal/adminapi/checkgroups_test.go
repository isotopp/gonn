package adminapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
)

// The comparison is the example for the app, and what the page sends goes to the action as
// it is.
func TestCheckgroupsOnTheWeb(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		daemon := &waitingMessages{messages: exampleMessages()}
		var applied []string
		var failure error
		a.act = func(req control.Request) (control.Response, error) {
			switch req.Action {
			case "controlmsg.compare":
				at := slices.IndexFunc(daemon.messages, func(m admission.ListedControl) bool { return m.MessageID == req.Args[0] })
				data, err := json.Marshal(admission.CheckgroupsComparison{
					Message: daemon.messages[at], Mark: "bWFyayBvZiB0aGUgZXhhbXBsZQ", Listed: 6, Skipped: 2,
					Differences: admission.Differences{
						Add:      []admission.ListedGroup{{Name: "de.comp.neu", Description: "Neues."}, {Name: "de.comp.neu.moderiert", Moderated: true, Submission: "wrapped"}, {Name: "de.leer"}},
						Remove:   []admission.ListedGroup{{Name: "de.alt.weg", Moderated: true, Submission: "plain", Description: "Geht."}, {Name: "de.weg"}},
						Moderate: []admission.ListedGroup{{Name: "de.talk", Description: "Reden."}},
						Describe: []admission.DescriptionDifference{{Name: "de.talk", Before: "Reden.", After: "Gespräche."}, {Name: "de.test", After: "Versuche."}},
						LeftOut:  []string{"de.leer"},
					},
				})
				return control.Response{Data: data}, err
			case "controlmsg.apply-checkgroups":
				applied = req.Args
				return control.Response{Output: "applied 5 changes\n"}, failure
			}
			return daemon.act(req)
		}
		cookie := a.session(a.identity("kris"))
		const path = "control-messages/%3Ccg@example.org%3E/checkgroups"
		checkControlExample(t, "control-comparison.json", a.expect(200, "", "GET", path, "", cookie).body)
		a.expect(404, "not_found", "GET", "control-messages/%3Cnone@example.org%3E/checkgroups", "", cookie)
		a.expect(404, "not_found", "GET", "control-messages/%3Cgood@example.org%3E/checkgroups", "", cookie)

		const choice = `{"add":{"except":["de.leer"]},"remove":{"only":[]},"moderate":{"except":[]},"describe":{"except":[]}}`
		const counts = `"counts":{"add":2,"remove":0,"moderate":1,"describe":2,"left_out":3}`
		a.expect(400, "bad_request", "POST", path, `{"choice":`+choice+`,`+counts+`}`, jsonType, cookie)
		a.expect(400, "bad_request", "POST", path, `{"mark":"m",`+counts+`}`, jsonType, cookie)
		if applied != nil {
			t.Errorf("a wrong request ran %q", applied)
		}
		a.expect(200, "", "POST", path, `{"mark":"m","choice":`+choice+`,`+counts+`}`, jsonType, cookie)
		if want := []string{"<cg@example.org>", "2", "0", "1", "2", "3", "m", choice}; !slices.Equal(applied, want) {
			t.Errorf("the action got %q; want %q", applied, want)
		}
		failure = &control.Refusal{Words: "nothing was changed"}
		a.expect(422, "refused", "POST", path, `{"mark":"m","choice":`+choice+`,`+counts+`}`, jsonType, cookie)

		// Half of 100,000 long names is more than other calls take.
		failure = nil
		names := strings.TrimSuffix(strings.Repeat(`"de.a.group.with.a.name.of.forty.letters..",`, 50000), ",")
		long := `{"add":{"only":[` + names + `]}}`
		a.expect(200, "", "POST", path, `{"mark":"m","choice":`+long+`,`+counts+`}`, jsonType, cookie)
		if len(long) <= maxBody || applied[7] != long {
			t.Errorf("of a choice of %d bytes, the action got %d", len(long), len(applied[7]))
		}
		a.expect(413, "too_large", "POST", path, `{"mark":"`+strings.Repeat("m", control.RequestSize)+`"}`, jsonType, cookie)
	})
}
