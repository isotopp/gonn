// Package webapi is what the JSON interfaces have in common around a call: reading a
// body, sending an answer and its headers, and finding out why no call takes a request.
//
// Each interface keeps its calls, its sessions, its limits, its rule for requests from
// other sites and its errors.
package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// Bodies reads the bodies of an interface, and refuses them with its errors.
type Bodies struct {
	// NotJSON is for a body that is not declared as JSON, and TooLarge for one with
	// too many bytes.
	NotJSON, TooLarge error
	// Malformed makes the error for any other. The text is for people.
	Malformed func(text string) error
}

// CheckType refuses a changing request that is not declared as JSON. A page of
// another site can send one of those only after it asked gonn for permission, which
// gonn does not give. The same holds for any DELETE.
func (b Bodies) CheckType(r *http.Request) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodDelete:
		return nil
	}
	if !IsJSON(r) {
		return b.NotJSON
	}
	return nil
}

// Read reads a body of at most limit bytes into value. It refuses fields that value
// does not have, so that a misspelled or newer one is noticed. No error has a value of
// the body, which can be a password.
func (b Bodies) Read(w http.ResponseWriter, r *http.Request, limit int64, value any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(value)
	if err == nil {
		if _, err = decoder.Token(); err == io.EOF {
			return nil
		} else if err == nil {
			return b.Malformed("The body has more than one JSON value.")
		}
	}
	if IsTooLarge(err) {
		return b.TooLarge
	}
	if wrong, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return b.Malformed("The field " + strconv.Quote(wrong.Field) + " has the wrong type.")
	}
	if unknown, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return b.Malformed("The body has the unknown field " + unknown + ".")
	}
	return b.Malformed("The body is not valid JSON.")
}

// IsJSON reports whether the body of a request is declared as JSON.
func IsJSON(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

// IsTooLarge reports whether reading a body failed at the limit of an
// http.MaxBytesReader.
func IsTooLarge(err error) bool {
	_, ok := errors.AsType[*http.MaxBytesError](err)
	return ok
}

// SetHeaders sets the headers of every answer. Nobody keeps it, and a browser takes it
// for no other type, runs and loads nothing if it is opened as a page, and shows it on
// no page of another origin. An answer that needs others replaces them.
func SetHeaders(header http.Header) {
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
}

// Send sends a JSON value, and ends it with a newline.
func Send(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

// Untaken returns zero if a call of the mux takes the request. Otherwise it returns
// the status for the answer, 404 or 405, and for 405 sets the header Allow. The caller
// writes the answer, since the mux would do it in plain text.
func Untaken(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) int {
	handler, pattern := mux.Handler(r)
	if pattern != "" {
		return 0
	}
	found := probe{header: make(http.Header)}
	handler.ServeHTTP(&found, r)
	if found.status != http.StatusMethodNotAllowed {
		return http.StatusNotFound
	}
	w.Header().Set("Allow", found.header.Get("Allow"))
	return http.StatusMethodNotAllowed
}

// probe takes a reply and keeps its status and headers.
type probe struct {
	header http.Header
	status int
}

func (p *probe) Header() http.Header            { return p.header }
func (p *probe) Write(data []byte) (int, error) { return len(data), nil }
func (p *probe) WriteHeader(status int)         { p.status = status }
