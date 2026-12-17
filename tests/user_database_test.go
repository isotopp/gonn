package tests

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"gonn/internal/reader"
	"gonn/internal/site"
	"gonn/internal/sitefile"
	"gonn/internal/userdb"
)

// The users' databases follow the accounts (T-05 of the reader-interface
// epic, US-05): reader remove, an account missing after a reload, and one
// missing at the start delete theirs, a new account of the same name starts
// empty, and a missing readers.yaml deletes nothing. The accounts and the
// storage directory are in two directories outside the site, and the databases
// are only in the second (T-02 of the data-out-of-etc epic, US-02).
func TestUserDatabasesFollowTheAccounts(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	elsewhere := shortControlTestDir(t)
	nnrpDir := filepath.Join(elsewhere, "accounts")
	storageDir := filepath.Join(elsewhere, "data")
	if err := os.Rename(filepath.Join(siteDir, "storage"), storageDir); err != nil {
		t.Fatal(err)
	}
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Paths.NNRP, cfg.Paths.Storage = nnrpDir, storageDir
	if err := sitefile.ReplaceYAML(filepath.Join(siteDir, site.File), cfg); err != nil {
		t.Fatal(err)
	}
	usersDir := filepath.Join(storageDir, "users")
	readersFile := filepath.Join(nnrpDir, reader.AccountsFile)
	secret := filepath.Join(t.TempDir(), "secret")
	writeFile(t, secret, "fixture\n")
	stop := startControlTestDaemon(t, binary, siteDir)
	defer func() { stop() }()

	// create makes the database of an account, which must have none, as a web
	// login does.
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
	// addAccount makes an account and returns its ID.
	addAccount := func(name string) string {
		t.Helper()
		controlTestCommand(t, binary, siteDir, true, "reader", "add", name, "--groups", "local.*", "--password-file", secret)
		accounts, err := reader.ReadAccounts(nnrpDir)
		if err != nil {
			t.Fatal(err)
		}
		return accounts[name].AccountID
	}
	// add makes an account with a database and returns the account's ID.
	add := func(name string) string {
		t.Helper()
		id := addAccount(name)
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

	// The first web login makes the directory and the database.
	first := addAccount("alice")
	if _, err := os.Stat(usersDir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s before the first web login: %v; want none", usersDir, err)
	}
	s := &syncRoundSite{t: t, binary: binary, site: siteDir}
	s.offerWebReaders()
	s.webDevice().call(http.StatusOK, "POST", "session", `{"username":"alice","password":"fixture"}`)
	expect("after the web login", first, true)
	if info, err := os.Stat(usersDir); err != nil || info.Mode() != fs.ModeDir|0o700 {
		t.Fatalf("%s: %v, %v; want a directory of mode 0700", usersDir, info, err)
	}
	for _, dir := range []string{siteDir, nnrpDir} {
		if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if strings.Contains(filepath.Base(path), ".sqlite") {
				t.Errorf("%s is outside the storage directory", path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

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
