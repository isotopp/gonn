package admins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isotopp/gonn/internal/password"
)

// verifier has the form of a verifier, but is that of no known password. Tests
// use it to save a hash.
const verifier = "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func writeAdmins(t *testing.T, dir, text string) string {
	t.Helper()
	path := filepath.Join(dir, File)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func change(t *testing.T, accounts Accounts, dir, action string, args ...string) Accounts {
	t.Helper()
	next, err := accounts.Change(dir, action, args)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return next
}

func TestLoad(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if accounts, err := Load(dir); err != nil || len(accounts) != 0 {
		t.Errorf("without a file: %v, %v", accounts, err)
	}
	const kris = "admins:\n  - name: kris\n    verifier: " + verifier + "\n    access: full\n"
	path := writeAdmins(t, dir, kris)
	accounts, err := Load(dir)
	if want := (Account{Name: "kris", Verifier: verifier, Access: Full}); err != nil || len(accounts) != 1 || accounts["kris"] != want {
		t.Errorf("an account written by hand: %+v, %v", accounts, err)
	}
	for _, test := range []struct{ text, want string }{
		{"admins: s3cret\n", ": invalid admin account configuration"},
		{strings.Replace(kris, "access", "acces", 1), ": invalid admin account configuration"},
		{strings.Replace(kris, "kris", "a:b", 1), ": invalid admin name"},
		{strings.Replace(kris, "kris", "command", 1), `: no admin may be called "command", which stands for the gonn commands in the journal of changes`},
		{kris + strings.TrimPrefix(kris, "admins:\n"), `: duplicate admin "kris"`},
		{strings.Replace(kris, verifier, "s3cret", 1), `: admin "kris" has an invalid verifier`},
		{strings.Replace(kris, "full", "s3cret", 1), `: admin "kris": the access must be full or read-only`},
		{strings.Replace(kris, "    access: full\n", "", 1), `: admin "kris": the access must be full or read-only`},
	} {
		writeAdmins(t, dir, test.text)
		if _, err := Load(dir); err == nil || err.Error() != path+test.want {
			t.Errorf("%s\nLoad: %v; want %s", test.text, err, test.want)
		}
	}
	writeAdmins(t, dir, kris)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || err.Error() != path+" must be a private regular file" {
		t.Errorf("a file that others may read: %v", err)
	}
}

// Each change is saved, and the comments stay with their accounts.
func TestChangesKeepTheComments(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeAdmins(t, dir, "# Who may in.\nadmins:\n  # The boss.\n  - name: kris\n    verifier: "+verifier+
		"\n    access: full # all\n  # On holiday.\n  - name: zoe\n    verifier: "+verifier+"\n    access: read-only\n")
	accounts, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	accounts = change(t, accounts, dir, "admin.access", "kris", "read-only")
	accounts = change(t, accounts, dir, "admin.disable", "zoe")
	mark := accounts["zoe"].Mark
	accounts = change(t, accounts, dir, "admin.add", "anna", "full", "anna-password")
	expect := func(want string) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("%s, %v; want\n%s", data, err, want)
		}
		if loaded, err := Load(dir); err != nil || len(loaded) != len(accounts) || loaded["zoe"] != accounts["zoe"] || loaded["kris"] != accounts["kris"] {
			t.Errorf("loaded %+v, %v; want %+v", loaded, err, accounts)
		}
	}
	anna := accounts["anna"]
	expect("# Who may in.\nadmins:\n  - name: anna\n    verifier: " + anna.Verifier + "\n    access: full\n    mark: " + anna.Mark +
		"\n  # The boss.\n  - name: kris\n    verifier: " + verifier + "\n    access: read-only # all\n  # On holiday.\n  - name: zoe\n    verifier: " +
		verifier + "\n    access: read-only\n    disabled: true\n    mark: " + mark + "\n")
	accounts = change(t, accounts, dir, "admin.remove", "anna")
	accounts = change(t, accounts, dir, "admin.enable", "zoe")
	expect("# Who may in.\nadmins:\n  # The boss.\n  - name: kris\n    verifier: " + verifier +
		"\n    access: read-only # all\n  # On holiday.\n  - name: zoe\n    verifier: " + verifier + "\n    access: read-only\n    mark: " + mark + "\n")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v; want the mode 0600", info, err)
	}
}

func TestARefusedChangeSavesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	accounts := Accounts{"kris": {Name: "kris", Verifier: verifier, Access: Full}}
	for _, test := range []struct {
		action string
		args   []string
		want   string
	}{
		{"admin.add", []string{"kris", "full", "a-password"}, `admin "kris" already exists`},
		{"admin.add", []string{"command", "full", "a-password"}, `no admin may be called "command"`},
		{"admin.add", []string{"gonn", "full", "a-password"}, `no admin may be called "gonn"`},
		{"admin.add", []string{"a b", "full", "a-password"}, "invalid admin name"},
		{"admin.add", []string{"anna", "some", "a-password"}, "the access must be full or read-only"},
		{"admin.add", []string{"anna", "full", ""}, "password must be"},
		{"admin.add", []string{"anna", "a-password"}, "expected an admin name"},
		{"admin.rotate", []string{"anna", "a-password"}, `unknown admin "anna"`},
		{"admin.access", []string{"kris", "none"}, "the access must be full or read-only"},
		{"admin.remove", []string{"anna"}, `unknown admin "anna"`},
		{"admin.disable", nil, "expected an admin name"},
	} {
		if next, err := accounts.Change(dir, test.action, test.args); next != nil || err == nil || !strings.HasPrefix(err.Error(), test.want) {
			t.Errorf("%s %q: %v, %v; want %s", test.action, test.args, next, err, test.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, File)); !os.IsNotExist(err) {
		t.Errorf("a refused change wrote the file: %v", err)
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	if got, _ := json.Marshal(Accounts(nil).List()); string(got) != `{"admins":[]}` {
		t.Errorf("an empty list is %s", got)
	}
	list := Accounts{
		"zoe":  {Name: "zoe", Verifier: verifier, Access: ReadOnly, Disabled: true, Mark: "m"},
		"kris": {Name: "kris", Verifier: verifier, Access: Full},
	}.List()
	if got, _ := json.Marshal(list); string(got) != `{"admins":[{"name":"kris","enabled":true,"access":"full"},{"name":"zoe","enabled":false,"access":"read-only"}]}` {
		t.Errorf("the list is %s", got)
	}
	if got := list.Text(); got != "kris\tenabled\tfull\nzoe\tdisabled\tread-only\n" {
		t.Errorf("the text is %q", got)
	}
}

// An identity ends with each change but that of the access, and stays ended. Only
// a login costs a hash, and always one. The test is not parallel, since it counts
// the hashes.
func TestLoginAndAccess(t *testing.T) {
	dir := t.TempDir()
	var registry Registry
	if _, valid := registry.Access(Identity{}); valid {
		t.Error("the zero identity is valid without accounts")
	}
	do := func(action string, args ...string) {
		t.Helper()
		registry.Publish(change(t, registry.Accounts(), dir, action, args...))
	}
	do("admin.add", "kris", "full", "first-password")

	var hashes atomic.Int32
	password.SetVerifyHook(func() { hashes.Add(1) })
	t.Cleanup(func() { password.SetVerifyHook(nil) })
	login := func(name, secret string, want bool) Identity {
		t.Helper()
		hashes.Store(0)
		identity, ok := registry.Login(name, secret)
		if ok != want || (identity != Identity{}) != want || hashes.Load() != 1 {
			t.Errorf("Login(%q, %q) = %+v, %v with %d hashes; want %v with one", name, secret, identity, ok, hashes.Load(), want)
		}
		return identity
	}
	access := func(identity Identity, want Access) {
		t.Helper()
		hashes.Store(0)
		if got, valid := registry.Access(identity); got != want || valid != (want != "") || hashes.Load() != 0 {
			t.Errorf("Access = %q, %v with %d hashes; want %q without one", got, valid, hashes.Load(), want)
		}
	}
	login("nobody", "first-password", false)
	login("kris", "other-password", false)
	first := login("kris", "first-password", true)
	access(first, Full)
	access(Identity{}, "")
	if first.Name() != "kris" {
		t.Errorf("the name is %q", first.Name())
	}
	do("admin.access", "kris", "read-only")
	access(first, ReadOnly)

	do("admin.disable", "kris")
	access(first, "")
	login("kris", "first-password", false)
	do("admin.enable", "kris")
	access(first, "")

	second := login("kris", "first-password", true)
	do("admin.rotate", "kris", "first-password") // Also with the same password.
	access(second, "")

	third := registry.Accounts()["kris"].identity()
	access(third, ReadOnly)
	do("admin.remove", "kris")
	access(third, "")
	do("admin.add", "kris", "full", "first-password")
	access(third, "")

	// A login under way when the account changes gets nothing.
	password.SetVerifyHook(func() {
		password.SetVerifyHook(nil)
		do("admin.disable", "kris")
	})
	if identity, ok := registry.Login("kris", "first-password"); ok {
		t.Errorf("logged in as %+v while the account was disabled", identity)
	}
}
