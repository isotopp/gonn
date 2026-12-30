package nntp_test

import (
	"fmt"
	"sync"
	"testing"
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
