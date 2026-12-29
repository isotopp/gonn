package readerapi

import "net/http"

// errorCode is the code of an error. There are no others, and each has one
// status, so the test of the record knows all of them.
type errorCode int

const (
	// An error without a code is one of the server.
	codeInternal errorCode = iota
	codeBadRequest
	codeUnknownCharset
	codeNotAnImage
	codeNoSession
	codeLoginFailed
	codeOtherSite
	codeNoPostIdentity
	codeGroupRefused
	codeAnswerByMail
	codeModerated
	codePostRefused
	codeNotFound
	codeWrongMethod
	codeChanged
	codeTooManyRules
	codeKeyUsed
	codeUnconfirmed
	codeGroupNeeded
	codeTooLarge
	codeNotJSON
	codePostLimit
	codeLockedOut
	codeTooManyRequests
	codeMailFailed
	codeUnavailable
	codeBusy
)

// errorCodes are the statuses and codes as the client gets them. They are
// promises of the interface (ADR 0001, versions of interfaces and apps).
var errorCodes = [...]struct {
	status int
	name   string
}{
	codeBadRequest:      {http.StatusBadRequest, "bad_request"},
	codeUnknownCharset:  {http.StatusBadRequest, "unknown_charset"},
	codeNotAnImage:      {http.StatusBadRequest, "not_an_image"},
	codeNoSession:       {http.StatusUnauthorized, "no_session"},
	codeLoginFailed:     {http.StatusUnauthorized, "login_failed"},
	codeOtherSite:       {http.StatusForbidden, "other_site"},
	codeNoPostIdentity:  {http.StatusForbidden, "no_post_identity"},
	codeGroupRefused:    {http.StatusForbidden, "group_refused"},
	codeAnswerByMail:    {http.StatusForbidden, "answer_by_mail"},
	codeModerated:       {http.StatusForbidden, "moderated"},
	codePostRefused:     {http.StatusForbidden, "post_refused"},
	codeNotFound:        {http.StatusNotFound, "not_found"},
	codeWrongMethod:     {http.StatusMethodNotAllowed, "wrong_method"},
	codeChanged:         {http.StatusConflict, "changed"},
	codeTooManyRules:    {http.StatusConflict, "too_many_rules"},
	codeKeyUsed:         {http.StatusConflict, "key_used"},
	codeUnconfirmed:     {http.StatusConflict, "unconfirmed"},
	codeGroupNeeded:     {http.StatusConflict, "group_needed"},
	codeTooLarge:        {http.StatusRequestEntityTooLarge, "too_large"},
	codeNotJSON:         {http.StatusUnsupportedMediaType, "not_json"},
	codePostLimit:       {http.StatusTooManyRequests, "post_limit"},
	codeLockedOut:       {http.StatusTooManyRequests, "locked_out"},
	codeTooManyRequests: {http.StatusTooManyRequests, "too_many_requests"},
	codeInternal:        {http.StatusInternalServerError, "internal"},
	codeMailFailed:      {http.StatusServiceUnavailable, "mail_failed"},
	codeUnavailable:     {http.StatusServiceUnavailable, "unavailable"},
	codeBusy:            {http.StatusServiceUnavailable, "busy"},
}

func (c errorCode) status() int    { return errorCodes[c].status }
func (c errorCode) String() string { return errorCodes[c].name }

// errorAnswer is the body of an error.
type errorAnswer struct {
	Error errorDetails `json:"error"`
	// Present is there with codeChanged only.
	Present *subscriptionList `json:"present,omitempty"`
}

type errorDetails struct {
	Code string `json:"code"`
	Text string `json:"text"`
}
