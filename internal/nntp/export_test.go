package nntp

import "net"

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
