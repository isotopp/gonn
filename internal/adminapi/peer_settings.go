package adminapi

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/isotopp/gonn/internal/control"
)

// The calls that set up and change what is agreed with a peer. The daemon decides what
// they may do: it refuses to send a stored password to another address for whoever comes
// from the web (management.CheckOutboundFromWeb). The CA file of a peer is not in them,
// since only a command may name a file that the daemon reads (ADR 0003).
func registerPeerSettings(s *Service) {
	set := func(pattern string, w work[none]) { handle(s, pattern, w, changes(peerKind)) }
	handle(s, "POST /peers/{peer}/outbound", act("peer.outbound.set", outboundFeed), changes(peerKind))
	set("DELETE /peers/{peer}/outbound", act("peer.outbound.remove", thePeer))
	handle(s, "POST /peers/{peer}/inbound", act("peer.inbound.set", inboundFeed), changes(peerKind))
	set("DELETE /peers/{peer}/inbound", act("peer.inbound.remove", thePeer))
	handle(s, "POST /peers/{peer}/legacy/outbound", act("peer.legacy.outbound.set", legacyOutboundFeed), changes(peerKind))
	set("DELETE /peers/{peer}/legacy/outbound", act("peer.legacy.outbound.remove", thePeer))
	handle(s, "POST /peers/{peer}/legacy/inbound", act("peer.legacy.inbound.set", legacyInboundFeed), changes(peerKind))
	set("DELETE /peers/{peer}/legacy/inbound", act("peer.legacy.inbound.remove", thePeer))
	handle(s, "POST /peers/{peer}/path-identities", do(setPathIdentities,
		"peer.outbound.set", "peer.inbound.set", "peer.legacy.outbound.set", "peer.legacy.inbound.set"), changes(peerKind))

	subscribed := func(c *call, in peerGroups) []string { return []string{c.PathValue("peer"), in.Groups} }
	handle(s, "POST /peers/{peer}/limit", act("peer.subscription.limit", subscribed), changes(peerKind))
	handle(s, "POST /peers/{peer}/request", act("peer.subscription.request", subscribed), changes(peerKind))

	login := func(c *call, in passwordInput) []string {
		return []string{c.PathValue("peer"), c.PathValue("login"), in.Password}
	}
	handle(s, "POST /peers/{peer}/logins/{login}", act("peer.user.add", login), changes(peerKind))
	handle(s, "POST /peers/{peer}/logins/{login}/password", act("peer.user.rotate", login), changes(peerKind))
	set("DELETE /peers/{peer}/logins/{login}", act("peer.user.remove", func(c *call, _ none) []string {
		return []string{c.PathValue("peer"), c.PathValue("login")}
	}))
}

// feedOptions are what both kinds of feeds to a peer have. What is left out stays.
type feedOptions struct {
	Connections *int `json:"connections"`
	// Paused lets a new feed begin paused. The call resumes none.
	Paused bool `json:"paused"`
	pathIdentities
}

// pathIdentities are the names that a peer puts in Path. An empty list is the name of the
// peer alone, and without a list they stay.
type pathIdentities struct {
	PathIdentities []string `json:"path_identities"`
}

func (o feedOptions) args() (args []string) {
	if o.Connections != nil {
		args = append(args, "connections", strconv.Itoa(*o.Connections))
	}
	if o.Paused {
		args = append(args, "paused", "true")
	}
	return append(args, o.pathIdentities.args()...)
}

func (p pathIdentities) args() (args []string) {
	if p.PathIdentities != nil && len(p.PathIdentities) == 0 {
		return []string{"path-identity", ""}
	}
	for _, name := range p.PathIdentities {
		args = append(args, "path-identity", name)
	}
	return args
}

// outboundInput is a feed to a peer with TLS and a login. Without a password, the peer
// keeps the one it has, if nothing changes where it goes.
type outboundInput struct {
	Address  string  `json:"address"`
	Username string  `json:"username"`
	Password string  `json:"password"`
	TLSMode  *string `json:"tls_mode"`
	TLSName  *string `json:"tls_name"`
	feedOptions
}

func outboundFeed(c *call, in outboundInput) []string {
	args := []string{c.PathValue("peer"), in.Address, in.Username, in.Password}
	if in.TLSMode != nil {
		args = append(args, "tls-mode", *in.TLSMode)
	}
	if in.TLSName != nil {
		args = append(args, "tls-name", *in.TLSName)
	}
	return append(args, in.feedOptions.args()...)
}

type inboundInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	pathIdentities
}

func inboundFeed(c *call, in inboundInput) []string {
	return append([]string{c.PathValue("peer"), in.Username, in.Password}, in.pathIdentities.args()...)
}

type legacyOutboundInput struct {
	Address string `json:"address"`
	feedOptions
}

func legacyOutboundFeed(c *call, in legacyOutboundInput) []string {
	return append([]string{c.PathValue("peer"), "address", in.Address}, in.feedOptions.args()...)
}

// legacyInboundInput has the hosts, addresses and networks that a legacy peer connects
// from.
type legacyInboundInput struct {
	From []string `json:"from"`
	pathIdentities
}

func legacyInboundFeed(c *call, in legacyInboundInput) []string {
	args := []string{c.PathValue("peer")}
	if len(in.From) == 0 {
		in.From = []string{""} // It is refused. Without any, the action keeps those from before.
	}
	for _, source := range in.From {
		args = append(args, "from", source)
	}
	return append(args, in.pathIdentities.args()...)
}

type peerGroups struct {
	Groups string `json:"groups"`
}

// setPathIdentities changes them with the action of a feed that the peer has, as the
// commands do. All else of the feed is left out, and so stays.
func setPathIdentities(c *call, in pathIdentities) (any, error) {
	name := c.PathValue(peerKind.name)
	if in.PathIdentities == nil {
		return nil, badRequest("The field \"path_identities\" is missing.")
	}
	entries, err := peerEntries(c)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(entries, func(entry peerEntry) bool { return entry.name == name })
	if at < 0 {
		return nil, errNotFound
	}
	var peer struct {
		Legacy            bool
		Inbound, Outbound json.RawMessage
	}
	if err := json.Unmarshal(entries[at].state, &peer); err != nil {
		return nil, err
	}
	fed, feeds := string(peer.Outbound) != "null", string(peer.Inbound) != "null"
	action, args := "", []string{name}
	switch {
	case peer.Legacy && fed:
		action = "peer.legacy.outbound.set"
	case peer.Legacy && feeds:
		action = "peer.legacy.inbound.set"
	case fed:
		action, args = "peer.outbound.set", append(args, "", "", "")
	case feeds:
		action, args = "peer.inbound.set", append(args, "", "")
	default:
		return nil, &control.Refusal{Words: "the names in Path are set with a feed, and this peer has none"}
	}
	return c.run(action, append(args, in.args()...)...)
}
