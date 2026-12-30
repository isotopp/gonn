package nntp_test

import (
	"fmt"
	"io"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/loginguard"
	"gonn/internal/password"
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

// Guesses at one name from several sessions of one address wait one after the
// other. The peer gets in from its own address after the delay of its name.
func TestGuessesFromSeveralSessionsWaitInLine(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.Options{DelayAfter: 1, MaxDelay: 8 * time.Second, LockoutAfter: 20}, nil, nil)
		s := newTestSite(t, siteOptions{failures: failures})
		var guesses sync.WaitGroup
		var mu sync.Mutex
		var last time.Duration
		for range 4 {
			guesses.Go(func() {
				took := timedLogin(s, "192.0.2.1", "wrong", 481)
				mu.Lock()
				defer mu.Unlock()
				last = max(last, took)
			})
		}
		guesses.Wait()
		if want := (1 + 2 + 4) * time.Second; last != want {
			t.Errorf("the last of 4 guesses was answered after %s; want %s", last, want)
		}
		if took := timedLogin(s, "192.0.2.2", feedSecret, 281); took != 8*time.Second {
			t.Errorf("the peer got in after %s; want 8s", took)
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
			failures.Fail(tcpAddress("198.51.100.1").AddrPort().Addr(), feedUser)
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
					failures.Fail(tcpAddress("203.0.113.9").AddrPort().Addr(), feedUser)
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
