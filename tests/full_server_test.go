package tests

import (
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
			conn, reader := waitingReader(t, s)
			readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
			return func() {
				sendNNTPCommand(t, conn, reader, "STAT <absent@example.net>", 430)
				sendNNTPCommand(t, conn, reader, "QUIT", 205)
			}
		}},
	} {
		implicit := transitTestAddress(t, stats, service.name+" implicit TLS")
		startTLS := transitTestAddress(t, stats, service.name+" STARTTLS")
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
			_, _, greeting := nntpGreeting(t, s.site, startTLS, false)
			return strings.HasPrefix(greeting, "201 "), greeting
		})
	}

	// Four refusals per service from 127.0.0.1 within a minute: one line
	// each.
	for _, service := range []string{"transit", "reader"} {
		want := "service=" + service + " addr=127.0.0.1"
		var got []string
		for _, line := range waitLogLines(t, s.log, "connection refused") {
			if strings.Contains(line, want) {
				got = append(got, line)
			}
		}
		if len(got) != 1 || !strings.Contains(got[0], "INFO") || !strings.Contains(got[0], `reason="Too many connections"`) {
			t.Fatalf("refusal log lines for %s: %q; want one INFO line with the reason", service, got)
		}
	}
}
