package management

import (
	"log/slog"
	"sync"
	"time"

	"gonn/internal/control"
	"gonn/internal/metadata"
	"gonn/internal/peers"
)

// maxPeerEntries is how many changes of a peer the journal takes in a day. The log has all.
// Without a limit, one peer with a script could drive out what everybody else did.
const maxPeerEntries = 20

// peerEntries counts the entries of each peer since the day began.
type peerEntries struct {
	mu    sync.Mutex
	day   string
	count map[string]int
}

// take reports whether a peer has an entry left at the time now.
func (p *peerEntries) take(peer string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != p.day {
		p.day, p.count = day, map[string]int{}
	}
	p.count[peer]++
	return p.count[peer] <= maxPeerEntries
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
	if !s.peerEntries.take(credential.Peer, now) {
		return
	}
	s.journal.Enter(metadata.JournalEntry{At: now, By: control.ByPeer + credential.Peer, Action: "peer.subscription.request",
		About: []string{credential.Peer}, AboutCount: 1, Details: "username=" + control.Quoted(credential.Username), Old: old, New: new})
}
