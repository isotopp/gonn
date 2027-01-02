package weblogin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/weblogin"
)

// Each login that has its answer counts once, for its service and its result.
func TestLoginsAreCountedByServiceAndResult(t *testing.T) {
	type check func(http.ResponseWriter, *http.Request, string, string, func() bool) *weblogin.Refusal
	const addr = "192.0.2.1"
	right, wrong := func() bool { return true }, func() bool { return false }
	try := func(ctx context.Context, login check, from, name string, verify func() bool) {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
		r.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(from), 1).String()
		login(httptest.NewRecorder(), r, "test", name, verify)
	}
	for service, of := range map[loginguard.Service]func(*weblogin.Gate) check{
		loginguard.WebReader: func(g *weblogin.Gate) check { return g.CheckReader },
		loginguard.PeerWeb:   func(g *weblogin.Gate) check { return g.CheckPeer },
		loginguard.AdminWeb:  func(g *weblogin.Gate) check { return g.CheckAdmin },
	} {
		for result, act := range map[loginguard.Result]func(*testing.T, *loginguard.Counter, check){
			loginguard.OK:     func(t *testing.T, _ *loginguard.Counter, login check) { try(t.Context(), login, addr, "kris", right) },
			loginguard.Failed: func(t *testing.T, _ *loginguard.Counter, login check) { try(t.Context(), login, addr, "kris", wrong) },
			loginguard.LockedOut: func(t *testing.T, failures *loginguard.Counter, login check) {
				failures.Fail(netip.MustParseAddr(addr), loginguard.Reader("another"))
				try(t.Context(), login, addr, "kris", right)
			},
			loginguard.Busy: func(t *testing.T, _ *loginguard.Counter, login check) {
				ctx, leave := context.WithCancel(t.Context())
				var all sync.WaitGroup
				for _, from := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3", "198.51.100.4"} {
					all.Go(func() { try(t.Context(), login, from, from, func() bool { time.Sleep(time.Minute); return true }) })
				}
				synctest.Wait()
				all.Go(func() { try(ctx, login, addr, "gone", right) })
				synctest.Wait()
				leave() // One that gives up is not counted.
				try(t.Context(), login, addr, "kris", right)
				all.Wait()
			},
		} {
			t.Run(service.String()+" "+result.String(), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					failures := loginguard.New(loginguard.Options{LockoutAfter: 1}, nil, nil)
					var told atomic.Int64 // For the journal.
					failures.OnFailure(func(string, string, netip.Addr) { told.Add(1) })
					gate := weblogin.New(failures, nil)
					gate.SetWait(20 * time.Second)
					act(t, failures, of(gate))
					var want loginguard.Stats
					want.Logins[service][result] = 1
					switch result {
					case loginguard.Busy:
						want.Logins[service][loginguard.OK] = 4 // Those in the places.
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
