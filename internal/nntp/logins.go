package nntp

import (
	"context"
	"crypto/tls"
	"fmt"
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
	// nntpRefusalTime bounds the TLS handshake and the 400 greeting of a
	// refused connection.
	nntpRefusalTime = 5 * time.Second
)

// The reasons in the 400 greeting of a refused connection.
const (
	refusedSessions        = "Too many sessions"
	refusedWaiting         = "Too many sessions waiting for login"
	refusedWaitingFromAddr = "Too many sessions waiting for login from your address"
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
func (w *waitingLogins) admit(remote net.Addr) (loggedIn func(), refusal string) {
	group := loginguard.AddressKey(remoteAddr(remote))
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.total >= w.limit {
		return nil, refusedWaiting
	}
	if w.byAddress[group] >= w.perAddress {
		return nil, refusedWaitingFromAddr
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
	}), ""
}

// admit starts a session for conn, or refuses it with a 400 greeting when
// the service has GONN_MAX_SESSIONS sessions, or too many sessions that have
// not logged in, in all or from conn's address.
func (s *Service) admit(ctx context.Context, conn net.Conn, implicit bool) {
	select {
	case s.sessions <- struct{}{}:
	default:
		s.refuse(conn, implicit, refusedSessions)
		return
	}
	loggedIn, refusal := s.logins.admit(conn.RemoteAddr())
	if refusal != "" {
		<-s.sessions
		s.refuse(conn, implicit, refusal)
		return
	}
	s.workers.Go(func() {
		defer func() { <-s.sessions }()
		defer loggedIn()
		s.serveSession(ctx, conn, implicit, loggedIn)
	})
}

// refuse greets conn with 400 and the reason, after the TLS handshake on an
// implicit TLS listener, and closes it.
func (s *Service) refuse(conn net.Conn, implicit bool, reason string) {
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
		if err := conn.SetDeadline(time.Now().Add(nntpRefusalTime)); err != nil {
			return
		}
		greeted := conn
		if implicit {
			secured := tls.Server(conn, s.tls)
			if err := secured.Handshake(); err != nil {
				return
			}
			greeted = secured
		}
		if _, err := fmt.Fprintf(greeted, "400 %s\r\n", reason); err != nil {
			return
		}
		_ = greeted.Close()
	})
}
