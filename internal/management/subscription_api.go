package management

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/webapi"
)

const maxSubscriptionRequest = 64 << 10

// subscriptionUpdate is the body of a PUT.
type subscriptionUpdate struct {
	Requested string `json:"requested"`
}

// peersCalls are the calls of the peers' interface, by path. Peers rely on
// them, and on their fields and refusals. TestTheCodeKeepsTheRecord compares
// them with internal/apirecord/peers-v1.txt, where an addition has to be
// entered. Any other change needs a new version (AGENTS.md).
func (s *Service) peersCalls() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		subscriptionRoute: s.servePeerSubscription,
		statisticsRoute:   s.servePeerStatistics,
	}
}

func (s *Service) registerPeersCalls(mux *http.ServeMux) {
	for path, serve := range s.peersCalls() {
		mux.HandleFunc(path, serve)
	}
}

type subscriptionDocument struct {
	json []byte
	etag string
}

// SubscriptionAPIView is the JSON document of a peer's subscription in the
// HTTPS API: the subscription and the carried groups it selects.
type SubscriptionAPIView struct {
	SubscriptionView
	EffectiveGroups []string `json:"effectiveGroups"`
}

func newSubscriptionDocument(subscription peers.Subscription, catalogue groups.Catalogue) (subscriptionDocument, error) {
	view := SubscriptionAPIView{
		SubscriptionView: viewOfSubscription(subscription),
		EffectiveGroups:  []string{},
	}
	for _, group := range catalogue.Entries() {
		if subscription.Effective.Match(group.Name) {
			view.EffectiveGroups = append(view.EffectiveGroups, group.Name)
		}
	}
	body, err := json.Marshal(view)
	if err != nil {
		return subscriptionDocument{}, err
	}
	body = append(body, '\n')
	return subscriptionDocument{json: body, etag: entityTag(body)}, nil
}

func (s *Service) servePeerSubscription(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("peer")
	if !peers.ValidName(name) {
		refuse(w, unknownPath)
		return
	}
	credential, ok := s.authenticateManagement(w, r, name)
	if !ok {
		return
	}

	matches := r.Header.Values("If-Match")
	var update subscriptionUpdate
	badUpdate := accepted
	if r.Method == http.MethodPut && len(matches) != 0 {
		// Reading the request body must not hold up other daemon operations.
		update, badUpdate = readSubscriptionUpdate(w, r)
	}
	document, refused, err := s.subscriptionReply(credential, r.Method, matches, update, badUpdate)
	switch refused {
	case accepted:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", document.etag)
		_, _ = w.Write(document.json)
	case badPattern:
		refusePattern(w, err)
	case wrongMethod:
		refuseMethod(w, "GET, PUT")
	case failed:
		slog.Warn("manage peer subscription", "peer", name, "error", err)
		refuse(w, failed)
	default:
		refuse(w, refused)
	}
}

// subscriptionReply returns the document to send, or why there is none. Only
// the refusals badPattern and failed come with an error.
func (s *Service) subscriptionReply(
	credential peers.ManagementCredential, method string, matches []string, update subscriptionUpdate, badUpdate refusal,
) (subscriptionDocument, refusal, error) {
	var peer peers.Peer
	var authorized bool
	var catalogue groups.Catalogue
	s.locked(func(d Daemon) {
		var found bool
		peer, found = d.Registry.Lookup(credential.Peer)
		authorized = found && d.managementCredentialCurrent(credential)
		catalogue = s.admission.Groups()
	})
	var empty subscriptionDocument
	if !authorized {
		return empty, unauthenticated, nil
	}
	if method != http.MethodGet && method != http.MethodPut {
		return empty, wrongMethod, nil
	}
	if method == http.MethodPut && len(matches) == 0 {
		return empty, noTag, nil
	}

	current, err := newSubscriptionDocument(peer.Subscription, catalogue)
	if err != nil {
		return empty, failed, err
	}
	if method == http.MethodGet {
		return current, accepted, nil
	}
	// One current, strong validator is required. A wildcard, weak tag,
	// duplicate header, or list must not bypass the concurrent edit check.
	if len(matches) != 1 || matches[0] != current.etag {
		return empty, staleTag, nil
	}
	if badUpdate != accepted {
		return empty, badUpdate, nil
	}

	// Base the edit on the active administrator limit in the matched
	// representation. Hand edits become active through the operator reload.
	allowed, _ := peer.Subscription.Effective.Patterns()
	effective, err := peers.CompileEffectiveSubscription(allowed, update.Requested)
	if err != nil {
		return empty, badPattern, err
	}
	next := peer.Subscription
	next.Requested = update.Requested
	next.Effective = effective
	document, err := newSubscriptionDocument(next, catalogue)
	if err != nil {
		return empty, failed, err
	}

	var refused refusal
	s.locked(func(d Daemon) {
		document, refused, err = s.storeSubscriptionReply(d, credential, peer, next, catalogue, current, document)
	})
	if refused == accepted {
		s.enterSubscription(credential, peer.Subscription.Requested, next.Requested)
	}
	return document, refused, err
}

// storeSubscriptionReply runs under the daemon's mutex. It checks that the
// credential and the subscription are still those the reply was computed
// for, and stores the update.
func (s *Service) storeSubscriptionReply(
	d Daemon, credential peers.ManagementCredential, peer peers.Peer, next peers.Subscription,
	catalogue groups.Catalogue, current, document subscriptionDocument,
) (subscriptionDocument, refusal, error) {
	var empty subscriptionDocument
	livePeer, found := d.Registry.Lookup(credential.Peer)
	if !found || !d.managementCredentialCurrent(credential) {
		return empty, unauthenticated, nil
	}
	if viewOfSubscription(livePeer.Subscription) != viewOfSubscription(peer.Subscription) {
		return empty, staleTag, nil
	}
	// Usually the catalogue captured above is still current. If it changed,
	// preserve the ETag contract and project the saved request onto the live
	// catalogue. A change outside the current selection may keep the tag valid.
	if liveGroups := s.admission.Groups(); !liveGroups.Equal(catalogue) {
		live, err := newSubscriptionDocument(livePeer.Subscription, liveGroups)
		if err != nil {
			return empty, failed, err
		}
		if live.etag != current.etag {
			return empty, staleTag, nil
		}
		document, err = newSubscriptionDocument(next, liveGroups)
		if err != nil {
			return empty, failed, err
		}
	}
	registry, err := storeSubscription(d.PeerRoot, d.Registry, livePeer, next, false)
	if err != nil {
		return empty, failed, err
	}
	d.PublishRegistry(registry)
	return document, accepted, nil
}

// readSubscriptionUpdate reads the body piece by piece, and not with webapi.Bodies, which
// would take another spelling of the field, or the field twice.
func readSubscriptionUpdate(w http.ResponseWriter, r *http.Request) (subscriptionUpdate, refusal) {
	if !webapi.IsJSON(r) {
		return subscriptionUpdate{}, wrongMediaType
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSubscriptionRequest))
	for _, expected := range []json.Token{json.Delim('{'), "requested"} {
		token, err := decoder.Token()
		if err != nil {
			return subscriptionUpdate{}, refusedBody(err)
		}
		if token != expected {
			return subscriptionUpdate{}, badBody
		}
	}
	var requested *string
	if err := decoder.Decode(&requested); err != nil {
		return subscriptionUpdate{}, refusedBody(err)
	}
	if requested == nil {
		return subscriptionUpdate{}, badBody
	}
	end, err := decoder.Token()
	if err != nil {
		return subscriptionUpdate{}, refusedBody(err)
	}
	if end != json.Delim('}') {
		return subscriptionUpdate{}, badBody
	}
	if _, err := decoder.Token(); err != io.EOF {
		return subscriptionUpdate{}, refusedBody(err)
	}
	return subscriptionUpdate{*requested}, accepted
}

// refusedBody tells why a body could not be read.
func refusedBody(err error) refusal {
	if webapi.IsTooLarge(err) {
		return tooLarge
	}
	return badBody
}
