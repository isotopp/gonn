package tests

import (
	"bufio"
	"net"
	"strings"
	"testing"
)

// Sessions that have not logged in may use at most half of
// GONN_MAX_SESSIONS on a service, and GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS
// from one address (US-02 of the security-review epic). A refused
// connection gets a 400 greeting with the reason.

func TestSessionsThatHaveNotLoggedInAreLimitedPerAddress(t *testing.T) {
	t.Parallel()
	probe, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback: %v", err)
	}
	_ = probe.Close()
	setDaemonEnv(t, "GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS", "3")
	s := newSyncRoundSite(t)
	if n := len(waitLogLines(t, s.log, "max-login-sessions-per-address=3")); n != 1 {
		t.Fatalf("the runtime settings line does not show the per-address limit:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	// The reader's implicit TLS listener is on 127.0.0.1 and its STARTTLS
	// listener on ::1, so one service has two source addresses.
	s.control("operator", "config", "set", "reader.starttls", "[::1]:0")
	s.control("reload")
	implicit, startTLS := s.readerAddress("implicit TLS"), s.readerAddress("STARTTLS")

	first, firstReader := waitingReader(t, s)
	waitingReader(t, s)
	waitingReader(t, s)
	const perAddress = "Too many sessions waiting for login from your address"
	expectRefused(t, s.site, implicit, true, perAddress)

	// Another address still connects, and the limit is per service.
	if _, _, greeting := nntpGreeting(t, s.site, startTLS, false); !strings.HasPrefix(greeting, "201 ") {
		t.Fatalf("greeting from another address %q; want 201", greeting)
	}
	feed, _ := dialIHAVEPeer(t, s.binary, s.site)
	_ = feed.Close()

	// A session that logs in frees its place.
	readerFixtureAuth(t, first, firstReader, "reader-fixture", "fixture-reader", 281)
	waitingReader(t, s)
	expectRefused(t, s.site, implicit, true, perAddress)
}

func TestSessionsThatHaveNotLoggedInUseAtMostHalfTheSessions(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MAX_SESSIONS", "4")
	s := newSyncRoundSite(t)
	implicit, startTLS := s.readerAddress("implicit TLS"), s.readerAddress("STARTTLS")
	const half, full = "Too many sessions waiting for login", "Too many sessions"
	login := func(conn net.Conn, reader *bufio.Reader) {
		t.Helper()
		readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
	}

	a, aReader := waitingReader(t, s)
	waitingReader(t, s) // b waits for good.
	expectRefused(t, s.site, implicit, true, half)
	expectRefused(t, s.site, startTLS, false, half)

	// Sessions that log in are admitted up to the full limit.
	login(a, aReader)
	c, cReader := waitingReader(t, s)
	expectRefused(t, s.site, implicit, true, half)
	login(c, cReader)
	d, dReader := waitingReader(t, s)
	login(d, dReader)
	expectRefused(t, s.site, implicit, true, full)
	expectRefused(t, s.site, startTLS, false, full)
}
