package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"gonn/internal/peers"
)

const maxSubscriptionRequest = 64 << 10

var (
	errSubscriptionMediaType = errors.New("Content-Type must be application/json")
	errSubscriptionShape     = errors.New("expected a JSON object containing only a requested string")
)

type subscriptionDocument struct {
	json []byte
	etag string
}

func newSubscriptionDocument(subscription peers.Subscription) (subscriptionDocument, error) {
	body, err := json.Marshal(viewOfSubscription(subscription))
	if err != nil {
		return subscriptionDocument{}, err
	}
	body = append(body, '\n')
	return subscriptionDocument{json: body, etag: fmt.Sprintf("\"%x\"", sha256.Sum256(body))}, nil
}

func (s *controlServer) servePeerSubscription(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("peer")
	if !peers.ValidName(name) {
		http.NotFound(w, r)
		return
	}
	credential, ok := s.authenticateManagement(w, r, name)
	if !ok {
		return
	}

	matches := r.Header.Values("If-Match")
	var requested string
	var parseErr error
	if r.Method == http.MethodPut && len(matches) != 0 {
		// Reading the request body must not hold up other daemon operations.
		requested, parseErr = readSubscriptionUpdate(w, r)
	}
	document, status, err := s.subscriptionReply(credential, r.Method, matches, requested, parseErr)
	switch status {
	case http.StatusUnauthorized:
		rejectManagementCredential(w)
	case http.StatusOK:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", document.etag)
		_, _ = w.Write(document.json)
	case http.StatusInternalServerError:
		slog.Warn("manage peer subscription", "peer", name, "error", err)
		http.Error(w, "Could not process peer subscription", status)
	default:
		if status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", "GET, PUT")
		}
		http.Error(w, err.Error(), status)
	}
}

func (s *controlServer) subscriptionReply(
	credential peers.ManagementCredential, method string, matches []string, requested string, parseErr error,
) (subscriptionDocument, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var empty subscriptionDocument
	peer, found := s.peers.Lookup(credential.Peer)
	if !found || !s.managementCredentialCurrentLocked(credential) {
		return empty, http.StatusUnauthorized, nil
	}
	if method != http.MethodGet && method != http.MethodPut {
		return empty, http.StatusMethodNotAllowed, errors.New("method not allowed")
	}
	if method == http.MethodPut && len(matches) == 0 {
		return empty, http.StatusPreconditionRequired, errors.New("If-Match is required")
	}

	current, err := newSubscriptionDocument(peer.Subscription)
	if err != nil {
		return empty, http.StatusInternalServerError, err
	}
	if method == http.MethodGet {
		return current, http.StatusOK, nil
	}
	// One current, strong validator is required. A wildcard, weak tag,
	// duplicate header, or list must not bypass the concurrent edit check.
	if len(matches) != 1 || matches[0] != current.etag {
		return empty, http.StatusPreconditionFailed, errors.New("reload the subscription before saving")
	}
	if parseErr != nil {
		return empty, subscriptionInputStatus(parseErr), parseErr
	}

	// Base the edit on the active administrator limit in the matched
	// representation. Hand edits become active through the operator reload.
	allowed, _ := peer.Subscription.Effective.Patterns()
	effective, err := peers.CompileEffectiveSubscription(allowed, requested)
	if err != nil {
		return empty, http.StatusBadRequest, err
	}
	next := peer.Subscription
	next.Requested = requested
	next.Effective = effective
	document, err := newSubscriptionDocument(next)
	if err != nil {
		return empty, http.StatusInternalServerError, err
	}
	if err := s.storeSubscriptionLocked(peer, next, false); err != nil {
		return empty, http.StatusInternalServerError, err
	}
	return document, http.StatusOK, nil
}

func subscriptionInputStatus(err error) int {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, errSubscriptionMediaType):
		return http.StatusUnsupportedMediaType
	case errors.As(err, &tooLarge):
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusBadRequest
	}
}

func readSubscriptionUpdate(w http.ResponseWriter, r *http.Request) (string, error) {
	if contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || contentType != "application/json" {
		return "", errSubscriptionMediaType
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSubscriptionRequest))
	for _, expected := range []json.Token{json.Delim('{'), "requested"} {
		token, err := decoder.Token()
		if err != nil {
			return "", subscriptionDecodeError(err)
		}
		if token != expected {
			return "", errSubscriptionShape
		}
	}
	var requested *string
	if err := decoder.Decode(&requested); err != nil {
		return "", subscriptionDecodeError(err)
	}
	if requested == nil {
		return "", errSubscriptionShape
	}
	end, err := decoder.Token()
	if err != nil {
		return "", subscriptionDecodeError(err)
	}
	if end != json.Delim('}') {
		return "", errSubscriptionShape
	}
	if _, err := decoder.Token(); err != io.EOF {
		return "", subscriptionDecodeError(err)
	}
	return *requested, nil
}

func subscriptionDecodeError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return err
	}
	return errSubscriptionShape
}
