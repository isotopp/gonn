package outbound

import (
	"context"
	"errors"
	"fmt"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peers"
)

// agreement is a peers.Outbound or a peers.LegacyOutbound. Two compare equal
// if the peer's agreement has not changed, in its kind or otherwise.
type agreement interface{ ConnectionLimit() int }

// agreementOf returns the agreement under which this site feeds the peer, or
// nil without one.
func agreementOf(peer peers.Peer) agreement {
	switch {
	case peer.Outbound != nil:
		return *peer.Outbound
	case peer.HasLegacyOutbound():
		return *peer.Legacy.Outbound
	}
	return nil
}

func isLegacy(a agreement) bool {
	_, legacy := a.(peers.LegacyOutbound)
	return legacy
}

func kindOf(a agreement) peerflow.Kind {
	if isLegacy(a) {
		return peerflow.Legacy
	}
	return peerflow.Login
}

// addressOf returns the host and port of the peer that is fed.
func addressOf(peer peers.Peer) string {
	switch a := agreementOf(peer).(type) {
	case peers.Outbound:
		return a.Address
	case peers.LegacyOutbound:
		return a.Address()
	}
	return ""
}

// openSession connects to the downstream until it is ready for commands. The
// two kinds share only what comes before and after the login: dialLegacy has
// no login to send.
func openSession(ctx context.Context, site string, a agreement) (*outboundClient, error) {
	switch a := a.(type) {
	case peers.Outbound:
		return dialOutbound(ctx, site, a)
	case peers.LegacyOutbound:
		return dialLegacy(ctx, a)
	}
	return nil, errors.New("no outbound agreement")
}

// statusError is a reply with which the downstream does not take the feed.
type statusError struct {
	what string
	code int
}

func (e *statusError) Error() string { return fmt.Sprintf("%s (status %d)", e.what, e.code) }

// explainRefusal says what a refusal means for a legacy feed. It returns nil if
// err is no refusal of the feed as such. A peer that wants a login or TLS can
// say so in reply to the first article, when the session has long started, so
// the refusal then counts as a failed connection as well.
func explainRefusal(err error) error {
	status, found := errors.AsType[*statusError](err)
	if !found {
		return nil
	}
	var meaning string
	switch status.code {
	case 480:
		meaning = "the peer wants a login, which a legacy feed never sends, so it cannot be fed as legacy"
	case 483:
		meaning = "the peer wants TLS, which a legacy feed does not have, so it cannot be fed as legacy"
	case 502:
		meaning = "the peer takes no feed from the address of this site"
	default:
		return nil
	}
	return &connectFailure{&stepError{counters.StepLogin, fmt.Errorf("%w: %s", status, meaning)}}
}
