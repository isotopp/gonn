package tests

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/site"
	"gonn/internal/sitefile"
)

func TestTransitTLSAuthentication(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	secret := filepath.Join(t.TempDir(), "fixture-password")
	if err := os.WriteFile(secret, []byte(" transit fixture password \n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "inbound", "set", "incoming", "feed-login", "--password-file", secret)
	status := controlTestCommand(t, binary, site, true, "stats")
	implicit := transitTestAddress(t, status, "transit implicit TLS")
	startTLS := transitTestAddress(t, status, "transit STARTTLS")
	if implicit == startTLS {
		t.Fatalf("both transports share a listening address %q", implicit)
	}
	tlsConfig := transitTestCertificate(t, site)

	t.Run("implicit TLS", func(t *testing.T) {
		conn := dialTransitTest(t, implicit)
		defer conn.Close()
		secured := tls.Client(conn, tlsConfig)
		if err := secured.Handshake(); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(secured)
		expectNNTPResponse(t, reader, 201)
		exerciseTLSAuthentication(t, secured, reader)
	})

	t.Run("mandatory STARTTLS", func(t *testing.T) {
		conn := dialTransitTest(t, startTLS)
		defer conn.Close()
		reader := bufio.NewReader(conn)
		expectNNTPResponse(t, reader, 201)
		if caps := getTransitCapabilities(t, conn, reader); !strings.Contains(caps, "STARTTLS\r\n") || strings.Contains(caps, "AUTHINFO") {
			t.Fatalf("unexpected pre-TLS capabilities: %q", caps)
		}
		sendNNTPCommand(t, conn, reader, "AUTHINFO USER feed-login", 483)
		sendNNTPCommand(t, conn, reader, "IHAVE <test@example.net>", 483)
		sendNNTPCommand(t, conn, reader, "STARTTLS", 382)
		secured := tls.Client(conn, tlsConfig)
		if err := secured.Handshake(); err != nil {
			t.Fatal(err)
		}
		exerciseTLSAuthentication(t, secured, bufio.NewReader(secured))
	})
}

func exerciseTLSAuthentication(t *testing.T, conn net.Conn, reader *bufio.Reader) {
	t.Helper()
	if caps := getTransitCapabilities(t, conn, reader); !strings.Contains(caps, "AUTHINFO USER\r\n") || (strings.Contains(caps, "STARTTLS") || strings.Contains(caps, "STREAMING")) {
		t.Fatalf("unexpected encrypted capabilities: %q", caps)
	}
	sendNNTPCommand(t, conn, reader, "STARTTLS", 502)
	sendNNTPCommand(t, conn, reader, "IHAVE <test@example.net>", 480)
	sendNNTPCommand(t, conn, reader, "CHECK <test@example.net>", 480)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS fixture", 482)
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER feed-login", 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS wrong", 481)
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER feed-login", 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS  transit fixture password ", 281)
	if caps := getTransitCapabilities(t, conn, reader); strings.Contains(caps, "AUTHINFO") || strings.Contains(caps, "READER") {
		t.Fatalf("unexpected authenticated capabilities: %q", caps)
	}
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER feed-login", 502)
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
}

func transitTestAddress(t *testing.T, status, label string) string {
	t.Helper()
	for line := range strings.SplitSeq(status, "\n") {
		if address, found := strings.CutPrefix(line, label+": "); found {
			if _, port, err := net.SplitHostPort(address); err == nil && port != "0" {
				return address
			}
		}
	}
	t.Fatalf("no bound %q address in %q", label, status)
	return ""
}

func transitTestCertificate(t *testing.T, site string) *tls.Config {
	t.Helper()
	cert, err := os.ReadFile(filepath.Join(site, "tls", "cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		t.Fatal("invalid site certificate")
	}
	return &tls.Config{ServerName: "localhost", RootCAs: roots, MinVersion: tls.VersionTLS12}
}

func dialTransitTest(t *testing.T, address string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, daemonGuard())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	return conn
}

func sendNNTPCommand(t *testing.T, conn net.Conn, reader *bufio.Reader, command string, want int) {
	t.Helper()
	if _, err := fmt.Fprintf(conn, "%s\r\n", command); err != nil {
		t.Fatal(err)
	}
	expectNNTPResponse(t, reader, want)
}

func expectNNTPResponse(t *testing.T, reader *bufio.Reader, want int) {
	t.Helper()
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, fmt.Sprintf("%03d ", want)) || !strings.HasSuffix(line, "\r\n") {
		t.Fatalf("expected NNTP response %03d, got %q (%v)", want, line, err)
	}
}

func getTransitCapabilities(t *testing.T, conn net.Conn, reader *bufio.Reader) string {
	t.Helper()
	sendNNTPCommand(t, conn, reader, "CAPABILITIES", 101)
	var capabilities strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == ".\r\n" {
			return capabilities.String()
		}
		capabilities.WriteString(line)
	}
}

func TestTransitListenerReload(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	reserve := func() net.Listener {
		t.Helper()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener
	}
	implicitPort, startTLSPort, occupied := reserve(), reserve(), reserve()
	implicit, startTLS := implicitPort.Addr().String(), startTLSPort.Addr().String()
	cfg.Transit.Implicit, cfg.Transit.StartTLS = implicit, startTLS
	config := sitefile.Path(siteDir, site.File)
	if err := sitefile.ReplaceYAML(config, cfg); err != nil {
		t.Fatal(err)
	}
	if err := implicitPort.Close(); err != nil {
		t.Fatal(err)
	}
	if err := startTLSPort.Close(); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, siteDir)
	defer stop()

	tlsConfig := transitTestCertificate(t, siteDir)
	expectImplicit := func(address string) {
		t.Helper()
		conn := dialTransitTest(t, address)
		defer conn.Close()
		secured := tls.Client(conn, tlsConfig)
		if err := secured.Handshake(); err != nil {
			t.Fatal(err)
		}
		expectNNTPResponse(t, bufio.NewReader(secured), 201)
	}
	expectStartTLS := func(address string) {
		t.Helper()
		conn := dialTransitTest(t, address)
		defer conn.Close()
		reader := bufio.NewReader(conn)
		expectNNTPResponse(t, reader, 201)
		sendNNTPCommand(t, conn, reader, "STARTTLS", 382)
		secured := tls.Client(conn, tlsConfig)
		if err := secured.Handshake(); err != nil {
			t.Fatal(err)
		}
	}

	cfg.Transit.Implicit, cfg.Transit.StartTLS = startTLS, occupied.Addr().String()
	if err := sitefile.ReplaceYAML(config, cfg); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, siteDir, false, "reload")
	expectImplicit(implicit)
	expectStartTLS(startTLS)

	cfg.Transit.StartTLS = implicit
	if err := sitefile.ReplaceYAML(config, cfg); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, siteDir, true, "reload")
	expectImplicit(startTLS)
	expectStartTLS(implicit)
}
