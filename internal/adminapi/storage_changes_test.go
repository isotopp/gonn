package adminapi

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/control"
)

// storageDaemon stands in for a daemon with the site of storage.json.
func (a *api) storageDaemon() {
	stats, rules, _ := storageSite(time.Now().UTC())
	a.act = func(req control.Request) (control.Response, error) {
		switch req.Action {
		case "stats":
			return control.Response{Data: stats}, nil
		case "storage.rule.list":
			return control.Response{Data: rules}, nil
		}
		return control.Response{Output: "done\n"}, nil
	}
}

func TestTheAnswersForOneThingOfTheStorage(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.storageDaemon()
		kris := a.session(a.identity("kris"))
		get := func(path string) []byte { return []byte(a.expect(200, "", "GET", "storage/"+path, "", kris).body) }
		checkExample(t, "storage-buffer.json", get("buffers/main1"))
		for path, want := range map[string]string{
			// As it is staged, with the rule after it.
			"rules/binaries": `{"name":"binaries","groups":"alt.binaries.*","to":"bin","before":"default"}`,
			"rules/default":  `{"name":"default","groups":"*","to":"main","before":""}`,
			"metabufs/local": `{"name":"local","members":["local"]}`,
			"buffers/bin2":   `{"name":"bin2","capacity_bytes":107374182400,"state":"active","auto_remove":false,"metabuf":"bin"}`,
		} {
			var got marked
			if err := json.Unmarshal(get(path), &got); err != nil || string(got.State) != want || got.Mark == "" {
				t.Errorf("%s: %s", path, got.State)
			}
		}
		for _, path := range []string{"rules/cancels", "metabufs/old", "buffers/nobody"} { // The first two are staged to go.
			a.expect(404, "not_found", "GET", "storage/"+path, "", kris)
		}
	})
}

// Each change runs one action with what it is about, but not on a view that is old.
func TestTheChangesOfTheStorage(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.storageDaemon()
		kris := a.session(a.identity("kris"))
		for _, c := range []struct {
			method, path, body string
			thing              string // Whose mark it needs, or empty for a new one.
			job                bool
			action             string
			args               []string
		}{
			{"PUT", "rules/new", `{"groups":"rec.*","to":"main","before":"history"}`, "", false, "storage.rule.set", []string{"new", "rec.*", "main", "history"}},
			{"PUT", "rules/local", `{"groups":"local.*,!local.test","to":"trash"}`, "rules/local", false, "storage.rule.set", []string{"local", "local.*,!local.test", "trash", ""}},
			{"DELETE", "rules/local", "", "rules/local", false, "storage.rule.remove", []string{"local"}},
			{"POST", "metabufs/new", "{}", "", false, "storage.metabuf.add", []string{"new"}},
			{"DELETE", "metabufs/fresh", "", "metabufs/fresh", false, "storage.metabuf.remove", []string{"fresh"}},
			{"POST", "buffers/new", `{"size":"10 GiB","metabuf":"main"}`, "", false, "storage.buffer.add", []string{"new", "10 GiB", "main"}},
			{"POST", "buffers/main2/retire", "{}", "buffers/main2", false, "storage.buffer.retire", []string{"main2"}},
			{"POST", "buffers/main1/drain", "{}", "buffers/main1", true, "storage.buffer.drain", []string{"main1"}},
			{"POST", "buffers/main0/remove", "{}", "buffers/main0", true, "storage.buffer.remove", []string{"main0"}},
			{"POST", "buffers/main1/remove-when-empty", "{}", "buffers/main1", true, "storage.buffer.autoremove", []string{"main1"}},
		} {
			mark := noMark
			if c.thing != "" {
				mark = parse[marked](a, a.expect(200, "", "GET", "storage/"+c.thing, "", kris)).Mark
			}
			before := len(a.ran())
			a.expect(409, "changed", c.method, "storage/"+c.path, c.body, jsonType, kris, markHeader("old"))
			if got := a.ran()[before:]; slices.ContainsFunc(got, func(one ran) bool { return changesSite(one.Action) }) {
				t.Errorf("%s with an old mark ran %v", c.path, got)
			}
			got := a.expect(200, "", c.method, "storage/"+c.path, c.body, jsonType, kris, markHeader(mark))
			if c.job {
				if started := parse[jobInfo](a, got); started.Kind != c.action || started.CanStop || !slices.Equal(started.About, c.args) {
					t.Errorf("%s: %s", c.path, got.body)
				}
				a.service.actions.Wait()
			}
			if got := a.ran(); !reflect.DeepEqual(got[len(got)-1], ran{"kris", control.Request{Action: c.action, Args: c.args}}) {
				t.Errorf("%s ran %v", c.path, got[len(got)-1])
			}
		}
	})
}

// Applying and dropping carry the plan that was shown. The action compares it.
func TestApplyAndDiscardCarryThePlan(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.storageDaemon()
		kris := a.session(a.identity("kris"))
		a.expect(200, "", "GET", "storage/plan", "", kris)
		for path, action := range map[string]string{"storage/apply": "storage.sync", "storage/discard": "storage.discard"} {
			before := len(a.ran())
			a.expect(400, "bad_request", "POST", path, "{}", jsonType, kris)
			if len(a.ran()) != before {
				t.Errorf("%s ran without a plan", path)
			}
			a.expect(200, "", "POST", path, `{"shown":"x1"}`, jsonType, kris)
			a.service.actions.Wait()
			if got := a.ran(); !reflect.DeepEqual(got[len(got)-1], ran{"kris", control.Request{Action: action, Args: []string{"x1"}}}) {
				t.Errorf("%s ran %v", path, got[len(got)-1])
			}
		}
	})
}

// A drain goes on without the page that began it, and a page that is loaded again finds it
// with how far it is.
func TestADrainIsThereForANewPage(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.storageDaemon()
		act, release := a.act, make(chan struct{})
		a.long = func(ctx context.Context, req control.Request) (control.Response, error) {
			if req.Action == "storage.buffer.drain" {
				control.ReporterOf(ctx).Progress(128, 1000)
				<-release
			}
			return act(req)
		}
		kris := a.session(a.identity("kris"))
		mark := parse[marked](a, a.expect(200, "", "GET", "storage/buffers/main1", "", kris)).Mark
		started := parse[jobInfo](a, a.expect(200, "", "POST", "storage/buffers/main1/drain", "{}", jsonType, kris, markHeader(mark)))
		synctest.Wait()
		list := parse[struct{ Jobs []jobInfo }](a, a.expect(200, "", "GET", "jobs", "", a.session(a.identity("kris"))))
		if len(list.Jobs) != 1 || list.Jobs[0].ID != started.ID || list.Jobs[0].State != "running" || list.Jobs[0].Progress == nil || list.Jobs[0].Progress.Done != 128 {
			t.Errorf("the jobs of a new page: %+v", list)
		}
		close(release)
	})
}
