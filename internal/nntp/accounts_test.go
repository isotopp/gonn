package nntp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/password"
)

func TestReaderAccountIDMigrationPersistsOnlyValidatedAccounts(t *testing.T) {
	site := t.TempDir()
	path := filepath.Join(site, ReaderAccountsFile)
	verifier, err := password.Hash("legacy-fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	legacy := "users:\n  - username: legacy\n    verifier: " + verifier + "\n    groups: local.one\n"
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	invalid := legacy + "  - username: invalid\n    verifier: rejected\n"
	write(invalid)
	if _, err := ReadReaderAccounts(site); err == nil {
		t.Fatal("invalid legacy accounts were accepted")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != invalid {
		t.Fatalf("failed account upgrade changed its source: %v", err)
	}

	write(legacy)
	accounts, err := ReadReaderAccounts(site)
	if err != nil {
		t.Fatal(err)
	}
	id := accounts["legacy"].AccountID
	if data, err := os.ReadFile(path); err != nil || id == "" || !strings.Contains(string(data), "account-id: "+id) {
		t.Fatalf("legacy reader ID was not persisted: %v", err)
	}
	reopened, err := ReadReaderAccounts(site)
	if err != nil || reopened["legacy"].AccountID != id {
		t.Fatalf("reopened account did not keep its ID: %v", err)
	}

	// A live reload with the same legacy credentials restores the persisted
	// identity if an operator's source file omits its newly added field.
	write(legacy)
	reloaded, err := LoadReaderAccounts(site, reopened)
	if err != nil || reloaded["legacy"].AccountID != id {
		t.Fatalf("legacy reload changed the active account identity: %v", err)
	}
}
