package outbound

import (
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peers"
)

const (
	// A peer that stays unreachable is retried every outboundRetryDelay.
	// The same failure is logged again only after this long.
	connectionLogRepeat = time.Hour
	// A different failure is logged sooner, but a peer whose failures
	// alternate does not fill the log.
	connectionLogChange = time.Minute
	// A peer whose session failed has recovered when it answers offers and no session has
	// failed for this long. It may break off at one article, which comes again every
	// outboundRetryDelay, and answer all others.
	connectionLogSettled = outboundIdleTime
)

// connectionLog logs outbound connections that fail to connect, verify TLS
// or log in, or whose peer refuses a legacy feed, sessions that fail later, and that the
// peer works again, so has brought an offer to its end:
//
//	WARN outbound connection failed peer=<peer> address=<address> step=<step> error=<error>
//	WARN outbound session failed peer=<peer> address=<address> step=<step> error=<error>
//	INFO outbound connection restored peer=<peer> address=<address>
//
// An additional connection that fails while the peer has others open says
// nothing about the peer as a whole, so it has a message and a memory of its
// own, with the same limits:
//
//	WARN additional outbound connection failed peer=<peer> address=<address> open=<n> step=<step> error=<error>
//
// The zero value is ready to use.
type connectionLog struct {
	mu         sync.Mutex
	failing    map[string]connectionFailure // By peer name.
	additional map[string]connectionFailure // Additional connections, by peer name.
	broken     map[string]time.Time         // Sessions that worked before they failed, by peer name.
	// sessions has the last session failure that was logged, by peer name. Unlike failing,
	// it outlasts a recovery: the next failure may be the same again.
	sessions map[string]connectionFailure
	lastEnd  map[string]time.Time // The last session that failed, logged or not, by peer name.
}

type connectionFailure struct {
	agreement agreement
	cause     string
	logged    time.Time
}

// failed logs a failed connection of a peer that has no other, unless the
// last such failure was logged too recently.
func (l *connectionLog) failed(peer peers.Peer, step counters.DeliveryStep, err error, at time.Time) {
	if l.due(peer, err, at, &l.failing) {
		slog.Warn("outbound connection failed", "peer", peer.Name, "address", addressOf(peer), "step", step.String(), "error", err)
	}
}

// sessionFailed logs a session that failed after the login, while the peer brought no
// offer to its end. It has the limits of failed, and shares its memory: a peer is failing
// or not. The limits hold also when the peer has worked in between.
func (l *connectionLog) sessionFailed(peer peers.Peer, step counters.DeliveryStep, err error, at time.Time) {
	if l.due(peer, err, at, &l.failing, &l.sessions) {
		logSessionFailed(peer, step, err)
	}
}

// brokeOff logs a session that failed after it had worked, and was the peer's only one. A
// peer may do so again and again and take its feed all the same, so this is logged once
// in connectionLogRepeat, whatever the cause and also after a session that worked.
func (l *connectionLog) brokeOff(peer peers.Peer, step counters.DeliveryStep, err error, at time.Time) {
	l.mu.Lock()
	last, found := l.broken[peer.Name]
	l.mu.Unlock()
	if found && at.Sub(last) < connectionLogRepeat || !l.due(peer, err, at, &l.failing, &l.sessions) {
		return
	}
	l.mu.Lock()
	remember(&l.broken, peer, at)
	l.mu.Unlock()
	logSessionFailed(peer, step, err)
}

// sessionEnded is for every session that failed after the login, also one that is not
// logged because others go on.
func (l *connectionLog) sessionEnded(peer peers.Peer, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	remember(&l.lastEnd, peer, at)
}

func remember[V any](memory *map[string]V, peer peers.Peer, value V) {
	if *memory == nil {
		*memory = make(map[string]V)
	}
	(*memory)[peer.Name] = value
}

func logSessionFailed(peer peers.Peer, step counters.DeliveryStep, err error) {
	slog.Warn("outbound session failed", "peer", peer.Name, "address", addressOf(peer), "step", step.String(), "error", err)
}

// additionalFailed logs an additional connection that failed while open others
// work, unless the last such failure was logged too recently.
func (l *connectionLog) additionalFailed(peer peers.Peer, open int, step counters.DeliveryStep, err error, at time.Time) {
	if l.due(peer, err, at, &l.additional) {
		slog.Warn("additional outbound connection failed", "peer", peer.Name, "address", addressOf(peer), "open", open, "step", step.String(), "error", err)
	}
}

// due reports whether to log a failure, by what each of the memories has, and records it
// in all of them if so. A failure under a changed agreement is due at once: the operator
// is watching whether the change helped.
func (l *connectionLog) due(peer peers.Peer, err error, at time.Time, memories ...*map[string]connectionFailure) bool {
	failure := connectionFailure{agreement: agreementOf(peer), cause: connectionCause(err), logged: at}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, failures := range memories {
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
	}
	for _, failures := range memories {
		remember(failures, peer, failure)
	}
	return true
}

// opened is for a connection that has started, with open in all. With all the agreed
// ones open, a later failure of an additional one is news again; with fewer, the peer may
// still be refusing the rest.
func (l *connectionLog) opened(peer peers.Peer, open int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if open >= agreementOf(peer).ConnectionLimit() {
		delete(l.additional, peer.Name)
	}
}

// succeeded is for a peer that answers offers. It logs the recovery from a logged failure,
// unless a session has just failed.
func (l *connectionLog) succeeded(peer peers.Peer, at time.Time) {
	l.mu.Lock()
	_, found := l.failing[peer.Name]
	last, failed := l.lastEnd[peer.Name]
	settled := !failed || at.Sub(last) >= connectionLogSettled
	if settled {
		delete(l.failing, peer.Name)
	}
	l.mu.Unlock()
	if found && settled {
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
