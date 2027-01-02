package tests

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/site"
)

// One NNTP listener pair serves peers and readers (US-01 of the
// one-nntp-listener epic): a session starts in transit mode, and MODE
// READER switches it to reader mode.

// A site with the settings gonn init writes has the two NNTP listeners on
// their default addresses, and gonn stats shows them, as text and as JSON,
// in place of the four of the transit and reader services.
//
// The other tests bind port 0, and the ephemeral ports it gives start far
// above 1563, so this test can run beside them. It is skipped when
// something else holds a default port.
func TestADefaultSiteShowsTwoNNTPListeners(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"127.0.0.1:1563", "127.0.0.1:1119"} {
		probe, err := net.Listen("tcp", address)
		if err != nil {
			t.Skipf("the default address %s is taken: %v", address, err)
		}
		_ = probe.Close()
	}
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	controlTestCommand(t, binary, dir, true, "init")
	t.Cleanup(startControlTestDaemon(t, binary, dir))

	text := controlTestCommand(t, binary, dir, true, "stats")
	if want := "gonn is running\nNNTP implicit TLS: 127.0.0.1:1563\nNNTP STARTTLS: 127.0.0.1:1119\nmanagement HTTPS: \nmetrics HTTP: \n"; statsListeners(text) != want {
		t.Errorf("stats listeners:\n%s\nwant:\n%s", statsListeners(text), want)
	}
	var stats struct {
		Listeners map[string]string `json:"listeners"`
	}
	if err := json.Unmarshal([]byte(controlTestCommand(t, binary, dir, true, "stats", "--output", "json")), &stats); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"nntp_implicit_tls": "127.0.0.1:1563", "nntp_starttls": "127.0.0.1:1119", "management_https": "", "metrics_http": ""}
	if len(stats.Listeners) != len(want) {
		t.Errorf("JSON listeners %v; want %v", stats.Listeners, want)
	}
	for key, address := range want {
		if got, ok := stats.Listeners[key]; !ok || got != address {
			t.Errorf("JSON listener %s = %q; want %q", key, got, address)
		}
	}
	// A peer and a reader find the same greeting on the implicit TLS port.
	_, _, greeting := nntpGreeting(t, dir, "127.0.0.1:1563", true)
	if greeting != "201 gonn ready\r\n" {
		t.Errorf("greeting %q; want 201 gonn ready", greeting)
	}
}

// sharedListenerSite is a running site with reader mode on, the peer
// upstream (feed-login), the reader reader-fixture and the group
// local.carried.
func sharedListenerSite(t *testing.T) (binary, dir string) {
	t.Helper()
	binary = buildControlTestBinary(t)
	dir = shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	t.Cleanup(startControlTestDaemon(t, binary, dir))
	configureIHAVEPeer(t, binary, dir)
	secret := filepath.Join(t.TempDir(), "reader-password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, dir, true, "reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	controlTestCommand(t, binary, dir, true, "group", "add", "local.carried")
	controlTestCommand(t, binary, dir, true, "config", "set", "reader.enabled", "true")
	return binary, dir
}

// dialPeer logs in as the peer upstream on the NNTP listener at address,
// with implicit TLS or by STARTTLS, without MODE READER.
func dialPeer(t *testing.T, dir, address string, startTLS bool) (net.Conn, *bufio.Reader) {
	t.Helper()
	raw := dialTransitTest(t, address)
	if startTLS {
		plain := bufio.NewReader(raw)
		expectNNTPResponse(t, plain, 201)
		sendNNTPCommand(t, raw, plain, "STARTTLS", 382)
	}
	conn := tls.Client(raw, transitTestCertificate(t, dir))
	if err := conn.Handshake(); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	reader := bufio.NewReader(conn)
	if !startTLS {
		expectNNTPResponse(t, reader, 201)
	}
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER feed-login", 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS fixture-secret", 281)
	return conn, reader
}

// dialReader logs in as reader-fixture on the NNTP listener at address,
// after MODE READER.
func dialReader(t *testing.T, dir, address string, startTLS bool) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, reader := connectReaderFixture(t, dir, address, startTLS)
	t.Cleanup(func() { _ = conn.Close() })
	readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
	return conn, reader
}

// A peer feeds and a reader reads on the same port, on the implicit TLS
// listener and on the STARTTLS one.
func TestPeersAndReadersShareEachListener(t *testing.T) {
	t.Parallel()
	binary, dir := sharedListenerSite(t)
	stats := controlTestCommand(t, binary, dir, true, "stats")
	for _, listener := range []struct {
		name     string
		startTLS bool
	}{{"implicit TLS", false}, {"STARTTLS", true}} {
		address := transitTestAddress(t, stats, "NNTP "+listener.name)
		id := "<shared-" + strings.ReplaceAll(listener.name, " ", "-") + "@example.net>"
		peer, peerReader := dialPeer(t, dir, address, listener.startTLS)
		offerArticle(t, peer, peerReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fed on "+listener.name+"\r\n"), 235)
		reader, readerReader := dialReader(t, dir, address, listener.startTLS)
		browseResponse(t, reader, readerReader, "STAT "+id, "223")
	}
}

// A reload that turns reader.enabled off ends the sessions in reader mode
// and keeps the peers' sessions.
func TestAReloadThatTurnsReadersOffKeepsThePeers(t *testing.T) {
	t.Parallel()
	binary, dir := sharedListenerSite(t)
	address := transitTestAddress(t, controlTestCommand(t, binary, dir, true, "stats"), "NNTP implicit TLS")
	peer, peerReader := dialPeer(t, dir, address, false)
	_, readerReader := dialReader(t, dir, address, false)

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Reader.Enabled = false })
	controlTestCommand(t, binary, dir, true, "reload")
	expectClosed(t, readerReader, "a reader's session after reader mode was turned off")
	id := "<after-readers-off@example.net>"
	offerArticle(t, peer, peerReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "still fed\r\n"), 235)
	expectNoReaderMode(t, dir, address)
}

// A reload moves one NNTP listener and turns the other off by emptying its
// address.
func TestAReloadMovesOneNNTPListenerAndEmptiesTheOther(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	t.Cleanup(startControlTestDaemon(t, binary, dir))
	before := transitTestAddress(t, controlTestCommand(t, binary, dir, true, "stats"), "NNTP STARTTLS")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	moved := free.Addr().String()
	_ = free.Close()

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.NNTP.Implicit, cfg.NNTP.StartTLS = moved, "" })
	controlTestCommand(t, binary, dir, true, "reload")
	stats := controlTestCommand(t, binary, dir, true, "stats")
	if lines := strings.Split(statsListeners(stats), "\n"); !slices.Contains(lines, "NNTP implicit TLS: "+moved) || !slices.Contains(lines, "NNTP STARTTLS: ") {
		t.Fatalf("stats after the reload:\n%s\nwant implicit TLS on %s and no STARTTLS", statsListeners(stats), moved)
	}
	if _, _, greeting := nntpGreeting(t, dir, moved, true); greeting != "201 gonn ready\r\n" {
		t.Errorf("greeting on the moved listener %q; want 201 gonn ready", greeting)
	}
	if conn, err := net.DialTimeout("tcp", before, daemonGuard()); err == nil {
		_ = conn.Close()
		t.Errorf("the emptied STARTTLS listener %s still accepts", before)
	}
}
