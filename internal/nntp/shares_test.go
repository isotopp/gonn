package nntp_test

import (
	"fmt"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/nntp"
)

const (
	refusedWaiting  = "Too many sessions waiting for login"
	refusedSessions = "Too many connections"
	refusedPeer     = "Too many connections of this peer"
	refusedAccount  = "Too many connections of this account"
	refusedReaders  = "Too many connections of readers"
)

// readerLogin is a reader's login, up to the reply with the code.
func (s *testSite) readerLogin(code int) *client {
	s.t.Helper()
	c := s.dial(true)
	c.do("MODE READER", 201)
	c.login(readerUser, readerSecret, code)
	return c
}

// peerLogin is a peer's login, up to the reply with the code.
func (s *testSite) peerLogin(code int) *client {
	s.t.Helper()
	c := s.dial(true)
	c.login(feedUser, feedSecret, code)
	return c
}

// refusedLogin checks that a right password is refused for the reason, with 400,
// and that the session ends.
func (c *client) refusedLogin(user, secret, reason string) {
	c.t.Helper()
	c.do("AUTHINFO USER "+user, 381)
	c.exchange("AUTHINFO PASS "+secret, "400 "+reason)
	c.expectClosed()
}

// Sessions of one network that never log in do not keep others out: the oldest of
// them goes when somebody comes from elsewhere. Within that network a newcomer is
// refused, so more connections gain nothing.
func TestOneNetworkDoesNotTakeAllPlacesBeforeTheLogin(t *testing.T) {
	const limit = 16 // So eight may wait.
	for name, address := range map[string]string{
		"IPv6, each from another /64":  "2001:db8:1:%x::1",
		"IPv4, each from another host": "198.51.100.%d",
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				s := legacySite{testSite: newTestSite(t, siteOptions{sessionLimit: limit, loginsPerAddress: 8})}
				from := func(i int) net.Addr { return tcpAddress(fmt.Sprintf(address, i)) }
				var waiting []*client
				for i := range limit / 2 {
					waiting = append(waiting, s.dialFrom(from(i), false))
				}
				s.refusedFrom(from(100), refusedWaiting)

				peer := s.dialFrom(tcpAddress("203.0.113.1"), true)
				waiting[0].expectClosed()
				peer.login(feedUser, feedSecret, 281)
				waiting[1].do("HELP", 100)
				waiting[1].block()

				// The place of the peer is free again. After one of the network has
				// taken it, the next peer gets the place of the second.
				s.dialFrom(from(101), false)
				s.refusedFrom(from(102), refusedWaiting)
				s.dialFrom(tcpAddress("2001:db8:2::1"), true).login(feedUser, feedSecret, 281)
				waiting[1].expectClosed()
				waiting[2].do("CAPABILITIES", 101)
			})
		})
	}
}

// An address that has its share of waiting sessions gets no other's place.
func TestAnAddressOverItsLimitDisplacesNobody(t *testing.T) {
	s := legacySite{testSite: newTestSite(t, siteOptions{sessionLimit: 8, loginsPerAddress: 1})}
	var waiting []*client
	for i := range 3 {
		waiting = append(waiting, s.dialFrom(tcpAddress(fmt.Sprintf("10.0.0.%d", i)), false))
	}
	s.dialFrom(foreignAddress, false)
	s.refusedFrom(foreignAddress, "Too many sessions waiting for login from your address")
	for _, c := range waiting {
		c.do("CAPABILITIES", 101)
	}
}

// A session gives its place back at once, whatever it does when it has to go: in
// the TLS handshake, or while its login is delayed after failures.
func TestADisplacedSessionEndsAtOnce(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.Options{Window: time.Hour, DelayAfter: 1, MaxDelay: time.Minute}, nil, nil)
		s := newTestSite(t, siteOptions{sessionLimit: 4, failures: failures})
		start := time.Now()

		server, handshaking := net.Pipe()
		t.Cleanup(func() { _ = handshaking.Close() })
		s.service.Serve(addressedConn{server, tcpAddress("198.51.100.1")}, true)
		delayed := s.dialFrom(tcpAddress("198.51.100.2"), true)
		for range 2 {
			failures.Fail(netip.MustParseAddr("198.51.100.2"), loginguard.Peer(feedUser))
		}
		delayed.do("AUTHINFO USER "+feedUser, 381)
		delayed.write("AUTHINFO PASS " + feedSecret + "\r\n")
		synctest.Wait()

		first, second := s.dialFrom(tcpAddress("203.0.113.1"), true), s.dialFrom(tcpAddress("192.0.2.1"), true)
		synctest.Wait()
		if _, err := handshaking.Write([]byte("x")); err == nil {
			t.Error("the session in the handshake is still there")
		}
		delayed.expectClosed()
		if took := time.Since(start); took != 0 {
			t.Errorf("the sessions ended after %v", took)
		}
		first.login("nobody", "wrong", 481)
		second.login(readerUser, readerSecret, 481)
	})
}

// One reader account has as many sessions as the setting says. A change holds for
// the next login, and a place is free again when a session ends.
func TestAReaderAccountHasALimitOfSessions(t *testing.T) {
	s := newTestSite(t, siteOptions{sessionLimit: 64, loginsPerAddress: 64})
	var open []*client
	for range 16 {
		open = append(open, s.readerLogin(281))
	}
	s.switched(true).refusedLogin(readerUser, readerSecret, refusedAccount)
	open[0].do("QUIT", 205)
	open[0].expectClosed()
	s.eventually(func() bool { return s.service.SessionsOfReaders() == 15 })
	s.readerLogin(281)
	s.sessions.Publish(nntp.Settings{Registry: fixtures.registry, PathIdentity: pathIdentity, SessionsPerReader: 17})
	s.readerLogin(281)
	s.switched(true).refusedLogin(readerUser, readerSecret, refusedAccount)
	open[1].do("DATE", 111) // Those that are open go on.
}

// A quarter of the sessions is never for readers, and no peer has more than a
// quarter, so each finds room beside the other.
func TestReadersAndPeersHaveTheirSharesOfTheSessions(t *testing.T) {
	s := newTestSite(t, siteOptions{sessionLimit: 8})
	for range 6 {
		s.readerLogin(281)
	}
	s.switched(true).refusedLogin(readerUser, readerSecret, refusedReaders)
	s.eventually(func() bool { return s.service.OpenSessions() == 6 })
	first := s.peerLogin(281)
	second := s.peerLogin(281)
	s.dialRefused(refusedSessions)
	first.do("QUIT", 205)
	s.eventually(func() bool { return s.service.OpenSessions() == 7 })
	s.peerLogin(281)
	second.do("MODE STREAM", 203)

	s = newTestSite(t, siteOptions{sessionLimit: 8})
	s.peerLogin(281)
	s.peerLogin(281)
	s.dial(true).refusedLogin(feedUser, feedSecret, refusedPeer)
	s.readerLogin(281)
}

// When readers have all they may have, and connections that never log in the rest,
// a peer still gets in.
func TestAPeerGetsInWhenAllSessionsAreTaken(t *testing.T) {
	s := legacySite{testSite: newTestSite(t, siteOptions{sessionLimit: 8})}
	for range 6 {
		s.readerLogin(281)
	}
	oldest := s.dialFrom(tcpAddress("198.51.100.1"), false)
	s.dialFrom(tcpAddress("198.51.100.2"), false)
	s.refusedFrom(tcpAddress("198.51.100.3"), refusedSessions)
	peer := s.dialFrom(tcpAddress("203.0.113.1"), true)
	oldest.expectClosed()
	peer.login(feedUser, feedSecret, 281)
}

// So does a legacy peer, also from the network that the others are in: its address
// is its login.
func TestALegacyPeerGetsInWhenAllSessionsAreTaken(t *testing.T) {
	s := newLegacySite(t, siteOptions{sessionLimit: 2})
	oldest := s.dialFrom(tcpAddress("192.0.2.100"), false)
	s.readerLogin(281)
	s.legacy().do("MODE STREAM", 203)
	oldest.expectClosed()
}

// A site with very few sessions serves a reader and a peer: one after the other
// with one session, and at the same time with more.
func TestVeryFewSessionsServeReadersAndPeers(t *testing.T) {
	for limit := 1; limit <= 3; limit++ {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			s := newTestSite(t, siteOptions{sessionLimit: limit})
			reader := s.readerLogin(281)
			if limit == 1 {
				s.dialRefused(refusedSessions)
				reader.do("QUIT", 205)
				s.eventually(func() bool { return s.service.OpenSessions() == 0 })
			}
			peer := s.peerLogin(281)
			peer.do("MODE STREAM", 203)
			peer.do("QUIT", 205)
			s.eventually(func() bool { return s.service.OpenSessions() < limit })
			s.dial(true)
		})
	}
}

// eventually waits until a session that has ended is counted no more.
func (s *testSite) eventually(done func() bool) {
	s.t.Helper()
	for deadline := time.Now().Add(closeWait); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			s.t.Fatal("the places of ended sessions stay taken")
		}
	}
}
