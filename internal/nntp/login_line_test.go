package nntp_test

import (
	"fmt"
	"io"
	"maps"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/password"
)

// timedLogin starts a session from ip in transit mode, logs in with the peer's
// name, checks the code of the answer and returns how long it took.
func timedLogin(s *testSite, ip, secret string, code int) time.Duration {
	c := s.dialFrom(tcpAddress(ip), true)
	_ = c.raw.SetDeadline(time.Now().Add(5 * time.Minute))
	c.do("AUTHINFO USER "+feedUser, 381)
	began := time.Now()
	c.do("AUTHINFO PASS "+secret, code)
	return time.Since(began)
}

// attemptLogin connects from ip, sends a login for the peer in one go and returns
// the client with the greeting, if that refuses it, or else the last reply. It
// closes nothing. With patience, it gives up after that time, with an empty reply.
func attemptLogin(s *testSite, ip, user, secret string, patience time.Duration) (c *client, reply string) {
	server, conn := net.Pipe()
	_ = conn.SetDeadline(time.Now().Add(patience))
	s.service.Serve(addressedConn{server, tcpAddress(ip)}, true)
	c = &client{t: s.t, raw: conn, conn: conn}
	c.handshake()
	line := func() string {
		text, _ := c.r.ReadString('\n')
		return strings.TrimSpace(text)
	}
	if greeting := line(); !strings.HasPrefix(greeting, "201 ") {
		return c, greeting
	}
	if _, err := io.WriteString(c.conn, "AUTHINFO USER "+user+"\r\n"); err != nil {
		return c, ""
	}
	line()
	if _, err := io.WriteString(c.conn, "AUTHINFO PASS "+secret+"\r\n"); err != nil {
		return c, ""
	}
	return c, line()
}

// oldSecret is a wrong password that takes no time to check: it is not UTF-8.
const oldSecret = "\xff"

// device tries a wrong password for name again and again until stop is closed, on
// several connections at once, and gives up on each try after its patience.
func device(s *testSite, ip, name string, connections int, patience time.Duration, stop <-chan struct{}) {
	for {
		var tries sync.WaitGroup
		for range connections {
			tries.Go(func() {
				c, _ := attemptLogin(s, ip, name, oldSecret, patience)
				_ = c.raw.Close()
			})
		}
		select {
		case <-stop:
			tries.Wait()
			return
		case <-time.After(patience + 1070*time.Millisecond): // Seldom at a full minute.
		}
		tries.Wait()
	}
}

// A device with an old password gives up after some time and connects again. What it
// leaves behind must not take the places before login of its address: others behind it
// get in.
func TestAbandonedLoginsTakeFewPlaces(t *testing.T) {
	// The count of the address ends in this time, and begins anew.
	const minutes = 14
	for _, test := range []struct {
		devices, connections int
		patience             time.Duration
	}{
		{1, 1, 20 * time.Second}, {1, 2, 20 * time.Second}, {1, 1, 40 * time.Second}, {1, 2, 40 * time.Second},
		{3, 1, 20 * time.Second}, {1, 8, 20 * time.Second},
	} {
		t.Run(fmt.Sprintf("%d devices, %d connections, %s", test.devices, test.connections, test.patience), func(t *testing.T) {
			t.Parallel()
			inBubble(t, func(t *testing.T) {
				failures := loginguard.New(loginguard.DefaultOptions(), nil, nil)
				s := newTestSite(t, siteOptions{failures: failures, sessionLimit: 256, loginsPerAddress: 8})
				stop := make(chan struct{})
				var devices sync.WaitGroup
				for i := range test.devices {
					devices.Go(func() { device(s, "192.0.2.1", fmt.Sprintf("device%d", i), test.connections, test.patience, stop) })
					time.Sleep(1700 * time.Millisecond)
				}
				refused := map[string]int{}
				for range minutes {
					time.Sleep(time.Minute)
					c, reply := attemptLogin(s, "192.0.2.1", feedUser, feedSecret, time.Minute)
					if !strings.HasPrefix(reply, "281 ") {
						refused[reply]++
					}
					_ = c.raw.Close()
				}
				close(stop)
				devices.Wait()
				if len(refused) > 0 {
					t.Errorf("of %d good logins, these were refused: %v", minutes, refused)
				}
			})
		})
	}
}

// The failures of a peer and those of a reader with the same name count apart.
func TestAReaderDoesNotShareTheFailuresOfAPeer(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.DefaultOptions(), nil, nil)
		s := newTestSite(t, siteOptions{failures: failures})
		c := s.dialFrom(tcpAddress("192.0.2.1"), true)
		c.login(readerUser, "wrong", 481)
		c = s.dialFrom(tcpAddress("192.0.2.1"), true)
		c.do("MODE READER", 201)
		for range 2 {
			c.login(readerUser, "wrong", 481)
		}
		failed := func(account loginguard.Account) (n int) {
			// From elsewhere, only the count of the account itself makes it wait.
			elsewhere := tcpAddress("198.51.100.1").AddrPort().Addr()
			for ; n < 10; n++ {
				if delay, _ := failures.Check(elsewhere, account); delay > 0 {
					return loginguard.DefaultDelayAfter - n
				}
				failures.Fail(tcpAddress("198.51.100.2").AddrPort().Addr(), account)
			}
			return -1
		}
		if peer, reader := failed(loginguard.Peer(readerUser)), failed(loginguard.Reader(readerUser)); peer != 1 || reader != 2 {
			t.Errorf("%d failures count for the peer and %d for the reader; want 1 and 2", peer, reader)
		}
	})
}

// slowSite is a site where the peer's name failed so often from 192.0.2.1 that its
// next attempt waits for 30 seconds.
func slowSite(t *testing.T) *testSite {
	failures := loginguard.New(loginguard.DefaultOptions(), nil, nil)
	for range 12 {
		failures.Fail(tcpAddress("192.0.2.1").AddrPort().Addr(), loginguard.Peer(feedUser))
	}
	return newTestSite(t, siteOptions{failures: failures, loginsPerAddress: 8})
}

// Once the wrong attempts stop, the right password waits for the one whose turn it is,
// and for its own delay. The other attempts are gone, also if their clients are not.
func TestTheRightPasswordWaitsForOneAbandonedAttempt(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		s := slowSite(t)
		var wrong sync.WaitGroup
		for range 7 {
			wrong.Go(func() {
				c, _ := attemptLogin(s, "192.0.2.1", feedUser, "old", time.Second)
				_ = c.raw.Close()
			})
		}
		wrong.Wait()
		if took := timedLogin(s, "192.0.2.1", feedSecret, 281); took > time.Minute {
			t.Errorf("the right password got in after %s; want at most a minute", took)
		}
	})
}

// A client that opens eight connections at once with the right password, after such
// failures, gets in with the first. One more waits for it and then gets in too. The
// others are told at once that they can come back later, and then need not wait.
func TestManyGoodLoginsAfterFailures(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		s := slowSite(t)
		var logins sync.WaitGroup
		var mu sync.Mutex
		answers := map[string]int{}
		for range 8 {
			logins.Go(func() {
				began := time.Now()
				c, reply := attemptLogin(s, "192.0.2.1", feedUser, feedSecret, 5*time.Minute)
				if strings.HasPrefix(reply, "400 ") {
					c.expectClosed()
				}
				mu.Lock()
				answers[fmt.Sprintf("%s after %s", reply, time.Since(began))]++
				mu.Unlock()
			})
		}
		logins.Wait()
		want := map[string]int{
			"281 Authentication accepted after 30s":               2,
			"400 Authentication temporarily unavailable after 0s": 6,
		}
		if !maps.Equal(answers, want) {
			t.Errorf("answers %v; want %v", answers, want)
		}
		if took := timedLogin(s, "192.0.2.1", feedSecret, 281); took != 0 {
			t.Errorf("a login after that waited for %s", took)
		}
	})
}

// Guesses at one name from several sessions of one address do not run side by side: one
// has its turn, the latest waits, and the others are not checked. The peer gets in from
// its own address after the delay of its name.
func TestGuessesFromSeveralSessionsWaitInLine(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.Options{DelayAfter: 1, MaxDelay: 8 * time.Second, LockoutAfter: 20}, nil, nil)
		s := newTestSite(t, siteOptions{failures: failures})
		var guesses sync.WaitGroup
		var checked atomic.Int32
		// Five at a time for a minute.
		for range 5 {
			guesses.Go(func() {
				for began := time.Now(); time.Since(began) < time.Minute; time.Sleep(time.Second / 2) {
					c, reply := attemptLogin(s, "192.0.2.1", feedUser, "wrong", time.Hour)
					if strings.HasPrefix(reply, "481 ") {
						checked.Add(1)
					}
					_ = c.raw.Close()
				}
			})
		}
		guesses.Wait()
		// After 0, 1, 2 and 4 seconds, and then each 8.
		if n := checked.Load(); n < 8 || n > 12 {
			t.Errorf("%d guesses were checked in a minute; want about 10", n)
		}
		if took := timedLogin(s, "192.0.2.2", feedSecret, 281); took != 8*time.Second {
			t.Errorf("the peer got in after %s; want 8s", took)
		}
	})
}

// Attempts that were on their way when their address was locked out are not checked any
// more, and look like a wrong password.
func TestALockoutEndsTheLoginsUnderWay(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		const left, atOnce, burst = 2, 4, 30
		failures := loginguard.New(loginguard.Options{DelayAfter: 1000, LockoutAfter: 20}, nil, nil)
		for i := range 20 - left {
			failures.Fail(tcpAddress("192.0.2.1").AddrPort().Addr(), loginguard.Peer(fmt.Sprintf("before%d", i)))
		}
		s := newTestSite(t, siteOptions{failures: failures, sessionLimit: 2 * burst, loginsPerAddress: burst})
		var checked atomic.Int32
		password.SetVerifyHook(func() { checked.Add(1); time.Sleep(time.Second / 10) })
		defer password.SetVerifyHook(nil)
		var guesses sync.WaitGroup
		for i := range burst {
			guesses.Go(func() {
				if _, reply := attemptLogin(s, "192.0.2.1", fmt.Sprintf("name%d", i), "wrong", time.Minute); !strings.HasPrefix(reply, "481 ") {
					t.Errorf("guess %d got %q", i, reply)
				}
			})
		}
		guesses.Wait()
		if n := checked.Load(); n < left || n >= left+atOnce {
			t.Errorf("%d passwords were checked; the lockout comes after %d", n, left)
		}
	})
}

// The delay of a name can be longer than the login deadline. Then a login that
// waited for it still gets a place for its password check if all are taken at that
// moment. Otherwise a stranger could keep a peer out.
func TestALoginPastItsDeadlineWaitsForAPlace(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.Options{DelayAfter: 1, MaxDelay: 30 * time.Second}, nil, nil)
		s := newTestSite(t, siteOptions{failures: failures})
		for range 10 {
			failures.Fail(tcpAddress("198.51.100.1").AddrPort().Addr(), loginguard.Peer(feedUser))
		}
		password.SetVerifyHook(func() { time.Sleep(2 * time.Second) })
		defer password.SetVerifyHook(nil)
		var others sync.WaitGroup
		for _, ip := range []string{"198.51.100.2", "198.51.100.3", "198.51.100.4", "198.51.100.5"} {
			others.Go(func() {
				time.Sleep(29 * time.Second)
				c := s.dialFrom(tcpAddress(ip), true)
				c.login("nobody-"+ip, "wrong", 481)
			})
		}
		if took := timedLogin(s, "192.0.2.2", feedSecret, 281); took != 33*time.Second {
			t.Errorf("the peer got in after %s; want 33s", took)
		}
		others.Wait()
	})
}

// While many sessions of one network wait for their password check, a peer from
// elsewhere waits for one or two.
func TestAFullLineOfLoginsHoldsUpNoPeer(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		const hash = time.Second
		s := newTestSite(t, siteOptions{sessionLimit: 128})
		password.SetVerifyHook(func() { time.Sleep(hash) })
		defer password.SetVerifyHook(nil)
		var crowd sync.WaitGroup
		for i := range 28 {
			crowd.Go(func() {
				c := s.dialFrom(tcpAddress(fmt.Sprintf("2001:db8:1:%x::1", i)), true)
				c.login(fmt.Sprintf("guess%d", i), "wrong", 481)
			})
		}
		time.Sleep(hash / 2)
		if took := timedLogin(s, "192.0.2.2", feedSecret, 281); took >= 3*hash {
			t.Errorf("the peer got in after %s; want less than %s", took, 3*hash)
		}
		crowd.Wait()
	})
}

// A session that is closed for another while its login waits, whatever it waits
// for, holds up nobody afterwards: it leaves the line of its name, the slots for
// password checks and its place among the sessions.
func TestADisplacedLoginLeavesEveryLine(t *testing.T) {
	const (
		limit   = 20 // So ten sessions may wait for their login.
		delay   = 8 * time.Second
		hash    = 5 * time.Second
		address = "198.51.100.1"
	)
	attempt := func(c *client, user string) {
		c.do("AUTHINFO USER "+user, 381)
		c.write("AUTHINFO PASS wrong\r\n")
	}
	for name, test := range map[string]struct {
		failed int // Failures of the peer's name before.
		// wait brings the first session to where it waits, and returns the others
		// that it needs.
		wait func(s *testSite, first *client) []*client
		// after is what others do once the first is gone. It returns how many of
		// them have logged in.
		after func(t *testing.T, s *testSite) int
	}{
		"in the line of its name": {4, func(s *testSite, first *client) []*client {
			running := s.dialFrom(tcpAddress(address), true)
			attempt(running, feedUser)
			synctest.Wait()
			attempt(first, feedUser)
			return []*client{running}
		}, func(t *testing.T, s *testSite) int {
			if took := timedLogin(s, address, feedSecret, 281); took != 2*delay {
				t.Errorf("the next in line got in after %s; want %s", took, 2*delay)
			}
			return 1
		}},
		"in its delay": {4, func(s *testSite, first *client) []*client {
			attempt(first, feedUser)
			return nil
		}, func(t *testing.T, s *testSite) int {
			if took := timedLogin(s, address, feedSecret, 281); took != delay {
				t.Errorf("the next got in after %s; want %s", took, delay)
			}
			return 1
		}},
		"for a slot": {0, func(s *testSite, first *client) (busy []*client) {
			for i := range 4 {
				c := s.dialFrom(tcpAddress(fmt.Sprintf("198.51.100.%d", 10+i)), true)
				attempt(c, fmt.Sprintf("guess%d", i))
				busy = append(busy, c)
			}
			synctest.Wait()
			attempt(first, feedUser)
			return busy
		}, func(t *testing.T, s *testSite) int {
			time.Sleep(hash) // All four slots are free then.
			var logins sync.WaitGroup
			for i := range 4 {
				logins.Go(func() {
					if took := timedLogin(s, fmt.Sprintf("192.0.2.%d", i), feedSecret, 281); took != hash {
						t.Errorf("a login beside three others took %s; want %s", took, hash)
					}
				})
			}
			logins.Wait()
			return 4
		}},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				failures := loginguard.New(loginguard.Options{DelayAfter: 1, MaxDelay: delay}, nil, nil)
				s := newTestSite(t, siteOptions{sessionLimit: limit, failures: failures})
				for range test.failed {
					failures.Fail(tcpAddress("203.0.113.9").AddrPort().Addr(), loginguard.Peer(feedUser))
				}
				password.SetVerifyHook(func() {
					if test.failed == 0 {
						time.Sleep(hash)
					}
				})
				defer password.SetVerifyHook(nil)

				first := s.dialFrom(tcpAddress(address), true)
				others := test.wait(s, first)
				synctest.Wait()
				var idle []*client
				for i := len(others) + 1; i < limit/2; i++ {
					idle = append(idle, s.dialFrom(tcpAddress(fmt.Sprintf("198.51.100.%d", 100+i)), false))
				}
				if got := s.service.OpenSessions(); got != limit/2 {
					t.Fatalf("%d sessions are open; want %d", got, limit/2)
				}
				newcomer := s.dialFrom(tcpAddress("203.0.113.1"), false)
				began := time.Now()
				first.expectClosed()
				synctest.Wait()
				if took := time.Since(began); took != 0 {
					t.Errorf("the session ended after %s", took)
				}
				if got := s.service.OpenSessions(); got != limit/2 {
					t.Errorf("%d sessions are open after one took the place of another; want %d", got, limit/2)
				}
				for _, c := range append(idle, newcomer) {
					_ = c.raw.Close()
				}
				for _, c := range others {
					go func() { _, _ = io.Copy(io.Discard, c.conn) }()
				}
				synctest.Wait()
				in := test.after(t, s)
				for _, c := range others {
					_ = c.raw.Close()
				}
				s.eventually(func() bool { return s.service.OpenSessions() == in })
			})
		})
	}
}

// A login that gives way to a later one gives back its place among the sessions, once,
// also if it is closed for another session while its client does not take the answer.
func TestALoginThatGivesWayFreesItsPlace(t *testing.T) {
	for name, displaced := range map[string]bool{"answered": false, "closed for another": true} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				failures := loginguard.New(loginguard.Options{DelayAfter: 1, MaxDelay: 8 * time.Second}, nil, nil)
				for range 4 {
					failures.Fail(tcpAddress("192.0.2.1").AddrPort().Addr(), loginguard.Peer(feedUser))
				}
				s := newTestSite(t, siteOptions{failures: failures, sessionLimit: 8}) // Four may wait.
				count := func(when string, open, waiting int) {
					t.Helper()
					synctest.Wait()
					if o, w := s.service.OpenSessions(), s.service.WaitingSessions(); o != open || w != waiting {
						t.Errorf("%s: %d sessions, %d before login; want %d, %d", when, o, w, open, waiting)
					}
				}
				attempt := func(c *client) {
					c.do("AUTHINFO USER "+feedUser, 381)
					c.write("AUTHINFO PASS " + feedSecret + "\r\n")
					synctest.Wait()
				}
				way := s.dialFrom(tcpAddress("192.0.2.1"), true)
				running, latest := s.dialFrom(tcpAddress("192.0.2.1"), true), s.dialFrom(tcpAddress("192.0.2.1"), true)
				attempt(running)
				attempt(way)
				count("in line", 3, 3)
				attempt(latest) // Now way has to go.
				if displaced {
					idle := s.dialFrom(tcpAddress("192.0.2.2"), false)
					newcomer := s.dialFrom(tcpAddress("203.0.113.1"), false)
					synctest.Wait() // Else way can still send the answer that waits in its pipe.
					way.expectClosed()
					count("closed", 4, 4)
					_, _ = idle.raw.Close(), newcomer.raw.Close()
				} else {
					way.expectLine("400 Authentication temporarily unavailable")
					way.expectClosed()
				}
				count("gone", 2, 2)
				running.expect(281)
				latest.expect(281)
				count("logged in", 2, 0)
			})
		})
	}
}
