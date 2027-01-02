package nntp

import (
	"net"
	"time"

	"github.com/isotopp/gonn/internal/searchlimit"
)

// Serve starts a session on conn as a listener does for a connection it
// accepted, on an implicit TLS listener when implicit is set. The package
// tests drive sessions over a net.Pipe through it.
func (s *Service) Serve(conn net.Conn, implicit bool) {
	s.admit(s.ctx, conn, implicit)
}

// Accept serves the connections of listener until it is closed.
func (s *Service) Accept(listener net.Listener) {
	s.accept(&nntpListener{ctx: s.ctx, listener: listener})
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
func (s *Service) SetSearchWait(wait time.Duration) { s.searches.SetWait(wait) }

// Searches returns how many XPAT commands run or wait.
func (s *Service) Searches() int { return s.searches.Searches() }

// SearchLimit returns the limit that the XPAT commands share with the web.
func (s *Service) SearchLimit() *searchlimit.Limit { return s.searches }

// OpenSessions returns how many sessions have a place.
func (s *Service) OpenSessions() int {
	s.places.mu.Lock()
	defer s.places.mu.Unlock()
	return s.places.open
}

// SessionsOfReaders returns how many sessions have logged in as readers.
func (s *Service) SessionsOfReaders() int {
	s.places.mu.Lock()
	defer s.places.mu.Unlock()
	return s.places.reading
}

// WaitingSessions returns how many sessions have a place and have not logged in.
func (s *Service) WaitingSessions() int {
	s.places.mu.Lock()
	defer s.places.mu.Unlock()
	return len(s.places.waiting)
}
