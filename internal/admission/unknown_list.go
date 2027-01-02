package admission

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/proposals"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// The values of metadata.PendingControl.Yields: which entries go first when the
// review list is full.
const (
	// yieldsNever is for all messages but those below. Without a good signature
	// there can be only as many of them as the site has groups.
	yieldsNever = iota
	// yieldsLast is for a checkgroups that anybody can have made up, for a
	// hierarchy that the site carries.
	yieldsLast
	// yieldsForCarried is for a newgroup or checkgroups that anybody can have made up,
	// for new groups in a top-level hierarchy that the site carries.
	yieldsForCarried
	// yieldsFirst is for one in another hierarchy.
	yieldsFirst
)

// yieldRules says how readily messages yield on a site with the groups.
type yieldRules struct {
	groups groups.Catalogue
	// carriedIn has the hierarchies of groups, made when they are first needed.
	carriedIn func() checkgroups.CarriedSet
}

func newYieldRules(catalogue groups.Catalogue) *yieldRules {
	return &yieldRules{groups: catalogue, carriedIn: sync.OnceValue(func() checkgroups.CarriedSet {
		return checkgroups.NewCarriedSet(catalogue)
	})}
}

// yields says how readily a message goes from a full review list. A newgroup
// for a new group and a checkgroups need no key, so strangers can send any number.
// They all go for other messages about a carried group. Among themselves, one goes
// only for one that yields less. Those that wait stay
// otherwise, and the new one is not listed: so a flood cannot push out what came
// before it.
//
// A good signature shows that the message comes from the owner of a key of the
// site, so it does not yield, even if the key is off.
func (r *yieldRules) yields(control metadata.PendingControl) int {
	if control.Kind == "rmgroup" || control.Signature.Rank >= controlkeys.KeySwitchedOff.Rank() {
		return yieldsNever
	}
	if control.Checkgroups == nil {
		if _, carried := r.groups.Lookup(control.Scope); carried {
			return yieldsNever
		}
		return r.yieldsBelow(control.Scope)
	}
	yields := yieldsFirst
	for hierarchy := range checkgroups.Included(control.Scope) {
		if r.carriedIn().Holds(hierarchy) {
			return yieldsLast
		}
		yields = min(yields, r.yieldsBelow(hierarchy))
	}
	return yields
}

// yieldsBelow is for a message about a group or hierarchy that the site does not
// carry.
func (r *yieldRules) yieldsBelow(name string) int {
	if r.carriedIn().Holds(proposals.Hierarchy(name)) {
		return yieldsForCarried
	}
	return yieldsFirst
}

// freeRenewals is how often renewYields reads the list for one message without holding
// groupsMu. If the groups change each time meanwhile, it holds groupsMu the next time.
const freeRenewals = 2

// renewYields works out again how readily those that wait yield, once after each change
// of the groups: a group that a message is about can be carried by now. The caller
// holds groupsMu. The whole list can take some tenths of a second, so renewYields lets go of
// groupsMu meanwhile, and says so: the groups can be others afterwards.
//
// No message is listed until the list has the order for the groups as they are. So
// nothing is added while it is read, and what is decided on meanwhile is no longer there to
// be changed.
func (a *Service) renewYields(ctx context.Context) (letGo bool) {
	for try := 1; !a.yieldsRenewed && a.state.WritesStores(); try++ {
		letGo = true
		a.groupsMu.Unlock()
		a.renewMu.Lock()
		a.groupsMu.Lock()
		err := a.renewOnce(ctx, try <= freeRenewals)
		a.renewMu.Unlock()
		if err != nil {
			slog.Warn("renew the order of the pending control messages", "error", err)
			break
		}
	}
	return letGo
}

// renewOnce reads the list once for renewYields, unless another message had that done. With
// free it lets go of groupsMu meanwhile. The caller holds renewMu and groupsMu.
func (a *Service) renewOnce(ctx context.Context, free bool) error {
	if a.yieldsRenewed {
		return nil
	}
	rules := a.yieldRules
	if free {
		a.groupsMu.Unlock()
	}
	err := a.controls.RenewYields(ctx, rules.yields)
	if free {
		a.groupsMu.Lock()
	}
	a.state.ControlWrite(err)
	a.yieldsRenewed = err == nil && a.yieldRules == rules
	return err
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
	// Shown is the ChoiceOf the groups. Only GroupsLike sets it.
	Shown string `json:"shown,omitempty"`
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

// unknownView is what gonn knows of the unknown groups at one moment.
type unknownView struct {
	rows    map[string]unknowngroups.Group
	waiting map[string]metadata.PendingControl
	site    *proposals.Site
}

// viewUnknown reads the counts and the newgroups that wait. The catalogue and the
// junk list come last, so that a group that is decided on meanwhile is left out.
// With many groups it takes some tenths of a second, so the caller holds no lock.
func (a *Service) viewUnknown(ctx context.Context) (unknownView, error) {
	view := unknownView{rows: map[string]unknowngroups.Group{}, waiting: map[string]metadata.PendingControl{}}
	if a.unknown != nil {
		for _, group := range a.unknown.Groups() {
			view.rows[group.Name] = group
		}
	}
	pending, err := a.controls.PendingNewgroups(ctx)
	if err != nil {
		return unknownView{}, err
	}
	for _, control := range pending {
		if groups.IsReserved(control.Scope) {
			continue
		}
		view.waiting[control.Scope] = control
		if row, seen := view.rows[control.Scope]; !seen {
			row.Name = control.Scope
			view.rows[control.Scope] = row
		}
	}
	active := a.State()
	view.site = proposals.NewSite(active.Groups, active.JunkList, a.currentControlChecks().Keys.PatternFor)
	return view, nil
}

// errNeverSeen is the error for a group that is in no article and no newgroup.
var errNeverSeen = errors.New("gonn knows of no article and no newgroup for the group")

// group returns one group with its proposal. The error is proposals.ErrCarried,
// proposals.ErrJunkList or errNeverSeen.
func (v unknownView) group(name string) (UnknownGroup, error) {
	row, seen := v.rows[name]
	control, waits := v.waiting[name]
	var newgroup *proposals.Newgroup
	if waits {
		newgroup = &proposals.Newgroup{Moderated: control.Moderated, Good: controlkeys.State(control.Signature.State) == controlkeys.GoodSignature}
	}
	proposal, err := v.site.Propose(name, row, newgroup)
	if err != nil {
		return UnknownGroup{}, err
	}
	if !seen {
		return UnknownGroup{}, errNeverSeen
	}
	group := unknownGroup(row, proposal)
	if waits {
		group.Proposal = true
		group.Newgroup = &WaitingNewgroup{
			MessageID: control.MessageID, Received: control.Received.UTC().Truncate(time.Second), Moderated: control.Moderated,
			Description: articletext.SafeLine(control.Description, groups.MaxDescriptionBytes), Signature: listedSignature(control.Signature),
		}
	}
	return group, nil
}

// ListUnknownGroups lists the groups that gonn proposes, by name, or with all
// every one that it knows of. The articles of the last seconds, or a file that was
// changed by hand, can leave a group in the counts that is decided on. So the
// groups are looked at again here. What strangers wrote is safe on a terminal.
func (a *Service) ListUnknownGroups(ctx context.Context, all bool) (UnknownGroups, error) {
	view, err := a.viewUnknown(ctx)
	if err != nil {
		return UnknownGroups{}, err
	}
	list := UnknownGroups{Groups: []UnknownGroup{}}
	for _, name := range slices.Sorted(maps.Keys(view.rows)) {
		if _, waits := view.waiting[name]; !waits && !view.rows[name].Proposal && !all {
			continue
		}
		if group, err := view.group(name); err == nil {
			list.add(group)
		}
	}
	return list, nil
}

func (l *UnknownGroups) add(group UnknownGroup) {
	if group.Proposal {
		l.Proposals++
	}
	l.Groups = append(l.Groups, group)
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

// CountProposals returns the number of groups that ListUnknownGroups proposes. It
// never waits for groupsMu, which is held through a reload: the statistics need
// it.
func (a *Service) CountProposals(ctx context.Context) (int, error) {
	proposed, err := a.proposed(ctx)
	return len(proposed), err
}

// proposed returns the names of the groups that are proposals. It does not take
// groupsMu, so its caller may hold it or not.
func (a *Service) proposed(ctx context.Context) (map[string]struct{}, error) {
	var names []string
	if a.controls != nil {
		var err error
		if names, err = a.controls.PendingNewgroupNames(ctx); err != nil {
			return nil, err
		}
		names = slices.DeleteFunc(names, groups.IsReserved)
	}
	if a.unknown != nil {
		names = append(names, a.unknown.Proposals()...)
	}
	carried, junk := *a.carried.Load(), a.currentJunkList()
	proposed := make(map[string]struct{}, len(names))
	for _, name := range names {
		if proposals.Undecided(carried, junk, name) == nil {
			proposed[name] = struct{}{}
		}
	}
	return proposed, nil
}

// Text has a line with the number of proposals, and then the groups.
func (l UnknownGroups) Text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "proposals: %d\n", l.Proposals)
	for _, group := range l.Groups {
		out.WriteString(group.Text())
	}
	return out.String()
}

// Text has the name and some lines about the group.
func (g UnknownGroup) Text() string {
	var out strings.Builder
	out.WriteString(g.Name)
	if !g.Proposal {
		out.WriteString(" (no proposal yet)")
	}
	decision := string(g.Default)
	if g.Default == proposals.JunkHierarchy {
		decision = "junk all of " + g.Hierarchy
	}
	fmt.Fprintf(&out, "\n  default: %s, since %s\n", decision, g.Reason)
	if g.Key && g.Similar != "" {
		fmt.Fprintf(&out, "  similar: %s, which the site carries\n", g.Similar)
	}
	if newgroup := g.Newgroup; newgroup != nil {
		state := "unmoderated"
		if newgroup.Moderated {
			state = "moderated"
		}
		fmt.Fprintf(&out, "  newgroup: %s %s, %s\n", newgroup.MessageID, state, newgroup.Signature)
		if newgroup.Description != "" {
			fmt.Fprintf(&out, "  description: %s\n", newgroup.Description)
		}
	}
	if g.Articles == 0 {
		return out.String()
	}
	more := ""
	if g.ManyAuthors {
		more = " or more"
	}
	fmt.Fprintf(&out, "  articles: %d, approved: %d, authors: %d%s\n", g.Articles, g.Approved, g.Authors, more)
	if g.MaybeModerated {
		out.WriteString("  moderation: the group may be moderated, since all articles are approved\n")
	}
	fmt.Fprintf(&out, "  first: %s, last: %s\n  peers: %s\n  last article: %s %s\n", g.First.Format(time.RFC3339),
		g.Last.Format(time.RFC3339), strings.Join(g.Peers, ", "), g.MessageID, g.Subject)
	return out.String()
}
