package adminapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/password"
)

func TestASessionFromLoginToLogout(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		login := a.expect(200, "", "POST", "session", loginBody, jsonType)
		if login.body != `{"name":"kris","access":"full"}`+"\n" || len(login.cookies) != 1 {
			t.Fatalf("login: %s", login.text())
		}
		cookie := login.cookies[0]
		if cookie.Name != "__Secure-gonn-admin" || cookie.Path != "/admin/" || !cookie.Secure || !cookie.HttpOnly ||
			cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" {
			t.Errorf("the cookie: %s", cookie.Raw)
		}
		other := a.login("kris")
		if other == cookieHeader(cookie) {
			t.Error("two logins have the same session")
		}
		logout := a.expect(204, "", "DELETE", "session", "", cookieHeader(cookie))
		if len(logout.cookies) != 1 || logout.cookies[0].MaxAge >= 0 || logout.cookies[0].Path != cookie.Path {
			t.Errorf("logout left the cookie: %s", logout.text())
		}
		a.expect(401, "no_session", "GET", "session", "", cookieHeader(cookie))
		a.expect(200, "", "GET", "session", "", other)
		// Of two cookies of the name, one is from somebody else.
		a.expect(401, "no_session", "GET", "session", "", other+"; "+strings.TrimPrefix(cookieHeader(cookie), "Cookie: "))
	})
}

func TestASessionEndsWithTime(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		kris := a.identity("kris")
		idle := a.session(kris)
		for range 3 {
			time.Sleep(maxIdle / 2)
			a.expect(200, "", "GET", "site", "", idle)
		}
		// The page that refreshes itself is no use.
		time.Sleep(maxIdle / 2)
		a.expect(200, "", "GET", "site", "", idle, RefreshHeader+": 1")
		time.Sleep(maxIdle / 2)
		a.expect(401, "no_session", "GET", "site", "", idle, RefreshHeader+": 1")
		a.expect(401, "no_session", "GET", "site", "", idle)

		busy := a.session(kris)
		for range 23 {
			time.Sleep(maxIdle / 2)
			a.expect(200, "", "GET", "site", "", busy)
		}
		time.Sleep(maxIdle / 2)
		a.expect(401, "no_session", "GET", "site", "", busy)
	})
}

// A change of the account counts at the next request, and what has ended does not come
// back.
func TestASessionFollowsItsAccount(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		kris := a.identity("kris")
		for name, change := range map[string]func(admins.Accounts){
			"another password": func(all admins.Accounts) {
				one := all["kris"]
				one.Verifier = otherVerifier
				all["kris"] = one
			},
			"disabled": func(all admins.Accounts) {
				one := all["kris"]
				one.Disabled = true
				all["kris"] = one
			},
			"removed": func(all admins.Accounts) { delete(all, "kris") },
		} {
			cookie := a.session(kris)
			a.publish(change)
			for range 2 {
				if got, err := a.try(t.Context(), "GET", "site", nil, cookie); err != nil || got.code() != "no_session" {
					t.Errorf("%s: %s, %v", name, got.text(), err)
				}
				a.publish(nil)
			}
		}
		cookie := a.session(kris)
		a.publish(func(all admins.Accounts) {
			one := all["kris"]
			one.Access = admins.ReadOnly
			all["kris"] = one
		})
		a.expect(403, "read_only", "GET", "journal", "", cookie)
		a.publish(nil)
		a.expect(200, "", "GET", "journal", "", cookie)
	})
}

// The oldest session goes when there are too many, but one that is over does not count.
func TestTheLimitOfSessions(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		kris, zoe := a.identity("kris"), a.identity("zoe")
		other := a.session(zoe)
		var cookies []string
		for range maxSessions {
			cookies = append(cookies, a.session(kris))
			time.Sleep(time.Second)
		}
		a.expect(200, "", "GET", "site", "", cookies[0])
		cookies = append(cookies, a.session(kris))
		a.expect(401, "no_session", "GET", "site", "", cookies[0])
		for _, cookie := range append(cookies[1:], other) {
			a.expect(200, "", "GET", "site", "", cookie)
		}

		time.Sleep(maxIdle - time.Second)
		a.expect(200, "", "GET", "site", "", cookies[1])
		time.Sleep(time.Second)
		a.session(kris)
		if n := len(a.service.sessions.open); n != 2 {
			t.Errorf("%d sessions are kept; want the used and the new one", n)
		}
		a.expect(200, "", "GET", "site", "", cookies[1])
	})
}

// An unknown name and a wrong password get the same reply after the same wait. Both
// count, and are in the log without the password.
func TestFailedLogins(t *testing.T) {
	log := logged(t)
	testAlone(t, func(t *testing.T, a *api) {
		attempt := func(status int, code, name string, wait time.Duration) string {
			t.Helper()
			began := time.Now()
			got := a.expect(status, code, "POST", "session", `{"name":"`+name+`","password":"wrong-one"}`, jsonType)
			if took := time.Since(began); took != wait || len(got.cookies) != 0 {
				t.Errorf("the login of %s took %s, want %s: %s", name, took, wait, got.text())
			}
			return got.text()
		}
		if wrong, unknown := attempt(401, "login_failed", "kris", 0), attempt(401, "login_failed", "nobody", 0); wrong != unknown {
			t.Errorf("a wrong password got %s\nan unknown name %s", wrong, unknown)
		}
		attempt(401, "login_failed", "nobody", time.Second)
		attempt(401, "login_failed", "nobody", 2*time.Second)
		attempt(429, "locked_out", "kris", 0)
		if got := a.expect(429, "locked_out", "POST", "session", loginBody, jsonType); got.header.Get("Retry-After") == "" {
			t.Error("a lockout without Retry-After")
		}
	})
	if n := strings.Count(log.String(), `msg="login failed" service=admin user=`); n != 4 {
		t.Errorf("%d failures in the log; want 4, without those during the lockout:\n%s", n, log)
	}
	if strings.Contains(log.String(), "wrong-one") || strings.Contains(log.String(), secret) {
		t.Errorf("the log has a password:\n%s", log)
	}
}

// The time of a login does not tell which names there are: each costs one password hash,
// also with an unknown or disabled name. The test needs the hook of the hashes for itself.
func TestEachLoginCostsOneHash(t *testing.T) {
	var hashes atomic.Int32
	password.SetVerifyHook(func() { hashes.Add(1) })
	t.Cleanup(func() { password.SetVerifyHook(nil) })
	testAlone(t, func(t *testing.T, a *api) {
		a.publish(func(accounts admins.Accounts) {
			zoe := accounts["zoe"]
			zoe.Disabled = true
			accounts["zoe"] = zoe
		})
		for _, login := range []struct {
			name, password string
			status         int
			code           string
		}{
			{"nobody", secret, 401, "login_failed"},
			{"zoe", secret, 401, "login_failed"},
			{"kris", "wrong", 401, "login_failed"},
			{"kris", secret, 200, ""},
		} {
			hashes.Store(0)
			a.expect(login.status, login.code, "POST", "session", `{"name":"`+login.name+`","password":"`+login.password+`"}`, jsonType)
			if n := hashes.Load(); n != 1 {
				t.Errorf("the login of %s with %q cost %d hashes; want 1", login.name, login.password, n)
			}
		}
	})
}

// A login is in the log with the name, the access and the address, so that a break-in can
// be found. The use of the session is not.
func TestLoginsAreInTheLog(t *testing.T) {
	log := logged(t)
	testAlone(t, func(t *testing.T, a *api) {
		login := a.expect(200, "", "POST", "session", loginBody, jsonType)
		cookie := "Cookie: " + cookieName + "=" + login.cookies[0].Value
		a.expect(200, "", "GET", "session", "", cookie)
		a.expect(200, "", "GET", "site", "", cookie)
	})
	if n := strings.Count(log.String(), `level=INFO msg="login succeeded" service=admin user=kris access=full addr=`); n != 1 || strings.Count(log.String(), "login succeeded") != 1 {
		t.Errorf("%d logins in the log; want 1:\n%s", n, log)
	}
	if strings.Contains(log.String(), secret) {
		t.Errorf("the log has a password:\n%s", log)
	}
}

// Without an account, the login page can say what to do. The other calls do not.
func TestWithoutAnAccount(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.accounts.Publish(nil)
		for _, method := range []string{"GET", "DELETE"} {
			a.expect(401, "no_accounts", method, "session", "")
		}
		if got := a.expect(401, "no_accounts", "POST", "session", loginBody, jsonType); !strings.Contains(got.body, "gonn admin add") {
			t.Errorf("the text: %s", got.body)
		}
		a.expect(401, "no_session", "GET", "site", "")
	})
}

// Somebody guesses at an admin, and logs in elsewhere on the web in between.
func TestALoginElsewhereDoesNotClearTheGuessesAtAnAdmin(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		elsewhere := func() {
			r := httptest.NewRequest("POST", "/readers/api/v1/session", nil)
			r.RemoteAddr = "192.0.2.1:1" // The clients of httptest.NewTestServer have this address.
			if refusal := a.service.options.Logins.CheckReader(httptest.NewRecorder(), r, "reader", "ann", func() bool { return true }); refusal != nil {
				t.Fatalf("a login elsewhere got %d", refusal.Status)
			}
		}
		const wrong = `{"name":"kris","password":"wrong"}`
		for range 4 {
			elsewhere()
			a.expect(401, "login_failed", "POST", "session", wrong, jsonType)
		}
		a.expect(429, "locked_out", "POST", "session", wrong, jsonType)
	})
}
