package nntp

import (
	"maps"
	"net"
	"testing"

	"gonn/internal/groups"
)

// Serve starts a session on conn as a listener does for a connection it
// accepted, on an implicit TLS listener when implicit is set. The package
// tests drive sessions over a net.Pipe through it.
func (s *Service) Serve(conn net.Conn, implicit bool) {
	s.admit(s.ctx, conn, implicit)
}

// CommandWords returns the command words of the role's command table, in
// any session state.
func CommandWords(role Role) []string {
	var words []string
	for _, entry := range commandTable(role) {
		words = append(words, entry.name)
	}
	return words
}

// WithModerates returns the accounts with the patterns of the groups one
// of them moderates replaced, without the disk sync of a user command.
func (accounts ReaderAccounts) WithModerates(t *testing.T, username, patterns string) ReaderAccounts {
	t.Helper()
	policy, err := groups.Compile(patterns)
	if err != nil {
		t.Fatal(err)
	}
	account := accounts[username]
	account.Moderates, account.moderates = patterns, policy
	next := maps.Clone(accounts)
	next[username] = account
	return next
}
