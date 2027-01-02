package weblogin_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/weblogin"
	"github.com/isotopp/gonn/internal/webserver"
)

// A login that waits longer than the server's timeouts still gets its
// answer. On HTTP/2 a write timeout ends the request while it waits, so the
// deadlines must move before the wait. Otherwise a stranger who causes a long
// delay for a name keeps its owner out. Network and time are those of a synctest
// bubble: a real handshake can take longer than a timeout that is short enough for
// a test.
func TestAWaitOutlastsTheTimeoutsOfTheServer(t *testing.T) {
	t.Parallel()
	const wait = 3 * webserver.Timeout
	client := netip.MustParseAddr("192.0.2.1") // of httptest.NewTestServer
	for name, test := range map[string]struct {
		delay  time.Duration
		busy   bool
		line   bool
		status int
	}{
		"others in line":       {line: true, status: http.StatusServiceUnavailable},
		"delay after failures": {delay: wait, status: http.StatusOK},
		"no slot in time":      {busy: true, status: http.StatusServiceUnavailable},
	} {
		for _, http2 := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", HTTP/2", false: ", HTTP/1.1"}[http2], func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					failures := loginguard.New(loginguard.Options{Window: time.Hour, DelayAfter: 1, MaxDelay: max(test.delay, time.Nanosecond)}, time.Now, nil)
					if test.line {
						defer failures.Join(client, loginguard.Reader("alice")).Leave()
					}
					for range 20 {
						if test.delay > 0 {
							failures.Fail(netip.MustParseAddr("198.51.100.1"), loginguard.Reader("alice"))
						}
					}
					stopping := make(chan struct{})
					defer close(stopping)
					gate := weblogin.New(failures, stopping)
					gate.SetWait(wait)
					release := make(chan struct{})
					if test.busy {
						for i := range 4 {
							go gate.CheckReader(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), "test", fmt.Sprintf("holder%d", i), func() bool {
								<-release
								return true
							})
						}
						synctest.Wait()
					}
					server := httptest.NewTestServer(t, nil)
					server.EnableHTTP2 = http2
					server.Config = webserver.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if refusal := gate.CheckReader(w, r, "test", "alice", func() bool { return true }); refusal != nil {
							w.WriteHeader(refusal.Status)
						}
					}))
					defer server.Close()
					defer close(release)
					began := time.Now()
					response, err := server.Client().Post("https://news.example/login", "", nil)
					if err != nil {
						t.Fatal(err)
					}
					defer response.Body.Close()
					if _, err := io.Copy(io.Discard, response.Body); err != nil || response.StatusCode != test.status {
						t.Errorf("status %d over %s, %v; want %d", response.StatusCode, response.Proto, err, test.status)
					}
					if took := time.Since(began); took < wait || response.ProtoAtLeast(2, 0) != http2 {
						t.Errorf("answered after %s over %s; want a wait of %s", took, response.Proto, wait)
					}
				})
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
		for i := range burst {
			logins.Go(func() {
				r := httptest.NewRequest(http.MethodPost, "/", nil)
				refusal := gate.CheckReader(httptest.NewRecorder(), r, "test", fmt.Sprintf("name%d", i), func() bool {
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

// Guesses at one name wait in line, whatever other logins come from the address. Who
// waits too long is told to come back later, and the owner gets in from elsewhere.
func TestGuessesAtOneNameWaitInLine(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		gate := weblogin.New(loginguard.New(loginguard.DefaultOptions(), nil, nil), nil)
		gate.SetWait(20 * time.Second)
		login := func(address, name string, right bool) (status int, took time.Duration) {
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			r.RemoteAddr = address + ":1"
			began := time.Now()
			refusal := gate.CheckReader(httptest.NewRecorder(), r, "test", name, func() bool {
				time.Sleep(50 * time.Millisecond)
				return right
			})
			if refusal == nil {
				return http.StatusOK, time.Since(began)
			}
			return refusal.Status, time.Since(began)
		}
		var mu sync.Mutex
		answers := map[int]int{}
		var guesses sync.WaitGroup
		for range 200 {
			guesses.Go(func() {
				status, took := login("192.0.2.1", "alice", false)
				if took > time.Minute+45*time.Second {
					t.Errorf("a guess was answered after %s", took)
				}
				mu.Lock()
				answers[status]++
				mu.Unlock()
			})
		}
		for range 60 {
			time.Sleep(time.Second)
			if status, took := login("192.0.2.1", "mallory", true); status != http.StatusOK || took > 2*time.Second {
				t.Errorf("another reader at the address got %d after %s", status, took)
			}
		}
		if status, took := login("192.0.2.2", "alice", true); status != http.StatusOK || took > 31*time.Second {
			t.Errorf("the owner elsewhere got %d after %s", status, took)
		}
		guesses.Wait()
		if n := answers[http.StatusUnauthorized]; n > 13 || n+answers[http.StatusServiceUnavailable] != 200 {
			t.Errorf("answers %v; want at most 13 guesses checked", answers)
		}
	})
}

// The attempts of a locked-out address leave one line a minute in the log, with their
// number. Each failure before has its own line, for fail2ban. The client sees no
// difference. The test needs the log for itself.
func TestALockedOutAddressDoesNotFillTheLog(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	synctest.Test(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.Options{DelayAfter: 100, LockoutAfter: 20}, nil, loginguard.LogEvent)
		gate := weblogin.New(failures, nil)
		login := func(i int) int {
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			return gate.CheckReader(httptest.NewRecorder(), r, "web-reader", fmt.Sprintf("name%d", i), func() bool { return false }).Status
		}
		for i := range 20 {
			if status := login(i); status != http.StatusUnauthorized {
				t.Fatalf("failure %d got %d", i+1, status)
			}
		}
		for i := range 1000 {
			if status := login(i); status != http.StatusTooManyRequests {
				t.Fatalf("attempt %d of the locked-out address got %d", i+1, status)
			}
			if i%500 == 499 {
				failures.Sweep() // As the daemon does each minute.
			}
		}
	})
	for text, want := range map[string]int{
		`msg="login failed"`: 20, `msg="login lockout refused attempts" addr=192.0.2.1 count=500`: 2, "\n": 23,
	} {
		if got := strings.Count(log.String(), text); got != want {
			t.Errorf("%q is %d times in the log; want %d", text, got, want)
		}
	}
}

// Each of the three logins on the web counts for an account of its own kind.
func TestLoginsOnTheWebCountByKind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failures := loginguard.New(loginguard.Options{DelayAfter: 1}, nil, nil)
		gate := weblogin.New(failures, nil)
		type check func(http.ResponseWriter, *http.Request, string, string, func() bool) *weblogin.Refusal
		for name, test := range map[string]struct {
			check   check
			account func(string) loginguard.Account
		}{
			"reader": {gate.CheckReader, loginguard.Reader},
			"peer":   {gate.CheckPeer, loginguard.Peer},
			"admin":  {gate.CheckAdmin, loginguard.Admin},
		} {
			elsewhere := netip.MustParseAddr("198.51.100.1")
			if delay, _ := failures.Check(elsewhere, test.account("kris")); delay != 0 {
				t.Errorf("%s: failures of others count", name)
			}
			test.check(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), "test", "kris", func() bool { return false })
			if delay, _ := failures.Check(elsewhere, test.account("kris")); delay == 0 {
				t.Errorf("%s: the failure does not count", name)
			}
		}
	})
}
