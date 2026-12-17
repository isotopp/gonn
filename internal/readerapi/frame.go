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
	"reflect"
	"strconv"
	"strings"
	"time"

	"gonn/internal/counters"
	"gonn/internal/reader"
	"gonn/internal/userdb"
)

// maxBody is the largest request body of a call, in bytes, unless the call
// is registered with handleUpTo.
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
}

// none is the input of a call that takes no body.
type none struct{}

// nothing is the result of a call that answers with no body, and status 204.
type nothing struct{}

// registration is a call as it was registered, with the types of its input
// and its result. The test of the record compares them with what the
// interface promises.
type registration struct {
	pattern string
	in, out reflect.Type
}

// handle registers a call for readers who are logged in. pattern is a method
// and a path below Prefix, in the syntax of http.ServeMux. It also names the
// call in the metrics.
func handle[In, Out any](s *service, pattern string, run func(*service, *call, In) (Out, error)) {
	handleUpTo(s, pattern, func() int64 { return maxBody }, run)
}

// handleUpTo is handle for a call whose body may have as many bytes as limit
// says at the time.
func handleUpTo[In, Out any](s *service, pattern string, limit func() int64, run func(*service, *call, In) (Out, error)) {
	route[In](s, pattern, func(x *exchange, r *http.Request) (out Out, err error) {
		identity, session, db, err := s.resume(x, r)
		if err != nil {
			return out, err
		}
		defer func() { db.Return() }()
		s.web.SessionUsed(session)
		// Only now, so that nobody without a session takes a place.
		if x.place, err = s.places.enter(identity.AccountID()); err != nil {
			return out, err
		}
		var in In
		if _, empty := any(in).(none); !empty {
			// The body may arrive slowly. It is read only now, so that
			// nobody sends one without a session.
			db.Return()
			if err := readJSON(x, r, limit(), &in); err != nil {
				return out, err
			}
		}
		if err := x.begin(); err != nil {
			return out, err
		}
		if _, empty := any(in).(none); !empty {
			again, err := s.users.BorrowExisting(r.Context(), identity.AccountID())
			if err != nil {
				return out, err
			}
			db = again
		}
		view, ok := s.readers.View(identity)
		if !ok {
			return out, errNoSession
		}
		return run(s, &call{
			Request: r, View: view, Identity: identity, DB: db,
			Client: s.logins.ClientAddress(r), session: session,
		}, in)
	})
}

// handleLogin registers the call that needs no session. Its body has at most
// limit bytes.
func handleLogin[In, Out any](s *service, pattern string, limit int64, run func(*service, *exchange, *http.Request, In) (Out, error)) {
	route[In](s, pattern, func(x *exchange, r *http.Request) (out Out, err error) {
		var in In
		if err := readJSON(x, r, limit, &in); err != nil {
			return out, err
		}
		x.began = time.Now()
		return run(s, x, r, in)
	})
}

// route registers a handler, writes its result or error, and counts the
// request. While it writes, the request has neither a database nor a place
// for work any more. In is what the handler reads from the body.
func route[In, Out any](s *service, pattern string, run func(*exchange, *http.Request) (Out, error)) {
	s.calls = append(s.calls, registration{pattern, reflect.TypeFor[In](), reflect.TypeFor[Out]()})
	counter := s.web.Call(pattern)
	method, path, _ := strings.Cut(pattern, " ")
	s.mux.HandleFunc(method+" "+strings.TrimSuffix(Prefix, "/")+path, func(w http.ResponseWriter, r *http.Request) {
		x := &exchange{ResponseWriter: w, began: time.Now()}
		// Also when run panics, which counts as failed.
		result := counters.WebFailed
		var took time.Duration
		defer func() {
			counter.Record(result, took)
			if x.place != nil {
				x.place.leave()
			}
		}()

		var reply http.Handler
		err := checkContentType(r)
		if err == nil {
			var value any
			if value, err = run(x, r); err == nil {
				reply, err = replyWith(value)
			}
		}
		took = time.Since(x.began)
		gone := err != nil && r.Context().Err() != nil
		if x.place != nil {
			x.place.finish()
		}
		if err != nil {
			writeError(x, r, err)
		} else {
			reply.ServeHTTP(x, r)
		}
		if result = resultOf(x.status, err); gone {
			result = counters.WebAborted
		}
	})
}

// replyWith makes the reply of a call's result. A type that needs a case here
// needs one in the test of the record too (promises_test.go).
func replyWith(result any) (http.Handler, error) {
	switch result := result.(type) {
	case nothing:
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }), nil
	case http.Handler:
		return result, nil
	case articleAnswer:
		body, err := json.Marshal(result)
		return data{contentType: "application/json", body: append(body, '\n')}, err
	case groupsAnswer:
		if result.all != nil {
			return replyWith(result.all)
		}
		return replyWith(result.subscribed)
	}
	body, err := json.Marshal(result)
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { sendJSON(w, http.StatusOK, body) }), err
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := s.origins.Check(r); err != nil {
		s.unrouted.Record(counters.WebRefused, 0)
		writeError(w, r, errOtherSite)
		return
	}
	if handler, pattern := s.mux.Handler(r); pattern == "" {
		s.unrouted.Record(counters.WebRefused, 0)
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
	// code is for programs, and gives the status too. It stays the same; the
	// text is for people and may change.
	code errorCode
	text string
	// present is the present list, when it is not the one a change is based on.
	present *subscriptionList
	// retryAfter, in seconds, is sent unless it is zero.
	retryAfter int
	// failure says that gonn, or a server that it needs, is to blame. Such a
	// reply is not counted as a refusal, although it is a 503.
	failure bool
}

func (e *apiError) Error() string { return e.code.String() + ": " + e.text }

func badRequest(text string) *apiError {
	return &apiError{code: codeBadRequest, text: text}
}

var (
	errNoSession = &apiError{code: codeNoSession, text: "Log in first."}
	errOtherSite = &apiError{code: codeOtherSite, text: "The request came from another site."}
	// errNotFound is the one answer for what does not exist, what is gone,
	// and what the reader may not see.
	errNotFound    = &apiError{code: codeNotFound, text: "Not found."}
	errWrongMethod = &apiError{code: codeWrongMethod, text: "This address does not take that method."}
	errTooLarge    = &apiError{code: codeTooLarge, text: "The request is too large."}
	errNotJSON     = &apiError{code: codeNotJSON, text: "Content-Type must be application/json."}
	errInternal    = &apiError{code: codeInternal, text: "Something went wrong on the server."}
	errUnavailable = &apiError{code: codeUnavailable, text: "Temporarily unavailable. Try again.", retryAfter: 1}
)

// RefuseUnavailable answers a request that the listener gets while gonn stops,
// in the form that clients of this interface expect.
func RefuseUnavailable(w http.ResponseWriter, r *http.Request) { writeError(w, r, errUnavailable) }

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
	writeJSON(w, r, reply.code.status(), errorAnswer{errorDetails{reply.code.String(), reply.text}, reply.present})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		writeError(w, r, err)
		return
	}
	sendJSON(w, status, body)
}

func sendJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
