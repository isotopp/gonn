package outbound

import (
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"

	"gonn/internal/peers"
)

const (
	// A peer that stays unreachable is retried every outboundRetryDelay.
	// The same failure is logged again only after this long.
	connectionLogRepeat = time.Hour
	// A different failure is logged sooner, but a peer whose failures
	// alternate does not fill the log.
	connectionLogChange = time.Minute
)

// connectionLog logs outbound connections that fail to connect, verify TLS
// or log in, or whose peer refuses a legacy feed, and the first one that works
// again:
//
//	WARN outbound connection failed peer=<peer> address=<address> error=<error>
//	INFO outbound connection restored peer=<peer> address=<address>
//
// An additional connection that fails while the peer has others open says
// nothing about the peer as a whole, so it has a message and a memory of its
// own, with the same limits:
//
//	WARN additional outbound connection failed peer=<peer> address=<address> open=<n> error=<error>
//
// The zero value is ready to use.
type connectionLog struct {
	mu         sync.Mutex
	failing    map[string]connectionFailure // By peer name.
	additional map[string]connectionFailure // Additional connections, by peer name.
}

type connectionFailure struct {
	agreement agreement
	cause     string
	logged    time.Time
}

// failed logs a failed connection of a peer that has no other, unless the
// last such failure was logged too recently.
func (l *connectionLog) failed(peer peers.Peer, err error, at time.Time) {
	if l.due(&l.failing, peer, err, at) {
		slog.Warn("outbound connection failed", "peer", peer.Name, "address", addressOf(peer), "error", err)
	}
}

// additionalFailed logs an additional connection that failed while open others
// work, unless the last such failure was logged too recently.
func (l *connectionLog) additionalFailed(peer peers.Peer, open int, err error, at time.Time) {
	if l.due(&l.additional, peer, err, at) {
		slog.Warn("additional outbound connection failed", "peer", peer.Name, "address", addressOf(peer), "open", open, "error", err)
	}
}

// due reports whether to log a failure, and records it in failures if so. A
// failure under a changed agreement is due at once: the operator is watching
// whether the change helped.
func (l *connectionLog) due(failures *map[string]connectionFailure, peer peers.Peer, err error, at time.Time) bool {
	failure := connectionFailure{agreement: agreementOf(peer), cause: connectionCause(err), logged: at}
	l.mu.Lock()
	defer l.mu.Unlock()
	last, found := (*failures)[peer.Name]
	if found && last.agreement == failure.agreement {
		interval := connectionLogChange
		if last.cause == failure.cause {
			interval = connectionLogRepeat
		}
		if at.Sub(last.logged) < interval {
			return false
		}
	}
	if *failures == nil {
		*failures = make(map[string]connectionFailure)
	}
	(*failures)[peer.Name] = failure
	return true
}

// succeeded logs a connection that works after a logged failure. With all
// the agreed connections open, a later failure of an additional one is
// news again; with fewer, the peer may still be refusing the rest.
func (l *connectionLog) succeeded(peer peers.Peer, open int) {
	l.mu.Lock()
	_, found := l.failing[peer.Name]
	delete(l.failing, peer.Name)
	if open >= agreementOf(peer).ConnectionLimit() {
		delete(l.additional, peer.Name)
	}
	l.mu.Unlock()
	if found {
		slog.Info("outbound connection restored", "peer", peer.Name, "address", addressOf(peer))
	}
}

// connectionCause is what two attempts that fail alike have in common: the
// text of a network error without its addresses, as the local port differs
// on every attempt.
func connectionCause(err error) string {
	var network *net.OpError
	if errors.As(err, &network) {
		return network.Op + ": " + network.Err.Error()
	}
	return err.Error()
}
