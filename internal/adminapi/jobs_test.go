package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/control"
)

// jobInput is the input of the tests' jobs.
type jobInput struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

const started = "2000-01-01T00:00:00Z" // The time in a new synctest bubble.

// addJobs registers a job for each way to make one. The stand-in for the daemon says
// what they do.
func (a *api) addJobs() {
	name := func(_ *call, in jobInput) []string { return []string{in.Name} }
	handle(a.service, "POST /expire", job("operator.expire", noArguments), unmarked("a test"))
	handle(a.service, "POST /drain", stoppableJob("storage.buffer.drain", name), unmarked("a test"))
	handle(a.service, "POST /remove", stoppableJob("storage.buffer.remove", name), unmarked("a test"))
	handle(a.service, "POST /cleanup", job("storage.buffer.cleanup", noArguments), unmarked("a test"))
	handle(a.service, "POST /check", job("storage.check", noArguments))
	handle(a.service, "POST /rotate", job("user.rotate", func(_ *call, in jobInput) []string { return []string{in.Name, in.Password} }), unmarked("a test"))
}

// setLong says what the daemon does from now on.
func (a *api) setLong(do func(context.Context, control.Request) (control.Response, error)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.long = do
}

// untilStopped is an action that ends only when it is stopped.
func untilStopped(ctx context.Context, _ control.Request) (control.Response, error) {
	<-ctx.Done()
	return control.Response{}, fmt.Errorf("drain: %w", ctx.Err())
}

// begin starts a job and returns the answer.
func (a *api) begin(path, body, cookie string) jobInfo {
	a.t.Helper()
	return parse[jobInfo](a, a.expect(200, "", "POST", path, body, jsonType, cookie))
}

func parse[T any](a *api, got reply) (value T) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(got.body), &value); err != nil {
		a.t.Fatalf("%s: %v", got.body, err)
	}
	return value
}

func (a *api) wantBody(got reply, want string) {
	a.t.Helper()
	if got.body != want+"\n" {
		a.t.Errorf("got  %swant %s", got.body, want)
	}
}

// The whole life of a job that reports, as each admin sees it, though the browser that
// started it is gone.
func TestAJobFromStartToEnd(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		kris := a.session(a.identity("kris"))
		a.publish(func(all admins.Accounts) {
			all["ann"] = admins.Account{Name: "ann", Verifier: verifier, Access: admins.Full}
		})
		ann := a.session(a.identity("ann"))
		a.wantBody(a.expect(200, "", "GET", "jobs", "", ann), `{"jobs":[]}`)

		next := make(chan struct{})
		a.setLong(func(ctx context.Context, _ control.Request) (control.Response, error) {
			report := control.ReporterOf(ctx)
			<-next
			report.Progress(5, 20)
			report.Result(map[string]int{"hit": 1})
			<-next
			report.Progress(20, 20)
			report.Result(map[string]int{"hit": 2})
			return control.Response{Data: json.RawMessage(`{"hits":2}`)}, nil
		})
		const head = `{"id":1,"kind":"storage.buffer.drain","about":["b1"],"by":"kris","state":`
		const running = head + `"running","can_stop":true,"started":"` + started + `"`
		a.wantBody(a.expect(200, "", "POST", "drain", `{"name":"b1"}`, jsonType, kris), running+`,"result_count":0}`)
		a.expect(204, "", "DELETE", "session", "", kris)
		a.wantBody(a.expect(200, "", "GET", "jobs/1", "", ann), running+`,"result_count":0,"results":[]}`)
		next <- struct{}{}
		synctest.Wait()
		a.wantBody(a.expect(200, "", "GET", "jobs/1", "", ann), running+`,"progress":{"done":5,"total":20},"result_count":1,"results":[{"hit":1}]}`)
		time.Sleep(3 * time.Second)
		next <- struct{}{}
		synctest.Wait()
		const done = head + `"done","can_stop":true,"started":"` + started + `","ended":"2000-01-01T00:00:03Z","progress":{"done":20,"total":20},"result_count":2`
		a.wantBody(a.expect(200, "", "GET", "jobs/1", "", ann), done+`,"results":[{"hit":1},{"hit":2}],"answer":{"hits":2}}`)
		a.wantBody(a.expect(200, "", "GET", "jobs", "", ann), `{"jobs":[`+done+`}]}`)
		// A stop that comes too late is no error.
		a.wantBody(a.expect(200, "", "DELETE", "jobs/1", "", ann), done+`}`)
		if got := a.ran(); len(got) != 1 || got[0].account != "kris" || got[0].Args[0] != "b1" {
			t.Errorf("ran %v", got)
		}
	})
}

// An action that knows nothing of jobs has a start and an end. It has no place among
// the requests, and no limit of time.
func TestAnActionWithoutReportsAsAJob(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		cookie := a.session(a.identity("kris"))
		a.setLong(func(context.Context, control.Request) (control.Response, error) {
			time.Sleep(20 * time.Minute)
			return control.Response{Output: "all sound\n"}, nil
		})
		a.begin("expire", "", cookie)
		if n := len(a.service.places); n != 0 {
			t.Errorf("a job has %d places", n)
		}
		time.Sleep(19 * time.Minute)
		if got := parse[jobInfo](a, a.expect(200, "", "GET", "jobs/1", "", cookie)); got.State != jobRunning {
			t.Errorf("after 19 minutes: %+v", got)
		}
		time.Sleep(2 * time.Minute)
		a.wantBody(a.expect(200, "", "GET", "jobs/1", "", cookie),
			`{"id":1,"kind":"operator.expire","about":[],"by":"kris","state":"done","can_stop":false,"started":"`+started+
				`","ended":"2000-01-01T00:20:00Z","result_count":0,"results":[],"answer":{"text":"all sound\n"}}`)
	})
}

// Refusals show their words, faults are only in the log, and no password is anywhere.
func TestAJobThatFails(t *testing.T) {
	log := logged(t)
	testAlone(t, func(t *testing.T, a *api) {
		a.addJobs()
		cookie := a.session(a.identity("kris"))
		for i, c := range []struct {
			err        error
			code, text string
		}{
			{&control.Refusal{Words: `unknown reader "alice"`, Cause: errors.New("deep cause")}, "refused", `unknown reader "alice"`},
			{&control.Refusal{Words: "not good enough: s3cret-word"}, "refused", control.HiddenError},
			{errors.New("open /var/lib/gonn/x: permission denied"), "internal", errInternal.text},
			{errors.New("cannot store s3cret-word"), "internal", errInternal.text},
		} {
			a.setLong(func(context.Context, control.Request) (control.Response, error) { return control.Response{}, c.err })
			a.begin("rotate", `{"name":"alice","password":"s3cret-word"}`, cookie)
			synctest.Wait()
			got := a.expect(200, "", "GET", fmt.Sprintf("jobs/%d", i+1), "", cookie)
			job := parse[jobInfo](a, got)
			if job.State != jobFailed || job.Failure == nil || *job.Failure != (errorDetails{c.code, c.text}) || job.About[0] != "alice" || strings.Contains(got.body, "s3cret") {
				t.Errorf("%v: %s", c.err, got.body)
			}
		}
	})
	if text := log.String(); strings.Count(text, `level=ERROR msg="admin request failed" call="POST /admin/api/rotate"`) != 2 ||
		!strings.Contains(text, "permission denied") || !strings.Contains(text, control.HiddenError) || strings.Contains(text, "s3cret") {
		t.Errorf("the log:\n%s", text)
	}
}

func TestStopAJob(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		cookie := a.session(a.identity("kris"))
		causes := make(chan error, 1)
		hold := make(chan struct{})
		a.setLong(func(ctx context.Context, req control.Request) (control.Response, error) {
			if req.Action == "operator.expire" {
				<-hold
				return control.Response{}, nil
			}
			control.ReporterOf(ctx).Result("first")
			_, err := untilStopped(ctx, req)
			causes <- context.Cause(ctx)
			<-hold
			return control.Response{}, err
		})
		a.begin("drain", `{"name":"b1"}`, cookie)
		a.begin("expire", "", cookie)
		synctest.Wait()

		if got := a.expect(422, "refused", "DELETE", "jobs/2", "", cookie); !strings.Contains(got.body, "cannot be stopped") {
			t.Errorf("a job that cannot be stopped: %s", got.body)
		}
		got := parse[jobInfo](a, a.expect(200, "", "DELETE", "jobs/1", "", cookie))
		if got.State != jobRunning || got.StoppedBy != "kris" {
			t.Errorf("a job that is being stopped: %+v", got)
		}
		// What the journal gets.
		if cause := <-causes; cause == nil || cause.Error() != "stopped by kris" {
			t.Errorf("the cause is %v", cause)
		}
		close(hold)
		synctest.Wait()
		stopped := parse[jobDetails](a, a.expect(200, "", "GET", "jobs/1", "", cookie))
		if stopped.State != jobStopped || stopped.StoppedBy != "kris" || stopped.Failure != nil || len(stopped.Results) != 1 {
			t.Errorf("a stopped job: %+v", stopped)
		}
		if got := parse[jobInfo](a, a.expect(200, "", "GET", "jobs/2", "", cookie)); got.State != jobDone {
			t.Errorf("the other job: %+v", got)
		}

		// An action that was done before it saw the stop is done, and one that failed has failed.
		for i, c := range []struct {
			err  error
			want jobState
		}{
			{nil, jobDone}, {errors.New("disk"), jobFailed},
			{&control.Refusal{Words: "nothing was changed", Cause: context.Canceled}, jobStopped},
		} {
			a.setLong(func(ctx context.Context, _ control.Request) (control.Response, error) {
				<-ctx.Done()
				return control.Response{}, c.err
			})
			path := fmt.Sprintf("jobs/%d", a.begin("drain", `{"name":"b1"}`, cookie).ID)
			a.expect(200, "", "DELETE", path, "", cookie)
			synctest.Wait()
			got := parse[jobInfo](a, a.expect(200, "", "GET", path, "", cookie))
			if got.State != c.want || (got.StoppedBy != "") != (c.want == jobStopped) {
				t.Errorf("case %d: %+v", i, got)
			}
		}

		for _, path := range []string{"jobs/99", "jobs/0", "jobs/-1", "jobs/x"} {
			a.expect(404, "not_found", "GET", path, "", cookie)
			a.expect(404, "not_found", "DELETE", path, "", cookie)
		}
	})
}

// The end of the daemon's context ends all jobs, also those that nobody can stop, and
// Wait waits for them.
func TestJobsEndWithTheDaemon(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		cookie := a.session(a.identity("kris"))
		a.setLong(untilStopped)
		a.begin("drain", `{"name":"b1"}`, cookie)
		a.begin("expire", "", cookie)
		// Switching the interface off does not end them.
		a.service.Offer(false)
		synctest.Wait()
		waited := make(chan struct{})
		go func() { a.service.Wait(); close(waited) }()
		synctest.Wait()
		select {
		case <-waited:
			t.Fatal("the jobs are gone")
		default:
		}
		began := time.Now()
		a.stop()
		<-waited
		if took := time.Since(began); took != 0 {
			t.Errorf("the stop took %s", took)
		}
	})
}

func TestTheLimitsOfJobs(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		cookie := a.session(a.identity("kris"))
		a.setLong(untilStopped)
		a.begin("drain", `{"name":"b1"}`, cookie)
		if got := a.expect(422, "refused", "POST", "drain", `{"name":"b2"}`, jsonType, cookie); !strings.Contains(got.body, "kris") {
			t.Errorf("a second one of a kind: %s", got.body)
		}
		a.begin("remove", `{"name":"b1"}`, cookie)
		a.begin("cleanup", "", cookie)
		a.begin("check", "", cookie)
		a.expect(422, "refused", "POST", "expire", "", jsonType, cookie)
		synctest.Wait()
		if got := a.ran(); len(got) != 4 {
			t.Errorf("these ran: %v", got)
		}
		// The place of one that has ended is free.
		a.expect(200, "", "DELETE", "jobs/1", "", cookie)
		synctest.Wait()
		if got := a.begin("drain", `{"name":"b2"}`, cookie); got.ID != 5 {
			t.Errorf("the next number is %d", got.ID)
		}
		var ids []int
		for _, job := range parse[jobList](a, a.expect(200, "", "GET", "jobs", "", cookie)).Jobs {
			ids = append(ids, job.ID)
		}
		if fmt.Sprint(ids) != "[5 4 3 2 1]" {
			t.Errorf("the list has %v; want the latest first", ids)
		}
	})
}

// A finished job is there for an hour, and has the first results.
func TestWhatIsKeptOfAJob(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addJobs()
		identity := a.identity("kris")
		var late control.Reporter
		a.setLong(func(ctx context.Context, _ control.Request) (control.Response, error) {
			late = control.ReporterOf(ctx)
			for i := range maxResults + 5 {
				late.Result(i)
			}
			return control.Response{}, nil
		})
		a.begin("expire", "", a.session(identity))
		synctest.Wait()
		late.Result("late")
		late.Progress(1, 1)
		time.Sleep(jobKept - time.Second)
		got := parse[jobDetails](a, a.expect(200, "", "GET", "jobs/1", "", a.session(identity)))
		if len(got.Results) != maxResults || string(got.Results[maxResults-1]) != "999" || got.ResultCount != maxResults+5 || got.Progress != nil {
			t.Errorf("%d results of %d, progress %v", len(got.Results), got.ResultCount, got.Progress)
		}
		time.Sleep(2 * time.Second)
		cookie := a.session(identity)
		a.expect(404, "not_found", "GET", "jobs/1", "", cookie)
		a.wantBody(a.expect(200, "", "GET", "jobs", "", cookie), `{"jobs":[]}`)
	})
}

// A GET must not start anything, and a read-only account sees no jobs.
func TestAJobNeedsAChangingCallAndFullAccess(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		handle(a.service, "GET /list", job("storage.buffer.list", noArguments))
		handle(a.service, "POST /list", job("storage.buffer.list", noArguments), forReadOnly)
		a.expect(500, "internal", "GET", "list", "", a.session(a.identity("kris")))
		a.expect(403, "read_only", "POST", "list", "", jsonType, a.session(a.identity("zoe")))
		if got := a.ran(); len(got) != 0 {
			t.Errorf("these ran: %v", got)
		}
	})
}

// A job that changes a thing needs the mark of what the page showed, like any other
// change. It does not hold up the changes after it.
func TestAJobOfAStaleView(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addReaders(readers{"alice": "comp.*"})
		handle(a.service, "POST /readers/{reader}/drain", stoppableJob("storage.buffer.drain",
			func(c *call, _ none) []string { return []string{c.PathValue("reader")} }), changes(readerKind))
		a.setLong(func(ctx context.Context, req control.Request) (control.Response, error) {
			if req.Action == "storage.buffer.drain" {
				return untilStopped(ctx, req)
			}
			return a.act(req)
		})
		root := a.session(a.identity("kris"))
		shown := a.reader("alice", root)
		change := func(groups string) {
			a.expect(200, "", "POST", "readers/alice/groups", `{"groups":"`+groups+`"}`, jsonType, root, markHeader(a.reader("alice", root).Mark))
		}
		change("sci.*")

		a.changed("readers/alice/drain", "", shown.Mark, root)
		if jobs := parse[jobList](a, a.expect(200, "", "GET", "jobs", "", root)).Jobs; len(jobs) != 0 {
			t.Fatalf("a stale view started %+v", jobs)
		}
		a.expect(200, "", "POST", "readers/alice/drain", "", jsonType, root, markHeader(a.reader("alice", root).Mark))
		change("rec.*")
		if jobs := parse[jobList](a, a.expect(200, "", "GET", "jobs", "", root)).Jobs; len(jobs) != 1 || jobs[0].State != jobRunning {
			t.Fatalf("after a change beside it: %+v", jobs)
		}
		a.expect(200, "", "DELETE", "jobs/1", "", root)
	})
}
