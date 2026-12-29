package admission

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"gonn/internal/controlkeys"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/proposals"
	"gonn/internal/unknowngroups"
)

// The values of metadata.PendingControl.Yields: which entries go first when the
// review list is full.
const (
	// yieldsNever is for all messages but the newgroups below.
	yieldsNever = iota
	// yieldsForCarried is for a newgroup that anybody can have made up, for a
	// new group in a hierarchy that the site carries.
	yieldsForCarried
	// yieldsFirst is for one in another hierarchy.
	yieldsFirst
)

// yields says how readily a message goes from a full review list. A newgroup
// for a new group needs no key, so strangers can send any number. They all go for
// a message about a carried group. Among themselves, one goes only for a group in
// a hierarchy that the site carries, if its own is not. Those that wait stay
// otherwise, and the new one is not listed: so a flood cannot push out what came
// before it. What the flood keeps out can still become a proposal by its articles.
//
// A good signature shows that the message comes from the owner of a key of the
// site, so it does not yield, even if the key is off. The caller holds groupsMu.
func (a *Service) yields(control metadata.PendingControl) int {
	if control.Kind != "newgroup" || control.Signature.Rank >= controlkeys.KeySwitchedOff.Rank() {
		return yieldsNever
	}
	if _, carried := a.groups.Lookup(control.Scope); carried {
		return yieldsNever
	}
	if a.hierarchies == nil {
		a.hierarchies = proposals.Hierarchies(a.groups)
	}
	if _, carried := a.hierarchies[proposals.Hierarchy(control.Scope)]; carried {
		return yieldsForCarried
	}
	return yieldsFirst
}

// dropCarried takes groups that are carried from now on off the proposals: out of
// the counts, and their newgroups off the review list. One with a good signature
// stays there, since it may say more of the group than the operator did. A failed
// write is logged: ListUnknownGroups leaves carried groups out in any case. The
// caller holds groupsMu.
func (a *Service) dropCarried(names []string) {
	if len(names) == 0 {
		return
	}
	if a.unknown != nil {
		a.unknown.Remove(names...)
	}
	if a.controls == nil || !a.state.WritesStores() {
		return
	}
	err := a.controls.DeleteYieldingNewgroups(context.Background(), names)
	a.state.ControlWrite(err)
	if err != nil {
		slog.Warn("remove the pending newgroups of groups that are carried now", "error", err)
	}
}

// UnknownGroups is the reply of group unknown list.
type UnknownGroups struct {
	// Proposals counts the proposals, which are all in Groups. Groups may have
	// others too.
	Proposals int            `json:"proposal_count"`
	Groups    []UnknownGroup `json:"groups"`
}

// UnknownGroup is a group that the site does not carry. The fields of a last
// article are missing if there was none.
type UnknownGroup struct {
	Name string `json:"name"`
	// Proposal is whether gonn proposes the group: a newgroup waits, or enough
	// articles of different authors came.
	Proposal bool  `json:"proposal"`
	Articles int64 `json:"articles"`
	Approved int64 `json:"approved"`
	Authors  int   `json:"authors"`
	// ManyAuthors says that there may be more than Authors.
	ManyAuthors bool       `json:"or_more_authors,omitempty"`
	First       *time.Time `json:"first,omitempty"`
	Last        *time.Time `json:"last,omitempty"`
	Peers       []string   `json:"peers"`
	MessageID   string     `json:"message_id,omitempty"`
	Subject     string     `json:"subject,omitempty"`
	// Newgroup is the message that waits for review, if there is one.
	Newgroup *WaitingNewgroup `json:"newgroup,omitempty"`
	// The others are those of proposals.Proposal.
	Default        proposals.Default `json:"default"`
	Reason         string            `json:"reason"`
	Hierarchy      string            `json:"hierarchy"`
	Key            bool              `json:"signed_hierarchy"`
	Similar        string            `json:"similar,omitempty"`
	Moderated      bool              `json:"moderated"`
	MaybeModerated bool              `json:"maybe_moderated"`
}

// WaitingNewgroup is a newgroup on the review list.
type WaitingNewgroup struct {
	MessageID   string          `json:"message_id"`
	Received    time.Time       `json:"received"`
	Moderated   bool            `json:"moderated"`
	Description string          `json:"description,omitempty"`
	Signature   ListedSignature `json:"signature"`
}

// ListUnknownGroups lists the groups that gonn proposes, by name, or with all
// every one that it knows of. The articles of the last seconds, or a file that was
// changed by hand, can leave a group in the counts that is decided on. So the
// groups are looked at again here. What strangers wrote is safe on a terminal.
func (a *Service) ListUnknownGroups(ctx context.Context, all bool) (UnknownGroups, error) {
	rows := map[string]unknowngroups.Group{}
	if a.unknown != nil {
		for _, group := range a.unknown.Groups() {
			rows[group.Name] = group
		}
	}
	pending, err := a.controls.PendingNewgroups(ctx)
	if err != nil {
		return UnknownGroups{}, err
	}
	waiting := make(map[string]metadata.PendingControl, len(pending))
	for _, control := range pending {
		if groups.IsReserved(control.Scope) {
			continue
		}
		waiting[control.Scope] = control
		if row, seen := rows[control.Scope]; !seen {
			row.Name = control.Scope
			rows[control.Scope] = row
		}
	}
	// Last, so that a group that came to be carried meanwhile is left out.
	active := a.State()
	site := proposals.NewSite(active.Groups, active.JunkList, a.currentControlChecks().Keys.PatternFor)
	list := UnknownGroups{Groups: []UnknownGroup{}}
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		row := rows[name]
		control, waits := waiting[name]
		if !waits && !row.Proposal && !all {
			continue
		}
		var newgroup *proposals.Newgroup
		if waits {
			newgroup = &proposals.Newgroup{Moderated: control.Moderated, Good: controlkeys.State(control.Signature.State) == controlkeys.GoodSignature}
		}
		proposal, err := site.Propose(name, row, newgroup)
		if err != nil {
			continue
		}
		group := unknownGroup(row, proposal)
		if waits {
			group.Proposal = true
			group.Newgroup = &WaitingNewgroup{
				MessageID: control.MessageID, Received: control.Received.UTC().Truncate(time.Second), Moderated: control.Moderated,
				Description: unknowngroups.OneLine(control.Description, groups.MaxDescriptionBytes), Signature: listedSignature(control.Signature),
			}
		}
		if group.Proposal {
			list.Proposals++
		}
		list.Groups = append(list.Groups, group)
	}
	return list, nil
}

func unknownGroup(row unknowngroups.Group, proposal proposals.Proposal) UnknownGroup {
	group := UnknownGroup{
		Name: row.Name, Proposal: row.Proposal, Articles: row.Articles, Approved: row.Approved,
		Authors: row.Authors, ManyAuthors: row.Authors >= unknowngroups.MaxAuthors,
		Peers: row.Peers, MessageID: row.MessageID, Subject: row.Subject,
		Default: proposal.Default, Reason: proposal.Reason, Hierarchy: proposal.Hierarchy, Key: proposal.Key,
		Similar: proposal.Similar, Moderated: proposal.Moderated, MaybeModerated: proposal.MaybeModerated,
	}
	if group.Peers == nil {
		group.Peers = []string{}
	}
	if row.Articles > 0 {
		first, last := row.First.UTC().Truncate(time.Second), row.Last.UTC().Truncate(time.Second)
		group.First, group.Last = &first, &last
	}
	return group
}

// CountProposals returns the number of groups that ListUnknownGroups proposes.
func (a *Service) CountProposals(ctx context.Context) (int, error) {
	var names []string
	if a.controls != nil {
		var err error
		if names, err = a.controls.PendingNewgroupNames(ctx); err != nil {
			return 0, err
		}
		names = slices.DeleteFunc(names, groups.IsReserved)
	}
	if a.unknown != nil {
		names = append(names, a.unknown.Proposals()...)
	}
	active := a.State()
	proposed := make(map[string]struct{}, len(names))
	for _, name := range names {
		if proposals.Undecided(active.Groups, active.JunkList, name) == nil {
			proposed[name] = struct{}{}
		}
	}
	return len(proposed), nil
}

// Text has a line with the number of proposals, and for each group its name and
// some lines about it.
func (l UnknownGroups) Text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "proposals: %d\n", l.Proposals)
	for _, group := range l.Groups {
		out.WriteString(group.Name)
		if !group.Proposal {
			out.WriteString(" (no proposal yet)")
		}
		decision := string(group.Default)
		if group.Default == proposals.JunkHierarchy {
			decision = "junk all of " + group.Hierarchy
		}
		fmt.Fprintf(&out, "\n  default: %s, since %s\n", decision, group.Reason)
		if group.Key && group.Similar != "" {
			fmt.Fprintf(&out, "  similar: %s, which the site carries\n", group.Similar)
		}
		if newgroup := group.Newgroup; newgroup != nil {
			state := "unmoderated"
			if newgroup.Moderated {
				state = "moderated"
			}
			fmt.Fprintf(&out, "  newgroup: %s %s, %s\n", newgroup.MessageID, state, newgroup.Signature)
			if newgroup.Description != "" {
				fmt.Fprintf(&out, "  description: %s\n", newgroup.Description)
			}
		}
		if group.Articles == 0 {
			continue
		}
		more := ""
		if group.ManyAuthors {
			more = " or more"
		}
		fmt.Fprintf(&out, "  articles: %d, approved: %d, authors: %d%s\n", group.Articles, group.Approved, group.Authors, more)
		if group.MaybeModerated {
			out.WriteString("  moderation: the group may be moderated, since all articles are approved\n")
		}
		fmt.Fprintf(&out, "  first: %s, last: %s\n  peers: %s\n  last article: %s %s\n", group.First.Format(time.RFC3339),
			group.Last.Format(time.RFC3339), strings.Join(group.Peers, ", "), group.MessageID, group.Subject)
	}
	return out.String()
}
