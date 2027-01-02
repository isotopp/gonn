package readerapi_test

import (
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/readerapi"
)

// A request that changes something must come from the app's own pages and
// have JSON, which a form of another site cannot send.
func TestOtherSitesCannotChangeAnything(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.login()
		for _, c := range []struct {
			status  int
			code    string
			headers []string
		}{
			{403, "other_site", []string{"Sec-Fetch-Site: cross-site"}},
			{403, "other_site", []string{"Sec-Fetch-Site: same-site"}},
			{403, "other_site", []string{"Origin: https://evil.example"}},
			{403, "other_site", []string{"Origin: null"}},
			{200, "", []string{"Sec-Fetch-Site: same-origin", "Origin: https://news.example"}},
			{200, "", []string{"Origin: https://news.example"}},
			{415, "not_json", []string{"Content-Type: text/plain"}},
			{415, "not_json", []string{"Content-Type: application/x-www-form-urlencoded"}},
			{200, "", []string{"Content-Type: application/json; charset=utf-8"}},
		} {
			a.expect(c.status, c.code, "POST", sessionPath, loginBody, c.headers...)
		}
		a.expect(http.StatusForbidden, "other_site", "DELETE", sessionPath, "", cookie, "Sec-Fetch-Site: cross-site")
		a.expect(http.StatusOK, "", "GET", sessionPath, "", cookie, "Sec-Fetch-Site: cross-site")
	})
}

func TestRequestsTheInterfaceDoesNotTake(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		for _, c := range []struct {
			name, body string
			status     int
			code, text string
		}{
			{"nothing", " ", 400, "bad_request", "not valid JSON"},
			{"half", `{"username":"alice"`, 400, "bad_request", "not valid JSON"},
			{"two values", loginBody + loginBody, 400, "bad_request", "more than one"},
			{"an unknown field", `{"user":"alice"}`, 400, "bad_request", `unknown field \"user\"`},
			{"a wrong type", `{"username":"alice","password":12345}`, 400, "bad_request", `field \"password\"`},
			{"too much", `{"username":"` + strings.Repeat("x", 20<<10) + `"}`, 413, "too_large", ""},
		} {
			got := a.expect(c.status, c.code, "POST", sessionPath, c.body)
			if !strings.Contains(got.body, c.text) || strings.Contains(got.body, "12345") {
				t.Errorf("%s: %s", c.name, got.body)
			}
		}
		a.expect(http.StatusNotFound, "not_found", "GET", readerapi.Prefix, "")
		a.expect(http.StatusNotFound, "not_found", "GET", readerapi.Prefix+"nothing", "")
		got := a.expect(http.StatusMethodNotAllowed, "wrong_method", "PUT", sessionPath, "{}")
		if allow := got.header.Get("Allow"); allow != "DELETE, GET, HEAD, POST" {
			t.Errorf("Allow = %q", allow)
		}
		if got.header.Get("Cache-Control") != "no-store" || got.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("an error without the headers: %v", got.header)
		}
	})
}

// stalled is the connection of a client that does not read.
type stalled struct {
	http.ResponseWriter
	release <-chan struct{}
}

func (s stalled) Write(data []byte) (int, error) {
	<-s.release
	return s.ResponseWriter.Write(data)
}

// The user's database is given back before the reply is written, so it is
// closed as unused while a client takes its time.
func TestASlowClientDoesNotHoldTheDatabase(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.login()
		release := make(chan struct{})
		a.writer = func(w http.ResponseWriter) http.ResponseWriter { return stalled{w, release} }
		done := make(chan reply)
		go func() { done <- a.do("GET", sessionPath, "", cookie) }()
		synctest.Wait()
		if files := a.files(); len(files) < 2 {
			t.Fatalf("the database is not open: %v", files)
		}
		time.Sleep(11 * time.Minute)
		if files := a.files(); len(files) != 1 {
			t.Errorf("the database is still open: %v", files)
		}
		close(release)
		if got := <-done; got.status != http.StatusOK {
			t.Errorf("the slow client got %s", got.text())
		}
	})
}
