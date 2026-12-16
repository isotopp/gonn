package tests

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"

	"gonn/internal/nntp"
	"gonn/internal/sitefile"
	"gonn/internal/userdb"
)

// The users' databases follow the accounts (T-05 of the reader-interface
// epic, US-05): reader remove, an account missing after a reload, and one
// missing at the start delete theirs, a new account of the same name starts
// empty, and a missing readers.yaml deletes nothing.
func TestUserDatabasesFollowTheAccounts(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	nnrpDir := filepath.Join(siteDir, "nnrp")
	usersDir := filepath.Join(nnrpDir, "users")
	readersFile := filepath.Join(nnrpDir, nntp.ReaderAccountsFile)
	secret := filepath.Join(t.TempDir(), "secret")
	writeFile(t, secret, "fixture\n")
	stop := startControlTestDaemon(t, binary, siteDir)
	defer func() { stop() }()

	// create makes the database of an account, which must have none. No
	// service of the daemon makes one before the web login (T-06).
	create := func(id string) {
		t.Helper()
		set := userdb.Open(usersDir)
		if _, err := set.BorrowExisting(t.Context(), id); !errors.Is(err, userdb.ErrNoDatabase) {
			t.Fatalf("account %s already has a database: %v", id, err)
		}
		db, err := set.Borrow(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		db.Return()
		if err := set.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// add makes an account with a database and returns the account's ID.
	add := func(name string) string {
		t.Helper()
		controlTestCommand(t, binary, siteDir, true, "reader", "add", name, "--groups", "local.*", "--password-file", secret)
		accounts, err := nntp.ReadReaderAccounts(nnrpDir)
		if err != nil {
			t.Fatal(err)
		}
		id := accounts[name].AccountID
		create(id)
		return id
	}
	expect := func(when, id string, want bool) {
		t.Helper()
		_, err := os.Stat(filepath.Join(usersDir, id+".sqlite"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		if got := err == nil; got != want {
			t.Fatalf("%s: database %s exists = %v; want %v", when, id, got, want)
		}
	}

	first := add("alice")
	bob := add("bob")
	controlTestCommand(t, binary, siteDir, true, "reader", "remove", "alice")
	expect("after reader remove", first, false)
	expect("after removing another reader", bob, true)
	second := add("alice") // fails if the new account has a database

	// An operator takes alice, the first in the file, out of it.
	var file struct {
		Users []map[string]any `yaml:"users"`
	}
	data, err := os.ReadFile(readersFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	file.Users = file.Users[1:]
	if err := sitefile.ReplaceYAML(readersFile, file); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, siteDir, true, "reload")
	expect("after a reload without the account", second, false)
	expect("after a reload with the account", bob, true)

	// Without the file, nobody knows whose databases these are.
	kept := readersFile + ".away"
	if err := os.Rename(readersFile, kept); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, siteDir, true, "reload")
	expect("after a reload without readers.yaml", bob, true)
	stop()
	stop = startControlTestDaemon(t, binary, siteDir)
	expect("after a start without readers.yaml", bob, true)
	stop()
	if err := os.Rename(kept, readersFile); err != nil {
		t.Fatal(err)
	}
	const unknown = "cccccccccccccccccccccccccccccccc"
	create(unknown)
	stop = startControlTestDaemon(t, binary, siteDir)
	expect("after a start with the account", bob, true)
	expect("after a start without the account", unknown, false)
}
