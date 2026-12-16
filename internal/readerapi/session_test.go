package readerapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/userdb"
)

// A login answers as GET /session does and sets the cookie with which the
// next requests are the reader's. Logging out ends the session.
func TestASessionFromLoginToLogout(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "")
		login := a.expect(http.StatusOK, "", "POST", sessionPath, loginBody)
		const want = `{"username":"alice","postIdentity":null,"motd":"Welcome.\n"}` + "\n"
		if login.body != want {
			t.Fatalf("login answered %s; want %s", login.body, want)
		}
		if len(login.cookies) != 1 {
			t.Fatalf("login set the cookies %v", login.cookies)
		}
		cookie := login.cookies[0]
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/readers/" ||
			cookie.Domain != "" || cookie.MaxAge != 30*24*60*60 || !strings.HasPrefix(cookie.Name, "__Secure-") {
			t.Fatalf("cookie attributes: %s", cookie.Raw)
		}

		db, err := a.users.BorrowExisting(t.Context(), accountID)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.ChangeSettings(t.Context(), map[string]json.RawMessage{
			"post-identity": json.RawMessage(`{"name":"Älice","address":"alice@example.net"}`),
		}); err != nil {
			t.Fatal(err)
		}
		db.Return()
		session := a.expect(http.StatusOK, "", "GET", sessionPath, "", cookieHeader(cookie))
		if want := `{"username":"alice","postIdentity":{"name":"Älice","address":"alice@example.net"},"motd":"Welcome.\n"}` + "\n"; session.body != want {
			t.Fatalf("GET session = %s; want %s", session.body, want)
		}
		for _, got := range []reply{login, session} {
			if got.header.Get("Cache-Control") != "no-store" || got.header.Get("X-Content-Type-Options") != "nosniff" ||
				got.header.Get("Content-Type") != "application/json" {
				t.Errorf("headers: %v", got.header)
			}
		}

		other := a.login()
		logout := a.expect(http.StatusNoContent, "", "DELETE", sessionPath, "", cookieHeader(cookie))
		if len(logout.cookies) != 1 || logout.cookies[0].MaxAge >= 0 || logout.cookies[0].Name != cookie.Name || logout.cookies[0].Path != cookie.Path {
			t.Fatalf("logout left the cookie: %v", logout.cookies)
		}
		a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", cookieHeader(cookie))
		a.expect(http.StatusOK, "", "GET", sessionPath, "", other)
	})
}

// A session ends with the next request after its account is disabled or
// removed, or has another password, and after 30 days without use.
func TestASessionEndsWithItsAccount(t *testing.T) {
	for _, c := range []struct {
		name    string
		account []string
	}{
		{"disabled", []string{"verifier: " + verifier, "disabled: true"}},
		{"another password", []string{"verifier: " + otherVerifier}},
		{"removed", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			test(t, func(t *testing.T, a *api) {
				cookie := a.login()
				a.account(c.account...)
				a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", cookie)
				// It does not come back with the account.
				a.account("verifier: " + verifier)
				a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", cookie)
			})
		})
	}
	t.Run("unused", func(t *testing.T) {
		test(t, func(t *testing.T, a *api) {
			cookie := a.login()
			if got := a.expect(http.StatusOK, "", "GET", sessionPath, "", cookie); len(got.cookies) != 0 {
				t.Fatalf("the cookie was set again at once: %v", got.cookies)
			}
			time.Sleep(userdb.SessionLifetime - time.Second)
			// The browser keeps the cookie as long as gonn the session.
			got := a.expect(http.StatusOK, "", "GET", sessionPath, "", cookie)
			if len(got.cookies) != 1 || cookieHeader(got.cookies[0]) != cookie {
				t.Fatalf("the used cookie was not set again: %v", got.cookies)
			}
			time.Sleep(userdb.SessionLifetime - time.Second)
			a.expect(http.StatusOK, "", "GET", sessionPath, "", cookie)
			time.Sleep(userdb.SessionLifetime)
			a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", cookie)
		})
	})
}

// Cookies gonn did not give get nothing, and leave nothing behind.
func TestInventedCookies(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		const name = "Cookie: __Secure-gonn-session="
		secretOf := strings.Repeat("A", 43)
		for _, value := range []string{
			"", "x", ".", accountID, accountID + ".", accountID + "." + secretOf, accountID + "." + secretOf + "AAAA",
			"00000000000000000000000000000000." + secretOf, "../../readers.yaml." + secretOf, strings.Repeat("a", 8000),
		} {
			a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", name+value)
		}
		if files := a.files(); len(files) != 0 {
			t.Fatalf("invented cookies made the files %v", files)
		}
		cookie := a.login()
		a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", name+accountID+"."+secretOf)
		// A second cookie of the name comes from someone else, such as
		// another host of the domain. gonn cannot tell which.
		_, value, _ := strings.Cut(cookie, ": ")
		a.expect(http.StatusUnauthorized, "no_session", "GET", sessionPath, "", name+accountID+"."+secretOf+"; "+value)
		a.expect(http.StatusOK, "", "GET", sessionPath, "", cookie)
	})
}

// A login does not take over the session a request came with.
func TestALoginMakesANewSession(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		first := a.login()
		second := a.expect(http.StatusOK, "", "POST", sessionPath, loginBody, first)
		if len(second.cookies) != 1 || cookieHeader(second.cookies[0]) == first {
			t.Fatalf("a second login set %v", second.cookies)
		}
	})
}

// Failures get one reply for an unknown name and a wrong password, after the
// same wait, and lock their address out. The log names the client, and no
// password.
func TestFailedLogins(t *testing.T) {
	log := logged(t)
	testAlone(t, func(t *testing.T, a *api) {
		a.logins.SetTrustedProxies([]netip.Prefix{trustedProxy})
		a.remote = "10.0.0.1:4000"
		const from = "X-Forwarded-For: 203.0.113.1, 192.0.2.7"
		attempt := func(status int, code, name, password string, wait time.Duration) reply {
			t.Helper()
			started := time.Now()
			got := a.expect(status, code, "POST", sessionPath, `{"username":"`+name+`","password":"`+password+`"}`, from)
			if took := time.Since(started); took != wait {
				t.Fatalf("login of %s took %s; want %s", name, took, wait)
			}
			if len(got.cookies) != 0 {
				t.Fatalf("a failed login set a cookie")
			}
			return got
		}
		wrong := attempt(http.StatusUnauthorized, "login_failed", username, "wrong-1", 0)
		unknown := attempt(http.StatusUnauthorized, "login_failed", "nobody", "wrong-2", 0)
		if wrong.text() != unknown.text() {
			t.Errorf("a wrong password got\n%s\nan unknown name\n%s", wrong.text(), unknown.text())
		}
		attempt(http.StatusUnauthorized, "login_failed", "carol", "wrong-3", time.Second)
		attempt(http.StatusUnauthorized, "login_failed", "dave", "wrong-4", 2*time.Second)
		if got := attempt(http.StatusTooManyRequests, "locked_out", username, secret, 0); got.header.Get("Retry-After") != "900" {
			t.Errorf("Retry-After = %q", got.header.Get("Retry-After"))
		}
		// Another client of the same proxy is not locked out.
		a.expect(http.StatusOK, "", "POST", sessionPath, loginBody, "X-Forwarded-For: 192.0.2.8")
		// Without the proxy the header counts for nothing.
		a.remote = clientAddress + ":4000"
		a.expect(http.StatusTooManyRequests, "locked_out", "POST", sessionPath, loginBody, "X-Forwarded-For: 192.0.2.8")
	})
	text := log.String()
	if n := strings.Count(text, `msg="login failed" service=web-reader user=`); n != 6 {
		t.Errorf("%d failures logged; want 6:\n%s", n, text)
	}
	if n := strings.Count(text, "addr=192.0.2.7"); n != 6 {
		t.Errorf("%d failures logged with the client's address; want 6:\n%s", n, text)
	}
	if strings.Contains(text, "wrong-") || strings.Contains(text, secret) {
		t.Errorf("the log has a password:\n%s", text)
	}
}

// A damaged database gives its user an error without details.
func TestADamagedDatabase(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		if err := os.MkdirAll(a.dir+"/users", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(a.dir+"/users/"+accountID+".sqlite", []byte(strings.Repeat("damaged ", 1000)), 0o600); err != nil {
			t.Fatal(err)
		}
		got := a.expect(http.StatusInternalServerError, "internal", "POST", sessionPath, loginBody)
		if strings.Contains(got.body, accountID) || len(got.cookies) != 0 {
			t.Fatalf("login with a damaged database: %s", got.text())
		}
	})
}

// An account removed between the check of its password and the opening of its
// database gets no session, and leaves no database behind.
func TestAnAccountRemovedDuringItsLogin(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		// With every place taken, the login waits for its database.
		var others []*userdb.DB
		for i := range 64 {
			db, err := a.users.Borrow(t.Context(), fmt.Sprintf("%032x", i))
			if err != nil {
				t.Fatal(err)
			}
			others = append(others, db)
		}
		done := make(chan reply)
		go func() { done <- a.do("POST", sessionPath, loginBody) }()
		synctest.Wait()
		a.account()
		if err := a.users.Remove(accountID); err != nil {
			t.Fatal(err)
		}
		for _, db := range others {
			db.Return()
		}
		if got := <-done; got.status != http.StatusUnauthorized || got.code(t) != "login_failed" || len(got.cookies) != 0 {
			t.Errorf("the login got %s", got.text())
		}
		for _, name := range a.files() {
			if strings.HasPrefix(name, accountID) {
				t.Errorf("the login left %s", name)
			}
		}
	})
}
