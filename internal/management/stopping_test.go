package management

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A request can arrive on an open connection after the stop has begun. Each
// interface refuses it in its own form.
func TestRequestsDuringTheStopAreRefusedInTheFormOfTheirInterface(t *testing.T) {
	t.Parallel()
	s := New(Options{})
	s.Close()
	for path, want := range map[string]string{
		"/readers/api/v1/groups":              `{"error":{"code":"unavailable",`,
		"/peers/api/v1/upstream/subscription": "Management service stopping\n",
	} {
		w := httptest.NewRecorder()
		s.trackManagementRequests(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != http.StatusServiceUnavailable || !strings.HasPrefix(w.Body.String(), want) {
			t.Errorf("%s = %d %s", path, w.Code, w.Body)
		}
		if policy := w.Header().Get("Content-Security-Policy"); policy != "default-src 'none'; frame-ancestors 'none'" ||
			w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Errorf("%s lacks a strict header: %v", path, w.Header())
		}
		if strings.HasPrefix(want, "{") && (w.Header().Get("Retry-After") == "" || w.Header().Get("Content-Type") != "application/json") {
			t.Errorf("%s has the headers %v", path, w.Header())
		}
	}
}
