package nntp

import (
	"net"
	"time"
)

// Serve starts a session on conn as a listener does for a connection it
// accepted, on an implicit TLS listener when implicit is set. The package
// tests drive sessions over a net.Pipe through it.
func (s *Service) Serve(conn net.Conn, implicit bool) {
	s.admit(s.ctx, conn, implicit)
}

// CommandWords returns the command words of the command table of transit
// mode, or of reader mode, in any session state.
func CommandWords(reader bool) []string {
	mode := transitMode
	if reader {
		mode = readerMode
	}
	var words []string
	for _, entry := range commandTable(mode) {
		words = append(words, entry.name)
	}
	return words
}

// SetSearchWait sets how long an XPAT command waits for others.
func (s *Service) SetSearchWait(wait time.Duration) {
	s.searches.mu.Lock()
	defer s.searches.mu.Unlock()
	s.searches.wait = wait
}

// Searches returns how many XPAT commands run or wait.
func (s *Service) Searches() int {
	s.searches.mu.Lock()
	defer s.searches.mu.Unlock()
	count := 0
	for _, account := range s.searches.accounts {
		count += account.searches
	}
	return count
}
