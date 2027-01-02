package loginguard

import (
	"log/slog"
	"net"
	"net/netip"

	"github.com/isotopp/gonn/internal/logtext"
)

// maxLoggedName is the most of a login name a failure line shows.
const maxLoggedName = 64

// LogFailure logs a failed login, one line for each, so an operator's
// fail2ban can act on it:
//
//	WARN login failed service=<service> user=<name> addr=<ip>:<port>
//
// The address is the client's, and the port is the one of gonn that it connected
// to, which tells the listeners apart. Without a port, port is 0 and left out. An
// IPv6 address before a port is in brackets.
//
// The name is cut to 64 bytes, at a rune boundary, and is quoted when it
// holds a blank, a quote, an equals sign or a control character, so a name
// with a line break cannot forge a log line.
func LogFailure(service, name string, addr netip.Addr, port uint16) {
	from := addr.Unmap().String()
	if addr.IsValid() && port != 0 {
		from = netip.AddrPortFrom(addr.Unmap(), port).String()
	}
	slog.Warn("login failed", "service", service, "user", logtext.Cut(name, maxLoggedName), "addr", from)
}

// Port is the port of a listener's address, or 0 if it has none.
func Port(listener net.Addr) uint16 {
	if addr, ok := listener.(*net.TCPAddr); ok {
		return addr.AddrPort().Port()
	}
	return 0
}

// LogSuccess logs a login to an account that can change or see the site:
//
//	INFO login succeeded service=<service> user=<name> access=<access> addr=<ip>
//
// The name is that of an account, so it needs no care as in LogFailure.
func LogSuccess(service, name, access string, addr netip.Addr) {
	slog.Info("login succeeded", "service", service, "user", name, "access", access, "addr", addr.Unmap().String())
}

// LogEvent logs the start or end of an address lockout, or how many attempts it
// refused. A daemon passes it to New as the report function.
func LogEvent(ev Event) {
	if ev.Refused > 0 {
		slog.Warn("login lockout refused attempts", "addr", ev.Address, "count", ev.Refused)
		return
	}
	if ev.Locked {
		slog.Warn("login lockout started", "addr", ev.Address, "until", ev.Until)
		return
	}
	slog.Info("login lockout ended", "addr", ev.Address)
}

// Options returns the thresholds the counter uses, with the defaults New
// filled in.
func (c *Counter) Options() Options { return c.opts }
