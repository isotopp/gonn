// Package adminapi is the interface of the web admin app: JSON over HTTPS below
// Prefix. The management listener serves it while web.admin is on.
//
// It is private to the app, which comes in the same binary, so it has no version
// and promises nothing to others (ADR 0002 of the epic web-admin). It knows nothing
// of groups, peers or accounts: a call is turned into the control action that the
// command for it sends, which the daemon runs in the same way.
//
// # Adding a call
//
// Register it in register, the only place that has the calls:
//
//	handle(s, "POST /peers/{peer}/pause", act("peer.pause", func(c *call, in pauseInput) []string {
//		return []string{c.PathValue("peer"), in.Direction}
//	}), changes(peerKind))
//
// **A call needs full access, unless it is registered with forReadOnly.** Only
// statistics are.
//
// The input is a struct with json tags. Its fields come from the JSON body, or for a
// GET from the query, where they are strings, numbers (int) and lists of strings. A
// field that it does not have is refused. A call without input takes none.
//
// act answers with the reply of the action: its data as it is, or {"text": …} for an
// action that has only text, which is for people to read. A call that needs more than
// one action, or none, is made with do. It names the actions that it may run, and
// runs them with call.run:
//
//	handle(s, "GET /attention", do(func(c *call, _ none) (any, error) { … }), forReadOnly)
//
// The result is sent as JSON, and one of the type nothing as 204. New panics if a call
// names an action that does not exist, or if a GET or a call for read-only accounts
// names one that changes something. The tests go through all calls.
//
// # Changing a thing
//
// Two people can have the same page open. So each thing that can be changed comes with
// a mark of its state, and the call that changes it sends the mark back. If the thing
// has another state by then, the call gets 409 "changed" with that state, and nothing
// happens. marks.go has all of this. A kind says once how the state of its things is
// read:
//
//	var peerKind = kind{name: "peer", actions: []string{"peer.list"}, state: func(c *call, key string) (any, error) { … }}
//
//	handle(s, "GET /peers/{peer}", show(peerKind))
//	handle(s, "POST /peers/{peer}/pause", act("peer.pause", …), changes(peerKind))
//
// **New panics if a call that can change something does not say how its thing is
// marked:** with changes, with changesEach for a call that has several things with
// their marks in its input and calls call.check for each, or with unmarked and the
// reason why it needs none.
//
// Changes through the web run one after the other, so none comes between the check and
// the action of another. **Something else in gonn still can:** a command, a genuine
// control message, or a peer that sets its subscription. The action then changes what
// it finds, with its own checks, and what it sets replaces what was set a moment
// before. The journal has both. No lock keeps the commands out, since a slow change in
// a browser would then stop them all, also gonn admin disable. An action for which that
// matters takes what was shown as an argument, and compares it under its own lock, as
// group.unknown.create does.
//
// # Errors
//
// They are sent as {"error": {"code": …, "text": …}}; errors.go has all codes. A
// *control.Refusal of an action becomes 422 "refused" with its words. Any other error
// that is no *apiError becomes 500, with its cause only in the log. Passwords in the
// arguments of an action do not get there.
//
// # What ends when
//
// An action that has begun does not end with its request. It goes on if the browser
// goes away, and keeps its place among the requests at once until it is done. Wait
// waits for all of them. The actions get their context from the daemon, which ends
// it when gonn stops.
//
// # Locks
//
// The turn of the changes is taken before all locks of the daemon. Nobody who holds one
// waits for it, and a change gives up after turnWait.
//
// The lock of the sessions is a leaf, held for a moment. The daemon takes it under
// its mutex when it calls Offer. No call runs with it.
package adminapi

import (
	"context"
	"net/http"
	"sync"

	"gonn/internal/admins"
	"gonn/internal/attention"
	"gonn/internal/control"
	"gonn/internal/metrichistory"
	"gonn/internal/weblogin"
)

// Prefix is the path all calls are below.
const Prefix = "/admin/api/"

const (
	// BuildHeader names the build of the app in each request, which is
	// web.Version.Build. Another build than the one served gets errReload.
	BuildHeader = "Gonn-Build"
	// RefreshHeader is in a GET that the app sends by itself, with any value. Such
	// a request does not prolong the session.
	RefreshHeader = "Gonn-Refresh"
)

// Options are what the interface is built on.
type Options struct {
	Accounts *admins.Registry
	// Logins checks passwords and knows the client's address. All web interfaces
	// share it.
	Logins *weblogin.Gate
	// Builds are the builds of the app that are served.
	Builds []string
	// Act runs a control action for an account, and enters it in the journal. It
	// does not end with the request. It checks no access. An error that is a
	// *control.Refusal has words for the browser.
	Act func(account string, req control.Request) (control.Response, error)
	// Site returns what the app shows of the site on each page. It is sent as JSON.
	Site func() any
	// Attention returns what needs attention, for all accounts. It gives up when the
	// context of the request ends.
	Attention func(context.Context) (attention.List, error)
	// Overview returns the articles of the last day and the state of each peer, for all
	// accounts. It is sent as JSON.
	Overview func(context.Context) any
	// History reads the history of the metrics, as metrichistory.History.Read does.
	History func(context.Context, metrichistory.Query) (metrichistory.Answer, error)
}

// Service is the interface. It answers every request with 404 until Offer
// switches it on.
type Service struct {
	options  Options
	mux      *http.ServeMux
	calls    []registration // In the mux.
	sessions sessions
	// places has an entry for each request that is worked on, and each action.
	places chan struct{}
	// turn has an entry while a change is at work, from its check to its end.
	turn    chan struct{}
	actions sync.WaitGroup
}

// New returns the interface, which expects requests with their whole path, Prefix
// included, over HTTPS.
func New(options Options) *Service {
	s := &Service{
		options: options, mux: http.NewServeMux(), places: make(chan struct{}, maxAtOnce), turn: make(chan struct{}, 1),
		sessions: sessions{accounts: options.Accounts},
	}
	register(s)
	return s
}

// Offer switches the interface on or off (web.admin). Off ends all sessions, and
// refuses the requests whose body is still on its way. An action that has begun
// goes on.
func (s *Service) Offer(on bool) { s.sessions.offer(on) }

// Wait waits for the actions that go on without their request. The caller has
// seen to it that no request comes any more.
func (s *Service) Wait() { s.actions.Wait() }
