package tests

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/sitefile"
)

// TestHTTPSPeerManagementAuthorization is the end-to-end test of the
// management API's logins: over TLS against the daemon, with the logins
// the peer commands add, rotate and remove. The cases of each login and
// route are tested in internal/management.
func TestHTTPSPeerManagementAuthorization(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	controlTestCommand(t, binary, site, true, "peer", "subscription", "limit", "upstream", "*")
	controlTestCommand(t, binary, site, true, "peer", "subscription", "request", "upstream", "local.*")

	controlTestCommand(t, binary, site, true, "config", "set", "web.address", "127.0.0.1:0")
	controlTestCommand(t, binary, site, true, "config", "set", "web.enabled", "true")
	status := controlTestCommand(t, binary, site, true, "stats")
	address := transitTestAddress(t, status, "management HTTPS")
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: daemonGuard()}
	get := func(peer, username, secret string, want int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+address+"/peers/api/v1/"+peer+"/subscription", nil)
		if err != nil {
			t.Fatal(err)
		}
		if username != "" {
			req.SetBasicAuth(username, secret)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		if resp.StatusCode != want {
			t.Fatalf("GET %s as %q gave status %d, want %d", peer, username, resp.StatusCode, want)
		}
		return resp
	}

	resp := get("upstream", "feed-login", "fixture-secret", http.StatusOK)
	firstFingerprint := sha256.Sum256(resp.TLS.PeerCertificates[0].Raw)
	var body struct {
		Allowed, Requested string
		Effective          struct{ Allowed, Requested string }
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Allowed != "*" || body.Requested != "local.*" || body.Effective.Requested != "local.*" {
		t.Fatalf("unexpected management view: %+v", body)
	}

	// The daemon serves the operators' handbook to anybody.
	chapter, err := client.Get("https://" + address + "/handbooks/operator/handbook/01-concepts")
	if err != nil {
		t.Fatal(err)
	}
	defer chapter.Body.Close()
	if chapter.StatusCode != http.StatusOK {
		t.Fatalf("chapter 1 of the handbook gave status %d", chapter.StatusCode)
	}

	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-management\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "user", "add", "upstream", "operator-login", "--password-file", secret)
	controlTestCommand(t, binary, site, false, "peer", "user", "add", "down", "operator-login", "--password-file", secret)
	controlTestCommand(t, binary, site, false, "peer", "user", "add", "down", "feed-login", "--password-file", secret)
	get("upstream", "operator-login", "fixture-management", http.StatusOK)
	if names := controlTestCommand(t, binary, site, true, "peer", "user", "list", "upstream"); names != "operator-login\n" {
		t.Fatalf("unexpected dedicated login list: %q", names)
	}
	identity, err := os.ReadFile(filepath.Join(site, "peers", "upstream", "identity.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(identity, []byte("operator-login")) || bytes.Contains(identity, []byte("fixture-management")) {
		t.Fatal("dedicated credential was not stored as a verifier")
	}
	assertDedicatedLoginCannotTransit(t, site, status)
	assertManagementRejectsPlainHTTP(t, client, address)

	if err := os.WriteFile(secret, []byte("rotated-management\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "user", "rotate", "upstream", "operator-login", "--password-file", secret)
	get("upstream", "operator-login", "fixture-management", http.StatusUnauthorized)
	get("upstream", "operator-login", "rotated-management", http.StatusOK)
	controlTestCommand(t, binary, site, true, "peer", "user", "remove", "upstream", "operator-login")
	get("upstream", "operator-login", "rotated-management", http.StatusUnauthorized)

	// A switch applies at once, on the listener that is already open.
	controlTestCommand(t, binary, site, true, "config", "set", "web.peers", "false")
	get("upstream", "feed-login", "fixture-secret", http.StatusNotFound)
	controlTestCommand(t, binary, site, true, "config", "set", "web.peers", "true")
	get("upstream", "feed-login", "fixture-secret", http.StatusOK)

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	controlTestCommand(t, binary, site, false, "config", "set", "web.address", occupied.Addr().String())
	get("upstream", "feed-login", "fixture-secret", http.StatusOK)

	cert, key := newCertificateFixture(t)
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/cert.pem"), cert); err != nil {
		t.Fatal(err)
	}
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/key.pem"), key); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")
	rotated := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	defer rotated.CloseIdleConnections()
	client = &http.Client{Transport: rotated, Timeout: daemonGuard()}
	resp = get("upstream", "feed-login", "fixture-secret", http.StatusOK)
	if active := sha256.Sum256(resp.TLS.PeerCertificates[0].Raw); active == firstFingerprint || active != pemFingerprint(t, cert) {
		t.Fatalf("management HTTPS did not activate reloaded certificate: %x", active)
	}
}

func assertDedicatedLoginCannotTransit(t *testing.T, site, status string) {
	t.Helper()
	raw := dialTransitTest(t, transitTestAddress(t, status, "NNTP implicit TLS"))
	defer raw.Close()
	conn := tls.Client(raw, transitTestCertificate(t, site))
	if err := conn.Handshake(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	expectNNTPResponse(t, reader, 201)
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER operator-login", 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS fixture-management", 481)
	sendNNTPCommand(t, conn, reader, "IHAVE <management-only@example.net>", 480)
}

func assertManagementRejectsPlainHTTP(t *testing.T, client *http.Client, address string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		"http://"+address+"/peers/api/v1/upstream/subscription", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("operator-login", "fixture-management")
	response, err := client.Do(req)
	if err != nil {
		return // A TLS-only listener may close the connection without an HTTP reply.
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest || response.Header.Get("WWW-Authenticate") != "" {
		t.Fatalf("plaintext request reached the protected resource: %d, %v", response.StatusCode, response.Header)
	}
}
