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

// The groups an account moderates are set, replaced and cleared like its
// group patterns, and readers.yaml holds them only if there are any (US-02).
func TestReaderModerates(t *testing.T) {
	site := t.TempDir()
	path := filepath.Join(site, ReaderAccountsFile)
	accounts := ReaderAccounts{}
	change := func(action string, args ...string) {
		t.Helper()
		next, err := accounts.Change(site, action, args)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		accounts = next
	}
	check := func(want string, match bool) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "moderates:") != (want != "") {
			t.Errorf("readers.yaml with moderates %q:\n%s", want, data)
		}
		loaded, err := ReadReaderAccounts(site)
		if err != nil {
			t.Fatal(err)
		}
		for source, account := range map[string]ReaderAccount{"changed": accounts["mod"], "loaded": loaded["mod"]} {
			if account.Moderates != want || account.moderates.Match("local.review") != match || account.Groups != "local.*" {
				t.Errorf("%s account: moderates %q, groups %q; want %q and %v", source, account.Moderates, account.Groups, want, match)
			}
		}
	}
	change("user.add", "mod", "local.*", "mod-fixture-password")
	check("", false)
	change("user.moderates", "mod", " local.*,!local.staff ")
	check("local.*,!local.staff", true)
	change("user.moderates", "mod", "comp.*")
	check("comp.*", false)
	change("user.moderates", "mod", "")
	check("", false)
	change("user.remove", "mod")
	change("user.add", "mod", "local.*", "local.review", "mod-fixture-password")
	check("local.review", true)

	for _, args := range [][]string{{"mod"}, {"nobody", "local.*"}, {"mod", "local.*.review"}, {"mod", "local.a,\nlocal.b"}} {
		if _, err := accounts.Change(site, "user.moderates", args); err == nil {
			t.Errorf("user.moderates %q was accepted", args)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), "moderates: local.review", "moderates: local..review", 1)
	if err := os.WriteFile(path, []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReaderAccounts(site); err == nil || !strings.Contains(err.Error(), `reader "mod" has invalid patterns of moderated groups`) {
		t.Errorf("invalid moderates in readers.yaml: %v", err)
	}
}
