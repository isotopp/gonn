package webserver

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/listen"
	"github.com/isotopp/gonn/internal/loginguard"
)

const (
	// filesForStores is how many files MaxConnections leaves to the stores, the
	// databases of readers and the queues, beside those of the NNTP sessions.
	filesForStores = 256
	// maxFiles stands for a limit of files that is none.
	maxFiles = 1 << 20
	// maxConnections is the most that MaxConnections returns: many files do not
	// mean that there is much memory.
	maxConnections = 1 << 14
	// refusalLogInterval is how often a Limits logs its refusals at most.
	refusalLogInterval = time.Minute
)

// MaxConnections is how many web connections may be open in a process that may open
// so many files and serves so many NNTP sessions. It is a quarter of the files, or
// less if the sessions and the stores would not have enough then. If they could use
// all, a sixteenth stays for the web. It is never more than maxConnections.
func MaxConnections(files uint64, sessions int) int {
	n := int(min(files, maxFiles))
	return min(maxConnections, max(1, n/16, min(n/4, n-sessions-filesForStores)))
}

// Limits bounds the open connections of a service, in all and from one address. An
// IPv6 address counts with the rest of its /64. A connection over a limit is closed
// at once, before TLS.
type Limits struct {
	service string
	total   int

	mu         sync.Mutex
	perAddress int
	exempt     []netip.Prefix
	// open and byAddress count the open connections, those of exempt addresses
	// too.
	open      int
	byAddress map[string]int
	// refused is what the log does not say yet, and logging is true until
	// refusalLogInterval after its last line.
	refused refusals
	logging bool
	// allRefused is all since the start. Its last is not set.
	allRefused refusals

	failedAccepts listen.Failures
}

// Stats are the connections that are open, and those turned away since the start.
type Stats struct {
	Service string
	// Total is the limit in all, or 0 without one.
	Open, Total int
	// OverTotal and OverAddress were over the two limits, and AcceptFailed counts the
	// accepts that failed.
	OverTotal, OverAddress int
	AcceptFailed           int64
}

// Stats returns the numbers of now.
func (l *Limits) Stats() Stats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return Stats{Service: l.service, Open: l.open, Total: l.total,
		OverTotal: l.allRefused.overTotal, OverAddress: l.allRefused.overAddress, AcceptFailed: l.failedAccepts.Count()}
}

// refusals counts connections that were closed at once.
type refusals struct {
	// overTotal and overAddress are those over the two limits, and last is the
	// address of the latest.
	overTotal, overAddress int
	last                   netip.Addr
}

// NewLimits returns the limits of a service, which the log names. Zero for total is no
// limit in all. For one address there is none before SetPerAddress.
func NewLimits(service string, total int) *Limits {
	return &Limits{service: service, total: total, byAddress: map[string]int{}}
}

// SetPerAddress limits the connections of one address, to at most half of all. Zero is
// no limit. Loopback and the networks in exempt have none. Connections that are open
// stay, and count.
func (l *Limits) SetPerAddress(limit int, exempt []netip.Prefix) {
	if l.total > 0 {
		limit = min(limit, max(1, l.total/2))
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.perAddress, l.exempt = limit, slices.Clone(exempt)
}

// Listener returns listener with the limits. All listeners of one Limits share them.
func (l *Limits) Listener(listener net.Listener) net.Listener {
	return &limitedListener{listener, l, l.failedAccepts.Watch(l.service, listener)}
}

type limitedListener struct {
	net.Listener
	limits  *Limits
	accepts *listen.Watch
}

func (l *limitedListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil, err
			}
			l.accepts.Failed(err)
			// net/http would go on too, and log each failure.
			if passing, ok := err.(net.Error); !ok || !passing.Temporary() {
				return nil, err
			}
			time.Sleep(listen.RetryAfter)
			continue
		}
		l.accepts.Worked()
		if leave, admitted := l.limits.admit(conn.RemoteAddr()); admitted {
			return &countedConn{conn, leave}, nil
		}
		_ = conn.Close()
	}
}

// countedConn is a connection that counts until it is closed.
type countedConn struct {
	net.Conn
	leave func()
}

func (c *countedConn) Close() error {
	defer c.leave()
	return c.Conn.Close()
}

// CloseWrite is for net/http, which sends the end of a plain connection before it
// closes it.
func (c *countedConn) CloseWrite() error {
	if conn, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return conn.CloseWrite()
	}
	return errors.ErrUnsupported
}

// admit counts a new connection, unless it is over a limit. leave stops counting it, and
// may be called more than once.
func (l *Limits) admit(remote net.Addr) (leave func(), admitted bool) {
	var addr netip.Addr
	if tcp, ok := remote.(*net.TCPAddr); ok {
		addr = tcp.AddrPort().Addr().Unmap().WithZone("")
	}
	key := loginguard.AddressKey(addr)
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.total > 0 && l.open >= l.total:
		l.refused.overTotal++
		l.allRefused.overTotal++
	case l.perAddress > 0 && l.byAddress[key] >= l.perAddress && !l.isExempt(addr):
		l.refused.overAddress++
		l.allRefused.overAddress++
	default:
		l.open++
		l.byAddress[key]++
		return sync.OnceFunc(func() { l.leave(key) }), true
	}
	l.refused.last = addr
	if !l.logging {
		l.logRefusals()
	}
	return nil, false
}

func (l *Limits) leave(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open--
	if l.byAddress[key]--; l.byAddress[key] == 0 {
		delete(l.byAddress, key)
	}
}

// isExempt requires mu.
func (l *Limits) isExempt(addr netip.Addr) bool {
	return addr.IsLoopback() || slices.ContainsFunc(l.exempt, func(network netip.Prefix) bool { return network.Contains(addr) })
}

// logRefusals requires mu. It logs the refusals since the last line, if there are any,
// and looks again after refusalLogInterval.
func (l *Limits) logRefusals() {
	refused := l.refused
	l.refused = refusals{}
	l.logging = refused != refusals{}
	if !l.logging {
		return
	}
	slog.Warn("web connections refused", "service", l.service, "count", refused.overTotal+refused.overAddress,
		"over-total", refused.overTotal, "over-address", refused.overAddress, "addr", refused.last)
	time.AfterFunc(refusalLogInterval, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.logRefusals()
	})
}
