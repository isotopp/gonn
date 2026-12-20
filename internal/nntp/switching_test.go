package nntp_test

import (
	"bufio"
	"bytes"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"gonn/internal/loginguard"
	"gonn/internal/nntp"
	"gonn/internal/site"
)

// The service that switches modes (ADR 0001 of the one-nntp-listener
// epic): every session starts in transit mode, and MODE READER switches it
// to reader mode.

// transitServices and readerServices are the services a transit and a
// reader test runs against: the fixed role, and the switching service in
// that mode.
var (
	transitServices = []nntp.Role{nntp.TransitRole, nntp.SwitchingRole}
	readerServices  = []nntp.Role{nntp.ReaderRole, nntp.SwitchingRole}
)

// eachService runs test once for each of the services.
func eachService(t *testing.T, roles []nntp.Role, test func(t *testing.T, role nntp.Role)) {
	for _, role := range roles {
		t.Run(string(role), func(t *testing.T) { test(t, role) })
	}
}

// switched is a session of the switching service in reader mode, on an
// implicit TLS listener or before TLS.
func (s *testSite) switched(implicit bool) *client {
	s.t.Helper()
	c := s.dial(implicit)
	c.exchange("MODE READER", "201 Reader mode, posting prohibited")
	return c
}

// dialRefused starts a session that the service refuses with the reason,
// and checks that it closes.
func (s *testSite) dialRefused(reason string) {
	s.t.Helper()
	server, conn := net.Pipe()
	s.t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(sessionWait)); err != nil {
		s.t.Fatal(err)
	}
	s.service.Serve(server, false)
	c := &client{t: s.t, raw: conn, conn: conn, r: bufio.NewReader(conn)}
	c.expectLine("400 " + reason)
	c.expectClosed()
}

// dialAddress connects to a listener of the service and reads the
// greeting.
func (s *testSite) dialAddress(address string) *client {
	s.t.Helper()
	conn, err := net.DialTimeout("tcp", address, sessionWait)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(sessionWait)); err != nil {
		s.t.Fatal(err)
	}
	c := &client{t: s.t, raw: conn, conn: conn, r: bufio.NewReader(conn)}
	c.greeting = c.expect(201)
	return c
}

// captureLog sends the default logger's lines to the returned buffer, without
// their time, until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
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
	return &buf
}

// The greeting names no service: the mode is chosen after it (US-02).
func TestSwitchingGreeting(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	for _, implicit := range []bool{false, true} {
		if c := s.dial(implicit); c.greeting != "201 gonn ready" {
			t.Fatalf("greeting %q", c.greeting)
		}
	}
}

// MODE READER before login switches to reader mode, before TLS, on
// implicit TLS and after a successful STARTTLS, which does not advertise
// it (US-03).
func TestMODEREADERSwitchesBeforeLogin(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	for name, dial := range map[string]func() *client{
		"before TLS":     func() *client { return s.dial(false) },
		"implicit TLS":   func() *client { return s.dial(true) },
		"after STARTTLS": func() *client { c := s.dial(false); c.startTLS(); return c },
	} {
		t.Run(name, func(t *testing.T) {
			c := dial()
			c.exchange("mode  reader ", "201 Reader mode, posting prohibited")
			if !c.encrypted() {
				c.do("AUTHINFO USER "+readerUser, 483)
				c.startTLS()
			}
			c.login(readerUser, readerSecret, 281)
			c.do("GROUP "+carriedGroup, 211)
		})
	}
}

// encrypted reports whether the client's session runs over TLS.
func (c *client) encrypted() bool { return c.conn != c.raw }

// While reader mode is off, MODE READER answers as transit does today, in
// every state, and closes (RFC 3977 §5.3.2).
func TestMODEREADERWhileReaderModeIsOff(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	s.service.SetReaderMode(false)
	for state, name := range sessionStates {
		t.Run(name, func(t *testing.T) {
			c := s.session(nntp.TransitRole, state)
			c.exchange("MODE READER", "502 Transit service only")
			c.expectClosed()
		})
	}
}

// The mode decides which accounts a login is checked against, so MODE
// READER after a peer login is refused and closes (RFC 4643 §2.2).
func TestMODEREADERAfterPeerLogin(t *testing.T) {
	c := newTestSite(t, nntp.SwitchingRole, siteOptions{}).feed()
	c.exchange("MODE READER", "502 Already logged in as a peer")
	c.expectClosed()
}

// A second MODE READER answers as the reader service does today, and
// changes nothing.
func TestMODEREADERInReaderMode(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	c := s.switched(false)
	c.exchange("MODE READER", "201 Reader mode, posting prohibited")
	c.do("MODE STREAM", 483)
	c.startTLS()
	c.exchange("MODE READER", "201 Reader mode, posting prohibited")
	c.login(readerUser, readerSecret, 281)
	c.exchange("MODE READER", "200 Reader mode, posting permitted")
	c.do("IHAVE <id@example.net>", 500)
}

// A pending AUTHINFO USER is forgotten at the switch.
func TestMODEREADERForgetsAPendingUser(t *testing.T) {
	c := newTestSite(t, nntp.SwitchingRole, siteOptions{}).dial(true)
	c.do("AUTHINFO USER "+readerUser, 381)
	c.do("MODE READER", 201)
	c.do("AUTHINFO PASS "+readerSecret, 482)
}

// A failed peer login does not prevent the switch, and still counts for
// the address.
func TestMODEREADERAfterAFailedPeerLogin(t *testing.T) {
	failures := loginguard.New(loginguard.Options{DelayAfter: 1000, LockoutAfter: 2}, nil, nil)
	c := newTestSite(t, nntp.SwitchingRole, siteOptions{failures: failures}).dial(true)
	c.login(feedUser, "wrong", 481)
	c.do("MODE READER", 201)
	c.login(readerUser, "wrong", 481)
	// Two failures of the address lock it out.
	c.login(readerUser, readerSecret, 481)
	c.expectClosed()
}

// Logins are checked against the accounts of the session's mode.
func TestLoginsFollowTheMode(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	s.dial(true).login(readerUser, readerSecret, 481)
	s.switched(true).login(feedUser, feedSecret, 481)
}

// In reader mode, every command but CAPABILITIES, HELP, QUIT, STARTTLS and
// MODE READER needs TLS, as on the reader service.
func TestReaderModeNeedsTLS(t *testing.T) {
	c := newTestSite(t, nntp.SwitchingRole, siteOptions{}).switched(false)
	for _, command := range []string{"AUTHINFO USER " + readerUser, "GROUP " + carriedGroup, "LIST", "POST", "ARTICLE 1", "MODE STREAM", "UNKNOWN"} {
		c.do(command, 483)
	}
	c.capabilities()
	c.do("HELP", 100)
	c.block()
	c.do("MODE READER", 201)
	c.do("QUIT", 205)
}

// CAPABILITIES in each state of both modes, on both transports, with reader
// mode on and off (US-02 and US-03).
func TestSwitchingCapabilities(t *testing.T) {
	readerList := []string{"READER", "HDR", "NEWNEWS", "OVER", "LIST ACTIVE ACTIVE.TIMES COUNTS NEWSGROUPS HEADERS OVERVIEW.FMT MODERATORS MOTD"}
	beforeLogin := append([]string{"AUTHINFO USER"}, readerList...)
	type step func(c *client)
	var (
		startTLS    step = (*client).startTLS
		modeReader  step = func(c *client) { c.do("MODE READER", 201) }
		peerLogin   step = func(c *client) { c.login(feedUser, feedSecret, 281) }
		readerLogin step = func(c *client) { c.login(readerUser, readerSecret, 281) }
		failedLogin step = func(c *client) { c.login(feedUser, "wrong", 481) }
	)
	// Two sites, by whether reader mode is off, keep the test fast.
	sites := map[bool]*testSite{false: newTestSite(t, nntp.SwitchingRole, siteOptions{}), true: newTestSite(t, nntp.SwitchingRole, siteOptions{})}
	sites[true].service.SetReaderMode(false)
	for _, test := range []struct {
		name     string
		implicit bool
		off      bool // Reader mode is off.
		steps    []step
		want     []string
	}{
		{"transit before TLS", false, false, nil, []string{"STARTTLS", "MODE-READER"}},
		{"transit after STARTTLS", false, false, []step{startTLS}, []string{"AUTHINFO USER"}},
		{"transit on implicit TLS", true, false, nil, []string{"AUTHINFO USER", "MODE-READER"}},
		{"transit after a failed login", true, false, []step{failedLogin}, []string{"AUTHINFO USER", "MODE-READER"}},
		{"transit after login", true, false, []step{peerLogin}, []string{"IHAVE", "STREAMING"}},
		{"transit after STARTTLS and login", false, false, []step{startTLS, peerLogin}, []string{"IHAVE", "STREAMING"}},
		{"reader off, before TLS", false, true, nil, []string{"STARTTLS"}},
		{"reader off, after STARTTLS", false, true, []step{startTLS}, []string{"AUTHINFO USER"}},
		{"reader off, on implicit TLS", true, true, nil, []string{"AUTHINFO USER"}},
		{"reader off, after login", true, true, []step{peerLogin}, []string{"IHAVE", "STREAMING"}},
		{"reader before TLS", false, false, []step{modeReader}, []string{"STARTTLS", "READER"}},
		{"reader after STARTTLS", false, false, []step{modeReader, startTLS}, beforeLogin},
		{"reader after STARTTLS first", false, false, []step{startTLS, modeReader}, beforeLogin},
		{"reader on implicit TLS", true, false, []step{modeReader}, beforeLogin},
		{"reader after login", true, false, []step{modeReader, readerLogin}, append(slices.Clone(readerList), "POST")},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := sites[test.off].dial(test.implicit)
			for _, step := range test.steps {
				step(c)
			}
			if got := c.capabilities(); !slices.Equal(got, append([]string{"VERSION 2"}, test.want...)) {
				t.Fatalf("capabilities %q, want VERSION 2 and %q", got, test.want)
			}
		})
	}
}

// Turning reader mode off ends the reader-mode sessions, logged in or
// not, and keeps the transit sessions. MODE READER then answers 502, until
// reader mode is on again.
func TestTurningReaderModeOffEndsReaderSessions(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	feed, waiting := s.feed(), s.dial(true)
	reader, switched := s.reader(), s.switched(false)
	s.service.SetReaderMode(false)
	reader.expectClosed()
	switched.expectClosed()
	feed.do("MODE STREAM", 203)
	waiting.login(feedUser, feedSecret, 281)
	c := s.dial(true)
	c.exchange("MODE READER", "502 Transit service only")
	c.expectClosed()
	s.service.SetReaderMode(true)
	s.reader().do("GROUP "+carriedGroup, 211)
}

// When a listener closes, its reader-mode sessions end, and its transit
// sessions keep running.
func TestClosingAListenerEndsItsReaderSessions(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{})
	change, err := s.service.Prepare(site.NNTPSettings{Enabled: true, StartTLS: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	change.Commit()
	address := s.service.Address(nntp.StartTLS)
	transit, reader := s.dialAddress(address), s.dialAddress(address)
	if transit.greeting != "201 gonn ready" {
		t.Fatalf("greeting %q", transit.greeting)
	}
	reader.do("MODE READER", 201)
	if change, err = s.service.Prepare(site.NNTPSettings{}); err != nil {
		t.Fatal(err)
	}
	change.Commit()
	reader.expectClosed()
	transit.startTLS()
	transit.login(feedUser, feedSecret, 281)
}

// Both modes take from one session pool: with a limit of 2 and one logged-in
// session of each, a third connection is refused (US-04).
func TestModesShareTheSessionLimit(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{sessionLimit: 2})
	s.feed()
	s.reader()
	s.dialRefused("Too many connections")
}

// Both modes count against one per-address limit of sessions that have not
// logged in.
func TestModesShareTheLoginLimitPerAddress(t *testing.T) {
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{loginsPerAddress: 2})
	s.dial(true)
	s.switched(true)
	s.dialRefused("Too many sessions waiting for login from your address")
}

// login failed names the session's mode, and a refused connection the
// service, which has no mode yet (US-04).
func TestLogLinesNameTheMode(t *testing.T) {
	buf := captureLog(t)
	s := newTestSite(t, nntp.SwitchingRole, siteOptions{loginsPerAddress: 1})
	c := s.dial(true)
	c.login(readerUser, readerSecret, 481)
	c.do("MODE READER", 201)
	c.login(feedUser, feedSecret, 481)
	s.dialRefused("Too many sessions waiting for login from your address")
	var lines []string
	for line := range strings.Lines(buf.String()) {
		lines = append(lines, strings.TrimSuffix(line, "\n"))
	}
	want := []string{
		`level=WARN msg="login failed" service=transit user=` + readerUser + ` addr="invalid IP"`,
		`level=WARN msg="login failed" service=reader user=` + feedUser + ` addr="invalid IP"`,
		`level=INFO msg="connection refused" service=nntp addr="invalid IP" reason="Too many sessions waiting for login from your address"`,
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("log:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}
