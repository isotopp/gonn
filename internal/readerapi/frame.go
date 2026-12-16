package readerapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"gonn/internal/reader"
	"gonn/internal/userdb"
)

// maxBody is the largest request body of a call, in bytes.
const maxBody = 1 << 20

// call is a request with a valid session.
type call struct {
	*http.Request
	// View is what the reader may see at this moment.
	View     *reader.View
	Identity reader.Identity
	// DB is the reader's database. It is given back when the handler
	// returns, so nothing of the result may still need it.
	DB *userdb.DB
	// Client is the address the request comes from.
	Client netip.Addr

	session sessionKey
	// writer is for the deadlines of a call that takes long. The result goes
	// out through the frame.
	writer http.ResponseWriter
}

// none is the input of a call that takes no body.
type none struct{}

// handle registers a call for readers who are logged in. pattern is a method
// and a path below Prefix, in the syntax of http.ServeMux.
func handle[In any](s *service, pattern string, run func(*service, *call, In) (any, error)) {
	s.route(pattern, func(w http.ResponseWriter, r *http.Request) (any, error) {
		identity, session, db, err := s.resume(w, r)
		if err != nil {
			return nil, err
		}
		defer func() { db.Return() }()
		var in In
		if _, empty := any(in).(none); !empty {
			// The body may arrive slowly. It is read only now, so that
			// nobody sends one without a session.
			db.Return()
			if err := readJSON(w, r, maxBody, &in); err != nil {
				return nil, err
			}
			again, err := s.users.BorrowExisting(r.Context(), identity.AccountID())
			if err != nil {
				return nil, err
			}
			db = again
		}
		view, ok := s.readers.View(identity)
		if !ok {
			return nil, errNoSession
		}
		return run(s, &call{
			Request: r, View: view, Identity: identity, DB: db,
			Client: s.logins.ClientAddress(r), session: session, writer: w,
		}, in)
	})
}

// route registers a handler that needs no session, and writes its result or
// error.
func (s *service) route(pattern string, run func(http.ResponseWriter, *http.Request) (any, error)) {
	method, path, _ := strings.Cut(pattern, " ")
	s.mux.HandleFunc(method+" "+strings.TrimSuffix(Prefix, "/")+path, func(w http.ResponseWriter, r *http.Request) {
		var result any
		err := checkContentType(r)
		if err == nil {
			result, err = run(w, r)
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		switch result := result.(type) {
		case nil:
			w.WriteHeader(http.StatusNoContent)
		case http.Handler:
			result.ServeHTTP(w, r)
		default:
			writeJSON(w, r, http.StatusOK, result)
		}
	})
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := s.origins.Check(r); err != nil {
		writeError(w, r, errOtherSite)
		return
	}
	if handler, pattern := s.mux.Handler(r); pattern == "" {
		// The mux answers in plain text. Keep only what it found.
		probe := probe{header: make(http.Header)}
		handler.ServeHTTP(&probe, r)
		if probe.status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", probe.header.Get("Allow"))
			writeError(w, r, errWrongMethod)
			return
		}
		writeError(w, r, errNotFound)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// probe takes a reply and keeps its status and headers.
type probe struct {
	header http.Header
	status int
}

func (p *probe) Header() http.Header            { return p.header }
func (p *probe) Write(data []byte) (int, error) { return len(data), nil }
func (p *probe) WriteHeader(status int)         { p.status = status }

// checkContentType refuses a changing request that is not declared as JSON.
// A page of another site can send one of those only after it asked gonn for
// permission, which gonn does not give. The same holds for any DELETE.
func checkContentType(r *http.Request) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodDelete:
		return nil
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return errNotJSON
	}
	return nil
}

// readJSON reads a body of at most limit bytes into value. It refuses fields
// that value does not have, so that a misspelled or newer one is noticed.
func readJSON(w http.ResponseWriter, r *http.Request, limit int64, value any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(value)
	if err == nil {
		if _, err = decoder.Token(); err == io.EOF {
			return nil
		} else if err == nil {
			return badRequest("The body has more than one JSON value.")
		}
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errTooLarge
	}
	if wrong, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return badRequest("The field " + strconv.Quote(wrong.Field) + " has the wrong type.")
	}
	if unknown, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return badRequest("The body has the unknown field " + unknown + ".")
	}
	return badRequest("The body is not valid JSON.")
}

// apiError is an error as the client gets it.
type apiError struct {
	status int
	// code is for programs. It stays the same; the text is for people and
	// may change.
	code, text string
	// retryAfter, in seconds, is sent unless it is zero.
	retryAfter int
}

func (e *apiError) Error() string { return e.code + ": " + e.text }

func badRequest(text string) *apiError {
	return &apiError{status: http.StatusBadRequest, code: "bad_request", text: text}
}

var (
	errNoSession = &apiError{status: http.StatusUnauthorized, code: "no_session", text: "Log in first."}
	errOtherSite = &apiError{status: http.StatusForbidden, code: "other_site", text: "The request came from another site."}
	// errNotFound is the one answer for what does not exist, what is gone,
	// and what the reader may not see.
	errNotFound    = &apiError{status: http.StatusNotFound, code: "not_found", text: "Not found."}
	errWrongMethod = &apiError{status: http.StatusMethodNotAllowed, code: "wrong_method", text: "This address does not take that method."}
	errTooLarge    = &apiError{status: http.StatusRequestEntityTooLarge, code: "too_large", text: "The request is too large."}
	errNotJSON     = &apiError{status: http.StatusUnsupportedMediaType, code: "not_json", text: "Content-Type must be application/json."}
	errInternal    = &apiError{status: http.StatusInternalServerError, code: "internal", text: "Something went wrong on the server."}
	errUnavailable = &apiError{status: http.StatusServiceUnavailable, code: "unavailable", text: "Temporarily unavailable. Try again.", retryAfter: 1}
)

// writeError sends err, and logs it when only the operator can do something
// about it.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	reply, ok := errors.AsType[*apiError](err)
	switch {
	case ok:
	case errors.Is(err, reader.ErrNoArticle):
		reply = errNotFound
	case errors.Is(err, userdb.ErrNoDatabase):
		// The account was removed meanwhile.
		reply = errNoSession
	case errors.Is(err, userdb.ErrClosed), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		reply = errUnavailable
	default:
		reply = errInternal
		if !errors.Is(err, userdb.ErrFailed) {
			slog.Error("reader request failed", "call", r.Pattern, "error", err)
		}
	}
	if reply.retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(reply.retryAfter))
	}
	type details struct {
		Code string `json:"code"`
		Text string `json:"text"`
	}
	writeJSON(w, r, reply.status, struct {
		Error details `json:"error"`
	}{details{reply.code, reply.text}})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
