package nntp_test

import (
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/password"
)

// Each login that has its answer counts once, for its mode and its result.
func TestLoginsAreCountedByModeAndResult(t *testing.T) {
	for service, account := range map[loginguard.Service]struct{ user, secret string }{
		loginguard.Transit:    {feedUser, feedSecret},
		loginguard.ReaderNNTP: {readerUser, readerSecret},
	} {
		login := func(s *testSite, ip, user, secret string, code int) {
			c := s.dialFrom(tcpAddress(ip), true)
			_ = c.raw.SetDeadline(time.Now().Add(5 * time.Minute))
			if service == loginguard.ReaderNNTP {
				c.do("MODE READER", 201)
			}
			c.login(user, secret, code)
		}
		for result, act := range map[loginguard.Result]func(*testSite, *loginguard.Counter){
			loginguard.OK:     func(s *testSite, _ *loginguard.Counter) { login(s, "192.0.2.1", account.user, account.secret, 281) },
			loginguard.Failed: func(s *testSite, _ *loginguard.Counter) { login(s, "192.0.2.1", account.user, "wrong", 481) },
			loginguard.LockedOut: func(s *testSite, failures *loginguard.Counter) {
				failures.Fail(tcpAddress("192.0.2.1").AddrPort().Addr(), loginguard.Admin("another"))
				login(s, "192.0.2.1", account.user, account.secret, 481)
			},
			loginguard.Busy: func(s *testSite, _ *loginguard.Counter) {
				password.SetVerifyHook(func() { time.Sleep(time.Minute) })
				defer password.SetVerifyHook(nil)
				var others sync.WaitGroup
				for i := range 4 {
					others.Go(func() { login(s, fmt.Sprintf("198.51.100.%d", i+1), fmt.Sprintf("nobody%d", i), "wrong", 481) })
				}
				synctest.Wait()
				login(s, "192.0.2.1", account.user, account.secret, 400)
				others.Wait()
			},
		} {
			t.Run(service.String()+" "+result.String(), func(t *testing.T) {
				inBubble(t, func(t *testing.T) {
					failures := loginguard.New(loginguard.Options{LockoutAfter: 1}, nil, nil)
					var told atomic.Int64 // For the journal.
					failures.OnFailure(func(string, string, netip.Addr) { told.Add(1) })
					s := newTestSite(t, siteOptions{failures: failures})
					act(s, failures)
					var want loginguard.Stats
					want.Logins[service][result] = 1
					switch result {
					case loginguard.Busy:
						want.Logins[service][loginguard.Failed], want.Locked = 4, 4 // Those in the places.
					case loginguard.Failed, loginguard.LockedOut:
						want.Locked = 1
					}
					if got := failures.Stats(); got != want {
						t.Errorf("counted %+v; want %+v", got, want)
					}
					if got, want := told.Load(), want.Logins[service][loginguard.Failed]; got != want {
						t.Errorf("told of %d failed logins; want %d", got, want)
					}
				})
			})
		}
	}
}
