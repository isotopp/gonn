package tests

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Repeated failed logins are slowed, then shut out, and every failure is
// logged (US-03 of the security-review epic). Transit, reader and
// management share one count per source address and per login name. The
// tests run with short GONN_LOGIN_* settings: attempts wait after 2
// failures, 1 s and then 2 s at most, and 5 failures lock the address out
// for a few seconds.

const (
	loginFailed       = "WARN login failed "
	loginLockoutStart = "login lockout started"
	loginLockoutEnd   = "login lockout ended"
)

// loginThrottleLockout is how long the tests lock an address out. A race
// build hashes slowly, so it gets longer.
func loginThrottleLockout() time.Duration { return daemonWait(5 * time.Second) }

// setLoginThrottleSettings sets the short GONN_LOGIN_* settings of these
// tests.
func setLoginThrottleSettings(t *testing.T) {
	t.Helper()
	setDaemonEnv(t, "GONN_LOGIN_WINDOW", "1m")
	setDaemonEnv(t, "GONN_LOGIN_DELAY_AFTER", "2")
	setDaemonEnv(t, "GONN_LOGIN_MAX_DELAY", "2s")
	setDaemonEnv(t, "GONN_LOGIN_LOCKOUT_AFTER", "5")
	setDaemonEnv(t, "GONN_LOGIN_LOCKOUT", loginThrottleLockout().String())
}

// skipWithoutIPv6Loopback skips a test that needs a second source address.
func skipWithoutIPv6Loopback(t *testing.T) {
	t.Helper()
	probe, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback: %v", err)
	}
	_ = probe.Close()
}

// loginAttempt is the outcome of one login: the reply, how long gonn took
// to answer it, and where to count the password hashes it cost.
type loginAttempt struct {
	reply string
	took  time.Duration
	// retryAfter is the Retry-After header of a management reply.
	retryAfter string
	// log is the daemon's log, which had hashesBefore hash lines when
	// the login started.
	log          *daemonLog
	hashesBefore int
}

// hashes returns the password hashes the login cost, after waiting for
// want of them: a hash's log line can arrive after the login's reply.
func (a loginAttempt) hashes(t *testing.T, want int) int {
	t.Helper()
	if want > 0 {
		waitLogged(t, a.log, hashStarted, a.hashesBefore+want)
	}
	return a.log.count(hashStarted) - a.hashesBefore
}

// timedNNTPLogin logs in as a reader with name and secret on an NNTP
// listener, implicit TLS or STARTTLS, after MODE READER, and times the reply
// to AUTHINFO PASS.
func timedNNTPLogin(t *testing.T, s *syncRoundSite, address string, startTLS bool, name, secret string) loginAttempt {
	t.Helper()
	conn, reader := connectReaderFixture(t, s.site, address, startTLS)
	return timedLogin(t, s, conn, reader, name, secret)
}

// timedPeerLogin logs in as a peer, in transit mode, with name and secret
// on the implicit TLS listener at address, and times the reply to AUTHINFO
// PASS.
func timedPeerLogin(t *testing.T, s *syncRoundSite, address, name, secret string) loginAttempt {
	t.Helper()
	conn, reader, greeting := nntpGreeting(t, s.site, address, true)
	if !strings.HasPrefix(greeting, "201 ") {
		t.Fatalf("greeting %q; want 201", greeting)
	}
	return timedLogin(t, s, conn, reader, name, secret)
}

// timedLogin sends name and secret on conn and times the reply to AUTHINFO
// PASS. It closes conn.
func timedLogin(t *testing.T, s *syncRoundSite, conn net.Conn, reader *bufio.Reader, name, secret string) loginAttempt {
	t.Helper()
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		t.Fatal(err)
	}
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER "+name, 381)
	return timeLogin(t, s, func() (string, string) {
		if _, err := fmt.Fprintf(conn, "AUTHINFO PASS %s\r\n", secret); err != nil {
			t.Fatal(err)
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("no reply to AUTHINFO PASS for %q: %q, %v", name, line, err)
		}
		return strings.TrimSuffix(line, "\r\n"), ""
	})
}

// timeLogin times login and counts the hashes it cost. A login that hashes
// starts its hash before it is answered.
func timeLogin(t *testing.T, s *syncRoundSite, login func() (reply, retryAfter string)) loginAttempt {
	t.Helper()
	before := s.log.count(hashStarted)
	started := time.Now()
	reply, retryAfter := login()
	return loginAttempt{reply: reply, took: time.Since(started), retryAfter: retryAfter, log: s.log, hashesBefore: before}
}

// managementClient returns a function that logs in to the management API
// of s with a name and a secret and times the reply.
func managementClient(t *testing.T, s *syncRoundSite) func(name, secret string) loginAttempt {
	t.Helper()
	s.control("config", "set", "web.address", "127.0.0.1:0")
	s.control("config", "set", "web.enabled", "true")
	address := transitTestAddress(t, s.control("stats"), "management HTTPS")
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, s.site), DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: daemonGuard()}
	return func(name, secret string) loginAttempt {
		t.Helper()
		return timeLogin(t, s, func() (string, string) {
			req, err := http.NewRequest(http.MethodGet, "https://"+address+"/peers/api/v1/upstream/subscription", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.SetBasicAuth(name, secret)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			return resp.Status, resp.Header.Get("Retry-After")
		})
	}
}

// expectRejected checks that an attempt was answered with reply after a
// password check, and after at least delay.
func expectRejected(t *testing.T, label string, got loginAttempt, reply string, delay time.Duration) {
	t.Helper()
	if !strings.HasPrefix(got.reply, reply) {
		t.Fatalf("%s: answered %q; want %s", label, got.reply, reply)
	}
	if n := got.hashes(t, 1); n != 1 {
		t.Fatalf("%s: %d password hashes; want 1", label, n)
	}
	if got.took < delay-50*time.Millisecond {
		t.Fatalf("%s: answered after %s; want a delay of %s", label, got.took, delay)
	}
}

// expectRefusedWithoutHash checks that an attempt was answered with reply
// and cost no password hash.
func expectRefusedWithoutHash(t *testing.T, label string, got loginAttempt, reply string) {
	t.Helper()
	if !strings.HasPrefix(got.reply, reply) {
		t.Fatalf("%s: answered %q; want %s", label, got.reply, reply)
	}
	if n := got.hashes(t, 0); n != 0 {
		t.Fatalf("%s: %d password hashes; want none", label, n)
	}
}

// failureLines returns the login failure lines of the log.
func failureLines(s *syncRoundSite) []string {
	var lines []string
	for _, line := range s.log.lines() {
		if strings.HasPrefix(line, loginFailed) {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestRepeatedFailuresFromOneAddressAreDelayedThenLockedOut(t *testing.T) {
	t.Parallel()
	skipWithoutIPv6Loopback(t)
	setLoginThrottleSettings(t)
	s := newLoginFaultSite(t)
	want := fmt.Sprintf("login-window=1m0s login-delay-after=2 login-max-delay=2s login-lockout-after=5 login-lockout=%s",
		loginThrottleLockout())
	if n := len(waitLogLines(t, s.log, want)); n != 1 {
		t.Fatalf("the runtime settings line does not show the login settings %q:\n%s", want, strings.Join(s.log.lines(), "\n"))
	}
	// The STARTTLS listener is on ::1, a second source address. Peers and
	// readers use the implicit TLS one on 127.0.0.1.
	s.control("config", "set", "nntp.starttls", "[::1]:0")
	s.control("reload")
	transit, otherAddress := s.readerAddress("implicit TLS"), s.readerAddress("STARTTLS")
	reader := transit
	management := managementClient(t, s)

	// Each attempt uses a new name, so only the address's count delays it.
	// Transit mode, reader mode and management count together.
	expectRejected(t, "failure 1, transit", timedPeerLogin(t, s, transit, "guess-1", "wrong"), "481 ", 0)
	expectRejected(t, "failure 2, transit", timedPeerLogin(t, s, transit, "guess-2", "wrong"), "481 ", 0)
	expectRejected(t, "failure 3, reader", timedNNTPLogin(t, s, reader, false, "guess-3", "wrong"), "481 ", time.Second)
	expectRejected(t, "failure 4, reader", timedNNTPLogin(t, s, reader, false, "guess-4", "wrong"), "481 ", 2*time.Second)
	expectRejected(t, "failure 5, management", management("guess-5", "wrong"), "401 ", 2*time.Second)
	lockedAt := time.Now()

	// The address is locked out in every mode and on management, even with the right
	// password, without a password check.
	if n := len(waitLogLines(t, s.log, loginLockoutStart+" addr=127.0.0.1")); n != 1 {
		t.Fatalf("%d lockout start lines for 127.0.0.1; want 1:\n%s", n, strings.Join(s.log.lines(), "\n"))
	}
	expectRefusedWithoutHash(t, "locked out, reader", timedNNTPLogin(t, s, reader, false, "reader-fixture", "fixture-reader"), "481 ")
	expectRefusedWithoutHash(t, "locked out, transit", timedPeerLogin(t, s, transit, "feed-login", "fixture-secret"), "481 ")
	locked := management("feed-login", "fixture-secret")
	expectRefusedWithoutHash(t, "locked out, management", locked, "429 ")
	if seconds, err := strconv.Atoi(locked.retryAfter); err != nil || seconds < 1 {
		t.Fatalf("the management lockout reply has Retry-After %q; want a number of seconds", locked.retryAfter)
	}

	// Another address still logs in at once.
	other := timedNNTPLogin(t, s, otherAddress, true, "reader-fixture", "fixture-reader")
	if !strings.HasPrefix(other.reply, "281 ") {
		t.Fatalf("a login from ::1 got %q; want 281", other.reply)
	}

	// The lockout ends after its time, once. A login during the lockout
	// would be refused and counted, so the test waits the lockout out.
	time.Sleep(time.Until(lockedAt.Add(loginThrottleLockout() + 100*time.Millisecond)))
	if got := timedNNTPLogin(t, s, reader, false, "reader-fixture", "fixture-reader"); !strings.HasPrefix(got.reply, "281 ") {
		t.Fatalf("a login after the lockout got %q; want 281", got.reply)
	}
	if n := len(waitLogLines(t, s.log, loginLockoutEnd+" addr=127.0.0.1")); n != 1 {
		t.Fatalf("%d lockout end lines for 127.0.0.1; want 1:\n%s", n, strings.Join(s.log.lines(), "\n"))
	}
	if n := s.log.count(loginLockoutStart); n != 1 {
		t.Fatalf("%d lockout start lines; want 1", n)
	}

	// One line per failure, with the port that was used, and one for the
	// three attempts refused during the lockout.
	if n := len(waitLogLines(t, s.log, "WARN login lockout refused attempts addr=127.0.0.1 count=3")); n != 1 {
		t.Fatalf("%d lines for the refused attempts; want 1:\n%s", n, strings.Join(s.log.lines(), "\n"))
	}
	wantLines := []string{
		loginFailed + "service=transit user=guess-1 addr=" + transit,
		loginFailed + "service=transit user=guess-2 addr=" + transit,
		loginFailed + "service=reader user=guess-3 addr=" + transit,
		loginFailed + "service=reader user=guess-4 addr=" + transit,
		loginFailed + "service=management user=guess-5 addr=" + transitTestAddress(t, s.control("stats"), "management HTTPS"),
	}
	waitLogged(t, s.log, loginFailed, len(wantLines))
	if got := failureLines(s); strings.Join(got, "\n") != strings.Join(wantLines, "\n") {
		t.Fatalf("login failure lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantLines, "\n"))
	}
}

func TestFailuresForOneNameFromSeveralAddressesAreDelayedButNeverRefused(t *testing.T) {
	t.Parallel()
	skipWithoutIPv6Loopback(t)
	setLoginThrottleSettings(t)
	s := newLoginFaultSite(t)
	s.control("config", "set", "nntp.starttls", "[::1]:0")
	s.control("reload")
	addresses := []struct {
		address  string
		startTLS bool
	}{{s.readerAddress("implicit TLS"), false}, {s.readerAddress("STARTTLS"), true}}

	// Six failures for one name, three from each address: neither address
	// reaches the lockout, and the name is never locked out.
	delays := []time.Duration{0, 0, time.Second, 2 * time.Second, 2 * time.Second, 2 * time.Second}
	for i, delay := range delays {
		from := addresses[i%2]
		got := timedNNTPLogin(t, s, from.address, from.startTLS, "reader-fixture", "wrong")
		expectRejected(t, fmt.Sprintf("failure %d", i+1), got, "481 ", delay)
	}
	if n := s.log.count(loginLockoutStart); n != 0 {
		t.Fatalf("%d lockout start lines; want none", n)
	}
	// The right password is delayed too, then accepted, and clears the
	// name's count.
	got := timedNNTPLogin(t, s, addresses[1].address, true, "reader-fixture", "fixture-reader")
	if !strings.HasPrefix(got.reply, "281 ") || got.took < 2*time.Second-50*time.Millisecond {
		t.Fatalf("the right password got %q after %s; want 281 after 2 s", got.reply, got.took)
	}
	// Its hash line can reach the log after the reply; wait for it, so
	// that the next attempt counts only its own.
	got.hashes(t, 1)
	got = timedNNTPLogin(t, s, addresses[1].address, true, "reader-fixture", "wrong")
	expectRejected(t, "after a success", got, "481 ", 0)
	// With the count still there, it would wait the whole two seconds. On a busy
	// machine the check of the password alone can take more than one.
	if got.took >= daemonWait(2*time.Second-50*time.Millisecond) {
		t.Fatalf("a failure after the success waited %s; want no delay", got.took)
	}
	waitLogged(t, s.log, loginFailed, len(delays)+1)
	if n := len(failureLines(s)); n != len(delays)+1 {
		t.Fatalf("%d login failure lines; want %d", n, len(delays)+1)
	}
}

func TestAHostileLoginNameIsLoggedOnOneLine(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	management := managementClient(t, s)
	hostile := "evil\"name\nWARN login failed service=reader user=forged addr=192.0.2.1 " + strings.Repeat("x", 64)
	if got := management(hostile, "wrong"); got.reply != "401 Unauthorized" {
		t.Fatalf("hostile management login got %q; want 401", got.reply)
	}
	conn, reader := connectReaderFixture(t, s.site, s.readerAddress("implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, reader, `quote"and=equals`, "wrong", 481)

	waitLogged(t, s.log, loginFailed, 2)
	lines := failureLines(s)
	if len(lines) != 2 {
		t.Fatalf("login failure lines:\n%s\nwant two", strings.Join(lines, "\n"))
	}
	for _, c := range []struct {
		line, service, name, addr string
	}{
		{lines[0], "management", hostile[:64], transitTestAddress(t, s.control("stats"), "management HTTPS")},
		{lines[1], "reader", `quote"and=equals`, s.readerAddress("implicit TLS")},
	} {
		rest, ok := strings.CutPrefix(c.line, loginFailed+"service="+c.service+" user=")
		quoted, found := strings.CutSuffix(rest, " addr="+c.addr)
		if !ok || !found {
			t.Fatalf("login failure line %q; want service=%s user=<name> addr=%s", c.line, c.service, c.addr)
		}
		name, err := strconv.Unquote(quoted)
		if err != nil || name != c.name {
			t.Fatalf("login failure line %q logs the name %q (%v); want %q quoted", c.line, quoted, err, c.name)
		}
	}
	for _, line := range s.log.lines() {
		if strings.HasPrefix(line, "WARN login failed service=reader user=forged") {
			t.Fatalf("the hostile name forged a log line:\n%s", strings.Join(s.log.lines(), "\n"))
		}
	}
}
