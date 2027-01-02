package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/site"
)

const (
	// maxJobs is how many jobs of all accounts run at once.
	maxJobs = 4
	// maxResults is how many results of a job are kept, the first ones.
	maxResults = 1000
	// jobKept is how long a job is kept after its end.
	jobKept = time.Hour
)

// job runs one action in the background, to which arguments gives the arguments. The
// call answers at once with the new job, which nobody can stop.
func job[In any](action string, arguments func(*call, In) []string) work[In] {
	return do(func(c *call, in In) (any, error) { return c.start(action, false, arguments(c, in)...) }, action)
}

// stoppableJob is job for an action that can be stopped. When its context ends, such
// an action must return soon, with the error of the context, and leave nothing half
// done.
func stoppableJob[In any](action string, arguments func(*call, In) []string) work[In] {
	return do(func(c *call, in In) (any, error) { return c.start(action, true, arguments(c, in)...) }, action)
}

type jobState string

const (
	jobRunning jobState = "running"
	jobDone    jobState = "done"
	jobFailed  jobState = "failed"
	jobStopped jobState = "stopped"
)

// jobInfo is a job in the list, and the answer to its start and its stop.
type jobInfo struct {
	// ID counts from 1 at each start of gonn.
	ID int `json:"id"`
	// Kind is the action.
	Kind string `json:"kind"`
	// About has the first things that the action is about, as the journal does.
	About []string `json:"about"`
	// Input is what the job was started with, if the call shows it (startShowing).
	Input any      `json:"input,omitempty"`
	By    string   `json:"by"`
	State jobState `json:"state"`
	// CanStop is set if the action can be stopped, also after its end.
	CanStop bool `json:"can_stop"`
	// StoppedBy is who asked a running job to stop, or stopped it.
	StoppedBy string       `json:"stopped_by,omitempty"`
	Started   time.Time    `json:"started"`
	Ended     *time.Time   `json:"ended,omitempty"`
	Progress  *jobProgress `json:"progress,omitempty"`
	// ResultCount also counts the results that are not kept.
	ResultCount int `json:"result_count"`
	// Failure is as in the answer to a call that fails. It has another name here, so
	// that nobody takes the answer about a failed job for one.
	Failure *errorDetails `json:"failure,omitempty"`
}

type jobProgress struct {
	Done  int64 `json:"done"`
	Total int64 `json:"total"` // 0 if nobody knows it.
}

// jobDetails is the answer of GET /jobs/{id}.
type jobDetails struct {
	jobInfo
	Results []json.RawMessage `json:"results"`
	// Answer is the reply of the action, as act sends it.
	Answer json.RawMessage `json:"answer,omitempty"`
}

type jobList struct {
	Jobs []jobInfo `json:"jobs"`
}

// jobs are those that run, and those that ended less than jobKept ago.
type jobs struct {
	mu   sync.Mutex
	last int // The latest number.
	all  []*runningJob
}

// runningJob is a job, also after its end. It is the control.Reporter of its action.
// What info, results and answer point to never changes.
type runningJob struct {
	// call is the pattern of the call, for the log.
	call   string
	cancel context.CancelCauseFunc

	mu *sync.Mutex // That of jobs, for all below.
	jobDetails
}

// start starts a job for the account. It goes on without the request, and ends with
// the context of the daemon.
func (c *call) start(action string, canStop bool, args ...string) (jobInfo, error) {
	return c.startShowing(nil, action, canStop, args...)
}

// startShowing is start for a job that shows its input, for a page that has to know what
// a job of its kind is about. Every account with full access sees it, and it must not
// change any more.
func (c *call) startShowing(input any, action string, canStop bool, args ...string) (jobInfo, error) {
	if !slices.Contains(c.entry.actions, action) || c.Method == http.MethodGet || c.Method == http.MethodHead {
		return jobInfo{}, fmt.Errorf("the call is not registered for a job with the action %s", action)
	}
	if c.Access != admins.Full {
		return jobInfo{}, errReadOnly
	}
	if err := c.mayRun(action); err != nil {
		return jobInfo{}, err
	}
	req := control.Request{Action: action, Args: args}
	about := control.Describe(req, "", site.IsSetting).About
	if about == nil {
		about = []string{}
	}
	ctx, cancel := context.WithCancelCause(c.service.options.Context)
	j := &runningJob{call: c.Pattern, cancel: cancel, mu: &c.service.jobs.mu, jobDetails: jobDetails{
		jobInfo: jobInfo{Kind: action, About: about, Input: input, By: c.Name, State: jobRunning, CanStop: canStop, Started: time.Now().UTC()},
		Results: []json.RawMessage{},
	}}
	info, err := c.service.jobs.add(j)
	if err != nil {
		cancel(nil)
		return jobInfo{}, err
	}
	c.service.actions.Go(func() {
		defer cancel(nil)
		answer, err := c.service.act(control.WithReporter(ctx, j), j.By, req)
		state, failure := jobDone, (*errorDetails)(nil)
		switch {
		case err == nil:
		case ctx.Err() != nil && (err == errUnavailable || errors.Is(err, context.Canceled)):
			state = jobStopped
		default:
			reply := describeError(j.call, err)
			// Other accounts see the job, and the words can quote the input.
			state, failure = jobFailed, &errorDetails{reply.code, control.Describe(req, reply.text, site.IsSetting).Error}
		}
		c.service.jobs.end(j, state, answer, failure)
	})
	return info, nil
}

// add gives a new job its number, or refuses it.
func (all *jobs) add(j *runningJob) (jobInfo, error) {
	all.mu.Lock()
	defer all.mu.Unlock()
	running := 0
	for _, other := range all.all {
		if other.State != jobRunning {
			continue
		}
		if other.Kind == j.Kind {
			return jobInfo{}, refused("This is running already. " + other.By + " started it as job " + strconv.Itoa(other.ID) + ".")
		}
		running++
	}
	if running >= maxJobs {
		return jobInfo{}, refused(strconv.Itoa(maxJobs) + " jobs are running already. Wait until one has ended.")
	}
	all.last++
	j.ID = all.last
	all.all = append(all.all, j)
	return j.jobInfo, nil
}

func (all *jobs) end(j *runningJob, state jobState, answer json.RawMessage, failure *errorDetails) {
	now := time.Now().UTC()
	all.mu.Lock()
	defer all.mu.Unlock()
	j.State, j.Ended, j.Answer, j.Failure = state, &now, answer, failure
	if state != jobStopped {
		j.StoppedBy = "" // It came too late.
	}
	time.AfterFunc(jobKept, func() {
		all.mu.Lock()
		defer all.mu.Unlock()
		all.all = slices.DeleteFunc(all.all, func(other *runningJob) bool { return other == j })
	})
}

func (j *runningJob) Progress(done, total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.State == jobRunning {
		j.jobDetails.Progress = &jobProgress{done, total}
	}
}

func (j *runningJob) Result(result any) {
	data, err := json.Marshal(result)
	if err != nil {
		slog.Error("admin request failed", "call", j.call, "error", err)
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.State != jobRunning {
		return
	}
	j.ResultCount++
	if len(j.Results) < maxResults {
		j.Results = append(j.Results, data)
	}
}

// find returns the job that the path names. The caller holds the lock.
func (all *jobs) find(c *call) (*runningJob, error) {
	id, err := strconv.Atoi(c.PathValue("id"))
	if err != nil {
		return nil, errNoJob
	}
	for _, j := range all.all {
		if j.ID == id {
			return j, nil
		}
	}
	return nil, errNoJob
}

// listJobs lists the jobs of all accounts, the latest first.
func listJobs(c *call, _ none) (any, error) {
	all := &c.service.jobs
	all.mu.Lock()
	defer all.mu.Unlock()
	list := jobList{Jobs: make([]jobInfo, 0, len(all.all))}
	for _, j := range slices.Backward(all.all) {
		list.Jobs = append(list.Jobs, j.jobInfo)
	}
	return list, nil
}

func getJob(c *call, _ none) (any, error) {
	all := &c.service.jobs
	all.mu.Lock()
	defer all.mu.Unlock()
	j, err := all.find(c)
	if err != nil {
		return nil, err
	}
	return j.jobDetails, nil
}

// stopJob tells a job to stop, and does not wait until it has. For one that has ended
// it does nothing.
func stopJob(c *call, _ none) (any, error) {
	all := &c.service.jobs
	all.mu.Lock()
	defer all.mu.Unlock()
	j, err := all.find(c)
	if err != nil {
		return nil, err
	}
	if j.State == jobRunning {
		if !j.CanStop {
			return nil, refused("This job cannot be stopped. It goes on until it is done.")
		}
		if j.StoppedBy == "" {
			j.StoppedBy = c.Name
			// The journal gets these words.
			j.cancel(errors.New("stopped by " + c.Name))
		}
	}
	return j.jobInfo, nil
}
