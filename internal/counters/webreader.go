package counters

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/latency"
)

// activeTime is how long a session counts as active after a request. A
// user's database stays open as long.
const activeTime = 10 * time.Minute

// WebResult is what became of a request of the web newsreader.
type WebResult uint8

const (
	// WebOK is an answer.
	WebOK WebResult = iota
	// WebRefused is a request gonn did not carry out, for a reason it gave.
	WebRefused
	// WebFailed is an error of gonn, whose cause is in the log.
	WebFailed
	// WebAborted is a request whose client went away before the answer.
	WebAborted
	webResults
)

// WebResults lists the results in the order they are reported.
var WebResults = [webResults]WebResult{WebOK, WebRefused, WebFailed, WebAborted}

// String is the result's label: ok, refused, failed or aborted.
func (r WebResult) String() string {
	return [webResults]string{"ok", "refused", "failed", "aborted"}[r]
}

// WebReader counts the requests of the web newsreader since the daemon
// started. The zero value is ready to use. It names calls, and never users.
type WebReader struct {
	running            atomic.Int64
	overUser, overSite atomic.Int64

	mu    sync.Mutex
	calls []*WebCall
	// sessions has the time of the last request by the hash of a session.
	sessions map[[32]byte]time.Time
	// swept is when sessions was last cleared of those no longer active.
	swept time.Time
}

// WebCall counts the requests of one call.
type WebCall struct {
	name     string
	requests [webResults]atomic.Int64
	duration latency.Histogram
}

// Call returns the counters of a call, creating them on first use. The name
// becomes a label, so it must not come from a request.
func (c *WebReader) Call(name string) *WebCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, call := range c.calls {
		if call.name == name {
			return call
		}
	}
	call := &WebCall{name: name}
	c.calls = append(c.calls, call)
	return call
}

// Record counts a request. took is the time gonn worked on it, and is kept
// for a WebOK only: a refusal takes next to none.
func (c *WebCall) Record(result WebResult, took time.Duration) {
	c.requests[result].Add(1)
	if result == WebOK {
		c.duration.Observe(took)
	}
}

// Began counts a request that gonn works on, until Ended.
func (c *WebReader) Began() { c.running.Add(1) }

// Ended takes back one Began.
func (c *WebReader) Ended() { c.running.Add(-1) }

// OverUser counts a request refused because its user had too many at once.
func (c *WebReader) OverUser() { c.overUser.Add(1) }

// OverSite counts a request refused because the site had too many at once.
func (c *WebReader) OverSite() { c.overSite.Add(1) }

// SessionUsed notes a request of a session, by the hash that stands for it.
func (c *WebReader) SessionUsed(session [32]byte) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Sub(c.swept) >= activeTime {
		c.sweep(now)
	}
	if c.sessions == nil {
		c.sessions = make(map[[32]byte]time.Time)
	}
	c.sessions[session] = now
}

// sweep requires the lock. It forgets the sessions no longer active.
func (c *WebReader) sweep(now time.Time) {
	c.swept = now
	for session, used := range c.sessions {
		if now.Sub(used) >= activeTime {
			delete(c.sessions, session)
		}
	}
}

// Snapshot reads the counters. The caller fills in the databases.
func (c *WebReader) Snapshot() WebReaderSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep(time.Now())
	s := WebReaderSnapshot{
		Running: c.running.Load(), OverUser: c.overUser.Load(), OverSite: c.overSite.Load(), Sessions: len(c.sessions),
	}
	for _, call := range c.calls {
		read := WebCallSnapshot{Name: call.name, Duration: call.duration.Snapshot()}
		for i := range read.Requests {
			read.Requests[i] = call.requests[i].Load()
		}
		s.Calls = append(s.Calls, read)
	}
	return s
}

// WebReaderSnapshot is one reading of the web newsreader's counters.
type WebReaderSnapshot struct {
	// Calls are in the order of their registration.
	Calls []WebCallSnapshot
	// Running is how many requests gonn works on now.
	Running int64
	// OverUser and OverSite count the requests refused by the limits on
	// requests at once.
	OverUser, OverSite int64
	// Sessions is how many had a request in the last ten minutes.
	Sessions int
	// Databases is how many users' databases are open.
	Databases int
}

// WebCallSnapshot is one call's requests, indexed by WebResult, and the time
// of those that were answered.
type WebCallSnapshot struct {
	Name     string
	Requests [webResults]int64
	Duration latency.Snapshot
}
