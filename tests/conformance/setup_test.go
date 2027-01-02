//go:build conformance

package conformance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
)

func writeSetupDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range secretFiles {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("secret-"+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tlsDir := filepath.Join(dir, "site", "tls")
	if err := os.MkdirAll(tlsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := site.GenerateCertificate(tlsDir, site.TLSSettings{Certificate: "cert.pem", Key: "key.pem"}); err != nil {
		t.Fatal(err)
	}
	cert, err := os.ReadFile(filepath.Join(tlsDir, "cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inn.pem"), cert, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadSetupReadsSecretsAndCertificates(t *testing.T) {
	setup, err := loadSetup(writeSetupDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if setup.HarnessPassword != "secret-harness.secret" || setup.CompareGonnPassword != "secret-compare-gonn.secret" || setup.CompareINNPassword != "secret-compare-inn.secret" || setup.GonnToINNPassword != "secret-gonn-to-inn.secret" {
		t.Fatal("secrets not read, or not trimmed")
	}
	if setup.GonnTLS.RootCAs == nil || setup.INNTLS.RootCAs == nil {
		t.Fatal("certificates not loaded")
	}
	if setup.GonnTLS.ServerName != "localhost" || setup.INNTLS.ServerName != "server.local" {
		t.Fatalf("server names %q, %q", setup.GonnTLS.ServerName, setup.INNTLS.ServerName)
	}
}

func TestLoadSetupNamesEveryMissingFile(t *testing.T) {
	dir := writeSetupDir(t)
	for _, name := range []string{"harness.secret", "inn.pem"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	_, err := loadSetup(dir)
	if err == nil {
		t.Fatal("loadSetup succeeded with missing files")
	}
	for _, name := range []string{"harness.secret", "inn.pem"} {
		if !strings.Contains(err.Error(), filepath.Join(dir, name)) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
	if strings.Contains(err.Error(), "secret-") {
		t.Errorf("error %q shows a secret", err)
	}
}

func TestLoadSetupRefusesAnEmptySecret(t *testing.T) {
	dir := writeSetupDir(t)
	if err := os.WriteFile(filepath.Join(dir, "compare-inn.secret"), []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSetup(dir); err == nil || !strings.Contains(err.Error(), "compare-inn.secret") {
		t.Fatalf("loadSetup = %v, want an error naming the empty secret", err)
	}
}
