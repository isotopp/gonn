package tests

import (
	"crypto/sha256"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/site"
)

// The certificate fixtures are also in cmd/gonn/certificate_test.go, whose
// test drives the daemon in process and stays there.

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
