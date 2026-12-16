package readerapi

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"gonn/internal/counters"
	"gonn/internal/webserver"
)

const (
	// maxWorking is how many requests of one user gonn works on at once,
	// and receives the bodies of.
	maxWorking = 8
	// maxOfUser is how many requests of one user there are at once, with
	// those whose replies are being sent. It bounds the memory that a
	// client which does not read its replies can take.
	maxOfUser = 32
	// maxOfSite is how many requests gonn works on at once for all users.
	maxOfSite = 64
	// sharedPlaces is how many of those any user may take. While more are
	// taken, a user gets one only if he has none. So a few users who ask
	// without a pause cannot keep the others out.
	sharedPlaces = maxOfSite / 2
	// workTime is how long a call may take before its reply begins. It is
	// longer than a mail to a moderator usually takes.
	workTime = 2 * time.Minute
)

var (
	errTooManyOfUser = &apiError{status: http.StatusTooManyRequests, code: "too_many_requests", text: "You have too many requests at once. Wait for the answers.", retryAfter: 1}
	errTooManyOfSite = &apiError{status: http.StatusServiceUnavailable, code: "busy", text: "The server is busy. Try again.", retryAfter: 1}
)

// places counts the requests at once. Nobody waits for a place: who gets
// none is refused. Its lock is held for the counting only.
//
// A request goes through up to four steps:
//
//	enter    its session is valid: it counts for its user
//	begin    its body is here: it counts for the site too
//	finish   its result is ready: it counts only as one of maxOfUser
//	leave    its reply is sent, or the client was cut off
//
// So strangers take no place, and what depends on the speed of a client's
// line takes none of the site's.
type places struct {
	counters *counters.WebReader

	mu      sync.Mutex
	working int
	users   map[string]*userPlaces
}

// userPlaces counts the requests of a user. onSite are those of working that
// count for the site too.
type userPlaces struct{ working, onSite, all int }

// place is that of one request.
type place struct {
	places *places
	user   string
	// ofUser and ofSite say what finish has to give back.
	ofUser, ofSite bool
}

// enter takes a place of a user, by account ID.
func (p *places) enter(user string) (*place, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	u := p.users[user]
	if u == nil {
		u = new(userPlaces)
	}
	if u.working >= maxWorking || u.all >= maxOfUser {
		p.counters.OverUser()
		return nil, errTooManyOfUser
	}
	u.working++
	u.all++
	if p.users == nil {
		p.users = make(map[string]*userPlaces)
	}
	p.users[user] = u
	return &place{places: p, user: user, ofUser: true}, nil
}

// begin takes a place of the site.
func (p *place) begin() error {
	p.places.mu.Lock()
	defer p.places.mu.Unlock()
	user := p.places.users[p.user]
	if p.places.working >= maxOfSite || p.places.working >= sharedPlaces && user.onSite > 0 {
		p.places.counters.OverSite()
		return errTooManyOfSite
	}
	p.places.working++
	user.onSite++
	p.ofSite = true
	p.places.counters.Began()
	return nil
}

// finish gives back the places for work. Only the first call counts.
func (p *place) finish() {
	p.places.mu.Lock()
	defer p.places.mu.Unlock()
	if p.ofSite {
		p.ofSite = false
		p.places.working--
		p.places.users[p.user].onSite--
		p.places.counters.Ended()
	}
	if p.ofUser {
		p.ofUser = false
		p.places.users[p.user].working--
	}
}

// leave ends the request. It must be called once.
func (p *place) leave() {
	p.finish()
	p.places.mu.Lock()
	defer p.places.mu.Unlock()
	u := p.places.users[p.user]
	if u.all--; u.all == 0 {
		delete(p.places.users, p.user)
	}
}

// exchange is a request on its way through the frame, and the writer of its
// reply.
type exchange struct {
	http.ResponseWriter
	// place is nil without a session.
	place *place
	// began is when gonn had the whole request.
	began time.Time
	// status is that of the reply, or zero before it.
	status int
}

// Unwrap is for http.ResponseController.
func (x *exchange) Unwrap() http.ResponseWriter { return x.ResponseWriter }

func (x *exchange) WriteHeader(status int) {
	x.status = status
	x.ResponseWriter.WriteHeader(status)
}

// begin starts the work of a call whose body is here, if the site has a
// place for it.
func (x *exchange) begin() error {
	x.began = time.Now()
	if err := x.place.begin(); err != nil {
		return err
	}
	// A writer without deadlines needs no time.
	_ = webserver.AllowWork(x.ResponseWriter, workTime)
	return nil
}

// resultOf tells how to count a request by the status of its reply and the
// error, if there was one. A 503 that is no failure comes from a limit, or
// from gonn stopping.
func resultOf(status int, err error) counters.WebResult {
	reply, ok := errors.AsType[*apiError](err)
	switch {
	case ok && reply.failure:
		return counters.WebFailed
	case status >= 200 && status < 400:
		return counters.WebOK
	case status >= 400 && status < 500, status == http.StatusServiceUnavailable:
		return counters.WebRefused
	default:
		return counters.WebFailed
	}
}
