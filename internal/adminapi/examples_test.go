package adminapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/control"
)

// The files in examples/ are answers of the interface. The tests of the app in
// web/admin use them, and the tests here and in cmd/gonn check that they are what
// gonn sends, so that both sides have the same idea of an answer.

// checkExample compares an answer with an example, apart from white space and the
// order of fields.
func checkExample(t *testing.T, name string, answer []byte) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("examples", name))
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(answer, &got); err != nil {
		t.Fatalf("%v in %s", err, answer)
	}
	if err := json.Unmarshal(text, &want); err != nil {
		t.Fatalf("%v in %s", err, name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the answer is not the example %s:\n%s", name, answer)
	}
}

func TestTheExamplesOfSessions(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		for name, account := range map[string]string{"session.json": "kris", "session-read-only.json": "zoe"} {
			got := a.expect(200, "", "GET", "session", "", a.session(a.identity(account)))
			checkExample(t, name, []byte(got.body))
		}
	})
}

// All actions that the journal can have. The app has words for each, and its test
// takes them from this example.
func TestTheExampleOfTheActions(t *testing.T) {
	t.Parallel()
	var names []string
	for _, name := range control.ActionNames() {
		if action, _ := control.ActionOf(name); action.Effect != control.Reads {
			names = append(names, name)
		}
	}
	answer, err := json.Marshal(names)
	if err != nil {
		t.Fatal(err)
	}
	checkExample(t, "actions.json", answer)
	if t.Failed() {
		t.Log("After a change of the example, the app needs words in web/admin/src/logic/actions.ts, and a new build.")
	}
}

func TestTheExamplesOfErrors(t *testing.T) {
	t.Parallel()
	present, err := readerKind.mark("alice", map[string]any{"name": "alice", "groups": "comp.*", "limits": map[string]int{"posts": 20}})
	if err != nil {
		t.Fatal(err)
	}
	var answers []map[string]any
	for _, err := range []error{
		errNoSession, errNoAccounts, errLoginFailed, errReadOnly, errOtherSite, errNotFound, errReload, errChanged(present),
		&control.Refusal{Words: "the group local.test does not exist"}, errInternal, errBusy, errUnavailable, errStillRunning, errNoHistory,
	} {
		recorder := httptest.NewRecorder()
		writeError(recorder, httptest.NewRequest(http.MethodGet, Prefix, nil), err)
		answer := map[string]any{"status": recorder.Code}
		if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		answers = append(answers, answer)
	}
	body, err := json.Marshal(answers)
	if err != nil {
		t.Fatal(err)
	}
	checkExample(t, "errors.json", body)
}

// jobs.json has a job in each state, with and without what an action may report, and
// job.json one with its results and its answer.
func TestTheExamplesOfJobs(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		a.publish(func(all admins.Accounts) {
			all["ann"] = admins.Account{Name: "ann", Verifier: verifier, Access: admins.Full}
		})
		kris, ann := a.session(a.identity("kris")), a.session(a.identity("ann"))
		finish := make(chan struct{})
		defer close(finish)
		a.setLong(func(ctx context.Context, req control.Request) (control.Response, error) {
			report := control.ReporterOf(ctx)
			switch req.Action {
			case "storage.check":
				time.Sleep(90 * time.Second)
				return control.Response{}, &control.Refusal{Words: "the article store is damaged; admission stopped until a restart"}
			case "operator.expire":
				report.Progress(12000, 12000)
				report.Result(map[string]any{"buffer": "main", "articles": 1200})
				report.Result(map[string]any{"buffer": "binaries", "articles": 34})
				time.Sleep(5 * time.Second)
				return control.Response{Output: "1234 articles expired\n"}, nil
			case "storage.buffer.drain":
				report.Progress(4500, 12000)
				return untilStopped(ctx, req)
			case "storage.buffer.remove":
				report.Progress(1700, 0)
				report.Result("first")
			}
			<-finish
			return control.Response{}, nil
		})
		a.begin("check", "", kris)
		time.Sleep(2 * time.Minute)
		a.begin("expire", "", ann)
		// Not a minute, at which the server closes the connection.
		time.Sleep(50 * time.Second)
		a.begin("drain", `{"name":"b1"}`, kris)
		time.Sleep(50 * time.Second)
		a.expect(200, "", "DELETE", "jobs/3", "", ann)
		synctest.Wait()
		a.begin("drain", `{"name":"b2"}`, kris)
		a.begin("cleanup", "", ann)
		a.begin("remove", `{"name":"b3"}`, kris)
		synctest.Wait()
		a.expect(200, "", "DELETE", "jobs/6", "", ann)

		checkExample(t, "jobs.json", []byte(a.expect(200, "", "GET", "jobs", "", kris).body))
		checkExample(t, "job.json", []byte(a.expect(200, "", "GET", "jobs/2", "", kris).body))
	})
}
