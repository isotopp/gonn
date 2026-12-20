package tests

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A few connections cannot lock out logins (US-02 of the security-review
// epic). A login that finds every hashing slot busy waits for one until
// its login deadline (session_limits_test.go bounds the sessions that have
// not logged in). The hashing slots are held through the gonnfaults hook
// "hash hold", which holds every password hash until the line goes, and
// counted through the hook's log line.

// hashStarted is the gonnfaults log line of each password hash.
const hashStarted = "password hash started"

// nntpLoginDeadline is how long after accept an NNTP session may take to
// log in by default (login.deadline).
const nntpLoginDeadline = 20 * time.Second

// shortLoginWait is the login.deadline and web.login-wait that the
// tests which wait one out set with config set, so they need not wait 20 s.
// Setting it on the running daemon also shows that reload applies it.
const shortLoginWait = 2 * time.Second

// newLoginFaultSite is the sync round site running the gonnfaults build. It
// lifts any fault before the daemon stops, so held hashes do not hold the
// shutdown.
func newLoginFaultSite(t *testing.T) *syncRoundSite {
	t.Helper()
	s := newSyncRoundSiteWith(t, buildFaultsTestBinary(t))
	t.Cleanup(func() { setFaults(t, s.site) })
	return s
}

// waitHashes waits until n password hashes have started in all, and
// returns the count then.
func waitHashes(t *testing.T, s *syncRoundSite, n int) int {
	t.Helper()
	var got int
	waitUntil(t, fmt.Sprintf("%d password hashes", n), func() (bool, any) {
		got = s.log.count(hashStarted)
		return got >= n, fmt.Sprintf("%d started", got)
	})
	return got
}

// readerAddress is the address of the site's NNTP listener with label,
// "implicit TLS" or "STARTTLS", which readers share with peers.
func (s *syncRoundSite) readerAddress(label string) string {
	s.t.Helper()
	return transitTestAddress(s.t, s.control("stats"), "NNTP "+label)
}

// nntpGreeting connects to an implicit TLS listener, or a STARTTLS one in
// plain text, and returns the connection and its greeting line. A refused
// connection is closed after its greeting.
func nntpGreeting(t *testing.T, site, address string, implicit bool) (net.Conn, *bufio.Reader, string) {
	t.Helper()
	conn := dialTransitTest(t, address)
	if implicit {
		secured := tls.Client(conn, transitTestCertificate(t, site))
		if err := secured.Handshake(); err != nil {
			_ = conn.Close()
			t.Fatal(err)
		}
		conn = secured
	}
	t.Cleanup(func() { _ = conn.Close() })
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("no greeting from %s: %q, %v", address, line, err)
	}
	return conn, reader, line
}

// expectRefused checks that a connection gets a 400 greeting with reason
// and is then closed.
func expectRefused(t *testing.T, site, address string, implicit bool, reason string) {
	t.Helper()
	_, reader, greeting := nntpGreeting(t, site, address, implicit)
	if greeting != "400 "+reason+"\r\n" {
		t.Fatalf("greeting %q; want 400 %s", greeting, reason)
	}
	if rest, err := reader.ReadString('\n'); err == nil {
		t.Fatalf("refused connection stayed open and sent %q", rest)
	}
}

// waitingReader connects a reader to the implicit TLS listener, switches
// to reader mode, and does not log in.
func waitingReader(t *testing.T, s *syncRoundSite) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, reader, greeting := nntpGreeting(t, s.site, s.readerAddress("implicit TLS"), true)
	if !strings.HasPrefix(greeting, "201 ") {
		t.Fatalf("greeting %q; want 201", greeting)
	}
	sendNNTPCommand(t, conn, reader, "MODE READER", 201)
	return conn, reader
}

// startReaderLogin connects a reader and sends its login with secret. It
// returns the connection and a channel that gets the reply to AUTHINFO
// PASS, or the read error, once gonn answers.
func startReaderLogin(t *testing.T, s *syncRoundSite, secret string) (net.Conn, <-chan string) {
	t.Helper()
	conn, reader := waitingReader(t, s)
	if err := conn.SetDeadline(time.Now().Add(nntpLoginDeadline + daemonGuard())); err != nil {
		t.Fatal(err)
	}
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER reader-fixture", 381)
	if _, err := fmt.Fprintf(conn, "AUTHINFO PASS %s\r\n", secret); err != nil {
		t.Fatal(err)
	}
	reply := make(chan string, 1)
	go func() {
		line, err := reader.ReadString('\n')
		if err != nil {
			line = "read error: " + err.Error()
		}
		reply <- line
	}()
	return conn, reply
}

// holdHashingSlots holds every password hash and starts four wrong-password
// reader logins, which take the reader's four hashing slots. It returns
// their replies and the hash count once all four are hashing.
func holdHashingSlots(t *testing.T, s *syncRoundSite) ([]<-chan string, int) {
	t.Helper()
	setFaults(t, s.site, "hash hold")
	before := s.log.count(hashStarted)
	var replies []<-chan string
	for range 4 {
		_, reply := startReaderLogin(t, s, "wrong-password")
		replies = append(replies, reply)
	}
	return replies, waitHashes(t, s, before+4)
}

func TestLoginWaitsForAHashingSlot(t *testing.T) {
	t.Parallel()
	s := newLoginFaultSite(t)
	holders, hashing := holdHashingSlots(t, s)

	_, reply := startReaderLogin(t, s, "fixture-reader")
	// Nothing marks a login that is not answered: watch for a while.
	select {
	case line := <-reply:
		t.Fatalf("a login with every hashing slot busy was answered %q", line)
	case <-time.After(daemonWait(time.Second)):
	}
	if got := s.log.count(hashStarted); got != hashing {
		t.Fatalf("%d password hashes started while the slots were held; want %d", got, hashing)
	}

	setFaults(t, s.site)
	for _, holder := range holders {
		if line := awaitLine(t, holder); !strings.HasPrefix(line, "481 ") {
			t.Fatalf("wrong-password login answered %q; want 481", line)
		}
	}
	if line := awaitLine(t, reply); !strings.HasPrefix(line, "281 ") {
		t.Fatalf("the waiting login was answered %q; want 281 once a slot freed", line)
	}
}

func TestLoginWaitingForAHashingSlotGets400AtItsDeadline(t *testing.T) {
	t.Parallel()
	s := newLoginFaultSite(t)
	s.control("config", "set", "login.deadline", shortLoginWait.String())
	holdHashingSlots(t, s)

	connected := time.Now()
	conn, reply := startReaderLogin(t, s, "fixture-reader")
	line := awaitLineWithin(t, reply, shortLoginWait+daemonGuard())
	waited := time.Since(connected)
	if line != "400 Authentication temporarily unavailable\r\n" {
		t.Fatalf("the waiting login was answered %q; want 400 at its deadline", line)
	}
	if waited < shortLoginWait-500*time.Millisecond {
		t.Fatalf("the waiting login got 400 after %s; want it to wait until its %s deadline", waited, shortLoginWait)
	}
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("the connection stayed open after 400")
	}
}

func TestManagementLoginWaitsForAHashingSlot(t *testing.T) {
	t.Parallel()
	s := newLoginFaultSite(t)
	s.control("config", "set", "web.address", "127.0.0.1:0")
	s.control("config", "set", "web.enabled", "true")
	address := transitTestAddress(t, s.control("stats"), "management HTTPS")
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, s.site), DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: nntpLoginDeadline + daemonGuard()}
	get := func(secret string) <-chan string {
		status := make(chan string, 1)
		go func() {
			req, err := http.NewRequest(http.MethodGet, "https://"+address+"/peers/api/v1/upstream/subscription", nil)
			if err != nil {
				status <- err.Error()
				return
			}
			req.SetBasicAuth("feed-login", secret)
			resp, err := client.Do(req)
			if err != nil {
				status <- "request error: " + err.Error()
				return
			}
			_ = resp.Body.Close()
			status <- resp.Status
		}()
		return status
	}
	hold := func() []<-chan string {
		t.Helper()
		setFaults(t, s.site, "hash hold")
		before := s.log.count(hashStarted)
		var holders []<-chan string
		for range 4 {
			holders = append(holders, get("wrong-password"))
		}
		waitHashes(t, s, before+4)
		return holders
	}

	// A login that finds the slots busy waits, and succeeds once one frees.
	holders := hold()
	waiting := get("fixture-secret")
	// Nothing marks a login that is not answered: watch for a while.
	select {
	case status := <-waiting:
		t.Fatalf("a management login with every hashing slot busy was answered %q", status)
	case <-time.After(daemonWait(time.Second)):
	}
	setFaults(t, s.site)
	if status := awaitLine(t, waiting); status != "200 OK" {
		t.Fatalf("the waiting management login got %q; want 200 once a slot freed", status)
	}
	for _, holder := range holders {
		if status := awaitLine(t, holder); status != "401 Unauthorized" {
			t.Fatalf("wrong-password management login got %q; want 401", status)
		}
	}

	// Past web.login-wait it gets 503.
	s.control("config", "set", "web.login-wait", shortLoginWait.String())
	hold()
	started := time.Now()
	status := awaitLineWithin(t, get("fixture-secret"), shortLoginWait+daemonGuard())
	waited := time.Since(started)
	if status != "503 Service Unavailable" {
		t.Fatalf("the waiting management login got %q; want 503 after %s", status, shortLoginWait)
	}
	if waited < shortLoginWait-500*time.Millisecond {
		t.Fatalf("the waiting management login got 503 after %s; want %s", waited, shortLoginWait)
	}
}

// awaitLine waits for a reply line from a channel.
func awaitLine(t *testing.T, reply <-chan string) string {
	t.Helper()
	return awaitLineWithin(t, reply, daemonGuard())
}

func awaitLineWithin(t *testing.T, reply <-chan string, wait time.Duration) string {
	t.Helper()
	select {
	case line := <-reply:
		return line
	case <-time.After(wait):
		t.Fatalf("no reply within %s", wait)
		return ""
	}
}
