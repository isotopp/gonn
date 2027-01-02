package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/webapi"
)

// apiError is an error as the app gets it. The app goes by the code, and may show
// the text.
type apiError struct {
	status     int
	code, text string
	// retryAfter, in seconds, is sent unless it is zero.
	retryAfter int
	// present is what there is now, for the code changed.
	present *marked
	// line is that of a control.Refusal.
	line int
}

func (e *apiError) Error() string { return e.code + ": " + e.text }

func badRequest(text string) *apiError {
	return &apiError{status: http.StatusBadRequest, code: "bad_request", text: text}
}

// These, bad_request, refused and changed are all errors that there are.
var (
	errNoSession = &apiError{status: http.StatusUnauthorized, code: "no_session", text: "Log in first."}
	// errNoAccounts takes the place of errNoSession and errLoginFailed on the calls
	// for the session, so that the login page can say what to do.
	errNoAccounts   = &apiError{status: http.StatusUnauthorized, code: "no_accounts", text: "There is no admin account yet. Make one on the server with: gonn admin add <name>"}
	errLoginFailed  = &apiError{status: http.StatusUnauthorized, code: "login_failed", text: "Wrong name or password."}
	errOtherSite    = &apiError{status: http.StatusForbidden, code: "other_site", text: "The request came from another site."}
	errReadOnly     = &apiError{status: http.StatusForbidden, code: "read_only", text: "Your account can only see the statistics."}
	errNotFound     = &apiError{status: http.StatusNotFound, code: "not_found", text: "Not found."}
	errNoJob        = &apiError{status: http.StatusNotFound, code: "not_found", text: "There is no such job. gonn forgets a job an hour after its end, and when it stops."}
	errWrongMethod  = &apiError{status: http.StatusMethodNotAllowed, code: "wrong_method", text: "This address does not take that method."}
	errReload       = &apiError{status: http.StatusConflict, code: "reload", text: "gonn has another version of this page. Load it again."}
	errTooLarge     = &apiError{status: http.StatusRequestEntityTooLarge, code: "too_large", text: "The request is too large."}
	errNoMark       = badRequest("The request does not say what state it changes: " + MarkHeader + " or the mark in its body is missing.")
	errNotShown     = badRequest("The request does not say what the page showed.")
	errNotJSON      = &apiError{status: http.StatusUnsupportedMediaType, code: "not_json", text: "Content-Type must be application/json."}
	errInternal     = &apiError{status: http.StatusInternalServerError, code: "internal", text: "Something went wrong on the server. Its log has the reason."}
	errBusy         = &apiError{status: http.StatusServiceUnavailable, code: "busy", text: "The server is busy. Try again.", retryAfter: 1}
	errTurnTaken    = &apiError{status: http.StatusServiceUnavailable, code: "busy", text: "Another change is still at work. Nothing was changed. Try again.", retryAfter: 1}
	errUnavailable  = &apiError{status: http.StatusServiceUnavailable, code: "unavailable", text: "Temporarily unavailable. Try again.", retryAfter: 1}
	errStillRunning = &apiError{status: http.StatusServiceUnavailable, code: "still_running", text: "This takes longer, and goes on. The journal shows when it is done."}
)

// bodies reads the bodies of the calls.
var bodies = webapi.Bodies{
	NotJSON: errNotJSON, TooLarge: errTooLarge,
	Malformed: func(text string) error { return badRequest(text) },
}

func refused(words string) *apiError {
	return &apiError{status: http.StatusUnprocessableEntity, code: "refused", text: words}
}

func errChanged(present marked) *apiError {
	return &apiError{status: http.StatusConflict, code: "changed", text: "This is no longer as the page showed it. Nothing was changed.", present: &present}
}

// errorAnswer is the body of an error.
type errorAnswer struct {
	Error errorDetails `json:"error"`
	// Present is only there for the code changed.
	Present *marked `json:"present,omitempty"`
	// Line is the line that is wrong in the text that was sent, from 1.
	Line int `json:"line,omitempty"`
}

type errorDetails struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// RefuseUnavailable answers a request that the listener gets while gonn stops.
func RefuseUnavailable(w http.ResponseWriter, r *http.Request) { writeError(w, r, errUnavailable) }

// describeError returns err as the app gets it. If only the operator can do something
// about it, its cause goes to the log, with the name of the call.
func describeError(name string, err error) *apiError {
	if reply, ok := err.(*apiError); ok {
		return reply
	}
	// Only at the top: an error that has a refusal and a fault is a fault.
	refusal, isRefusal := err.(*control.Refusal)
	switch {
	case isRefusal:
		reply := refused(refusal.Words)
		reply.line = refusal.Line
		return reply
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return errUnavailable
	default:
		slog.Error("admin request failed", "call", name, "error", err)
		return errInternal
	}
}

// writeError sends err, as describeError has it.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	reply := describeError(r.Pattern, err)
	if reply.retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(reply.retryAfter))
	}
	// Strings, a number, and a state that has been JSON before, are always JSON.
	body, _ := json.Marshal(errorAnswer{errorDetails{reply.code, reply.text}, reply.present, reply.line})
	webapi.Send(w, reply.status, body)
}
