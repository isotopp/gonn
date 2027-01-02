package management_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/management"
)

// The requests to both apps count by app and by what became of them. Those to all other
// paths do not.
func TestWebRequestsAreCounted(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.adminApp = true
	h.reload(true, true)
	h.base = "https://" + h.service.Address()
	for _, r := range []struct {
		request
		status int
	}{
		{request{path: "/admin/v1/"}, http.StatusOK},
		{request{path: "/admin/"}, http.StatusTemporaryRedirect},
		{request{path: "/admin/nonsense"}, http.StatusNotFound},
		{request{path: "/peers/v1/"}, http.StatusOK},
		{request{path: subscriptionPath("down")}, http.StatusUnauthorized},
		{request{path: "/readers/v1/"}, http.StatusOK},
		{request{path: "/"}, http.StatusOK},
		{request{path: "/adminx/"}, http.StatusNotFound},
	} {
		if got := h.do(r.request); got.status != r.status {
			t.Errorf("%s: %d, want %d", r.path, got.status, r.status)
		}
	}
	want := map[counters.WebApp][4]int64{counters.WebAdmin: {2, 1, 0, 0}, counters.WebPeers: {1, 1, 0, 0}}
	for app, got := range h.service.WebApps() {
		if want := want[counters.WebApp(app)]; got != want {
			t.Errorf("%s: %v, want %v", counters.WebApp(app), got, want)
		}
	}
}

// What a handler does decides about the result.
func TestTheResultOfAWebRequest(t *testing.T) {
	t.Parallel()
	answer := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
	}
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		gone    bool
		want    counters.WebResult
	}{
		"a page":              {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }, false, counters.WebOK},
		"nothing":             {func(http.ResponseWriter, *http.Request) {}, false, counters.WebOK},
		"not modified":        {answer(http.StatusNotModified), false, counters.WebOK},
		"wrong password":      {answer(http.StatusUnauthorized), false, counters.WebRefused},
		"busy":                {answer(http.StatusServiceUnavailable), false, counters.WebRefused},
		"a fault":             {answer(http.StatusInternalServerError), false, counters.WebFailed},
		"a panic":             {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, false, counters.WebFailed},
		"gone before the end": {answer(http.StatusServiceUnavailable), true, counters.WebAborted},
		"gone without answer": {func(http.ResponseWriter, *http.Request) {}, true, counters.WebAborted},
		"gone after it":       {answer(http.StatusOK), true, counters.WebOK},
	} {
		service := management.New(management.Options{})
		ctx, cancel := context.WithCancel(t.Context())
		if c.gone {
			cancel()
		}
		func() {
			defer func() { _ = recover() }()
			service.CountRequests(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/admin/api/x", nil), c.handler)
		}()
		cancel()
		got := service.WebApps()[counters.WebAdmin]
		if got[c.want] != 1 || got[0]+got[1]+got[2]+got[3] != 1 {
			t.Errorf("%s: %v, want one %s", name, got, c.want)
		}
	}
}
