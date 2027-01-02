package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/isotopp/gonn/internal/admission"
)

// groupDetails is the reply of group show: a carried group, and what the rest of the
// site does with it.
type groupDetails struct {
	admission.ListedGroup
	Storage groupStorage `json:"storage"`
	// Moderator is null for a group that is not moderated.
	Moderator *groupModerator `json:"moderator"`
	// Peers are those that get the group, by name.
	Peers []groupPeer `json:"peers"`
}

// groupStorage is the storage rule for an article that is in the group and in no
// other. To is its metabuf, or trash.
type groupStorage struct {
	Rule string `json:"rule"`
	To   string `json:"to"`
}

// groupModerator is where posts to a moderated group are mailed. Problem says why
// that is not possible. It can be there with an address.
type groupModerator struct {
	Address string `json:"address,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// groupPeer is a peer with an outbound feed and a subscription that has the group.
type groupPeer struct {
	Name   string `json:"name"`
	Paused bool   `json:"paused"`
}

// showGroup takes the daemon's mutex.
func (s *daemon) showGroup(args []string) (groupDetails, error) {
	if len(args) != 1 {
		return groupDetails{}, errors.New("expected a group name")
	}
	group, err := s.admission.CarriedGroup(args[0])
	if err != nil {
		return groupDetails{}, err
	}
	details := groupDetails{ListedGroup: group, Peers: []groupPeer{}}
	if rule, found := s.storage.Active().Config.RuleFor(group.Name); found {
		details.Storage = groupStorage{Rule: rule.Name, To: rule.Destination}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if group.Moderated {
		details.Moderator = s.moderatorOf(group.Name)
	}
	for _, peer := range s.peers.Entries() {
		if peer.HasOutbound() && peer.Subscription.Effective.Match(group.Name) {
			details.Peers = append(details.Peers, groupPeer{Name: peer.Name, Paused: peer.OutboundPaused})
		}
	}
	return details, nil
}

// moderatorOf requires the daemon's mutex.
func (s *daemon) moderatorOf(group string) *groupModerator {
	if !s.moderators.IsSet() {
		return &groupModerator{Problem: noModerators}
	}
	address, err := s.moderators.Address(group)
	if err != nil {
		return &groupModerator{Problem: err.Error()}
	}
	if !s.mail.Enabled() {
		return &groupModerator{Address: address, Problem: "gonn sends no mail, since mail.server is not set"}
	}
	return &groupModerator{Address: address}
}

// Text has a line for each thing, and one for the address if the group is moderated.
func (d groupDetails) Text() string {
	var out strings.Builder
	line := func(name, value string) { fmt.Fprintf(&out, "%s: %s\n", name, value) }
	out.WriteString(d.Name + "\n")
	line("description", orNone(d.Description))
	if d.Moderated {
		line("moderation", fmt.Sprintf("moderated (%s)", d.Submission))
	} else {
		line("moderation", "unmoderated")
	}
	if d.Moderator != nil {
		address := orNone(d.Moderator.Address)
		if d.Moderator.Problem != "" {
			address += " (" + d.Moderator.Problem + ")"
		}
		line("moderator address", address)
	}
	to := "metabuf " + d.Storage.To
	if d.Storage.To == "trash" {
		to = "trash, so they are not stored"
	}
	line("articles", fmt.Sprintf("by rule %s to %s", d.Storage.Rule, to))
	var peers []string
	for _, peer := range d.Peers {
		if peer.Paused {
			peer.Name += " (paused)"
		}
		peers = append(peers, peer.Name)
	}
	line("peers that get it", orNone(strings.Join(peers, ", ")))
	return out.String()
}

func orNone(text string) string {
	if text == "" {
		return "none"
	}
	return text
}
