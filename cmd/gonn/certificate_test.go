package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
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
	address := transitTestAddress(t, status, "NNTP implicit TLS")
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

// The number for the end of the certificate is that of the one in use, so it changes when
// gonn loads a renewed one.
func TestARenewedCertificateChangesWhenItEnds(t *testing.T) {
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	replace := func(ends time.Time) {
		t.Helper()
		cert, key := certificateUntil(t, ends)
		for name, data := range map[string][]byte{"tls/cert.pem": cert, "tls/key.pem": key} {
			if err := sitefile.ReplaceFile(sitefile.Path(dir, name), data); err != nil {
				t.Fatal(err)
			}
		}
	}
	first := time.Date(2090, 1, 2, 3, 4, 5, 0, time.UTC)
	second := first.AddDate(1, 0, 0)
	replace(first)
	stop := startCertificateTestDaemon(t, dir, make(chan time.Time))
	defer stop()
	expect := func(when string, ends time.Time) {
		t.Helper()
		if want, stats := "\ncertificate ends: "+ends.Format(time.RFC3339)+"\n", controlTestCommand(t, binary, dir, true, "stats"); !strings.Contains(stats, want) {
			t.Errorf("%s, stats lacks %q:\n%s", when, want, stats)
		}
	}
	expect("at the start", first)
	replace(second)
	expect("before the reload", first)
	controlTestCommand(t, binary, dir, true, "reload")
	expect("after the reload", second)
}

// certificateUntil makes a certificate for localhost with its key.
func certificateUntil(t *testing.T, ends time.Time) (cert, key []byte) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: ends}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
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
