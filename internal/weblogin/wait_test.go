package weblogin_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/loginguard"
	"gonn/internal/weblogin"
)

// A login that waits longer than the server's timeouts still gets its
// answer. On HTTP/2 a write timeout ends the request while it waits, so the
// deadlines must move before the wait. Otherwise a stranger who causes a long
// delay for a name keeps its owner out.
func TestAWaitOutlastsTheTimeoutsOfTheServer(t *testing.T) {
	t.Parallel()
	const timeout, wait = 100 * time.Millisecond, 300 * time.Millisecond
	for name, test := range map[string]struct {
		delay  time.Duration
		busy   bool
		status int
	}{
		"delay after failures": {delay: wait, status: http.StatusOK},
		"no slot in time":      {busy: true, status: http.StatusServiceUnavailable},
	} {
		for _, http2 := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", HTTP/2", false: ", HTTP/1.1"}[http2], func(t *testing.T) {
				t.Parallel()
				failures := loginguard.New(loginguard.Options{Window: time.Hour, DelayAfter: 1, MaxDelay: test.delay}, time.Now, nil)
				for range 20 {
					if test.delay > 0 {
						failures.Fail(netip.MustParseAddr("192.0.2.1"), "alice")
					}
				}
				stopping := make(chan struct{})
				defer close(stopping)
				gate := weblogin.New(failures, stopping)
				gate.SetWait(wait)
				release := make(chan struct{})
				holding := make(chan struct{})
				server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					hold := r.URL.Path == "/hold"
					refusal := gate.Check(w, r, "test", map[bool]string{true: "holder", false: "alice"}[hold], func() bool {
						if hold {
							holding <- struct{}{}
							<-release
						}
						return true
					})
					if refusal != nil {
						w.WriteHeader(refusal.Status)
					}
				}))
				server.EnableHTTP2 = http2
				server.Config.ReadTimeout, server.Config.WriteTimeout = timeout, timeout
				server.StartTLS()
				defer server.Close()
				defer close(release)
				if test.busy {
					for range 4 {
						go func() {
							if response, err := server.Client().Get(server.URL + "/hold"); err == nil {
								_ = response.Body.Close()
							}
						}()
						<-holding
					}
				}
				response, err := server.Client().Post(server.URL+"/login", "", nil)
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				if _, err := io.Copy(io.Discard, response.Body); err != nil || response.StatusCode != test.status {
					t.Errorf("status %d over %s, %v; want %d", response.StatusCode, response.Proto, err, test.status)
				}
			})
		}
	}
}

// Logins that were on their way when their address was locked out are not checked any
// more. Otherwise one burst has as many guesses as there are hashes in web.login-wait.
func TestALockoutEndsTheWaitingLogins(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const lockoutAfter, atOnce, burst = 6, 4, 100
		failures := loginguard.New(loginguard.Options{LockoutAfter: lockoutAfter}, nil, nil)
		gate := weblogin.New(failures, nil)
		gate.SetWait(time.Hour)
		var checked, refused atomic.Int32
		var logins sync.WaitGroup
		for range burst {
			logins.Go(func() {
				r := httptest.NewRequest(http.MethodPost, "/", nil)
				refusal := gate.Check(httptest.NewRecorder(), r, "test", "alice", func() bool {
					checked.Add(1)
					time.Sleep(time.Second)
					return false
				})
				if refusal.Status == http.StatusTooManyRequests && refusal.RetryAfter > 0 {
					refused.Add(1)
				}
			})
		}
		logins.Wait()
		// Those that are checked at the moment of the lockout still end.
		if n := checked.Load(); n < lockoutAfter || n >= lockoutAfter+atOnce {
			t.Errorf("%d passwords were checked; the lockout comes after %d", n, lockoutAfter)
		}
		if checked.Load()+refused.Load() != burst {
			t.Errorf("%d checked and %d locked out, of %d", checked.Load(), refused.Load(), burst)
		}
	})
}
