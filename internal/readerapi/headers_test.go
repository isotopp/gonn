package readerapi_test

import (
	"net/http"
	"testing"

	"github.com/isotopp/gonn/internal/readerapi"
)

// No answer is kept, taken for another type, opened as a page or put into one of
// another site, whether it is a result or an error. Replies made from an article have
// headers of their own (checkData).
func TestTheHeadersOfEveryAnswer(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.login()
		for name, got := range map[string]reply{
			"a login":         a.expect(200, "", "POST", sessionPath, loginBody),
			"a result":        a.expect(200, "", "GET", sessionPath, "", cookie),
			"no session":      a.expect(401, "no_session", "GET", sessionPath, ""),
			"another site":    a.expect(403, "other_site", "POST", sessionPath, loginBody, "Sec-Fetch-Site: cross-site"),
			"no such call":    a.expect(404, "not_found", "GET", readerapi.Prefix+"nothing", ""),
			"no such method":  a.expect(405, "wrong_method", "PUT", sessionPath, "{}"),
			"not JSON":        a.expect(415, "not_json", "POST", sessionPath, "x", "Content-Type: text/plain"),
			"an empty answer": a.expect(http.StatusNoContent, "", "DELETE", sessionPath, "", cookie),
		} {
			for header, want := range map[string]string{
				"Cache-Control":                "no-store",
				"X-Content-Type-Options":       "nosniff",
				"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
				"Cross-Origin-Resource-Policy": "same-origin",
			} {
				if values := got.header.Values(header); len(values) != 1 || values[0] != want {
					t.Errorf("%s: %s = %q; want %q", name, header, values, want)
				}
			}
		}
	})
}
