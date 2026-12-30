package reader

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"gonn/internal/groups"
	"gonn/internal/password"
	"gonn/internal/postlimit"
	"gonn/internal/sitefile"
)

// AccountsFile is the reader account file in the nnrp directory.
const AccountsFile = "readers.yaml"

// Account is one reader login with its group access.
type Account struct {
	Username  string `yaml:"username"`
	AccountID string `yaml:"account-id,omitempty"`
	Verifier  string `yaml:"verifier"`
	Groups    string `yaml:"groups,omitempty"`
	// Moderates are the patterns of the moderated groups the account may
	// post approved articles to.
	Moderates string `yaml:"moderates,omitempty"`
	Disabled  bool   `yaml:"disabled,omitempty"`
	// LoginMark is random and changes each time the account is disabled,
	// which ends the identities from before. Empty until the first time.
	LoginMark string `yaml:"login-mark,omitempty"`
	// PostsPerHour and ModeratedPostsPerHour are the account's own post
	// limits, 0 for none. Nil selects the site's.
	PostsPerHour          *int `yaml:"posts-per-hour,omitempty"`
	ModeratedPostsPerHour *int `yaml:"moderated-posts-per-hour,omitempty"`

	policy    groups.Policy
	moderates groups.Policy
}

// Policy returns the compiled group patterns of the account.
func (a Account) Policy() groups.Policy {
	return a.policy
}

// postLimits returns the account's post limits, with the site's for those
// it has none of its own for.
func (a Account) postLimits(site postlimit.Limits) postlimit.Limits {
	if a.PostsPerHour != nil {
		site.Posts = *a.PostsPerHour
	}
	if a.ModeratedPostsPerHour != nil {
		site.Moderated = *a.ModeratedPostsPerHour
	}
	return site
}

// SiteLimit is the value user.limit takes to go back to the site's limit.
const SiteLimit = "site"

// changeLimit changes one own post limit of an account to value: a count,
// 0 for no limit, SiteLimit for the site's, or nothing to keep it.
func changeLimit(limit **int, value string) error {
	switch value {
	case "":
	case SiteLimit:
		*limit = nil
	default:
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("a post limit must be a positive integer, or 0 for no limit, not %q", value)
		}
		*limit = &n
	}
	return nil
}

type accountFile struct {
	Users []Account `yaml:"users"`
}

// Accounts are the reader logins by username.
type Accounts map[string]Account

// ReadAccounts reads the reader accounts in the nnrp directory dir,
// giving each one without an account ID a new one and saving them.
func ReadAccounts(dir string) (Accounts, error) {
	return LoadAccounts(dir, nil)
}

// LoadAccounts reads the reader accounts in dir as ReadAccounts
// does, but an account without an ID keeps the one it has in current if its
// verifier is unchanged.
func LoadAccounts(dir string, current Accounts) (Accounts, error) {
	accounts, newIDs, err := readAccountsFile(dir, current)
	if err != nil {
		return nil, err
	}
	if newIDs {
		if err := writeAccounts(dir, accounts); err != nil {
			return nil, err
		}
	}
	return accounts, nil
}

// readAccountsFile reads the reader accounts as LoadAccounts does, but writes
// nothing. newIDs says that an account got an ID that the file does not have.
func readAccountsFile(dir string, current Accounts) (accounts Accounts, newIDs bool, err error) {
	path := filepath.Join(dir, AccountsFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return make(Accounts), false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, false, fmt.Errorf("%s must be a private regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()

	var entries accountFile
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&entries); err != nil {
		// YAML errors can contain the scalar value being decoded.
		return nil, false, fmt.Errorf("%s: invalid reader account configuration", path)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, false, fmt.Errorf("%s: expected one reader account document", path)
	}
	accounts = make(Accounts, len(entries.Users))
	accountIDs := make(map[string]bool, len(entries.Users))
	for _, account := range entries.Users {
		if !password.ValidUsername(account.Username) {
			return nil, false, fmt.Errorf("%s: invalid reader username", path)
		}
		if _, exists := accounts[account.Username]; exists {
			return nil, false, fmt.Errorf("%s: duplicate reader %q", path, account.Username)
		}
		if err := password.ValidateVerifier(account.Verifier); err != nil {
			return nil, false, fmt.Errorf("%s: reader %q has an invalid verifier", path, account.Username)
		}
		account.policy, err = groups.Compile(account.Groups)
		if err != nil {
			return nil, false, fmt.Errorf("%s: reader %q has invalid group patterns", path, account.Username)
		}
		account.moderates, err = groups.Compile(account.Moderates)
		if err != nil {
			return nil, false, fmt.Errorf("%s: reader %q has invalid patterns of moderated groups", path, account.Username)
		}
		for _, limit := range []*int{account.PostsPerHour, account.ModeratedPostsPerHour} {
			if limit != nil && *limit < 0 {
				return nil, false, fmt.Errorf("%s: reader %q has an invalid post limit", path, account.Username)
			}
		}
		if account.AccountID == "" {
			prior := current[account.Username]
			if prior.Verifier == account.Verifier {
				account.AccountID = prior.AccountID
			}
			if account.AccountID == "" {
				account.AccountID = randomID()
			}
			newIDs = true
		}
		if id, err := hex.DecodeString(account.AccountID); err != nil || len(id) != 16 || hex.EncodeToString(id) != account.AccountID ||
			accountIDs[account.AccountID] {
			return nil, false, fmt.Errorf("%s: reader %q has an invalid or duplicate account ID", path, account.Username)
		}
		accountIDs[account.AccountID] = true
		accounts[account.Username] = account
	}
	return accounts, newIDs, nil
}

// AccountList is the reply of reader list: the accounts sorted by
// username, without their verifiers or account IDs.
type AccountList struct {
	Readers []ListedAccount `json:"readers"`
}

// ListedAccount is a reader account in reader list: its username, whether
// it may log in, its group patterns and those of the groups it moderates,
// and its own post limits as readers.yaml has them. A limit that is the
// site's is left out.
type ListedAccount struct {
	Username  string `json:"username"`
	Enabled   bool   `json:"enabled"`
	Groups    string `json:"groups"`
	Moderates string `json:"moderates"`

	PostsPerHour          *int `json:"posts_per_hour,omitempty"`
	ModeratedPostsPerHour *int `json:"moderated_posts_per_hour,omitempty"`
}

// Text lists one line per account: name, state and group patterns, then as
// key=value the patterns of the groups it moderates and each own limit.
func (l AccountList) Text() string {
	var list strings.Builder
	for _, reader := range l.Readers {
		state := "enabled"
		if !reader.Enabled {
			state = "disabled"
		}
		fmt.Fprintf(&list, "%s\t%s\t%s", reader.Username, state, reader.Groups)
		if reader.Moderates != "" {
			fmt.Fprintf(&list, "\tmoderates=%s", reader.Moderates)
		}
		if reader.PostsPerHour != nil {
			fmt.Fprintf(&list, "\tposts-per-hour=%d", *reader.PostsPerHour)
		}
		if reader.ModeratedPostsPerHour != nil {
			fmt.Fprintf(&list, "\tmoderated-posts-per-hour=%d", *reader.ModeratedPostsPerHour)
		}
		list.WriteByte('\n')
	}
	return list.String()
}

// List lists the accounts sorted by username. It copies no secret: the
// verifier stays out of the reply.
func (accounts Accounts) List() AccountList {
	list := AccountList{Readers: []ListedAccount{}}
	for _, name := range slices.Sorted(maps.Keys(accounts)) {
		account := accounts[name]
		list.Readers = append(list.Readers, ListedAccount{
			Username: name, Enabled: !account.Disabled, Groups: account.Groups, Moderates: account.Moderates,
			PostsPerHour: account.PostsPerHour, ModeratedPostsPerHour: account.ModeratedPostsPerHour,
		})
	}
	return list
}

// Change applies a user command (user.add, user.rotate, user.groups,
// user.moderates, user.limit, user.enable, user.disable or user.remove)
// with its arguments, saves the accounts in the nnrp directory dir, and
// returns them. If the file has changes that are not loaded, it saves nothing.
// The accounts it was called on are not changed. user.add
// takes the username, the group patterns, optionally the patterns of the
// groups the account moderates, and the password. The arguments of
// user.limit after the username are the limits for all posts and for
// moderated posts, each as changeLimit takes it.
func (accounts Accounts) Change(dir, action string, args []string) (Accounts, error) {
	count := 1
	switch action {
	case "user.limit":
		count = 3
	case "user.add":
		count = 3
		if len(args) == 4 {
			count = 4
		}
	case "user.rotate", "user.groups", "user.moderates":
		count = 2
	}
	if len(args) != count || !password.ValidUsername(args[0]) {
		return nil, errors.New("expected a valid reader username and command arguments")
	}
	username := args[0]
	account, exists := accounts[username]
	if action == "user.add" {
		if exists {
			return nil, fmt.Errorf("reader %q already exists", username)
		}
		account.Username = username
		account.AccountID = randomID()
	} else if !exists {
		return nil, fmt.Errorf("unknown reader %q", username)
	}

	if action == "user.add" || action == "user.groups" {
		var err error
		if account.Groups, account.policy, err = compilePatterns(args[1]); err != nil {
			return nil, err
		}
	}
	moderates := ""
	switch {
	case action == "user.moderates":
		moderates = args[1]
	case action == "user.add" && len(args) == 4:
		moderates = args[2]
	}
	if action == "user.add" || action == "user.moderates" {
		var err error
		if account.Moderates, account.moderates, err = compilePatterns(moderates); err != nil {
			return nil, err
		}
	}
	if action == "user.add" || action == "user.rotate" {
		verifier, err := password.Hash(args[len(args)-1])
		if err != nil {
			return nil, err
		}
		account.Verifier = verifier
	}
	switch action {
	case "user.limit":
		if err := changeLimit(&account.PostsPerHour, args[1]); err != nil {
			return nil, err
		}
		if err := changeLimit(&account.ModeratedPostsPerHour, args[2]); err != nil {
			return nil, err
		}
	case "user.enable":
		account.Disabled = false
	case "user.disable":
		account.Disabled = true
		account.LoginMark = randomID()
	}

	next := maps.Clone(accounts)
	if action == "user.remove" {
		delete(next, username)
	} else {
		next[username] = account
	}
	if err := accounts.checkLoaded(dir); err != nil {
		return nil, err
	}
	if err := writeAccounts(dir, next); err != nil {
		return nil, err
	}
	return next, nil
}

// compilePatterns checks group patterns given to a command and returns them
// as they are saved, with their policy.
func compilePatterns(value string) (string, groups.Policy, error) {
	expression := strings.TrimSpace(value)
	policy, err := groups.Compile(expression)
	if err != nil {
		return "", groups.Policy{}, err
	}
	if strings.ContainsAny(expression, "\r\n\t") {
		return "", groups.Policy{}, errors.New("group patterns must fit on one line")
	}
	return expression, policy, nil
}

// randomID returns 128 random bits in hexadecimal.
func randomID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

// writeAccounts saves the accounts in dir, creating it when it is
// missing.
func writeAccounts(dir string, accounts Accounts) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return sitefile.UpdateYAML(filepath.Join(dir, AccountsFile), accounts.file())
}

// file is the content of the account file.
func (accounts Accounts) file() accountFile {
	entries := accountFile{Users: make([]Account, 0, len(accounts))}
	for _, name := range slices.Sorted(maps.Keys(accounts)) {
		entries.Users = append(entries.Users, accounts[name])
	}
	return entries
}

// checkLoaded refuses to save over changes to the account file in dir that are
// not loaded.
func (accounts Accounts) checkLoaded(dir string) error {
	return sitefile.CheckLoaded(filepath.Join(dir, AccountsFile), func() (bool, error) {
		saved, _, err := readAccountsFile(dir, accounts)
		if err != nil {
			return false, err
		}
		return sitefile.SameYAML(saved.file(), accounts.file())
	})
}
