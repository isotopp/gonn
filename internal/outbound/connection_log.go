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
// or log in, and the first one that works again:
//
//	WARN outbound connection failed peer=<peer> address=<address> error=<error>
//	INFO outbound connection restored peer=<peer> address=<address>
//
// The zero value is ready to use.
type connectionLog struct {
	mu      sync.Mutex
	failing map[string]connectionFailure // By peer name.
}

type connectionFailure struct {
	agreement peers.Outbound
	cause     string
	logged    time.Time
}

// failed logs a failed connection, unless the peer's last failure under the
// same agreement was logged too recently. A changed agreement is logged at
// once: the operator is watching whether the change helped.
func (l *connectionLog) failed(peer peers.Peer, err error, at time.Time) {
	failure := connectionFailure{agreement: *peer.Outbound, cause: connectionCause(err), logged: at}
	l.mu.Lock()
	last, found := l.failing[peer.Name]
	if found && last.agreement == failure.agreement {
		interval := connectionLogChange
		if last.cause == failure.cause {
			interval = connectionLogRepeat
		}
		if at.Sub(last.logged) < interval {
			l.mu.Unlock()
			return
		}
	}
	if l.failing == nil {
		l.failing = make(map[string]connectionFailure)
	}
	l.failing[peer.Name] = failure
	l.mu.Unlock()
	slog.Warn("outbound connection failed", "peer", peer.Name, "address", peer.Outbound.Address, "error", err)
}

// succeeded logs a connection that works after a logged failure.
func (l *connectionLog) succeeded(peer peers.Peer) {
	l.mu.Lock()
	_, found := l.failing[peer.Name]
	delete(l.failing, peer.Name)
	l.mu.Unlock()
	if found {
		slog.Info("outbound connection restored", "peer", peer.Name, "address", peer.Outbound.Address)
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
