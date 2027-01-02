package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/isotopp/gonn/internal/control"
)

// The answer of GET /maintenance has the state of the header file, and the last end of
// each job from the journal, whoever ran it. A job that never ran has none.
func TestTheExampleOfTheMaintenance(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		// What gonn search status --output json gives while a new file is made.
		status, err := os.ReadFile("../management/testdata/search-rebuild.json")
		if err != nil {
			t.Fatal(err)
		}
		a.act = func(req control.Request) (control.Response, error) {
			switch {
			case req.Action == "search.status":
				return control.Response{Data: status}, nil
			case slices.Equal(req.Args, []string{"", "", "1", "kind", "change", "action", "operator.expire"}):
				return control.Response{Data: json.RawMessage(`{"entries":[{"id":7,"kind":"change","time":"2026-12-30T09:00:00Z","by":"command","action":"operator.expire","about":[],"about_count":0,"details":"cleared 3 body references, 1 weeks of history, 0 queued deliveries, and 2 ownership records"}]}`)}, nil
			case slices.Equal(req.Args, []string{"", "", "1", "kind", "change", "action", "storage.check"}):
				return control.Response{Data: json.RawMessage(`{"entries":[{"id":9,"kind":"change","time":"2026-12-29T08:00:00Z","by":"zoe","action":"storage.check","about":[],"about_count":0,"details":"",` +
					`"error":"check article store \"/srv/<b>gonn</b>\": damaged: 000018.sst; admission stopped until a restart"}]}`)}, nil
			}
			return control.Response{Data: json.RawMessage(`{"entries":[]}`)}, nil
		}
		got := a.expect(200, "", "GET", "maintenance", "", a.session(a.identity("kris")))
		checkExample(t, "maintenance.json", []byte(got.body))
	})
}

// The journal is in a store that can be damaged. The page must work then too.
func TestTheMaintenanceWithoutTheJournal(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.act = func(req control.Request) (control.Response, error) {
			if req.Action == "admin.log" {
				return control.Response{}, errors.New("database disk image is malformed")
			}
			return control.Response{Data: json.RawMessage(`{"enabled":false}`)}, nil
		}
		got := a.expect(200, "", "GET", "maintenance", "", a.session(a.identity("kris")))
		a.wantBody(got, `{"search":{"enabled":false},"last":{},"last_error":{"code":"internal","text":"Something went wrong on the server. Its log has the reason."}}`)
	})
}

// Each job from its start to its result, and a second start while it runs.
func TestTheMaintenanceJobs(t *testing.T) {
	for _, c := range []struct {
		path, action string
		canStop      bool
	}{
		{"maintenance/expiry", "operator.expire", true},
		{"maintenance/check", "storage.check", true},
		{"maintenance/header-file", "search.rebuild", false},
	} {
		t.Run(c.action, func(t *testing.T) {
			test(t, func(t *testing.T, a *api) {
				kris := a.session(a.identity("kris"))
				finish := make(chan error)
				a.setLong(func(ctx context.Context, _ control.Request) (control.Response, error) {
					select {
					case err := <-finish:
						return control.Response{Output: "it went well\n"}, err
					case <-ctx.Done():
						return control.Response{}, ctx.Err()
					}
				})
				if first := a.begin(c.path, "{}", kris); first.State != jobRunning || first.Kind != c.action || first.CanStop != c.canStop {
					t.Errorf("the start: %+v", first)
				}
				a.expect(422, "refused", "POST", c.path, "{}", jsonType, kris)
				finish <- nil
				synctest.Wait()
				if done := parse[jobDetails](a, a.expect(200, "", "GET", "jobs/1", "", kris)); done.State != jobDone || string(done.Answer) != `{"text":"it went well\n"}` {
					t.Errorf("the end: %+v", done)
				}
				a.begin(c.path, "{}", kris)
				finish <- &control.Refusal{Words: "the disk is damaged"}
				synctest.Wait()
				if failed := parse[jobDetails](a, a.expect(200, "", "GET", "jobs/2", "", kris)); failed.State != jobFailed || failed.Failure.Text != "the disk is damaged" {
					t.Errorf("the failure: %+v", failed)
				}
				if got := a.ran(); len(got) != 2 || got[0].account != "kris" || len(got[0].Args) != 0 {
					t.Errorf("ran %v", got)
				}
			})
		})
	}
}
