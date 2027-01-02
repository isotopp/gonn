package management

import (
	"log/slog"
	"net/netip"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/peers"
)

// maxPerDay is how many changes of a peer the journal takes in a day. The log has all.
// Without a limit, one peer with a script could drive out what everybody else did.
const maxPerDay = 20

// enterPeerLogin enters the first use in a day of a login for the peers' app and API from an
// address. There is no login of its own: each request has the password.
func (s *Service) enterPeerLogin(credential peers.ManagementCredential, addr netip.Addr) {
	if s.peerLogins.Take(credential.Username+" "+loginguard.AddressKey(addr), time.Now()) {
		s.journal.PeerLogin(credential.Peer, managementService, addr, "first-of-the-day=yes username="+control.Quoted(credential.Username))
	}
}

// enterSubscription writes to the log and the journal that a peer changed what it wants. A
// request for the same as before is no change.
func (s *Service) enterSubscription(credential peers.ManagementCredential, before, after string) {
	value := func(text string) []control.Value { return []control.Value{{Name: "requested", Text: text, List: true}} }
	old, new := control.Changed(value(before), value(after))
	if old == "" && new == "" {
		return
	}
	slog.Info("peer changed its subscription", "peer", credential.Peer, "username", credential.Username, "old", old, "new", new)
	now := time.Now()
	if !s.peerEntries.Take(credential.Peer, now) {
		return
	}
	s.journal.Enter(metadata.JournalEntry{At: now, By: control.ByPeer + credential.Peer, Action: "peer.subscription.request",
		About: []string{credential.Peer}, AboutCount: 1, Details: "username=" + control.Quoted(credential.Username), Old: old, New: new})
}
