package management_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/userdb"
)

func TestASubscriptionNeedsALoginOfThatPeer(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct {
		name         string
		peer         string
		login        string
		secret       string
		want         int
		wantVerifies int32
	}{
		{"no credentials", "upstream", "", "", http.StatusUnauthorized, 0},
		{"unknown name", "upstream", "no-such-login", feedSecret, http.StatusUnauthorized, 1},
		{"wrong secret", "upstream", feedLogin, "wrong-secret", http.StatusUnauthorized, 1},
		{"another login's secret", "upstream", feedLogin, operatorSecret, http.StatusUnauthorized, 1},
		{"the peer's inbound login", "upstream", feedLogin, feedSecret, http.StatusOK, 1},
		{"a dedicated login of the peer", "upstream", operatorLogin, operatorSecret, http.StatusOK, 1},
		{"another peer's login", "upstream", downLogin, downSecret, http.StatusForbidden, 1},
		{"a dedicated login for another peer", "down", operatorLogin, operatorSecret, http.StatusForbidden, 1},
		{"a peer that does not exist", "nobody", feedLogin, feedSecret, http.StatusForbidden, 1},
		{"an invalid peer name", "Not_Valid!", feedLogin, feedSecret, http.StatusNotFound, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := h.verifier.calls.Load()
			got := h.do(request{path: subscriptionPath(c.peer), name: c.login, secret: c.secret})
			if got.status != c.want {
				t.Fatalf("GET %s as %q = %d, want %d: %s", c.peer, c.login, got.status, c.want, got.body)
			}
			if verifies := h.verifier.calls.Load() - before; verifies != c.wantVerifies {
				t.Errorf("the login was verified %d times, want %d", verifies, c.wantVerifies)
			}
			if c.want == http.StatusNotFound {
				return
			}
			if cache := got.header.Get("Cache-Control"); cache != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cache)
			}
			challenge := got.header.Get("WWW-Authenticate")
			if c.want == http.StatusUnauthorized && !strings.HasPrefix(challenge, "Basic realm=") {
				t.Errorf("401 without a Basic challenge: %q", challenge)
			}
			if c.want != http.StatusUnauthorized && challenge != "" {
				t.Errorf("%d with a challenge: %q", c.want, challenge)
			}
		})
	}
}

// A failed login does not tell an unknown name from a known one with the
// wrong secret: each costs one verification and gets the same reply.
func TestAnUnknownNameGetsTheReplyOfAWrongSecret(t *testing.T) {
	h := newHarness(t)
	wrong := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: "wrong-secret"})
	unknown := h.do(request{path: subscriptionPath("upstream"), name: "no-such-login", secret: "wrong-secret"})
	if wrong.text() != unknown.text() {
		t.Fatalf("an unknown name got\n%s\nwhile a wrong secret got\n%s", unknown.text(), wrong.text())
	}
	if calls := h.verifier.calls.Load(); calls != 2 {
		t.Fatalf("two failed logins were verified %d times, want 2", calls)
	}
}

func TestDisabledManagementRefusesAValidLogin(t *testing.T) {
	h := newHarness(t)
	h.daemon.set(func(d *fakeDaemon) { d.web.Enabled = false })
	got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret})
	if got.status != http.StatusUnauthorized || !strings.HasPrefix(got.header.Get("WWW-Authenticate"), "Basic ") {
		t.Fatalf("a login with management disabled got %d %v, want 401 with a challenge", got.status, got.header)
	}
}

func TestARotatedOrRemovedLoginNoLongerWorks(t *testing.T) {
	h := newHarness(t)
	get := func(secret string, want int) {
		t.Helper()
		if got := h.do(request{path: subscriptionPath("upstream"), name: operatorLogin, secret: secret}); got.status != want {
			t.Fatalf("GET with secret %q = %d, want %d", secret, got.status, want)
		}
	}
	withUsers := func(users ...peers.ManagementUser) {
		t.Helper()
		h.daemon.set(func(d *fakeDaemon) {
			peer, _ := d.registry.Lookup("upstream")
			peer.ManagementUsers = users
			next, err := d.registry.WithPeer(peer)
			if err != nil {
				t.Fatal(err)
			}
			d.registry = next
		})
	}
	get(operatorSecret, http.StatusOK)

	// A rotation changes the verifier, and the fake verifier the secret.
	withUsers(peers.ManagementUser{Username: operatorLogin, Verifier: otherVerifier})
	h.verifier.setSecret(operatorLogin, "rotated-secret")
	get(operatorSecret, http.StatusUnauthorized)
	get("rotated-secret", http.StatusOK)

	withUsers()
	get("rotated-secret", http.StatusUnauthorized)
}

// otherVerifier is a second well-formed verifier, of no known secret.
const otherVerifier = "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// The harness fakes the verifier; without the fake the login costs a real
// Argon2 hash. This is the only test that pays for it.
func TestTheDefaultVerifierChecksTheSecret(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(o *management.Options) { o.VerifyLogin = nil })
	if got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: "fixture-secret"}); got.status != http.StatusOK {
		t.Fatalf("the right secret got %d, want 200", got.status)
	}
	if got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret}); got.status != http.StatusUnauthorized {
		t.Fatalf("a wrong secret got %d, want 401", got.status)
	}
	if calls := h.verifier.calls.Load(); calls != 0 {
		t.Fatalf("the fake verifier was called %d times", calls)
	}
}

func TestRepeatedFailuresAreDelayedThenLockedOut(t *testing.T) {
	const delay = 50 * time.Millisecond
	failures := loginguard.New(loginguard.Options{
		DelayAfter: 1, MaxDelay: delay, LockoutAfter: 3, Lockout: 90 * time.Second,
	}, nil, nil)
	h := newHarness(t, func(o *management.Options) { o.LoginFailures = failures })
	attempt := func(name, secret string) (reply, time.Duration) {
		t.Helper()
		started := time.Now()
		got := h.do(request{path: subscriptionPath("upstream"), name: name, secret: secret})
		return got, time.Since(started)
	}

	if got, _ := attempt(feedLogin, "wrong-1"); got.status != http.StatusUnauthorized {
		t.Fatalf("failure 1 got %d, want 401", got.status)
	}
	for _, guess := range []string{"wrong-2", "wrong-3"} {
		got, took := attempt(feedLogin, guess)
		if got.status != http.StatusUnauthorized {
			t.Fatalf("%s got %d, want 401", guess, got.status)
		}
		if took < delay {
			t.Fatalf("%s was answered after %s, want a delay of %s", guess, took, delay)
		}
	}
	verified := h.verifier.calls.Load()

	// Three failures lock the address out: even the right secret is
	// refused, without a verification.
	got, _ := attempt(feedLogin, feedSecret)
	if got.status != http.StatusTooManyRequests || got.header.Get("Retry-After") != "90" {
		t.Fatalf("a locked-out login got %d, Retry-After %q; want 429 and 90", got.status, got.header.Get("Retry-After"))
	}
	if calls := h.verifier.calls.Load(); calls != verified {
		t.Fatalf("a locked-out login was verified")
	}
}

func TestASuccessfulLoginClearsTheFailures(t *testing.T) {
	failures := loginguard.New(loginguard.Options{DelayAfter: 100, LockoutAfter: 2}, nil, nil)
	h := newHarness(t, func(o *management.Options) { o.LoginFailures = failures })
	// Without the reset after each success, the second failure would lock
	// the address out and the last login would get 429.
	for i, attempt := range []struct {
		secret string
		want   int
	}{{"wrong", 401}, {feedSecret, 200}, {"wrong", 401}, {feedSecret, 200}} {
		if got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: attempt.secret}); got.status != attempt.want {
			t.Fatalf("attempt %d got %d, want %d", i+1, got.status, attempt.want)
		}
	}
}

// Four logins verify at once; the fifth waits for a free slot, and is
// answered once one frees.
func TestALoginWaitsForAHashingSlot(t *testing.T) {
	h := newHarness(t)
	type result struct {
		reply reply
		err   error
	}
	start := func(name, secret string) <-chan result {
		done := make(chan result, 1)
		go func() {
			got, err := h.try(request{path: subscriptionPath("upstream"), name: name, secret: secret})
			done <- result{got, err}
		}()
		return done
	}
	var holders []<-chan result
	for range 4 {
		holders = append(holders, start(feedLogin, holdSecret))
	}
	for range holders {
		select {
		case <-h.verifier.entered:
		case <-time.After(time.Minute):
			t.Fatal("the holding logins did not reach the verifier")
		}
	}
	// An unknown name waits for a slot as a known one does.
	waiting := []<-chan result{start(feedLogin, feedSecret), start("no-such-login", feedSecret)}
	// A window for a login that skipped the queue to answer; nothing
	// signals "still waiting", so this is a bounded look for the
	// absence of a reply, not a wait for an event.
	time.Sleep(100 * time.Millisecond)
	for _, w := range waiting {
		select {
		case got := <-w:
			t.Fatalf("a login with every slot busy was answered: %+v", got)
		default:
		}
	}
	if calls := h.verifier.calls.Load(); calls != 4 {
		t.Fatalf("%d verifications with four slots", calls)
	}

	h.verifier.unblock()
	for i, want := range []int{http.StatusOK, http.StatusUnauthorized} {
		if got := <-waiting[i]; got.err != nil || got.reply.status != want {
			t.Fatalf("waiting login %d got %d, %v; want %d", i, got.reply.status, got.err, want)
		}
	}
	for _, holder := range holders {
		if got := <-holder; got.err != nil || got.reply.status != http.StatusUnauthorized {
			t.Fatalf("a holding login got %d, %v; want 401", got.reply.status, got.err)
		}
	}
}

func TestMetricsOverHTTPSNeedTheBearerToken(t *testing.T) {
	h := newHarness(t)
	get := func(header http.Header, want int) reply {
		t.Helper()
		got := h.do(request{path: "/metrics", header: header})
		if got.status != want {
			t.Fatalf("GET /metrics with %v = %d, want %d: %s", header, got.status, want, got.body)
		}
		if cache := got.header.Get("Cache-Control"); cache != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", cache)
		}
		return got
	}
	bearer := func(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }

	// Without a token file the endpoint does not exist.
	get(bearer("fixture-token"), http.StatusNotFound)

	tokenFile := filepath.Join(h.site, "metrics.token")
	h.setTokenFile("metrics.token")
	// A token file that is missing or readable by others is not used.
	get(bearer("fixture-token"), http.StatusServiceUnavailable)
	get(nil, http.StatusUnauthorized)
	if err := os.WriteFile(tokenFile, []byte("fixture-token\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tokenFile, 0o640); err != nil {
		t.Fatal(err)
	}
	get(bearer("fixture-token"), http.StatusServiceUnavailable)
	if err := os.Chmod(tokenFile, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, header := range []http.Header{
		nil,
		bearer("wrong-token"),
		bearer("fixture-token-and-more"),
		{"Authorization": {"bearer fixture-token"}},
		// A peer's login is not enough to read every peer's metrics.
		{"Authorization": {"Basic ZmVlZC1sb2dpbjpmZWVkLXNlY3JldA=="}},
	} {
		got := get(header, http.StatusUnauthorized)
		if challenge := got.header.Get("WWW-Authenticate"); !strings.HasPrefix(challenge, "Bearer ") {
			t.Errorf("401 without a Bearer challenge: %q", challenge)
		}
	}
	if calls := h.verifier.calls.Load(); calls != 0 {
		t.Errorf("a metrics request verified a login %d times", calls)
	}
	// The right token's 200, with the counters, stays a daemon test: the
	// counters need the real subsystems.
}

func TestTheSubscriptionAppNeedsNoLogin(t *testing.T) {
	h := newHarness(t)
	got := h.do(request{path: "/peers/v1/"})
	if got.status != http.StatusOK || !strings.Contains(got.body, "Peer subscriptions") {
		t.Fatalf("GET /peers/v1/ = %d: %.200s", got.status, got.body)
	}
	if policy := got.header.Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'self'") {
		t.Errorf("the app has Content-Security-Policy %q", policy)
	}
}

// Behind a trusted proxy each client has its own count, and the proxy none.
func TestFailuresBehindAProxyCountForTheClient(t *testing.T) {
	failures := loginguard.New(loginguard.Options{DelayAfter: 100, LockoutAfter: 2}, nil, nil)
	h := newHarness(t, func(o *management.Options) { o.LoginFailures = failures })
	attempt := func(from, secret string, want int) {
		t.Helper()
		got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: secret, header: http.Header{"X-Forwarded-For": {from}}})
		if got.status != want {
			t.Fatalf("a login from %s got %d, want %d", from, got.status, want)
		}
	}
	h.proxies = "127.0.0.0/8"
	h.reload(true, false)
	attempt("192.0.2.1", "wrong", http.StatusUnauthorized)
	attempt("192.0.2.1", "wrong", http.StatusUnauthorized)
	attempt("192.0.2.1", feedSecret, http.StatusTooManyRequests)
	attempt("192.0.2.2", feedSecret, http.StatusOK)

	// A reload that trusts no proxy any more makes the header worthless.
	h.proxies = ""
	h.reload(true, false)
	attempt("192.0.2.1", feedSecret, http.StatusOK)
}

// The readers' and the peers' logins share the four slots.
func TestReaderLoginsShareTheHashingSlots(t *testing.T) {
	h := newHarness(t, func(o *management.Options) {
		o.Readers = reader.New(reader.Options{}, reader.Settings{})
		o.Users = userdb.Open(o.Site)
	})
	h.reload(true, true)
	h.service.SetLoginWait(50 * time.Millisecond)
	done := make(chan error, 4)
	for range 4 {
		go func() {
			_, err := h.try(request{path: subscriptionPath("upstream"), name: feedLogin, secret: holdSecret})
			done <- err
		}()
	}
	for range 4 {
		<-h.verifier.entered
	}
	login := request{
		method: http.MethodPost, path: "/readers/api/v1/session", body: strings.NewReader(`{"username":"alice","password":"x"}`),
		header: http.Header{"Content-Type": {"application/json"}},
	}
	if got := h.do(login); got.status != http.StatusServiceUnavailable || got.header.Get("Retry-After") != "1" {
		t.Errorf("a reader's login with every slot busy got %s", got.text())
	}
	h.verifier.unblock()
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	login.body = strings.NewReader(`{"username":"alice","password":"x"}`)
	if got := h.do(login); got.status != http.StatusUnauthorized {
		t.Errorf("a reader's login with a free slot got %s", got.text())
	}
	h.reload(true, false)
	if got := h.do(request{path: "/readers/api/v1/session"}); got.status != http.StatusNotFound {
		t.Errorf("the interface of an app that is off answered %s", got.text())
	}
}
