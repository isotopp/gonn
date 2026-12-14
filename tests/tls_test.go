package tests

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"gonn/internal/sitefile"
)

// tlsListener is one TLS endpoint of the daemon, found by its stats label.
type tlsListener struct {
	label    string
	startTLS bool
}

var daemonTLSListeners = []tlsListener{
	{"transit implicit TLS", false},
	{"transit STARTTLS", true},
	{"reader implicit TLS", false},
	{"reader STARTTLS", true},
	{"management HTTPS", false},
}

// startAllTLSListeners starts a daemon with transit, reader and management
// listening, and returns their addresses by stats label.
func startAllTLSListeners(t *testing.T) (binary, site string, addresses map[string]string) {
	t.Helper()
	binary = buildControlTestBinary(t)
	site = shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	for _, setting := range [][2]string{
		{"reader.implicit-tls", "127.0.0.1:0"},
		{"reader.starttls", "127.0.0.1:0"},
		{"reader.enabled", "true"},
		{"management.address", "127.0.0.1:0"},
		{"management.enabled", "true"},
	} {
		controlTestCommand(t, binary, site, true, "operator", "config", "set", setting[0], setting[1])
	}
	controlTestCommand(t, binary, site, true, "reload")
	status := controlTestCommand(t, binary, site, true, "stats")
	addresses = make(map[string]string)
	for _, l := range daemonTLSListeners {
		addresses[l.label] = transitTestAddress(t, status, l.label)
	}
	return binary, site, addresses
}

// handshakeListener connects to a listener, sends STARTTLS first if the
// listener needs it, and returns the outcome of the TLS handshake.
func handshakeListener(t *testing.T, l tlsListener, address string, cfg *tls.Config) (tls.ConnectionState, error) {
	t.Helper()
	raw := dialTransitTest(t, address)
	defer raw.Close()
	if l.startTLS {
		reader := bufio.NewReader(raw)
		expectNNTPResponse(t, reader, 201)
		sendNNTPCommand(t, raw, reader, "STARTTLS", 382)
	}
	conn := tls.Client(raw, cfg)
	if err := conn.Handshake(); err != nil {
		return tls.ConnectionState{}, err
	}
	return conn.ConnectionState(), nil
}

// tlsVersionConfig trusts the site certificate and offers exactly one
// protocol version.
func tlsVersionConfig(t *testing.T, site string, version uint16) *tls.Config {
	cfg := transitTestCertificate(t, site)
	cfg.MinVersion, cfg.MaxVersion = version, version
	return cfg
}

// allTLS12Suites lists every suite Go implements for TLS 1.2, secure and
// insecure, so a probe can see which of them a server accepts.
func allTLS12Suites() []*tls.CipherSuite {
	var suites []*tls.CipherSuite
	for _, suite := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
		if slices.Contains(suite.SupportedVersions, tls.VersionTLS12) {
			suites = append(suites, suite)
		}
	}
	return suites
}

// acceptedTLS12Suites offers each TLS 1.2 suite on its own and returns the
// IDs the server negotiated.
func acceptedTLS12Suites(t *testing.T, base *tls.Config, handshake func(*tls.Config) (tls.ConnectionState, error)) []uint16 {
	t.Helper()
	var accepted []uint16
	for _, suite := range allTLS12Suites() {
		cfg := base.Clone()
		cfg.MinVersion, cfg.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
		cfg.CipherSuites = []uint16{suite.ID}
		state, err := handshake(cfg)
		if err != nil {
			continue
		}
		if state.CipherSuite != suite.ID {
			t.Fatalf("offered only %s, negotiated %s", suite.Name, tls.CipherSuiteName(state.CipherSuite))
		}
		accepted = append(accepted, suite.ID)
	}
	return accepted
}

// referenceTLSServer serves the given certificate with a tls.Config that
// sets only MinVersion, so its suites are Go's defaults for the key type. A
// server with min set to the given version lets the test show that the
// client really offers TLS 1.0 and 1.1.
func referenceTLSServer(t *testing.T, cert, key []byte, minVersion uint16) string {
	t.Helper()
	certificate, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: minVersion}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(daemonGuard()))
			secured := tls.Server(conn, cfg)
			_ = secured.Handshake()
			_ = secured.Close()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	return listener.Addr().String()
}

func suiteNames(ids []uint16) []string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = tls.CipherSuiteName(id)
	}
	return names
}

// TestListenerTLSVersionsAndSuites pins the protocol versions and TLS 1.2
// suites of every daemon listener (S8). gonn sets only MinVersion, so the
// TLS 1.2 suites must be exactly those a Go server picks by default for the
// same certificate. The test finds that set by probing a reference server
// rather than by naming suites, so it follows Go's defaults as they change
// and still fails if gonn ever configures its own list.
func TestListenerTLSVersionsAndSuites(t *testing.T) {
	t.Parallel()
	_, site, addresses := startAllTLSListeners(t)
	cert := readTLSFixture(t, filepath.Join(site, "tls", "cert.pem"))
	key := readTLSFixture(t, filepath.Join(site, "tls", "key.pem"))

	// The refusals below only count if the client offers the old versions.
	legacy := referenceTLSServer(t, cert, key, tls.VersionTLS10)
	for _, version := range []uint16{tls.VersionTLS10, tls.VersionTLS11} {
		conn, err := tls.Dial("tcp", legacy, tlsVersionConfig(t, site, version))
		if err != nil {
			t.Fatalf("test client cannot offer %s: %v", tls.VersionName(version), err)
		}
		_ = conn.Close()
	}

	reference := referenceTLSServer(t, cert, key, tls.VersionTLS12)
	defaults := acceptedTLS12Suites(t, transitTestCertificate(t, site), func(cfg *tls.Config) (tls.ConnectionState, error) {
		conn, err := tls.Dial("tcp", reference, cfg)
		if err != nil {
			return tls.ConnectionState{}, err
		}
		defer conn.Close()
		return conn.ConnectionState(), nil
	})
	if len(defaults) == 0 {
		t.Fatal("reference server accepted no TLS 1.2 suite")
	}
	t.Logf("Go default TLS 1.2 suites for the site key: %v", suiteNames(defaults))
	insecure := make(map[uint16]bool)
	for _, suite := range tls.InsecureCipherSuites() {
		insecure[suite.ID] = true
	}

	for _, l := range daemonTLSListeners {
		t.Run(l.label, func(t *testing.T) {
			address := addresses[l.label]
			for _, version := range []uint16{tls.VersionTLS10, tls.VersionTLS11} {
				if state, err := handshakeListener(t, l, address, tlsVersionConfig(t, site, version)); err == nil {
					t.Errorf("%s accepted, negotiated %s", tls.VersionName(version), tls.VersionName(state.Version))
				}
			}
			state, err := handshakeListener(t, l, address, tlsVersionConfig(t, site, tls.VersionTLS13))
			if err != nil || state.Version != tls.VersionTLS13 {
				t.Errorf("TLS 1.3 handshake = %s, %v", tls.VersionName(state.Version), err)
			}
			accepted := acceptedTLS12Suites(t, transitTestCertificate(t, site), func(cfg *tls.Config) (tls.ConnectionState, error) {
				return handshakeListener(t, l, address, cfg)
			})
			for _, id := range accepted {
				if insecure[id] {
					t.Errorf("TLS 1.2 accepted insecure suite %s", tls.CipherSuiteName(id))
				}
			}
			if !slices.Equal(accepted, defaults) {
				t.Errorf("TLS 1.2 suites = %v, want Go defaults %v", suiteNames(accepted), suiteNames(defaults))
			}
		})
	}
}

// TestReloadServesReplacedCertificate replaces the site certificate and key
// on disk and checks that after reload every listener's next handshake
// presents the new certificate (S8).
func TestReloadServesReplacedCertificate(t *testing.T) {
	t.Parallel()
	binary, site, addresses := startAllTLSListeners(t)
	original := readTLSFixture(t, filepath.Join(site, "tls", "cert.pem"))
	cert, key := newCertificateFixture(t)
	roots := x509.NewCertPool()
	for _, pem := range [][]byte{original, cert} {
		if !roots.AppendCertsFromPEM(pem) {
			t.Fatal("invalid certificate fixture")
		}
	}
	served := func(l tlsListener) [sha256.Size]byte {
		t.Helper()
		cfg := &tls.Config{ServerName: "localhost", RootCAs: roots, MinVersion: tls.VersionTLS12}
		state, err := handshakeListener(t, l, addresses[l.label], cfg)
		if err != nil {
			t.Fatalf("%s handshake: %v", l.label, err)
		}
		return sha256.Sum256(state.PeerCertificates[0].Raw)
	}
	for _, l := range daemonTLSListeners {
		if got := served(l); got != pemFingerprint(t, original) {
			t.Fatalf("%s served %x before reload, want the original certificate", l.label, got)
		}
	}

	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/cert.pem"), cert); err != nil {
		t.Fatal(err)
	}
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/key.pem"), key); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")
	for _, l := range daemonTLSListeners {
		if got := served(l); got != pemFingerprint(t, cert) {
			t.Errorf("%s served %x after reload, want the replaced certificate", l.label, got)
		}
	}
}

// TestOutboundTLSVerification checks that an outbound peer is verified
// against tls-ca, or the system roots without it, and that tls-name only
// changes the name verified (S8). Each case uses its own downstream fixture,
// so its events belong to that case alone.
func TestOutboundTLSVerification(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	// The daemon dials only for queued articles, so queue one while the peer
	// points at a closed port.
	setDownstream(t, binary, site, "127.0.0.1:1")
	subscribeDownstream(t, binary, site)
	const id = "<outbound-tls@example.net>"
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)

	// peer outbound set keeps a TLS setting it isn't given, so every case
	// sets both; an empty tls-ca means the system roots, an empty tls-name
	// the address host.
	otherCA := newDownstreamFixture(t, false, nil).ca
	const ownCA = "own"
	for _, c := range []struct{ name, ca, tlsName string }{
		// The self-signed fixture isn't in the system roots.
		{"system roots", "", ""},
		{"system roots, matching tls-name", "", "localhost"},
		{"other tls-ca", otherCA, ""},
		{"other tls-ca, matching tls-name", otherCA, "localhost"},
		// With the right CA, a name the certificate doesn't carry is refused.
		{"wrong tls-name", ownCA, "untrusted.example.net"},
		{"wildcard tls-name", ownCA, "*"},
		{"dot tls-name", ownCA, "."},
		{"other IP tls-name", ownCA, "127.0.0.2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fixture := newDownstreamFixture(t, false, nil)
			ca := c.ca
			if ca == ownCA {
				ca = fixture.ca
			}
			setDownstream(t, binary, site, fixture.address, "--tls-ca", ca, "--tls-name", c.tlsName)
			if event := fixture.receive(t); event.kind != "tls-rejected" {
				t.Fatalf("untrusted peer reached %q, want a refused TLS handshake: %v", event.kind, event.err)
			}
		})
	}

	// A fixture is accepted once the CA is right and tls-name is empty, so
	// the refusals above are verification, not a broken connection. The
	// accepted session stays open while the queue has work, so a second
	// agreement change wouldn't reach a new fixture at once; the matching
	// "localhost" name is accepted in TestOutboundIHAVEVerifiesTLSAndPreservesMIME.
	fixture := newDownstreamFixture(t, false, nil)
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca, "--tls-name", "")
	if event := fixture.receive(t); event.kind != "article" || event.id != id {
		t.Fatalf("trusted peer: observation = %+v", event)
	}
	waitDownstreamQueueEmpty(t, site)
	// Stopping the daemon ends the open session, so the fixture can stop.
	stop()
}
