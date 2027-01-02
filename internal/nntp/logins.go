package nntp

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
)

const (
	// maxRefusals bounds the refused connections a service greets with 400
	// at once. Beyond it a refused connection is closed without a greeting,
	// so a flood of connections cannot make gonn handshake without bound.
	maxRefusals = 16
	// nntpRefusalWriteTime bounds the 400 greeting of a refused
	// connection. On an implicit TLS listener the handshake before it has
	// nntpTLSHandshakeTime, as for any session.
	nntpRefusalWriteTime = 5 * time.Second
	// refusalLogInterval is how often a refusal from one address is
	// logged at most, and maxRefusalLogAddresses how many addresses the
	// log remembers. Past that, refusals from new addresses go unlogged
	// until remembered ones are older than the interval, so a flood from
	// many addresses can neither fill the log nor memory.
	refusalLogInterval     = time.Minute
	maxRefusalLogAddresses = 1024
)

// The greetings of a refused connection. Those for a peer or a reader also
// answer a login, and the session ends.
var (
	refusedSessions        = newReply(400, "Too many connections")
	refusedWaiting         = newReply(400, "Too many sessions waiting for login")
	refusedWaitingFromAddr = newReply(400, "Too many sessions waiting for login from your address")
	refusedPeer            = newReply(400, "Too many connections of this peer")
	refusedAccount         = newReply(400, "Too many connections of this account")
	refusedReaders         = newReply(400, "Too many connections of readers")
	// refusedDisplaced is for a login whose session has lost its place meanwhile.
	refusedDisplaced = newReply(400, "Too many sessions waiting for login")
)

// displacedReason is in the log for a session that was closed for another. It
// gets no reply: it may be in a handshake.
const displacedReason = "Closed before login to make room for another network"

// remoteAddr is the IP address of a connection's remote end, or the zero
// address if it has none.
func remoteAddr(remote net.Addr) netip.Addr {
	if addr, ok := remote.(*net.TCPAddr); ok {
		return addr.AddrPort().Addr()
	}
	return netip.Addr{}
}

// refusalLog logs the service's refused connections at INFO, at most once
// per address per refusalLogInterval. A refused connection has no mode
// yet, so the line names the service:
//
//	INFO connection refused service=nntp addr=<ip> reason=<reason>
type refusalLog struct {
	// counts has all refusals, also those that are not logged.
	counts counters.Refused

	now  func() time.Time
	mu   sync.Mutex
	last map[netip.Addr]time.Time // When each address was last logged.
}

func newRefusalLog(now func() time.Time) *refusalLog {
	return &refusalLog{now: now, last: make(map[netip.Addr]time.Time)}
}

// refusalReasons has what a refusal counts as. One that is not here has been counted
// already.
var refusalReasons = map[*nntpReply]counters.Refusal{
	&refusedSessions: counters.RefusedFull, &refusedWaiting: counters.RefusedLoginFull, &refusedWaitingFromAddr: counters.RefusedAddress,
	&refusedPeer: counters.RefusedPeer, &refusedAccount: counters.RefusedAccount, &refusedReaders: counters.RefusedReaders,
}

// refused counts the refusal of a connection from remote, and logs it, unless one from
// its address was logged within refusalLogInterval.
func (l *refusalLog) refused(remote net.Addr, refusal *nntpReply) {
	if reason, counts := refusalReasons[refusal]; counts {
		l.counts.Add(reason)
	}
	l.log(remote, refusal.text)
}

func (l *refusalLog) log(remote net.Addr, reason string) {
	addr := remoteAddr(remote).Unmap()
	now := l.now()
	l.mu.Lock()
	if last, ok := l.last[addr]; ok && now.Sub(last) < refusalLogInterval {
		l.mu.Unlock()
		return
	}
	if _, ok := l.last[addr]; !ok && len(l.last) >= maxRefusalLogAddresses {
		for known, last := range l.last {
			if now.Sub(last) >= refusalLogInterval {
				delete(l.last, known)
			}
		}
		if len(l.last) >= maxRefusalLogAddresses {
			l.mu.Unlock()
			return
		}
	}
	l.last[addr] = now
	l.mu.Unlock()
	slog.Info("connection refused", "service", serviceName, "addr", addr.String(), "reason", reason)
}

// admit starts a session for conn, accepted by the listener whose context
// is listener, or refuses it with a 400 greeting when sessionPlaces has no place
// for it. A session of a legacy peer that may feed does not wait for a login.
func (s *Service) admit(listener context.Context, conn net.Conn, implicit bool) {
	legacy := s.attachLegacy(conn, implicit)
	ctx, end := context.WithCancel(s.ctx)
	place, displaced, refusal := s.places.admit(conn.RemoteAddr(), legacy.peer, legacy.link == nil, end)
	if refusal != nil {
		end()
		if legacy.link != nil {
			s.flow.DetachInbound(legacy.link)
		}
		s.refuse(conn, implicit, refusal)
		return
	}
	s.logDisplaced(displaced)
	s.workers.Go(func() {
		defer end()
		defer place.leave()
		s.serveSession(ctx, end, listener, conn, implicit, legacy, place)
	})
}

// logDisplaced counts and logs a session that was closed to make room for another, as a
// refused connection.
func (s *Service) logDisplaced(displaced *place) {
	if displaced != nil {
		s.refusalLog.counts.Add(counters.RefusedDisplaced)
		s.refusalLog.log(displaced.remote, displacedReason)
	}
}

// refuse greets conn with the refusal, after the TLS handshake on an
// implicit TLS listener, and closes it. The connection holds no session
// slot meanwhile, only one of the maxRefusals greeting slots.
func (s *Service) refuse(conn net.Conn, implicit bool, refusal *nntpReply) {
	s.refusalLog.refused(conn.RemoteAddr(), refusal)
	select {
	case s.refusals <- struct{}{}:
	default:
		_ = conn.Close()
		return
	}
	s.workers.Go(func() {
		defer func() { <-s.refusals }()
		defer conn.Close()
		stop := context.AfterFunc(s.ctx, func() { _ = conn.Close() })
		defer stop()
		greeted := conn
		if implicit {
			if err := conn.SetDeadline(time.Now().Add(nntpTLSHandshakeTime)); err != nil {
				return
			}
			secured := tls.Server(conn, s.tls)
			if err := secured.Handshake(); err != nil {
				return
			}
			greeted = secured
		}
		if err := conn.SetDeadline(time.Now().Add(nntpRefusalWriteTime)); err != nil {
			return
		}
		if err := refusal.write(greeted); err != nil {
			return
		}
		_ = greeted.Close()
	})
}
