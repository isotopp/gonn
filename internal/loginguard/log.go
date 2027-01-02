package loginguard

import (
	"log/slog"
	"net/netip"

	"github.com/isotopp/gonn/internal/logtext"
)

// maxLoggedName is the most of a login name a failure line shows.
const maxLoggedName = 64

// LogFailure logs a failed login, one line for each, so an operator's
// fail2ban can act on it:
//
//	WARN login failed service=<service> user=<name> addr=<ip>
//
// The name is cut to 64 bytes, at a rune boundary, and is quoted when it
// holds a blank, a quote, an equals sign or a control character, so a name
// with a line break cannot forge a log line.
func LogFailure(service, name string, addr netip.Addr) {
	slog.Warn("login failed", "service", service, "user", logtext.Cut(name, maxLoggedName), "addr", addr.Unmap().String())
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
