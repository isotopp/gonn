package nntp

import (
	"bytes"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

// Refused connections are logged at INFO with the address, at most once per
// address per minute (US-04 of the protocol-conformance epic).
func TestRefusalLogIsLimitedToOneLinePerAddressPerMinute(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	log := newRefusalLog(TransitRole, func() time.Time { return now })
	a := &net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 1}
	aOtherPort := &net.TCPAddr{IP: net.ParseIP("::ffff:192.0.2.7"), Port: 2}
	b := &net.TCPAddr{IP: net.ParseIP("2001:db8::1"), Port: 3}

	log.refused(a, refusedSessions)
	log.refused(aOtherPort, refusedWaiting) // Same address, another port.
	log.refused(b, refusedSessions)
	now = now.Add(time.Minute - time.Nanosecond)
	log.refused(a, refusedSessions)
	now = now.Add(time.Nanosecond)
	log.refused(a, refusedWaitingFromAddr)
	log.refused(b, refusedSessions)

	want := strings.Join([]string{
		`level=INFO msg="connection refused" service=transit addr=192.0.2.7 reason="Too many connections"`,
		`level=INFO msg="connection refused" service=transit addr=2001:db8::1 reason="Too many connections"`,
		`level=INFO msg="connection refused" service=transit addr=192.0.2.7 reason="Too many sessions waiting for login from your address"`,
		`level=INFO msg="connection refused" service=transit addr=2001:db8::1 reason="Too many connections"`,
	}, "\n") + "\n"
	if buf.String() != want {
		t.Fatalf("log:\n%s\nwant:\n%s", buf.String(), want)
	}
}

// The log remembers a bounded number of addresses. Once that many were
// logged within the minute, refusals from new addresses are not logged
// until entries expire.
func TestRefusalLogRemembersABoundedNumberOfAddresses(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	log := newRefusalLog(ReaderRole, func() time.Time { return now })
	addr := func(i int) net.Addr {
		return &net.TCPAddr{IP: net.IPv4(10, byte(i>>16), byte(i>>8), byte(i)), Port: 1}
	}
	for i := range maxRefusalLogAddresses + 10 {
		log.refused(addr(i), refusedSessions)
	}
	if got := strings.Count(buf.String(), "\n"); got != maxRefusalLogAddresses {
		t.Fatalf("%d lines for %d addresses; want %d", got, maxRefusalLogAddresses+10, maxRefusalLogAddresses)
	}
	if len(log.last) != maxRefusalLogAddresses {
		t.Fatalf("remembers %d addresses; want %d", len(log.last), maxRefusalLogAddresses)
	}

	// A minute later the old entries go and new addresses are logged.
	now = now.Add(time.Minute)
	buf.Reset()
	log.refused(addr(maxRefusalLogAddresses+20), refusedSessions)
	if got := strings.Count(buf.String(), "\n"); got != 1 {
		t.Fatalf("%d lines after the minute; want 1", got)
	}
	if len(log.last) != 1 {
		t.Fatalf("remembers %d addresses after the minute; want 1", len(log.last))
	}
}
