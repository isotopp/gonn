package nntp

import (
	"net"
	"time"

	"gonn/internal/peerflow"
)

// legacyFeed is the legacy peer that a new connection is from. The zero value
// is a connection from anybody else. link is nil if the peer is paused. leave
// stops the session from counting as one of the peer.
type legacyFeed struct {
	peer  string
	link  *peerflow.InboundLink
	leave func()
}

// attachLegacy finds out whether conn is from a legacy peer, and registers the
// session with the peer flow if so. On an implicit TLS listener nobody is,
// whatever the address.
func (s *Service) attachLegacy(conn net.Conn, implicit bool) legacyFeed {
	if implicit || s.legacyPeer == nil {
		return legacyFeed{}
	}
	addr := remoteAddr(conn.RemoteAddr())
	name, found := s.legacyPeer(addr)
	if !found {
		return legacyFeed{}
	}
	covered := func() bool {
		peer, found := s.legacyPeer(addr)
		return found && peer == name
	}
	link := s.flow.AttachLegacyInbound(name, covered, func() { _ = conn.Close() })
	if link == nil && !covered() {
		return legacyFeed{} // The peer changed meanwhile. In doubt it is nobody.
	}
	return legacyFeed{peer: name, link: link}
}

// feedsByAddress reports whether the session may feed without TLS and login.
func (s *nntpSession) feedsByAddress() bool {
	return s.legacy != "" && s.inbound != nil
}

// leaveLegacy makes the session of a legacy peer one of anybody, for good: it
// waits for a login from now on, with a login deadline of its own. Transfers
// in progress are finished first, while a pause can still end the session. If
// too many sessions wait already, it returns the reason, and the session must
// end. The session of a paused peer has waited for a login from the start, and
// keeps its deadline.
func (s *nntpSession) leaveLegacy() (refusal *nntpReply) {
	if s.legacy == "" {
		return nil
	}
	s.drainPipeline()
	s.legacy = ""
	s.leavePeer()
	s.disconnected()
	if s.inbound == nil {
		return nil
	}
	s.service.flow.DetachInbound(s.inbound)
	s.inbound = nil
	loggedIn, refusal := s.service.logins.admit(s.conn.RemoteAddr())
	if refusal != nil {
		s.service.refusalLog.refused(s.conn.RemoteAddr(), refusal)
		return refusal
	}
	s.loggedIn = loggedIn
	s.loginBy = time.Now().Add(s.service.access.loginDeadline())
	// If this fails, so does the reply that follows.
	_ = s.conn.SetDeadline(s.loginBy)
	return nil
}
