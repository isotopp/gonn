package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A login takes as long whether or not the name exists (US-01 of the
// security-review epic). On transit and reader, a login with an unknown
// name, a disabled name or a wrong password costs exactly one password
// hash, counted through the gonnfaults hash log line, and gets the same
// reply. The management API's logins are tested in internal/management
// (TestAnUnknownNameGetsTheReplyOfAWrongSecret).

// loginCase is one failing login: a name and a secret.
type loginCase struct {
	label, name, secret string
}

// expectOneHashAndSameReply runs each failing login through login, which
// returns its reply. It checks that each login costs exactly one hash and
// that every reply equals the first.
func expectOneHashAndSameReply(t *testing.T, s *syncRoundSite, cases []loginCase, login func(name, secret string) string) {
	t.Helper()
	var first string
	for i, c := range cases {
		before := s.log.count(hashStarted)
		reply := login(c.name, c.secret)
		waitHashes(t, s, before+1)
		if got := s.log.count(hashStarted) - before; got != 1 {
			t.Errorf("%s: %d password hashes; want 1", c.label, got)
		}
		if i == 0 {
			first = reply
			continue
		}
		if reply != first {
			t.Errorf("%s: reply\n%s\nwant the same reply as %s:\n%s", c.label, reply, cases[0].label, first)
		}
	}
}

// nntpFailedLogin connects to an implicit TLS listener, switches to reader
// mode with readerMode, logs in with name and secret, and returns the reply
// to AUTHINFO PASS.
func nntpFailedLogin(t *testing.T, s *syncRoundSite, address string, readerMode bool, name, secret string) string {
	t.Helper()
	conn, reader, greeting := nntpGreeting(t, s.site, address, true)
	defer conn.Close()
	if !strings.HasPrefix(greeting, "200 ") && !strings.HasPrefix(greeting, "201 ") {
		t.Fatalf("greeting %q; want 200 or 201", greeting)
	}
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		t.Fatal(err)
	}
	if readerMode {
		sendNNTPCommand(t, conn, reader, "MODE READER", 201)
	}
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER "+name, 381)
	if _, err := fmt.Fprintf(conn, "AUTHINFO PASS %s\r\n", secret); err != nil {
		t.Fatal(err)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("no reply to AUTHINFO PASS for %q: %q, %v", name, line, err)
	}
	return line
}

// addDisabledReader adds the reader account disabled-fixture, with the
// password fixture-reader, and disables it.
func addDisabledReader(t *testing.T, s *syncRoundSite) {
	t.Helper()
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.control("reader", "add", "disabled-fixture", "--password-file", secret)
	s.control("reader", "disable", "disabled-fixture")
}

func TestReaderLoginsCostOneHashWhetherOrNotTheNameExists(t *testing.T) {
	t.Parallel()
	s := newLoginFaultSite(t)
	addDisabledReader(t, s)
	address := s.readerAddress("implicit TLS")
	expectOneHashAndSameReply(t, s, []loginCase{
		{"wrong password", "reader-fixture", "wrong-password"},
		{"unknown name", "no-such-reader", "wrong-password"},
		// The disabled account's own password must not show it exists.
		{"disabled name", "disabled-fixture", "fixture-reader"},
		{"peer name", "feed-login", "fixture-secret"},
	}, func(name, secret string) string {
		return nntpFailedLogin(t, s, address, true, name, secret)
	})
}

// Transit has no disabled peer login: a paused inbound feed is refused only
// after a right password. A reader's name is unknown on transit.
func TestTransitLoginsCostOneHashWhetherOrNotTheNameExists(t *testing.T) {
	t.Parallel()
	s := newLoginFaultSite(t)
	address := transitTestAddress(t, s.control("stats"), "NNTP implicit TLS")
	expectOneHashAndSameReply(t, s, []loginCase{
		{"wrong password", "feed-login", "wrong-password"},
		{"unknown name", "no-such-peer", "wrong-password"},
		{"reader name", "reader-fixture", "fixture-reader"},
	}, func(name, secret string) string {
		return nntpFailedLogin(t, s, address, false, name, secret)
	})
}
