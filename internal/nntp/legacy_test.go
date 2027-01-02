package nntp_test

import (
	"bufio"
	"net"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/legacyaddr"
	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/peers"
)

// The legacy peer of these tests, its addresses, and one of nobody.
const legacyPeer = "inn"

var (
	legacyAddress  = tcpAddress("192.0.2.1")
	foreignAddress = tcpAddress("198.51.100.1")
)

func tcpAddress(ip string) *net.TCPAddr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(ip), 40000))
}

// legacyRegistry is the registry of the fixtures with the legacy peer, which
// connects from the sources. Without any it has no legacy peer.
func legacyRegistry(t *testing.T, paused bool, sources ...string) peers.Registry {
	t.Helper()
	if len(sources) == 0 {
		return fixtures.registry
	}
	peer := peers.Peer{Name: legacyPeer, InboundPaused: paused, PathIdentities: []string{feedIdentity}, Legacy: &peers.Legacy{}}
	for _, text := range sources {
		source, err := peers.ParseLegacySource(text)
		if err != nil {
			t.Fatal(err)
		}
		peer.Legacy.From = append(peer.Legacy.From, source)
	}
	registry, err := fixtures.registry.WithPeer(peer)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

// legacySite is a test site with the legacy peer.
type legacySite struct {
	*testSite
	book *legacyaddr.Book
}

func newLegacySite(t *testing.T, options siteOptions) legacySite {
	t.Helper()
	registry := legacyRegistry(t, false, "192.0.2.0/28")
	// It has no names, so nothing asks the resolver.
	book := legacyaddr.Start(t.Context(), registry, nil)
	t.Cleanup(book.Stop)
	options.legacyPeer = book.Peer
	s := legacySite{newTestSite(t, options), book}
	s.publish(registry)
	return s
}

// publish hands out a registry in the order of the daemon.
func (s legacySite) publish(registry peers.Registry) {
	s.book.Publish(registry)
	s.flow.Publish(registry)
	s.sessions.Publish(nntp.Settings{Registry: registry, PathIdentity: pathIdentity})
}

// legacy is a session of the legacy peer, before TLS.
func (s legacySite) legacy() *client {
	s.t.Helper()
	return s.dialFrom(legacyAddress, false)
}

// take sends an article with TAKETHIS and checks the code of the reply.
func (c *client) take(id string, code int) {
	c.t.Helper()
	wait := c.writeAsync("TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, "body\r\n")))
	c.expect(code)
	if err := wait(); err != nil {
		c.t.Fatal(err)
	}
}

var (
	plainCapabilities  = []string{"VERSION 2", "STARTTLS", "MODE-READER"}
	legacyCapabilities = []string{"VERSION 2", "STARTTLS", "IHAVE", "STREAMING", "MODE-READER"}
	plainHelp          = []string{"CAPABILITIES", "HELP", "MODE READER", "QUIT", "STARTTLS"}
)

// A legacy peer feeds at once, and its articles are filed as from the peer.
func TestLegacyPeerFeedsWithoutTLSAndLogin(t *testing.T) {
	for _, address := range []string{"192.0.2.1", "::ffff:192.0.2.1"} {
		t.Run(address, func(t *testing.T) {
			s := newLegacySite(t, siteOptions{})
			c := s.dialFrom(tcpAddress(address), false)
			if c.greeting != "201 gonn ready" {
				t.Errorf("greeting %q", c.greeting)
			}
			expectLines(t, c.capabilities(), legacyCapabilities...)
			c.exchange("MODE STREAM", "203 Streaming permitted")
			const streamed, offered, looped = "<streamed@example.net>", "<offered@example.net>", "<looped@example.net>"
			c.exchange("CHECK "+streamed, "238 "+streamed)
			c.take(streamed, 239)
			c.exchange("CHECK "+streamed, "438 "+streamed)
			c.do("IHAVE "+offered, 335)
			c.write(wire(feedArticle(offered, carriedGroup, "body\r\n")))
			c.expectLine("235 Article transferred")
			if want := []string{legacyPeer + " " + streamed, legacyPeer + " " + offered}; !slices.Equal(s.delivery.list(), want) {
				t.Errorf("queued %q, want %q", s.delivery.list(), want)
			}
			// The Path check knows the site's own name.
			c.do("IHAVE "+looped, 335)
			c.write(wire("Path: " + pathIdentity + "!" + feedArticle(looped, carriedGroup, "body\r\n")[len("Path: "):]))
			c.expectLine("437 Article rejected: Path already names this site")
			c.do("QUIT", 205)
			c.expectClosed()
		})
	}
}

// From another address, and on the port for implicit TLS from any, nothing is
// different from a site without legacy peers.
func TestOnlyTheAddressOnTheSTARTTLSPortMakesALegacyPeer(t *testing.T) {
	s := newLegacySite(t, siteOptions{})
	for _, c := range []struct {
		name         string
		remote       net.Addr
		implicit     bool
		code         int
		capabilities []string
	}{
		{"another address", foreignAddress, false, 483, plainCapabilities},
		{"no address", nil, false, 483, plainCapabilities},
		{"implicit TLS", legacyAddress, true, 480, []string{"VERSION 2", "AUTHINFO USER", "MODE-READER"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			session := s.dialFrom(c.remote, c.implicit)
			expectLines(t, session.capabilities(), c.capabilities...)
			for _, command := range []string{"MODE STREAM", "CHECK <id@example.net>", "IHAVE <id@example.net>", "HEAD <id@example.net>"} {
				session.do(command, c.code)
			}
			session.do("TAKETHIS <id@example.net>", c.code)
			session.expectClosed()
		})
	}
}

// Of all the commands gonn has, a legacy peer may use those for feeding, and
// none for reading. HELP lists those that run. The words come from the
// command tables, so a new command is refused here until it is let in.
func TestLegacyPeerMayOnlyFeed(t *testing.T) {
	s := newLegacySite(t, siteOptions{sessionLimit: 1000})
	words := slices.Concat(probeWords, nntp.CommandWords(false), nntp.CommandWords(true))
	slices.Sort(words)
	words = slices.DeleteFunc(slices.Compact(words), func(word string) bool { return word == "MODE" || word == "MODE READER" })
	codes := map[string]int{
		"CAPABILITIES": 101, "HELP": 100, "QUIT": 205, "STARTTLS": 382,
		"CHECK": 501, "IHAVE": 501, "MODE STREAM": 203, "TAKETHIS": 501,
	}
	allowed := []string{"MODE READER"}
	for word := range codes {
		allowed = append(allowed, word)
	}
	slices.Sort(allowed)
	expectLines(t, s.legacy().help(), allowed...)

	starttls := func(c *client) { c.startTLS() }
	modeReader := func(c *client) { c.do("MODE READER", 201) }
	for _, state := range []struct {
		name    string
		steps   []func(*client)
		allowed map[string]int
		refused int
	}{
		{"at once", nil, codes, 483},
		{"after MODE READER", []func(*client){modeReader}, map[string]int{"CAPABILITIES": 101, "HELP": 100, "QUIT": 205, "STARTTLS": 382}, 483},
		{"after STARTTLS", []func(*client){starttls}, map[string]int{"CAPABILITIES": 101, "HELP": 100, "QUIT": 205, "STARTTLS": 502, "AUTHINFO": 501}, 480},
		{"after both", []func(*client){modeReader, starttls}, map[string]int{"CAPABILITIES": 101, "HELP": 100, "QUIT": 205, "STARTTLS": 502, "AUTHINFO": 501, "MODE STREAM": 501}, 480},
	} {
		t.Run(state.name, func(t *testing.T) {
			for _, word := range words {
				c := s.legacy()
				for _, step := range state.steps {
					step(c)
				}
				wait := c.writeAsync(word + "\r\n")
				if word == "TAKETHIS" && state.name == "at once" {
					_ = wait()
					wait = c.writeAsync(".\r\n") // The session reads the article.
				}
				got := code(c)
				want, allowed := state.allowed[word]
				if !allowed {
					want = state.refused
				}
				// 500 is for what the mode does not have at all.
				if got != want && !(state.refused == 480 && got == 500 && !allowed) {
					t.Errorf("%s answers %d, want %d", word, got, want)
				}
				_ = c.raw.Close()
				_ = wait()
			}
		})
	}
}

// AUTHINFO is refused before TLS from every address, and a legacy peer's
// address opens nothing behind it.
func TestAUTHINFONeedsTLSFromEveryAddress(t *testing.T) {
	s := newLegacySite(t, siteOptions{})
	for name, remote := range map[string]net.Addr{"legacy": legacyAddress, "foreign": foreignAddress} {
		t.Run(name, func(t *testing.T) {
			c := s.dialFrom(remote, false)
			c.exchange("AUTHINFO USER "+feedUser, "483 Encryption required")
			c.exchange("AUTHINFO PASS "+feedSecret, "483 Encryption required")
			c.do("MODE READER", 201)
			c.exchange("AUTHINFO USER "+readerUser, "483 Encryption required")
		})
	}
}

// After STARTTLS or MODE READER the address counts for nothing, and with TLS
// and a login everything works as from any address.
func TestLegacyAddressEndsWithSTARTTLSAndMODEREADER(t *testing.T) {
	s := newLegacySite(t, siteOptions{})

	c := s.legacy()
	const first, second = "<first@example.net>", "<second@example.net>"
	c.take(first, 239)
	c.startTLS()
	expectLines(t, c.capabilities(), "VERSION 2", "AUTHINFO USER", "MODE-READER")
	c.exchange("IHAVE "+second, "480 Authentication required")
	c.login(feedUser, feedSecret, 281)
	c.take(second, 239)
	if want := []string{legacyPeer + " " + first, feedPeer + " " + second}; !slices.Equal(s.delivery.list(), want) {
		t.Errorf("queued %q, want %q", s.delivery.list(), want)
	}

	// The replies of the feed come before the one of MODE READER.
	c = s.legacy()
	const third = "<third@example.net>"
	wait := c.writeAsync("TAKETHIS " + third + "\r\n" + wire(feedArticle(third, carriedGroup, "body\r\n")) + "MODE READER\r\n")
	c.expectLine("239 " + third)
	c.expectLine("201 Reader mode, posting prohibited")
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	expectLines(t, c.capabilities(), "VERSION 2", "STARTTLS", "READER")
	c.exchange("GROUP "+carriedGroup, "483 Encryption required")
	c.exchange("MODE STREAM", "483 Encryption required")
	c.startTLS()
	c.exchange("GROUP "+carriedGroup, "480 Authentication required")
	c.login(readerUser, readerSecret, 281)
	c.do("GROUP "+carriedGroup, 211)
	c.do("ARTICLE "+third, 220)
	c.block()
	c.do("POST", 340)
	c.write(".\r\n")
	c.expect(441)

	// Nothing that happens to the peer ends these sessions.
	left := s.legacy()
	left.startTLS()
	s.publish(legacyRegistry(t, false))
	c.do("DATE", 111)
	left.login(feedUser, feedSecret, 281)
}

// Data after STARTTLS in the same packet is never read as commands.
func TestLegacySTARTTLSWithDataAfterIt(t *testing.T) {
	c := newLegacySite(t, siteOptions{}).legacy()
	c.write("STARTTLS\r\nMODE STREAM\r\n")
	c.expect(580)
	c.expectClosed()
}

// While reader mode is off, MODE READER ends the session, as from any address.
func TestLegacyMODEREADERWhileReaderModeIsOff(t *testing.T) {
	s := newLegacySite(t, siteOptions{})
	s.service.SetReaderMode(false)
	c := s.legacy()
	expectLines(t, c.capabilities(), "VERSION 2", "STARTTLS", "IHAVE", "STREAMING")
	c.exchange("MODE READER", "502 Transit service only")
	c.expectClosed()
}

// The sessions of a legacy peer do not wait for a login, so they leave the
// places for that to others at the same address. One that leaves the state
// takes such a place.
func TestLegacySessionsLeaveTheLoginPlacesToOthers(t *testing.T) {
	const refusal = "400 Too many sessions waiting for login from your address"
	s := newLegacySite(t, siteOptions{loginsPerAddress: 1, sessionLimit: 16})
	reader, starter, feeder := s.legacy(), s.legacy(), s.legacy()
	waiting := s.dialFrom(legacyAddress, true)

	reader.exchange("MODE READER", refusal)
	reader.expectClosed()
	starter.exchange("STARTTLS", refusal)
	starter.expectClosed()
	feeder.do("MODE STREAM", 203)

	waiting.login(feedUser, feedSecret, 281)
	reader = s.legacy()
	reader.do("MODE READER", 201) // Takes the place that the login gave back.
	starter = s.legacy()
	starter.exchange("STARTTLS", refusal)
	starter.expectClosed()
	reader.startTLS()
	reader.login(readerUser, readerSecret, 281)
	starter = s.legacy()
	starter.startTLS()
	starter.do("QUIT", 205)
	starter.expectClosed()
	// Its place is free once the session has ended.
	for deadline := time.Now().Add(closeWait); ; time.Sleep(time.Millisecond) {
		starter = s.legacy()
		starter.write("MODE READER\r\n")
		if code(starter) == 201 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the place of an ended session stays taken")
		}
	}
}

// They count among all the sessions of the service.
func TestLegacySessionsCountAsSessions(t *testing.T) {
	s := newLegacySite(t, siteOptions{sessionLimit: 2})
	s.legacy()
	s.dialFrom(foreignAddress, false)
	s.refusedFrom(foreignAddress, "Too many connections")
}

// refusedFrom checks that a connection from the address is refused.
func (s legacySite) refusedFrom(remote net.Addr, reason string) {
	s.t.Helper()
	server, conn := net.Pipe()
	s.t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(sessionWait)); err != nil {
		s.t.Fatal(err)
	}
	s.service.Serve(addressedConn{server, remote}, false)
	c := &client{t: s.t, raw: conn, conn: conn, r: bufio.NewReader(conn)}
	c.expectLine("400 " + reason)
	c.expectClosed()
}

// A legacy peer has a quarter of the sessions, from all its addresses
// together, and others still get in. A place is free again when a session ends,
// however it does, and when it is one of anybody.
func TestLegacyPeerHasAShareOfTheSessions(t *testing.T) {
	const refusal = "Too many connections of this peer"
	inBubble(t, func(t *testing.T) {
		s := newLegacySite(t, siteOptions{sessionLimit: 8})
		first, second := s.legacy(), s.dialFrom(tcpAddress("192.0.2.2"), false)
		full := func(when string) {
			t.Helper()
			t.Log(when)
			synctest.Wait()
			s.refusedFrom(tcpAddress("192.0.2.3"), refusal)
			s.dialFrom(foreignAddress, false).do("QUIT", 205)
			synctest.Wait()
		}
		full("two sessions")

		first.do("QUIT", 205)
		synctest.Wait()
		first = s.legacy()
		full("one ended")
		_ = first.raw.Close()
		synctest.Wait()
		first = s.legacy()
		full("one was cut off")

		first.startTLS()
		first.login(feedUser, feedSecret, 281)
		reading := s.legacy()
		full("one has TLS and a login")
		reading.do("MODE READER", 201)
		third := s.legacy()
		full("one is in reader mode")
		first.do("QUIT", 205)
		reading.do("QUIT", 205)
		full("those that left gave back no second place")

		s.publish(legacyRegistry(t, true, "192.0.2.0/28"))
		second.expectClosed()
		third.expectClosed()
		s.publish(legacyRegistry(t, false, "192.0.2.0/28"))
		synctest.Wait()
		s.legacy()
		s.legacy()
		full("a pause ended them")
	})
}

// The sessions of a paused legacy peer wait for a login, as those of anybody,
// and have the same limits.
func TestSessionsOfAPausedLegacyPeerWaitForALogin(t *testing.T) {
	const perAddress, total = "Too many sessions waiting for login from your address", "Too many sessions waiting for login"
	inBubble(t, func(t *testing.T) {
		s := newLegacySite(t, siteOptions{sessionLimit: 16, loginsPerAddress: 1})
		s.publish(legacyRegistry(t, true, "192.0.2.0/28"))
		c := s.legacy()
		s.refusedFrom(legacyAddress, perAddress)
		c.do("MODE READER", 201) // Still waits, in the same place.
		s.refusedFrom(legacyAddress, perAddress)
		c.startTLS()
		c.login(readerUser, readerSecret, 281)
		c = s.legacy()
		c.exchange("MODE STREAM", "400 Inbound feed temporarily unavailable")
		synctest.Wait()
		c = s.legacy()
		c.startTLS()
		s.refusedFrom(legacyAddress, perAddress)
		c.do("QUIT", 205)
		synctest.Wait()
		s.legacy()
	})
	inBubble(t, func(t *testing.T) {
		s := newLegacySite(t, siteOptions{sessionLimit: 4})
		s.publish(legacyRegistry(t, true, "192.0.2.0/28"))
		s.legacy()
		s.dialFrom(foreignAddress, false)
		s.refusedFrom(legacyAddress, total)
		s.refusedFrom(foreignAddress, total)
	})
}

// inBubble runs a test in a synctest bubble, where time passes only while all
// sessions wait.
func inBubble(t *testing.T, test func(*testing.T)) {
	t.Helper()
	synctest.Test(t, test)
}

// The login deadline is not for a legacy peer that feeds, but it begins when
// the session leaves the state.
func TestLegacySessionGetsALoginDeadlineWhenItLeaves(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		s := newLegacySite(t, siteOptions{})
		const deadline = 5 * time.Second
		s.sessions.Publish(nntp.Settings{Registry: legacyRegistry(t, false, "192.0.2.0/28"), PathIdentity: pathIdentity, LoginDeadline: deadline})
		c := s.legacy()
		time.Sleep(deadline + time.Second)
		c.do("MODE STREAM", 203)
		c.do("MODE READER", 201)
		// The deadline from the start of the session is over.
		time.Sleep(deadline - time.Second)
		c.do("DATE", 483)
		time.Sleep(time.Second - time.Nanosecond)
		c.do("DATE", 483)
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		c.expectClosed()
	})
}

// While a transfer runs, MODE READER waits for it as the peer's: a pause or the
// removal of the peer still ends the session, and not before the article is in.
func TestLegacySessionLeavesAfterItsTransfers(t *testing.T) {
	for name, next := range map[string]func(*testing.T) peers.Registry{
		"paused":  func(t *testing.T) peers.Registry { return legacyRegistry(t, true, "192.0.2.0/28") },
		"removed": func(t *testing.T) peers.Registry { return legacyRegistry(t, false) },
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				hold := make(chan struct{})
				s := newLegacySite(t, siteOptions{lookupError: func() error { <-hold; return nil }})
				c := s.legacy()
				const id = "<pipelined@example.net>"
				c.write("TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, "body\r\n")) + "MODE READER\r\n")
				synctest.Wait() // The transfer is held, and MODE READER waits.
				s.publish(next(t))
				synctest.Wait()
				if s.filed(id) {
					t.Fatal("the transfer was not held")
				}
				close(hold)
				c.expectClosed()
				if want := []string{legacyPeer + " " + id}; !slices.Equal(s.delivery.list(), want) {
					t.Errorf("queued %q, want %q", s.delivery.list(), want)
				}
			})
		})
	}
}

// A paused legacy peer gets the reply that one with a login gets after its
// login, when it wants to feed. Anybody else at the address goes on.
func TestPausedLegacyPeer(t *testing.T) {
	s := newLegacySite(t, siteOptions{loginsPerAddress: 1})
	s.publish(legacyRegistry(t, true, "192.0.2.0/28"))
	for _, command := range []string{"MODE STREAM", "CHECK <id@example.net>", "IHAVE <id@example.net>", "TAKETHIS <id@example.net>"} {
		c := s.legacy()
		expectLines(t, c.capabilities(), plainCapabilities...)
		expectLines(t, c.help(), plainHelp...)
		c.exchange("GROUP "+carriedGroup, "483 Encryption required")
		c.exchange(command, "400 Inbound feed temporarily unavailable")
		c.expectClosed()
	}
	c := s.legacy()
	c.do("MODE READER", 201)
	c.startTLS()
	c.login(readerUser, readerSecret, 281)
	c.do("DATE", 111)
}

// A pause, a removal or other sources end the sessions of the peer that they
// concern, after the transfer in progress.
func TestChangesOfALegacyPeerEndItsSessions(t *testing.T) {
	for name, next := range map[string]func(*testing.T) peers.Registry{
		"paused":        func(t *testing.T) peers.Registry { return legacyRegistry(t, true, "192.0.2.0/28") },
		"removed":       func(t *testing.T) peers.Registry { return legacyRegistry(t, false) },
		"other sources": func(t *testing.T) peers.Registry { return legacyRegistry(t, false, "192.0.2.2") },
	} {
		t.Run(name, func(t *testing.T) {
			s := newLegacySite(t, siteOptions{})
			idle, busy, kept := s.legacy(), s.legacy(), s.dialFrom(tcpAddress("192.0.2.2"), false)
			const id = "<during-change@example.net>"
			busy.do("IHAVE "+id, 335)
			s.publish(next(t))
			idle.expectClosed()
			busy.write(wire(feedArticle(id, carriedGroup, "body\r\n")))
			busy.expect(235)
			busy.expectClosed()
			if name == "other sources" {
				kept.do("MODE STREAM", 203)
				s.legacy().do("MODE STREAM", 483)
			} else {
				kept.expectClosed()
			}
		})
	}
}

// If the peer loses the address while the session begins, the session is one
// of anybody.
func TestLegacyPeerThatLosesTheAddressMeanwhile(t *testing.T) {
	asked := 0
	s := newTestSite(t, siteOptions{legacyPeer: func(netip.Addr) (string, bool) {
		asked++
		return legacyPeer, asked == 1
	}})
	s.flow.Publish(legacyRegistry(t, false, "192.0.2.0/28"))
	c := s.dialFrom(legacyAddress, false)
	expectLines(t, c.capabilities(), plainCapabilities...)
	c.do("MODE STREAM", 483)
}

// An address of nobody costs one question.
func TestAddressIsAskedOnceForAForeignConnection(t *testing.T) {
	asked := 0
	s := newTestSite(t, siteOptions{legacyPeer: func(netip.Addr) (string, bool) {
		asked++
		return "", false
	}})
	c := s.dialFrom(foreignAddress, false)
	c.do("MODE STREAM", 483)
	c.startTLS()
	s.dialFrom(foreignAddress, true)
	if asked != 1 {
		t.Errorf("asked %d times, want 1", asked)
	}
}

// Who has several sessions counts once, until the last of them ends. Nobody counts
// before the login, except for a legacy peer, whose address is its login.
func TestConnected(t *testing.T) {
	t.Parallel()
	s := newLegacySite(t, siteOptions{})
	expect := func(what string, peers, readers int) {
		t.Helper()
		deadline := time.Now().Add(sessionWait)
		for {
			gotPeers, gotReaders := s.service.Connected()
			if gotPeers == peers && gotReaders == readers {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d peers and %d readers; want %d and %d", what, gotPeers, gotReaders, peers, readers)
			}
			time.Sleep(time.Millisecond)
		}
	}
	first, second := s.dial(true), s.dial(true)
	expect("before a login", 0, 0)
	first.login(feedUser, feedSecret, 281)
	second.login(feedUser, feedSecret, 281)
	expect("two sessions of a peer", 1, 0)
	reader := s.dial(true)
	reader.do("MODE READER", 201)
	reader.login(readerUser, readerSecret, 281)
	legacy := s.legacy()
	expect("a reader and a legacy peer", 2, 1)
	_ = first.conn.Close()
	_ = legacy.conn.Close()
	expect("one session of the peer left", 1, 1)
	_ = second.conn.Close()
	_ = reader.conn.Close()
	expect("all gone", 0, 0)
	other := s.legacy()
	expect("a legacy peer again", 1, 0)
	other.do("MODE READER", 201)
	expect("a legacy peer that turned into a reader", 0, 0)
}
