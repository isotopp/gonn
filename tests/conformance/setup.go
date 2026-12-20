//go:build conformance

// Package conformance compares gonn with the test INN of
// developer/done/2026-12-13-protocol-conformance/inn-setup.md. It builds only
// with the tag conformance, and its checks against the two servers skip
// unless GONN_CONFORMANCE_DIR names the directory with the setup's secrets
// and certificates:
//
//	GONN_CONFORMANCE_DIR=$HOME/gonn-conformance go test -tags conformance ./tests/conformance/...
//
// Each run writes a Markdown report to $GONN_CONFORMANCE_DIR/reports, or to
// the file GONN_CONFORMANCE_REPORT names. During a run, gonn mails posts to
// moderated groups to a mail server of the harness (moderation.go).
package conformance

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The addresses of inn-setup.md's topology. gonn serves peers and readers
// on one listener pair: a session starts in transit mode, and MODE READER
// switches it to reader mode.
const (
	gonnImplicitTLSAddress = "192.168.1.30:1563" // nntp.implicit-tls
	gonnSTARTTLSAddress    = "192.168.1.30:1119" // nntp.starttls
	gonnTLSName            = "localhost"
	innReaderAddress       = "192.168.1.10:1119" // nnrpd, STARTTLS
	innTLSName             = "server.local"

	harnessUser = "harness" // transit login at gonn
	compareUser = "compare" // reader login at both sites

	ioTimeout = 30 * time.Second
)

// The files inn-setup.md keeps in GONN_CONFORMANCE_DIR.
var (
	secretFiles      = []string{"gonn-to-inn.secret", "inn-to-gonn.secret", "harness.secret", "compare-gonn.secret", "compare-inn.secret"}
	gonnCertificate  = filepath.Join("site", "tls", "cert.pem")
	innCertificate   = "inn.pem"
	certificateFiles = []string{gonnCertificate, innCertificate}
)

// Setup is what the harness needs to reach both sites.
type Setup struct {
	Dir                 string
	HarnessPassword     string
	CompareGonnPassword string
	CompareINNPassword  string
	GonnToINNPassword   string // gonn's peer login at innd
	GonnTLS             *tls.Config
	INNTLS              *tls.Config
	INN                 *INN
}

// loadSetup reads the secrets and certificates from dir. Its error names
// every missing, empty or unreadable file, never a secret.
func loadSetup(dir string) (*Setup, error) {
	var problems []string
	secrets := make(map[string]string)
	for _, name := range secretFiles {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, path+" is missing")
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s cannot be read: %v", path, err))
		case strings.TrimSpace(string(data)) == "":
			problems = append(problems, path+" is empty")
		default:
			secrets[name] = strings.TrimSpace(string(data))
		}
	}
	pools := make(map[string]*x509.CertPool)
	for _, name := range certificateFiles {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, path+" is missing")
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s cannot be read: %v", path, err))
		default:
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(data) {
				problems = append(problems, path+" holds no PEM certificate")
			}
			pools[name] = pool
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("conformance setup in %s (see inn-setup.md): %s", dir, strings.Join(problems, "; "))
	}
	return &Setup{
		Dir:                 dir,
		HarnessPassword:     secrets["harness.secret"],
		CompareGonnPassword: secrets["compare-gonn.secret"],
		CompareINNPassword:  secrets["compare-inn.secret"],
		GonnToINNPassword:   secrets["gonn-to-inn.secret"],
		GonnTLS:             &tls.Config{RootCAs: pools[gonnCertificate], ServerName: gonnTLSName, MinVersion: tls.VersionTLS12},
		INNTLS:              &tls.Config{RootCAs: pools[innCertificate], ServerName: innTLSName, MinVersion: tls.VersionTLS12},
		INN:                 &INN{},
	}, nil
}

var (
	setupOnce   sync.Once
	sharedSetup *Setup
	setupErr    error
)

// requireSetup returns the setup, skips the test when GONN_CONFORMANCE_DIR
// is not set, and fails it when the directory is incomplete.
func requireSetup(t *testing.T) *Setup {
	t.Helper()
	dir := os.Getenv("GONN_CONFORMANCE_DIR")
	if dir == "" {
		t.Skip("GONN_CONFORMANCE_DIR is not set; see inn-setup.md")
	}
	setupOnce.Do(func() {
		if sharedSetup, setupErr = loadSetup(dir); setupErr == nil {
			setupErr = sharedSetup.forwardModerated()
		}
	})
	if setupErr != nil {
		t.Fatal(setupErr)
	}
	return sharedSetup
}

// GonnTransit logs in to gonn's implicit-TLS listener as the harness peer,
// in transit mode.
func (s *Setup) GonnTransit(t *testing.T) *Client {
	t.Helper()
	return s.dial(t, "gonn transit", DialTLS, gonnImplicitTLSAddress, s.GonnTLS, false, harnessUser, s.HarnessPassword)
}

// GonnReader switches a session on gonn's implicit-TLS listener to reader
// mode with MODE READER, and logs in as compare.
func (s *Setup) GonnReader(t *testing.T) *Client {
	t.Helper()
	return s.dial(t, "gonn reader", DialTLS, gonnImplicitTLSAddress, s.GonnTLS, true, compareUser, s.CompareGonnPassword)
}

// INNReader logs in to INN's nnrpd as compare, after STARTTLS. nnrpd is a
// reader server and needs no MODE READER.
func (s *Setup) INNReader(t *testing.T) *Client {
	t.Helper()
	return s.dial(t, "INN reader", DialSTARTTLS, innReaderAddress, s.INNTLS, false, compareUser, s.CompareINNPassword)
}

// dial connects, sends MODE READER first if modeReader is set, and logs in.
func (s *Setup) dial(t *testing.T, label string, dial func(string, *tls.Config, time.Duration) (*Client, error), address string, cfg *tls.Config, modeReader bool, user, password string) *Client {
	t.Helper()
	client, err := dial(address, cfg, ioTimeout)
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	t.Cleanup(func() { client.Close() })
	if modeReader {
		if err := client.ModeReader(); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	if err := client.Login(user, password); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	return client
}
