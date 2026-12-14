package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/site"
	"gonn/internal/sitefile"
)

func TestCertificateRotation(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)

	firstCert := readTLSFixture(t, sitefile.Path(site, "tls/cert.pem"))
	secondCert, secondKey := newCertificateFixture(t)
	thirdCert, thirdKey := newCertificateFixture(t)
	roots := x509.NewCertPool()
	for _, cert := range [][]byte{firstCert, secondCert, thirdCert} {
		if !roots.AppendCertsFromPEM(cert) {
			t.Fatal("invalid fixture certificate")
		}
	}
	first := pemFingerprint(t, firstCert)
	second := pemFingerprint(t, secondCert)
	third := pemFingerprint(t, thirdCert)
	tlsConfig := &tls.Config{ServerName: "localhost", RootCAs: roots, MinVersion: tls.VersionTLS12}
	ticks := make(chan time.Time)
	stop := startCertificateTestDaemon(t, site, ticks)
	defer stop()

	status := controlTestCommand(t, binary, site, true, "stats")
	address := transitTestAddress(t, status, "transit implicit TLS")
	observe := func() [sha256.Size]byte {
		t.Helper()
		conn := dialTransitTest(t, address)
		defer conn.Close()
		secure := tls.Client(conn, tlsConfig)
		if err := secure.Handshake(); err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(secure.ConnectionState().PeerCertificates[0].Raw)
	}
	expect := func(want [sha256.Size]byte) {
		t.Helper()
		if got := observe(); got != want {
			t.Fatalf("server certificate is %x, want %x", got, want)
		}
	}
	tick := func() {
		t.Helper()
		select {
		case ticks <- time.Now():
		case <-time.After(2 * time.Second):
			t.Fatal("certificate refresher did not receive a scheduled tick")
		}
	}

	expect(first)
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/cert.pem"), secondCert); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, false, "reload")
	expect(first)
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/key.pem"), secondKey); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")
	expect(second)

	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/cert.pem"), thirdCert); err != nil {
		t.Fatal(err)
	}
	tick()
	tick() // The single refresher processed the first invalid replacement.
	expect(second)
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/key.pem"), thirdKey); err != nil {
		t.Fatal(err)
	}
	tick()
	tick() // The previous check saw the complete replacement.
	expect(third)
}

func startCertificateTestDaemon(t *testing.T, site string, ticks <-chan time.Time) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		finished <- serveSiteWithCertificateChecks(ctx, site, nil, certificateTestReadiness{ready}, ticks)
	}()
	select {
	case <-ready:
	case err := <-finished:
		cancel()
		t.Fatalf("daemon exited before readiness: %v", err)
	case <-time.After(daemonWait(5 * time.Second)):
		cancel()
		t.Fatal("daemon did not become ready")
	}
	return func() {
		cancel()
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("stop certificate test daemon: %v", err)
			}
		case <-time.After(daemonWait(5 * time.Second)):
			t.Error("certificate test daemon did not stop")
		}
	}
}

type certificateTestReadiness struct {
	ready chan struct{}
}

func (r certificateTestReadiness) Write(data []byte) (int, error) {
	if string(data) != "gonn ready\n" {
		return 0, io.ErrShortWrite
	}
	close(r.ready)
	return len(data), nil
}

func newCertificateFixture(t *testing.T) (cert, key []byte) {
	t.Helper()
	dir := t.TempDir()
	files := site.TLSSettings{Certificate: "cert.pem", Key: "key.pem"}
	if err := site.GenerateCertificate(dir, files); err != nil {
		t.Fatal(err)
	}
	return readTLSFixture(t, filepath.Join(dir, files.Certificate)), readTLSFixture(t, filepath.Join(dir, files.Key))
}

func readTLSFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func pemFingerprint(t *testing.T, cert []byte) [sha256.Size]byte {
	t.Helper()
	block, _ := pem.Decode(cert)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("invalid certificate fixture")
	}
	return sha256.Sum256(block.Bytes)
}
