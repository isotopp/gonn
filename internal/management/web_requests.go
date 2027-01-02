package management

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/isotopp/gonn/internal/counters"
)

// countRequests counts the requests to the admin interface and to the peers' interface,
// the files of their apps and their calls alike, by the status of the answer.
func (s *Service) countRequests(w http.ResponseWriter, r *http.Request, handler http.Handler) {
	app, counted := appOf(r.URL.Path)
	if !counted {
		handler.ServeHTTP(w, r)
		return
	}
	answer := &statusWriter{ResponseWriter: w}
	result := counters.WebFailed // Also if the handler panics.
	defer func() { s.webApps.Record(app, result) }()
	handler.ServeHTTP(answer, r)
	result = resultOf(answer.status, errors.Is(r.Context().Err(), context.Canceled))
}

// appOf returns the app that a path belongs to, unless it is one whose requests are not
// counted here.
func appOf(path string) (counters.WebApp, bool) {
	name, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	for _, app := range counters.WebApps {
		if name == app.String() {
			return app, true
		}
	}
	return 0, false
}

// resultOf is what became of a request with this status, or 0 if none was sent. gone says
// that the client did not wait for the end.
func resultOf(status int, gone bool) counters.WebResult {
	switch {
	case gone && (status == 0 || status >= 400):
		return counters.WebAborted
	case status < 400:
		return counters.WebOK
	case status < 500, status == http.StatusServiceUnavailable:
		return counters.WebRefused
	default:
		return counters.WebFailed
	}
}

// statusWriter knows the status that was sent.
type statusWriter struct {
	http.ResponseWriter
	status int
}

// Unwrap is for http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}
