package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"os"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/sitefile"
)

// The 12-hour certificate refresh keeps the current certificate when the
// key file has become readable by group or others, as start and reload
// refuse such a key (S7 of the security review), and takes the new pair
// once the key is private again.
func TestCertificateRefreshKeepsTheCertificateWhileTheKeyIsReadable(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	firstCert := readTLSFixture(t, sitefile.Path(site, "tls/cert.pem"))
	secondCert, secondKey := newCertificateFixture(t)
	roots := x509.NewCertPool()
	for _, cert := range [][]byte{firstCert, secondCert} {
		if !roots.AppendCertsFromPEM(cert) {
			t.Fatal("invalid fixture certificate")
		}
	}
	ticks := make(chan time.Time)
	stop := startCertificateTestDaemon(t, site, ticks)
	defer stop()
	address := transitTestAddress(t, controlTestCommand(t, binary, site, true, "stats"), "NNTP implicit TLS")
	expect := func(want []byte) {
		t.Helper()
		conn := dialTransitTest(t, address)
		defer conn.Close()
		secure := tls.Client(conn, &tls.Config{ServerName: "localhost", RootCAs: roots, MinVersion: tls.VersionTLS12})
		if err := secure.Handshake(); err != nil {
			t.Fatal(err)
		}
		if got := sha256.Sum256(secure.ConnectionState().PeerCertificates[0].Raw); got != pemFingerprint(t, want) {
			t.Fatalf("server certificate is %x, want %x", got, pemFingerprint(t, want))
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

	key := sitefile.Path(site, "tls/key.pem")
	if err := sitefile.ReplaceFile(key, secondKey); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(key, 0640); err != nil {
		t.Fatal(err)
	}
	if err := sitefile.ReplaceFile(sitefile.Path(site, "tls/cert.pem"), secondCert); err != nil {
		t.Fatal(err)
	}
	tick()
	tick() // The single refresher processed the first tick.
	expect(firstCert)

	if err := os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}
	tick()
	tick()
	expect(secondCert)
}
