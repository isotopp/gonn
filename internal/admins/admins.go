// Package admins has the accounts of the web admin interface: their file, the
// changes that gonn admin makes to them, and the check of a login. They are
// apart from the accounts of readers and peers, whose logins do not work here.
//
// # Use
//
// The daemon has one Registry with the accounts in use, and publishes to it
// after each change and each reload. Login turns a name and a password into an
// Identity, which a session keeps. Access tells for each request what the
// Identity may do at this moment, or that it is no longer valid.
//
// The package knows nothing of HTTP and sessions. The slots, delays and
// lockouts of logins are up to its caller, as they are with readers.
package admins

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/sitefile"
)

// File is the file of the admin accounts in the site directory.
const File = "admins.yaml"

// Access is what an account may do.
type Access string

const (
	// Full is access to everything that the interface offers.
	Full Access = "full"
	// ReadOnly is access to the statistics and nothing else.
	ReadOnly Access = "read-only"
)

func (a Access) check() error {
	if a != Full && a != ReadOnly {
		return fmt.Errorf("the access must be %s or %s", Full, ReadOnly)
	}
	return nil
}

// Account is one login of the web admin interface.
type Account struct {
	Name     string `yaml:"name"`
	Verifier string `yaml:"verifier"`
	Access   Access `yaml:"access"`
	Disabled bool   `yaml:"disabled,omitempty"`
	// Mark is random. It changes with the password and each time the account
	// is disabled, which ends the identities from before. An account that
	// somebody wrote into the file by hand may have none.
	Mark string `yaml:"mark,omitempty"`
}

type accountFile struct {
	Admins []Account `yaml:"admins"`
}

// Accounts are the admin accounts by name. They are never changed in place:
// Change returns new ones.
type Accounts map[string]Account

// Load reads the admin accounts of the site in dir. A site without the file has
// none.
func Load(dir string) (Accounts, error) {
	path := filepath.Join(dir, File)
	var file accountFile
	if _, err := sitefile.ReadPrivateYAML(path, "admin account", &file); err != nil {
		return nil, err
	}
	accounts := make(Accounts, len(file.Admins))
	for _, account := range file.Admins {
		if err := checkName(account.Name); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if _, exists := accounts[account.Name]; exists {
			return nil, fmt.Errorf("%s: duplicate admin %q", path, account.Name)
		}
		if err := password.ValidateVerifier(account.Verifier); err != nil {
			return nil, fmt.Errorf("%s: admin %q has an invalid verifier", path, account.Name)
		}
		if err := account.Access.check(); err != nil {
			return nil, fmt.Errorf("%s: admin %q: %w", path, account.Name, err)
		}
		accounts[account.Name] = account
	}
	return accounts, nil
}

// checkName refuses a name that no account may have.
func checkName(name string) error {
	if !password.ValidUsername(name) {
		return errors.New("invalid admin name")
	}
	if name == control.ByCommand {
		return fmt.Errorf("no admin may be called %q, which stands for the gonn commands in the journal of changes", name)
	}
	return nil
}

// Change carries out admin.add, admin.rotate, admin.access, admin.enable,
// admin.disable or admin.remove, saves the accounts in the site directory dir,
// and returns them. If the file has changes that are not loaded, it saves nothing.
// The accounts it was called on stay as they are. The first
// argument is the name. The access follows for admin.add and admin.access, and
// the password comes last for admin.add and admin.rotate.
func (accounts Accounts) Change(dir, action string, args []string) (Accounts, error) {
	count := 1
	switch action {
	case "admin.add":
		count = 3
	case "admin.rotate", "admin.access":
		count = 2
	}
	if len(args) != count {
		return nil, errors.New("expected an admin name and the arguments of the command")
	}
	name := args[0]
	if err := checkName(name); err != nil {
		return nil, err
	}
	account, exists := accounts[name]
	if action == "admin.add" {
		if exists {
			return nil, fmt.Errorf("admin %q already exists", name)
		}
		// A site can have one from before gonn made entries itself.
		if name == control.ByGonn {
			return nil, fmt.Errorf("no admin may be called %q, which stands for gonn itself in the journal of changes", name)
		}
		account.Name = name
	} else if !exists {
		return nil, fmt.Errorf("unknown admin %q", name)
	}

	if action == "admin.add" || action == "admin.access" {
		account.Access = Access(args[1])
		if err := account.Access.check(); err != nil {
			return nil, err
		}
	}
	if action == "admin.add" || action == "admin.rotate" {
		verifier, err := password.Hash(args[len(args)-1])
		if err != nil {
			return nil, err
		}
		account.Verifier = verifier
		account.Mark = rand.Text()
	}
	switch action {
	case "admin.enable":
		account.Disabled = false
	case "admin.disable":
		account.Disabled = true
		account.Mark = rand.Text()
	}

	next := maps.Clone(accounts)
	if next == nil {
		next = Accounts{}
	}
	next[name] = account
	if action == "admin.remove" {
		delete(next, name)
	}
	if err := accounts.checkLoaded(dir); err != nil {
		return nil, err
	}
	if err := sitefile.UpdateYAML(filepath.Join(dir, File), next.file()); err != nil {
		return nil, err
	}
	return next, nil
}

// file is the content of the account file.
func (accounts Accounts) file() accountFile { return accountFile{Admins: accounts.sorted()} }

// checkLoaded refuses to save over changes to the account file in dir that are
// not loaded.
func (accounts Accounts) checkLoaded(dir string) error {
	return sitefile.CheckLoaded(filepath.Join(dir, File), func() (bool, error) {
		saved, err := Load(dir)
		if err != nil {
			return false, err
		}
		return sitefile.SameYAML(saved.file(), accounts.file())
	})
}

// sorted returns the accounts sorted by name.
func (accounts Accounts) sorted() []Account {
	return slices.SortedFunc(maps.Values(accounts), func(a, b Account) int { return cmp.Compare(a.Name, b.Name) })
}

// AccountList is the reply of gonn admin list, sorted by name. It has no
// verifiers and no marks.
type AccountList struct {
	Admins []ListedAccount `json:"admins"`
}

// ListedAccount is an account in gonn admin list.
type ListedAccount struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Access  Access `json:"access"`
}

// Text has a line for each account: name, state and access.
func (l AccountList) Text() string {
	var list strings.Builder
	for _, admin := range l.Admins {
		state := "enabled"
		if !admin.Enabled {
			state = "disabled"
		}
		fmt.Fprintf(&list, "%s\t%s\t%s\n", admin.Name, state, admin.Access)
	}
	return list.String()
}

// List lists the accounts.
func (accounts Accounts) List() AccountList {
	list := AccountList{Admins: []ListedAccount{}}
	for _, account := range accounts.sorted() {
		list.Admins = append(list.Admins, ListedAccount{Name: account.Name, Enabled: !account.Disabled, Access: account.Access})
	}
	return list
}
