package tests

import (
	"bufio"
	"net"
	"strings"
	"testing"
)

// A full server says so before closing (US-04 of the protocol-conformance
// epic, RFC 3977 section 5.1): a connection beyond concurrency.max-sessions
// gets "400 Too many connections" and is closed at once, after the TLS
// handshake on an implicit TLS listener. The refused connection holds no
// session slot, and refusals are logged at most once per address per
// minute.

func TestFullServerGreetsWith400OnEveryListener(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MAX_SESSIONS", "1")
	s := newSyncRoundSite(t)
	const full = "Too many connections"
	stats := s.control("stats")
	// Peers and readers share the listeners and the session limit.
	implicit := transitTestAddress(t, stats, "NNTP implicit TLS")
	startTLS := transitTestAddress(t, stats, "NNTP STARTTLS")

	for _, service := range []struct {
		name  string
		login func(t *testing.T) func()
	}{
		{"transit", func(t *testing.T) func() {
			conn, reader := dialIHAVEPeer(t, s.binary, s.site)
			return func() {
				sendNNTPCommand(t, conn, reader, "STAT <absent@example.net>", 430)
				sendNNTPCommand(t, conn, reader, "QUIT", 205)
			}
		}},
		{"reader", func(t *testing.T) func() {
			// The probe that found the peer's slot free may hold it a
			// moment longer.
			var conn net.Conn
			var reader *bufio.Reader
			waitUntil(t, "a session for the reader", func() (bool, any) {
				c, r, greeting := nntpGreeting(t, s.site, implicit, true)
				conn, reader = c, r
				return strings.HasPrefix(greeting, "201 "), greeting
			})
			sendNNTPCommand(t, conn, reader, "MODE READER", 201)
			readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
			return func() {
				sendNNTPCommand(t, conn, reader, "STAT <absent@example.net>", 430)
				sendNNTPCommand(t, conn, reader, "QUIT", 205)
			}
		}},
	} {
		finish := service.login(t)

		// Each refusal is greeted, and refusing does not take the slot of
		// the first session, which still works.
		for range 2 {
			expectRefused(t, s.site, implicit, true, full)
			expectRefused(t, s.site, startTLS, false, full)
		}
		finish()

		// Once the first session ends, its slot is free again; refused
		// connections did not keep it.
		waitUntil(t, service.name+" slot free", func() (bool, any) {
			conn, _, greeting := nntpGreeting(t, s.site, startTLS, false)
			_ = conn.Close()
			return strings.HasPrefix(greeting, "201 "), greeting
		})
	}

	// Eight refusals from 127.0.0.1 within a minute, before any mode:
	// one line.
	var got []string
	for _, line := range waitLogLines(t, s.log, "connection refused") {
		if strings.Contains(line, "addr=127.0.0.1") {
			got = append(got, line)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], "INFO") || !strings.Contains(got[0], "service=nntp") || !strings.Contains(got[0], `reason="Too many connections"`) {
		t.Fatalf("refusal log lines: %q; want one INFO line with service=nntp and the reason", got)
	}
}
