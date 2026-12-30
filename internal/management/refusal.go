package management

import "net/http"

// refusal is an error of the peers' interface. There are no others, so the
// test of the record knows all of them.
type refusal int

const (
	// accepted is no refusal.
	accepted refusal = iota
	badBody
	badPattern
	badPeriod
	unauthenticated
	wrongPeer
	unknownPath
	wrongMethod
	staleTag
	tooLarge
	wrongMediaType
	noTag
	lockedOut
	failed
	noLoginSlot
	stopping
)

// refusals are the statuses and texts as the client gets them. They are
// promises of the interface (ADR 0001, versions of interfaces and apps).
var refusals = [...]struct {
	status int
	text   string
}{
	accepted: {http.StatusOK, ""},
	badBody:  {http.StatusBadRequest, "expected a JSON object containing only a requested string"},
	// Sent with refusePattern.
	badPattern:      {http.StatusBadRequest, "requested groups: …"},
	badPeriod:       {http.StatusBadRequest, "period must be hour, day, week or quarter"},
	unauthenticated: {http.StatusUnauthorized, "Authentication required"},
	wrongPeer:       {http.StatusForbidden, "Forbidden"},
	// As http.ServeMux writes it for other paths.
	unknownPath:    {http.StatusNotFound, "404 page not found"},
	wrongMethod:    {http.StatusMethodNotAllowed, "method not allowed"},
	staleTag:       {http.StatusPreconditionFailed, "reload the subscription before saving"},
	tooLarge:       {http.StatusRequestEntityTooLarge, "http: request body too large"},
	wrongMediaType: {http.StatusUnsupportedMediaType, "Content-Type must be application/json"},
	noTag:          {http.StatusPreconditionRequired, "If-Match is required"},
	lockedOut:      {http.StatusTooManyRequests, "Too many failed logins"},
	failed:         {http.StatusInternalServerError, "Could not process peer subscription"},
	noLoginSlot:    {http.StatusServiceUnavailable, "Authentication temporarily unavailable"},
	stopping:       {http.StatusServiceUnavailable, "Management service stopping"},
}

// refuse sends a refusal, with the header that belongs to it. For wrongMethod there is
// refuseMethod.
func refuse(w http.ResponseWriter, why refusal) {
	if why == unauthenticated {
		w.Header().Set("WWW-Authenticate", managementBasicChallenge)
	}
	http.Error(w, refusals[why].text, refusals[why].status)
}

// refuseMethod sends wrongMethod, with the methods that the call has.
func refuseMethod(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	refuse(w, wrongMethod)
}

// refusePattern sends badPattern with the error of the pattern, which begins
// as the text of badPattern does.
func refusePattern(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), refusals[badPattern].status)
}
