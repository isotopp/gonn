package nntp

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"gonn/internal/loginguard"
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

// The greetings of a refused connection.
var (
	refusedSessions        = newReply(400, "Too many connections")
	refusedWaiting         = newReply(400, "Too many sessions waiting for login")
	refusedWaitingFromAddr = newReply(400, "Too many sessions waiting for login from your address")
	refusedLegacy          = newReply(400, "Too many connections of this peer")
)

// remoteAddr is the IP address of a connection's remote end, or the zero
// address if it has none.
func remoteAddr(remote net.Addr) netip.Addr {
	if addr, ok := remote.(*net.TCPAddr); ok {
		return addr.AddrPort().Addr()
	}
	return netip.Addr{}
}

// waitingLogins counts a service's sessions that have not logged in, in all
// and per address group, and bounds both. An address group is an IPv4
// address alone, or an IPv6 address with the rest of its /64, as the login
// failure counter groups them (loginguard.AddressKey).
type waitingLogins struct {
	mu         sync.Mutex
	total      int
	byAddress  map[string]int
	limit      int
	perAddress int
}

func newWaitingLogins(sessionLimit, perAddress int) *waitingLogins {
	return &waitingLogins{
		byAddress:  make(map[string]int),
		limit:      max(1, sessionLimit/2),
		perAddress: max(1, perAddress),
	}
}

// admit counts a new session from remote. It returns the function that stops
// counting it, which may be called more than once, or the reason the session
// is refused.
func (w *waitingLogins) admit(remote net.Addr) (loggedIn func(), refusal *nntpReply) {
	group := loginguard.AddressKey(remoteAddr(remote))
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.total >= w.limit {
		return nil, &refusedWaiting
	}
	if w.byAddress[group] >= w.perAddress {
		return nil, &refusedWaitingFromAddr
	}
	w.total++
	w.byAddress[group]++
	return sync.OnceFunc(func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.total--
		if w.byAddress[group]--; w.byAddress[group] == 0 {
			delete(w.byAddress, group)
		}
	}), nil
}

// legacySessions counts the open sessions of each legacy peer, which its
// address alone lets in, and bounds them for each peer. So no peer can take
// all the sessions of the service.
type legacySessions struct {
	mu     sync.Mutex
	byPeer map[string]int
	limit  int
}

func newLegacySessions(sessionLimit int) *legacySessions {
	return &legacySessions{byPeer: make(map[string]int), limit: max(1, sessionLimit/4)}
}

// admit counts a new session of the peer. It returns the function that stops
// counting it, which may be called more than once, or the reason the session
// is refused.
func (l *legacySessions) admit(peer string) (leave func(), refusal *nntpReply) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byPeer[peer] >= l.limit {
		return nil, &refusedLegacy
	}
	l.byPeer[peer]++
	return sync.OnceFunc(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.byPeer[peer]--; l.byPeer[peer] == 0 {
			delete(l.byPeer, peer)
		}
	}), nil
}

// refusalLog logs the service's refused connections at INFO, at most once
// per address per refusalLogInterval. A refused connection has no mode
// yet, so the line names the service:
//
//	INFO connection refused service=nntp addr=<ip> reason=<reason>
type refusalLog struct {
	now  func() time.Time
	mu   sync.Mutex
	last map[netip.Addr]time.Time // When each address was last logged.
}

func newRefusalLog(now func() time.Time) *refusalLog {
	return &refusalLog{now: now, last: make(map[netip.Addr]time.Time)}
}

// refused logs the refusal of a connection from remote, unless one from
// its address was logged within refusalLogInterval.
func (l *refusalLog) refused(remote net.Addr, refusal *nntpReply) {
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
	slog.Info("connection refused", "service", serviceName, "addr", addr.String(), "reason", refusal.text)
}

// admit starts a session for conn, accepted by the listener whose context
// is listener, or refuses it with a 400 greeting when
// the service has GONN_MAX_SESSIONS sessions, or too many sessions that have
// not logged in, in all or from conn's address. A session of a legacy peer that
// may feed does not wait for a login, so it is not one of those. All sessions
// of a legacy peer together have a limit of their own.
func (s *Service) admit(listener context.Context, conn net.Conn, implicit bool) {
	select {
	case s.sessions <- struct{}{}:
	default:
		s.refuse(conn, implicit, &refusedSessions)
		return
	}
	legacy := s.attachLegacy(conn, implicit)
	loggedIn, leavePeer, refusal := func() {}, func() {}, (*nntpReply)(nil)
	if legacy.link == nil {
		loggedIn, refusal = s.logins.admit(conn.RemoteAddr())
	}
	if refusal == nil && legacy.peer != "" {
		if leavePeer, refusal = s.legacySessions.admit(legacy.peer); refusal != nil {
			loggedIn()
		}
	}
	if refusal != nil {
		if legacy.link != nil {
			s.flow.DetachInbound(legacy.link)
		}
		<-s.sessions
		s.refuse(conn, implicit, refusal)
		return
	}
	legacy.leave = leavePeer
	s.workers.Go(func() {
		defer func() { <-s.sessions }()
		s.serveSession(listener, conn, implicit, legacy, loggedIn)
	})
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
