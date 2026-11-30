package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"gonn/internal/groups"
	"gonn/internal/password"
)

const readerAccountsFile = "readers.yaml"

type readerAccount struct {
	Username string `yaml:"username"`
	Verifier string `yaml:"verifier"`
	Groups   string `yaml:"groups,omitempty"`
	Disabled bool   `yaml:"disabled,omitempty"`

	policy groups.Policy
}

type readerAccountFile struct {
	Users []readerAccount `yaml:"users"`
}

type readerAccounts map[string]readerAccount

// readerIdentity ties a live session to the credentials it presented at login.
type readerIdentity struct {
	username string
	verifier string
}

func readReaderAccounts(site string) (readerAccounts, error) {
	path := sitePath(site, readerAccountsFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return make(readerAccounts), nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("%s must be a private regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var entries readerAccountFile
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&entries); err != nil {
		// YAML errors can contain the scalar value being decoded.
		return nil, fmt.Errorf("%s: invalid reader account configuration", path)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("%s: expected one reader account document", path)
	}
	accounts := make(readerAccounts, len(entries.Users))
	for _, account := range entries.Users {
		if !password.ValidUsername(account.Username) {
			return nil, fmt.Errorf("%s: invalid reader username", path)
		}
		if _, exists := accounts[account.Username]; exists {
			return nil, fmt.Errorf("%s: duplicate reader %q", path, account.Username)
		}
		if err := password.ValidateVerifier(account.Verifier); err != nil {
			return nil, fmt.Errorf("%s: reader %q has an invalid verifier", path, account.Username)
		}
		account.policy, err = groups.Compile(account.Groups)
		if err != nil {
			return nil, fmt.Errorf("%s: reader %q has invalid group patterns", path, account.Username)
		}
		accounts[account.Username] = account
	}
	return accounts, nil
}

func (s *controlServer) authenticateReader(username, secret string) (readerIdentity, bool) {
	s.mu.Lock()
	account, exists := s.readers[username]
	enabled := s.cfg.Reader.Enabled && exists && !account.Disabled
	s.mu.Unlock()

	if !enabled || !password.Verify(account.Verifier, secret) {
		return readerIdentity{}, false
	}
	identity := readerIdentity{username: account.Username, verifier: account.Verifier}
	if _, allowed := s.readerAccess(identity); !allowed {
		return readerIdentity{}, false
	}
	return identity, true
}

// readerAccess returns the current group policy for a live reader session.
func (s *controlServer) readerAccess(identity readerIdentity) (groups.Policy, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readerAccessLocked(identity)
}

func (s *controlServer) readerAccessLocked(identity readerIdentity) (groups.Policy, bool) {
	account, exists := s.readers[identity.username]
	if !s.cfg.Reader.Enabled || !exists || account.Disabled || account.Verifier != identity.verifier {
		return groups.Policy{}, false
	}
	return account.policy, true
}

func (s *controlServer) listReaderAccounts() string {
	var list strings.Builder
	for _, name := range slices.Sorted(maps.Keys(s.readers)) {
		account := s.readers[name]
		state := "enabled"
		if account.Disabled {
			state = "disabled"
		}
		fmt.Fprintf(&list, "%s\t%s\t%s\n", name, state, account.Groups)
	}
	return list.String()
}

func (s *controlServer) changeReaderAccount(action string, args []string) (string, error) {
	count := 1
	switch action {
	case "user.add":
		count = 3
	case "user.rotate", "user.groups":
		count = 2
	}
	if len(args) != count || !password.ValidUsername(args[0]) {
		return "", errors.New("expected a valid reader username and command arguments")
	}
	username := args[0]
	account, exists := s.readers[username]
	if action == "user.add" {
		if exists {
			return "", fmt.Errorf("reader %q already exists", username)
		}
		account.Username = username
	} else if !exists {
		return "", fmt.Errorf("unknown reader %q", username)
	}

	if action == "user.add" || action == "user.groups" {
		expression := strings.TrimSpace(args[1])
		policy, err := groups.Compile(expression)
		if err != nil {
			return "", err
		}
		if strings.ContainsAny(expression, "\r\n\t") {
			return "", errors.New("group patterns must fit on one line")
		}
		account.Groups, account.policy = expression, policy
	}
	if action == "user.add" || action == "user.rotate" {
		verifier, err := password.Hash(args[len(args)-1])
		if err != nil {
			return "", err
		}
		account.Verifier = verifier
	}
	switch action {
	case "user.enable":
		account.Disabled = false
	case "user.disable":
		account.Disabled = true
	}

	next := maps.Clone(s.readers)
	if action == "user.remove" {
		delete(next, username)
	} else {
		next[username] = account
	}
	entries := readerAccountFile{Users: make([]readerAccount, 0, len(next))}
	for _, name := range slices.Sorted(maps.Keys(next)) {
		entries.Users = append(entries.Users, next[name])
	}
	if err := replaceYAML(sitePath(s.site, readerAccountsFile), entries); err != nil {
		return "", err
	}
	s.readers = next
	return "", nil
}
