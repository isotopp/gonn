package nntp_test

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
)

// The AUTHINFO USER/PASS exchange of RFC 4643 §2.3, with the answers that
// cost no password check.
func TestAuthInfoStateMachine(t *testing.T) {
	for _, test := range []struct {
		mode         mode
		user, secret string
	}{
		{transitMode, feedUser, feedSecret},
		{readerMode, readerUser, readerSecret},
	} {
		t.Run(string(test.mode), func(t *testing.T) {
			c := newTestSite(t, siteOptions{}).session(test.mode, encryptedState)
			c.do("AUTHINFO PASS "+test.secret, 482)
			for _, bad := range []string{"AUTHINFO", "AUTHINFO SASL PLAIN", "AUTHINFO GENERIC x", "AUTHINFO USERS " + test.user} {
				c.write(bad + "\r\n")
				c.expectLine("501 Expected AUTHINFO USER or PASS")
			}
			// A refused USER forgets the earlier one.
			c.do("AUTHINFO USER "+test.user, 381)
			for _, bad := range []string{"AUTHINFO USER", "AUTHINFO USER  ", "AUTHINFO USER two words", "AUTHINFO USER " + strings.Repeat("u", 256)} {
				c.write(bad + "\r\n")
				c.expectLine("501 Expected an authentication username")
			}
			c.do("AUTHINFO PASS "+test.secret, 482)
			// So does an empty PASS.
			c.do("AUTHINFO USER "+test.user, 381)
			c.write("AUTHINFO PASS\r\n")
			c.expectLine("501 Expected an authentication password")
			c.do("AUTHINFO PASS "+test.secret, 482)
			// A later USER replaces an earlier one; the keywords are
			// case-insensitive.
			c.do("AUTHINFO USER someone-else", 381)
			c.do("authinfo user "+test.user, 381)
			c.do("AUTHINFO pass "+test.secret, 281)
			c.do("AUTHINFO USER "+test.user, 502)
			c.do("AUTHINFO PASS "+test.secret, 502)
		})
	}
}

// A PASS line may exceed the 512-byte command limit; it is checked as a
// password, not refused as too long.
func TestLongPasswordIsChecked(t *testing.T) {
	c := newTestSite(t, siteOptions{}).dial(true)
	c.do("AUTHINFO USER "+feedUser, 381)
	c.do("AUTHINFO PASS "+strings.Repeat("p", 600), 481)
}

// Three refused logins end the session.
func TestThirdRefusedLoginEndsTheSession(t *testing.T) {
	c := newTestSite(t, siteOptions{}).dial(true)
	c.login(feedUser, "wrong", 481)
	c.login("unknown-login", feedSecret, 481)
	c.login(feedUser, " "+feedSecret, 481) // Leading blanks belong to the password.
	c.expectClosed()
}

// Each mode accepts only its own logins.
func TestLoginsAreRefusedByTheOtherMode(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	transit := s.dial(true)
	transit.login(readerUser, readerSecret, 481)
	reader := s.switched(true)
	reader.login(feedUser, feedSecret, 481)
	reader.login(disabledReader, readerSecret, 481)
}

// Turning reader mode off ends a reader-mode session that waits for its
// login.
func TestReaderLoginsNeedReaderMode(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.switched(true)
	s.service.SetReaderMode(false)
	c.expectClosed()
}

// And one that has logged in.
func TestReaderSessionEndsWithReaderMode(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.reader()
	s.service.SetReaderMode(false)
	c.expectClosed()
}

// A reader whose access ends while logged in is refused with 480, and the
// session ends.
func TestReaderSessionEndsWhenItsAccessEnds(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	settings := s.settings
	settings.Accounts = reader.Accounts{disabledReader: fixtures.readers[disabledReader]}
	s.access.Publish(settings)
	c.do("MODE READER", 201) // Posting is no longer permitted.
	c.do("GROUP "+carriedGroup, 480)
	c.expectClosed()
}

// A peer whose inbound feed is paused is refused after its password is
// checked.
func TestPausedFeedLoginIsRefused(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.flow.Publish(withInbound(t, fixtures.registry, true))
	c := s.dial(true)
	c.login(feedUser, feedSecret, 400)
	c.expectClosed()
}

// Pausing a peer lets the article in transfer finish, then ends the
// session.
func TestPausedFeedFinishesItsTransfer(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.dial(true)
	c.login(feedUser, feedSecret, 281)
	const id = "<during-pause@example.net>"
	c.do("IHAVE "+id, 335)
	s.flow.Publish(withInbound(t, fixtures.registry, true))
	c.write(wire(feedArticle(id, carriedGroup, "body\r\n")))
	c.expect(235)
	c.expectClosed()
	if !s.filed(id) {
		t.Fatal("the article in transfer was not filed")
	}
}

func withInbound(t *testing.T, registry peers.Registry, paused bool) peers.Registry {
	t.Helper()
	peer, _ := registry.Lookup(feedPeer)
	peer.InboundPaused = paused
	next, err := registry.WithPeer(peer)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// A locked-out address is refused with 481 even with the right password,
// as with a wrong one.
func TestLockedOutAddressIsRefused(t *testing.T) {
	failures := loginguard.New(loginguard.Options{DelayAfter: 1000, LockoutAfter: 2}, nil, nil)
	var told []string // Runs before the reply.
	failures.OnFailure(func(service, name string, _ netip.Addr) { told = append(told, service+" "+name) })
	s := newTestSite(t, siteOptions{failures: failures})
	c := s.dial(true)
	c.login(feedUser, "wrong", 481)
	c.login(feedUser, "wrong", 481)
	c = s.dial(true)
	c.login(feedUser, feedSecret, 481)
	// What was not checked is no failure.
	if want := "transit " + feedUser; !slices.Equal(told, []string{want, want}) {
		t.Errorf("told of %q", told)
	}
}
