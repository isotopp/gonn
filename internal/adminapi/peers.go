package adminapi

import (
	"encoding/json"
	"log/slog"

	"github.com/isotopp/gonn/internal/control"
)

// peerKind is a peer with its settings. Its state is the entry of gonn peer list: the
// agreements with their pauses, the Path identities, the subscription, and the names of
// the logins. Its queue and connections change all the time, so they are beside the
// state, as peerNow.
var peerKind = kind{name: "peer", actions: []string{"peer.list"}, state: func(c *call, key string) (any, error) {
	entries, err := peerEntries(c)
	for _, entry := range entries {
		if entry.name == key {
			return entry.state, nil
		}
	}
	return nil, err
}}

func registerPeers(s *Service) {
	handle(s, "GET /peers", do(listPeers, "peer.list", "stats"))
	handle(s, "GET /peers/{peer}", do(showPeer, "peer.list", "peer.status"))
	handle(s, "POST /peers/{peer}/pause", act("peer.pause", pausedPeer), changes(peerKind))
	handle(s, "POST /peers/{peer}/resume", act("peer.resume", pausedPeer), changes(peerKind))
	handle(s, "DELETE /peers/{peer}/queue", act("peer.purge", thePeer), changes(peerKind))
	handle(s, "DELETE /peers/{peer}", act("peer.remove", thePeer), changes(peerKind))
	registerPeerSettings(s)
}

// peerEntry is a peer in the reply of peer.list. The state is sent as it is.
type peerEntry struct {
	name  string
	state json.RawMessage
}

func (e *peerEntry) UnmarshalJSON(data []byte) error {
	var named struct {
		Name string `json:"name"`
	}
	err := json.Unmarshal(data, &named)
	*e = peerEntry{named.Name, append(json.RawMessage(nil), data...)}
	return err
}

func peerEntries(c *call) ([]peerEntry, error) {
	data, err := c.run("peer.list")
	if err != nil {
		return nil, err
	}
	var list struct {
		Peers []peerEntry `json:"peers"`
	}
	err = json.Unmarshal(data, &list)
	return list.Peers, err
}

// listedPeer is a peer in the list.
type listedPeer struct {
	marked
	// Now is null for a peer that gonn does not feed.
	Now *listedPeerNow `json:"now"`
}

type listedPeerNow struct {
	// Waiting is null if the queue cannot be read.
	Waiting     *int64 `json:"waiting"`
	Connections int    `json:"connections"`
}

func listPeers(c *call, _ none) (any, error) {
	entries, err := peerEntries(c)
	if err != nil {
		return nil, err
	}
	data, err := c.run("stats")
	if err != nil {
		return nil, err
	}
	var stats struct {
		Outbound []struct {
			Name        string `json:"name"`
			Waiting     *int64 `json:"waiting"`
			Connections int    `json:"open_connections"`
		} `json:"outbound"`
	}
	if err := json.Unmarshal(data, &stats); err != nil {
		return nil, err
	}
	now := map[string]*listedPeerNow{}
	for _, peer := range stats.Outbound {
		now[peer.Name] = &listedPeerNow{peer.Waiting, peer.Connections}
	}
	answer := struct {
		Peers []listedPeer `json:"peers"`
	}{[]listedPeer{}}
	for _, entry := range entries {
		one, err := peerKind.mark(entry.name, entry.state)
		if err != nil {
			return nil, err
		}
		answer.Peers = append(answer.Peers, listedPeer{one, now[entry.name]})
	}
	return answer, nil
}

// shownPeer is the answer for one peer.
type shownPeer struct {
	marked
	// Now is null if the queue cannot be read.
	Now *peerNow `json:"now"`
}

// peerNow is the work for a peer. It has some without a feed to the peer too, since
// the queue outlives the agreement.
type peerNow struct {
	Waiting     int64 `json:"waiting"`
	InTransfer  int64 `json:"in_transfer"`
	Connections int   `json:"connections"`
	// LastFailure is missing if no connection to the peer has failed since the start.
	LastFailure *peerFailure `json:"last_failure,omitempty"`
}

// peerFailure has the fields of gonn peer status.
type peerFailure struct {
	At    string `json:"at"`
	Step  string `json:"step"`
	Error string `json:"error"`
	Over  bool   `json:"over"`
}

func showPeer(c *call, _ none) (any, error) {
	name := c.PathValue(peerKind.name)
	present, err := peerKind.present(c, name)
	if err != nil {
		return nil, err
	}
	if present.Mark == noMark {
		return nil, errNotFound
	}
	data, err := c.run("peer.status", name)
	if ended := c.ended(); ended != nil {
		return nil, ended
	}
	if _, unknown := err.(*control.Refusal); unknown {
		return nil, errNotFound // It was removed a moment ago.
	}
	if err != nil {
		// A queue that cannot be read must not hide the settings.
		slog.Warn("the state of a peer cannot be read", "peer", name, "error", err)
		return shownPeer{present, nil}, nil
	}
	var status struct {
		Waiting     int64        `json:"outbound_queue_waiting"`
		InTransfer  int64        `json:"outbound_in_flight"`
		Connections int          `json:"outbound_open_connections"`
		LastFailure *peerFailure `json:"outbound_last_failure"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return nil, err
	}
	now := peerNow(status)
	return shownPeer{present, &now}, nil
}

// pauseInput has the direction as the command takes it: inbound, outbound or all.
type pauseInput struct {
	Direction string `json:"direction"`
}

func pausedPeer(c *call, in pauseInput) []string {
	return []string{c.PathValue(peerKind.name), in.Direction}
}

func thePeer(c *call, _ none) []string { return []string{c.PathValue(peerKind.name)} }
