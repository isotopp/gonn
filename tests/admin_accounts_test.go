package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admins"
)

// The commands make and change admin accounts, which outlast a restart. A reload
// takes admins.yaml with all other files or not at all, and gonn does not start
// with a broken one.
func TestAdminAccounts(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer func() { stop() }()
	gonn := func(success bool, args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, success, args...)
	}
	expect := func(admins string, reloaded bool) {
		t.Helper()
		if got := gonn(true, "admin", "list"); got != admins {
			t.Errorf("admin list: %q; want %q", got, admins)
		}
		if got := gonn(true, "group", "list"); strings.Contains(got, "local.reloaded") != reloaded {
			t.Errorf("group list: %q; want local.reloaded: %v", got, reloaded)
		}
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn(true, "admin", "add", "kris", "--password-file", secret)
	gonn(true, "admin", "add", "zoe", "--read-only", "--password-file", secret)
	if output := gonn(false, "admin", "add", "command", "--password-file", secret); !strings.Contains(output, `no admin may be called "command"`) {
		t.Errorf("an account called command: %s", output)
	}
	gonn(true, "admin", "disable", "zoe")
	expect("kris\tenabled\tfull\nzoe\tdisabled\tread-only\n", false)
	output := gonn(true, "admin", "list", "--output", "json")
	var list admins.AccountList
	decodeOne(t, output, &list)
	if len(list.Admins) != 2 || list.Admins[1] != (admins.ListedAccount{Name: "zoe", Access: admins.ReadOnly}) {
		t.Errorf("admin list as JSON: %s", output)
	}

	// An edit by hand, with a new group beside it.
	path := filepath.Join(site, admins.File)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(site, "groups.yaml"), "groups:\n  - name: local.reloaded\n    moderated: false\n")
	writeFile(t, path, strings.Replace(string(good), "name: kris", "name: command", 1))
	if output := gonn(false, "reload"); !strings.Contains(output, path+": no admin may be called") {
		t.Errorf("reload with an account called command: %s", output)
	}
	expect("kris\tenabled\tfull\nzoe\tdisabled\tread-only\n", false)
	writeFile(t, path, strings.Replace(string(good), "access: full", "access: read-only", 1))
	gonn(true, "reload")
	expect("kris\tenabled\tread-only\nzoe\tdisabled\tread-only\n", true)
	stop()

	chmod(t, path, 0o644)
	if output := serveFails(t, binary, site); !strings.Contains(output, path+" must be a private regular file") {
		t.Errorf("start with a file that others may read: %s", output)
	}
	chmod(t, path, 0o600)
	stop = startControlTestDaemon(t, binary, site)
	expect("kris\tenabled\tread-only\nzoe\tdisabled\tread-only\n", true)
}
