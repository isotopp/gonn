package tests

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// A session of the web newsreader survives a restart and ends when its
// account is disabled. Failed logins over NNTP and the web count together.
func TestWebReaderSession(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_LOGIN_DELAY_AFTER", "100")
	setDaemonEnv(t, "GONN_LOGIN_LOCKOUT_AFTER", "3")
	s := newSyncRoundSite(t)
	s.control("config", "set", "web.address", "127.0.0.1:0")
	s.control("config", "set", "web.readers", "true")
	s.control("config", "set", "web.enabled", "true")
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, s.site), DisableKeepAlives: true}
	client := &http.Client{Transport: transport, Timeout: daemonGuard()}
	// session sends a request to /session and returns the reply's body and
	// the cookie it sets.
	session := func(method, body, cookie string, want int) (string, string) {
		t.Helper()
		address := transitTestAddress(t, s.control("stats"), "management HTTPS")
		r, err := http.NewRequestWithContext(t.Context(), method, "https://"+address+"/readers/api/v1/session", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s session = %d %s, %v; want %d", method, resp.StatusCode, text, err, want)
		}
		for _, set := range resp.Cookies() {
			cookie = set.Name + "=" + set.Value
		}
		return string(text), cookie
	}
	login := func(password string, want int) string {
		t.Helper()
		_, cookie := session("POST", `{"username":"reader-fixture","password":"`+password+`"}`, "", want)
		return cookie
	}

	cookie := login("fixture-reader", http.StatusOK)
	s.restart()
	if body, _ := session("GET", "", cookie, http.StatusOK); !strings.Contains(body, `"username":"reader-fixture"`) {
		t.Fatalf("session after a restart: %s", body)
	}
	s.control("reader", "disable", "reader-fixture")
	session("GET", "", cookie, http.StatusUnauthorized)
	s.control("reader", "enable", "reader-fixture")

	for range 2 {
		conn, reader := connectReaderFixture(t, s.site, s.readerAddress("implicit TLS"), false)
		readerFixtureAuth(t, conn, reader, "reader-fixture", "wrong", 481)
		_ = conn.Close()
	}
	login("wrong", http.StatusUnauthorized)
	login("fixture-reader", http.StatusTooManyRequests)
}
