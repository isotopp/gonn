// Package weblogin is what the web interfaces of gonn share when they check
// a password: the slots for password hashes, the failure counter with its
// delays and lockouts, the log line of a failure, and the address a request
// comes from, also behind a reverse proxy.
//
// The daemon's web listener has one Gate. So the peers' and the readers'
// logins together hash at most maxHashes passwords at once.
//
// The package knows neither accounts nor replies: its caller checks the
// password and writes the answer.
package weblogin

import (
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/webserver"
)

const (
	// maxHashes is how many password hashes run at once. Each takes 64 MiB.
	maxHashes = 4
	// replyTime is the time left to read the request and write the reply
	// after a login waited, as without a wait.
	replyTime = webserver.Timeout
)

// Gate is the way in for logins. It is safe for concurrent use.
type Gate struct {
	failures *loginguard.Counter
	stopping <-chan struct{}
	slots    *loginguard.Slots
	wait     atomic.Int64
	proxies  atomic.Pointer[[]netip.Prefix]
}

// New returns a Gate that counts failures in failures. When stopping is
// closed, the waiting logins end. Until SetWait is called, a login does not
// wait for a slot.
func New(failures *loginguard.Counter, stopping <-chan struct{}) *Gate {
	return &Gate{failures: failures, stopping: stopping, slots: loginguard.NewSlots(maxHashes)}
}

// SetWait sets how long a login waits for a slot (web.login-wait). It
// applies to logins that start waiting after the call.
func (g *Gate) SetWait(wait time.Duration) { g.wait.Store(int64(wait)) }

// Refusal says why a login was refused, with an HTTP status. Each interface has
// its own text for it.
type Refusal struct {
	// Status is 401 for an unknown name or a wrong password, which are not
	// told apart, 429 for an address that is locked out, and 503 when there
	// was no slot in time, or the service stopped.
	Status int
	// RetryAfter is the time after which to try again, or zero for a 401.
	RetryAfter time.Duration
}

// RetryAfterSeconds is RetryAfter for the header of that name, rounded up.
func (r *Refusal) RetryAfterSeconds() int {
	return int((r.RetryAfter + time.Second - 1) / time.Second)
}

// CheckReader lets the login of a reader through to verify, which looks up name and checks the
// password with one hash, also for an unknown name. It waits first for its turn
// among the logins for this name from this address, then as long as the failure
// counter asks, then for a slot, which the networks get in turn
// (loginguard.Slots), and counts and logs the result;
// service names the interface in the log. It returns nil when verify accepts
// the login. An address that is locked out during the wait is refused too. A
// wait moves the request's deadlines on, so it does not cut the reply short.
// The log has the refused logins of a locked-out address only by their number.
func (g *Gate) CheckReader(w http.ResponseWriter, r *http.Request, service, name string, verify func() bool) *Refusal {
	return g.check(w, r, service, name, loginguard.WebReader, loginguard.Reader(name), verify, g.failures.Fail, g.failures.Succeed)
}

// CheckPeer is CheckReader for the login of a peer.
func (g *Gate) CheckPeer(w http.ResponseWriter, r *http.Request, service, name string, verify func() bool) *Refusal {
	return g.check(w, r, service, name, loginguard.PeerWeb, loginguard.Peer(name), verify, g.failures.Fail, g.failures.Succeed)
}

// CheckAdmin is CheckReader for the admin interface. Its failures count until the same admin
// logs in: nobody else's login clears them (loginguard.Counter.FailAdmin).
func (g *Gate) CheckAdmin(w http.ResponseWriter, r *http.Request, service, name string, verify func() bool) *Refusal {
	return g.check(w, r, service, name, loginguard.AdminWeb, loginguard.Admin(name), verify, g.failures.FailAdmin, g.failures.SucceedAdmin)
}

func (g *Gate) check(w http.ResponseWriter, r *http.Request, service, name string, kind loginguard.Service, account loginguard.Account, verify func() bool, fail, succeed func(netip.Addr, loginguard.Account)) *Refusal {
	addr := g.ClientAddress(r)
	refuse := func() *Refusal {
		g.failures.Count(kind, loginguard.LockedOut, addr)
		return &Refusal{http.StatusTooManyRequests, g.failures.Options().Lockout}
	}
	if _, lockedOut := g.failures.Check(addr, account); lockedOut {
		return refuse()
	}
	place := g.failures.Join(addr, account)
	defer place.Leave()
	// Nothing else ends the wait of a client that sends hundreds at once.
	limit := g.failures.Options().MaxDelay + time.Duration(g.wait.Load())
	if !g.await(w, r, place.Ready(), limit) {
		return &Refusal{http.StatusServiceUnavailable, time.Second}
	}
	// Those before it in line may have failed.
	delay, lockedOut := g.failures.Check(addr, account)
	if lockedOut {
		return refuse()
	}
	// The delay is waited without a slot. The slot comes before the lookup,
	// so an unknown name waits and hashes as a known one does.
	if !g.waitDelay(w, r, delay) {
		return &Refusal{http.StatusServiceUnavailable, time.Second}
	}
	slot := g.slots.Join(addr)
	defer slot.Leave()
	if !g.await(w, r, slot.Ready(), time.Duration(g.wait.Load())) {
		if !g.over(r) {
			g.failures.Count(kind, loginguard.Busy, addr)
		}
		return &Refusal{http.StatusServiceUnavailable, time.Second}
	}
	// Others from this address may have failed during the wait. Without this, a burst
	// of guesses goes on long after the lockout has begun.
	if _, lockedOut := g.failures.Check(addr, account); lockedOut {
		return refuse()
	}
	if !verify() {
		listener, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		loginguard.LogFailure(service, name, addr, loginguard.Port(listener))
		g.failures.Failed(service, name, addr)
		g.failures.Count(kind, loginguard.Failed, addr)
		fail(addr, account)
		return &Refusal{Status: http.StatusUnauthorized}
	}
	succeed(addr, account)
	g.failures.Count(kind, loginguard.OK, addr)
	return nil
}

// over reports whether the request ended, or the service stopped.
func (g *Gate) over(r *http.Request) bool {
	select {
	case <-r.Context().Done():
		return true
	case <-g.stopping:
		return true
	default:
		return false
	}
}

// waitDelay waits for delay. It returns false if the request ended or the
// service stopped first.
func (g *Gate) waitDelay(w http.ResponseWriter, r *http.Request, delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	extendDeadlines(w, delay)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-r.Context().Done():
		return false
	case <-g.stopping:
		return false
	}
	extendDeadlines(w, 0)
	return true
}

// await waits for ready, at most for limit. It returns false if the time ran
// out, the request ended or the service stopped first.
func (g *Gate) await(w http.ResponseWriter, r *http.Request, ready <-chan struct{}, limit time.Duration) bool {
	select {
	case <-ready:
		return true
	default:
	}
	extendDeadlines(w, limit)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	inTime := false
	select {
	case <-ready:
		inTime = true
	case <-timer.C:
	case <-r.Context().Done():
		return false
	case <-g.stopping:
		return false
	}
	extendDeadlines(w, 0)
	return inTime
}

// extendDeadlines leaves time for a wait and for replyTime after it. It has
// to come before the wait as well: on HTTP/2 the write deadline ends the
// request when it passes, also while nothing is written.
func extendDeadlines(w http.ResponseWriter, wait time.Duration) {
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(wait + replyTime)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
}
