package outbound

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peers"
)

// The same failure is logged once an hour, another one after a minute, and
// any failure at once after the operator changed the agreement. The local
// port in a network error does not make it another failure. The first
// connection that works after a logged failure is logged.
func TestConnectionLogLimitsRepeatedFailures(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	var log connectionLog
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	peer := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "down.example:563", Password: "secret"}}
	changed := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "down.example:563", Password: "other-secret"}}
	reset := func(port int) error {
		return &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: port}, Err: syscall.ECONNRESET}
	}
	refused := errors.New("downstream authentication rejected (status 481)")

	for _, step := range []struct {
		name  string
		after time.Duration // since start
		peer  peers.Peer
		err   error // nil: the connection works
		want  string
	}{
		{"works from the start", 0, peer, nil, ""},
		{"first failure", 0, peer, reset(50001), "level=WARN msg=\"outbound connection failed\" peer=down address=down.example:563"},
		{"same failure, another port", 2 * time.Minute, peer, reset(50002), ""},
		{"another failure", 3 * time.Minute, peer, refused, "status 481"},
		{"back within the minute", 3*time.Minute + 59*time.Second, peer, reset(50003), ""},
		{"same failure within the hour", 62 * time.Minute, peer, refused, ""},
		{"same failure after an hour", 63 * time.Minute, peer, refused, "status 481"},
		{"agreement changed", 63*time.Minute + time.Second, changed, refused, "status 481"},
		{"works again", 64 * time.Minute, changed, nil, "level=INFO msg=\"outbound connection restored\" peer=down address=down.example:563"},
		{"still works", 65 * time.Minute, changed, nil, ""},
		{"fails anew", 65 * time.Minute, changed, refused, "status 481"},
	} {
		buf.Reset()
		if step.err == nil {
			log.succeeded(step.peer, start.Add(step.after))
		} else {
			log.failed(step.peer, counters.StepLogin, step.err, start.Add(step.after))
		}
		got := buf.String()
		if !strings.Contains(got, step.want) || step.want == "" && got != "" {
			t.Errorf("%s: logged %q, want %q", step.name, got, step.want)
		}
		if strings.Contains(got, "secret") {
			t.Errorf("%s: logged the password: %q", step.name, got)
		}
	}
}

// A session that fails like one before is logged once an hour, also when the peer has
// recovered meanwhile. The recovery is logged when no session has failed for a while.
func TestConnectionLogRemembersSessionFailures(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	var log connectionLog
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	peer := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "down.example:563"}}
	changed := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "down.example:563", Password: "secret"}}
	closed, hung, refused := errors.New("closed"), errors.New("hung"), errors.New("refused")
	const (
		works = iota
		fails
		breaks // After it had worked.
		noConnection
		warning  = "level=WARN msg=\"outbound session failed\" peer=down address=down.example:563 step=session error="
		restored = "level=INFO msg=\"outbound connection restored\" peer=down address=down.example:563"
	)
	for _, step := range []struct {
		name  string
		after time.Duration // since start
		peer  peers.Peer
		event int
		err   error
		want  string
	}{
		{"first failure", 0, peer, fails, closed, warning + "closed"},
		{"answers in between", 2 * time.Second, peer, works, nil, ""},
		{"same failure", 4 * time.Second, peer, fails, closed, ""},
		{"no connection after it", 2 * time.Minute, peer, noConnection, refused, "refused"},
		{"answers, but a session has just failed", 2*time.Minute + time.Second, peer, fails, closed, ""},
		{"and answers", 2*time.Minute + 30*time.Second, peer, works, nil, ""},
		{"works for a while", 2*time.Minute + 31*time.Second, peer, works, nil, restored},
		{"still works", 3 * time.Minute, peer, works, nil, ""},
		{"same failure after the recovery", 59 * time.Minute, peer, fails, closed, ""},
		{"works again", 59*time.Minute + 50*time.Second, peer, works, nil, ""},
		{"breaks off, the same after an hour", time.Hour, peer, breaks, closed, warning + "closed"},
		{"breaks off for another reason", 100 * time.Minute, peer, breaks, hung, ""},
		{"fails for another reason", 101 * time.Minute, peer, fails, hung, warning + "hung"},
		{"agreement changed", 101*time.Minute + time.Second, changed, fails, hung, warning + "hung"},
	} {
		buf.Reset()
		switch at := start.Add(step.after); step.event {
		case works:
			log.succeeded(step.peer, at)
		case noConnection:
			log.failed(step.peer, counters.StepConnect, step.err, at)
		case fails:
			log.sessionEnded(step.peer, at)
			log.sessionFailed(step.peer, counters.StepSession, step.err, at)
		case breaks:
			log.sessionEnded(step.peer, at)
			log.brokeOff(step.peer, counters.StepSession, step.err, at)
		}
		if got := buf.String(); !strings.Contains(got, step.want) || step.want == "" && got != "" {
			t.Errorf("%s: logged %q, want %q", step.name, got, step.want)
		}
	}
}

// A further connection that is refused while others work has its own message
// and limits. A connection that works ends neither, unless the agreed number
// is open, and is not logged as a recovery.
func TestConnectionLogKeepsAdditionalConnectionsApart(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	var log connectionLog
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	peer := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "down.example:563", Connections: 3}}
	changed := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "down.example:563", Connections: 2}}
	refused := errors.New("downstream greeting refused (status 400)")
	const warning = "level=WARN msg=\"additional outbound connection failed\" peer=down address=down.example:563 open="

	for _, step := range []struct {
		name  string
		after time.Duration // since start
		peer  peers.Peer
		open  int
		works bool
		want  string
	}{
		{"first refusal", 0, peer, 1, false, warning + "1"},
		{"refused again a minute later", time.Minute, peer, 1, false, ""},
		{"another connection works", 2 * time.Minute, peer, 2, true, ""},
		{"the third is refused", 3 * time.Minute, peer, 2, false, ""},
		{"refused for an hour", time.Hour, peer, 2, false, warning + "2"},
		{"agreement changed", time.Hour + time.Second, changed, 1, false, warning + "1"},
		{"all open", time.Hour + 2*time.Second, changed, 2, true, ""},
		{"refused anew", time.Hour + 3*time.Second, changed, 1, false, warning + "1"},
	} {
		buf.Reset()
		if step.works {
			log.opened(step.peer, step.open)
			log.succeeded(step.peer, start.Add(step.after))
		} else {
			log.additionalFailed(step.peer, step.open, counters.StepConnect, refused, start.Add(step.after))
		}
		if got := buf.String(); !strings.Contains(got, step.want) || step.want == "" && got != "" {
			t.Errorf("%s: logged %q, want %q", step.name, got, step.want)
		}
	}
}
