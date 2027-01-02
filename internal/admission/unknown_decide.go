package admission

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/proposals"
)

// ErrChoiceChanged is the error for a decision about groups that are no longer
// as they were shown (ChoiceOf).
var ErrChoiceChanged = errors.New("something has changed since the question; nothing was created")

// ChoiceOf stands for what the operator is shown of groups before they are
// created: the names, moderation, descriptions and newgroups. The counts of
// articles do not matter, as they can change at any time.
func ChoiceOf(list []UnknownGroup) string {
	hash := sha256.New()
	for _, group := range list {
		var id, description string
		if group.Newgroup != nil {
			id, description = group.Newgroup.MessageID, group.Newgroup.Description
		}
		fmt.Fprintf(hash, "%s %v %v %s %q\n", group.Name, group.Moderated, group.MaybeModerated, id, description)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// UnknownAnswer is what gonn knows of one unknown group. Without a Group, Settled
// says why there is nothing to decide.
type UnknownAnswer struct {
	Group *UnknownGroup `json:"group,omitempty"`
	// Shown is the ChoiceOf the group, for who passes it on without knowing what is in it.
	Shown   string `json:"shown,omitempty"`
	Settled string `json:"settled,omitempty"`
}

// LookUpUnknownGroup returns what gonn knows of a group now.
func (a *Service) LookUpUnknownGroup(ctx context.Context, name string) (UnknownAnswer, error) {
	view, err := a.viewUnknown(ctx)
	if err != nil {
		return UnknownAnswer{}, err
	}
	group, err := view.group(name)
	if err != nil {
		return UnknownAnswer{Settled: err.Error()}, nil
	}
	return UnknownAnswer{Group: &group, Shown: ChoiceOf([]UnknownGroup{group})}, nil
}

// GroupsLike returns the groups that CreateGroupsLike would create for name.
func (a *Service) GroupsLike(ctx context.Context, name string) (UnknownGroups, error) {
	view, err := a.viewUnknown(ctx)
	if err != nil {
		return UnknownGroups{}, err
	}
	list, err := view.like(name)
	if err != nil {
		return UnknownGroups{}, err
	}
	list.Shown = ChoiceOf(list.Groups)
	return list, nil
}

// like returns the group and all proposals in its hierarchy. In a hierarchy with
// a key there are none: a signed list says which groups exist.
func (v unknownView) like(name string) (UnknownGroups, error) {
	first, err := v.group(name)
	if err != nil {
		return UnknownGroups{}, fmt.Errorf("%s: %w", name, err)
	}
	if first.Key {
		return UnknownGroups{}, fmt.Errorf("%s: the key for %s is on, and its signed list says which groups exist; decide on each group alone", name, first.Hierarchy)
	}
	list := UnknownGroups{}
	for _, other := range slices.Sorted(maps.Keys(v.rows)) {
		if proposals.Hierarchy(other) != first.Hierarchy {
			continue
		}
		group, err := v.group(other)
		if err == nil && !group.Key && (group.Proposal || other == name) {
			list.add(group)
		}
	}
	return list, nil
}

// choice is what a command wants to create.
type choice struct {
	groups    []UnknownGroup
	moderated map[string]bool
	// hierarchy is set if the groups are to be all proposals in it.
	hierarchy string
	// like is the group that stood for its hierarchy.
	like string
	// settled names the groups that need not be created.
	settled string
}

// CreateUnknownGroups creates groups that gonn knows of, all or none. args are the
// ChoiceOf that the operator was shown, or "" without a question, and the groups,
// each alone or with the word moderated or unmoderated after it. Without a word,
// the newgroup that waits decides; if none does and all articles of the group are
// approved, the operator has to say it. A group that is carried meanwhile is named
// and left as it is. Its newgroup is resolved with each group.
func (a *Service) CreateUnknownGroups(ctx context.Context, args []string) (string, error) {
	return a.create(ctx, func(view unknownView) (choice, error) { return view.chooseNamed(args) })
}

func (v unknownView) chooseNamed(args []string) (choice, error) {
	if len(args) < 2 {
		return choice{}, errors.New("expected at least one group")
	}
	var settled strings.Builder
	chosen := choice{moderated: map[string]bool{}}
	named := map[string]bool{}
	for _, arg := range args[1:] {
		name, state, stated := strings.Cut(arg, " ")
		if stated && state != "moderated" && state != "unmoderated" {
			return choice{}, fmt.Errorf("%q: want moderated or unmoderated after the name", arg)
		}
		if named[name] {
			continue
		}
		named[name] = true
		if !groups.ValidName(name) {
			return choice{}, fmt.Errorf("invalid newsgroup name %q", name)
		}
		if err := checkAddable(name); err != nil {
			return choice{}, err
		}
		group, err := v.group(name)
		switch {
		case errors.Is(err, proposals.ErrCarried):
			fmt.Fprintf(&settled, "%s: %v already\n", name, err)
			continue
		case errors.Is(err, proposals.ErrJunkList), errors.Is(err, errNeverSeen):
			return choice{}, fmt.Errorf("%s: %w; create it with gonn group add; nothing was created", name, err)
		case err != nil:
			return choice{}, err
		}
		chosen.moderated[name] = group.Moderated
		if stated {
			chosen.moderated[name] = state == "moderated"
		} else if group.MaybeModerated {
			return choice{}, fmt.Errorf("%s: all articles are approved, so the group may be moderated; say --moderated or --moderated=false; nothing was created", name)
		}
		chosen.groups = append(chosen.groups, group)
	}
	if len(chosen.groups) > 0 && args[0] != "" && args[0] != ChoiceOf(chosen.groups) {
		return choice{}, ErrChoiceChanged
	}
	chosen.settled = settled.String()
	return chosen, nil
}

// CreateGroupsLike creates the groups of GroupsLike, all or none. args are their
// ChoiceOf, or "" without a question, and the name. A group with nothing but
// approved articles is moderated, as the question said.
func (a *Service) CreateGroupsLike(ctx context.Context, args []string) (string, error) {
	return a.create(ctx, func(view unknownView) (choice, error) { return view.chooseLike(args) })
}

func (v unknownView) chooseLike(args []string) (choice, error) {
	if len(args) != 2 {
		return choice{}, errors.New("expected one group")
	}
	list, err := v.like(args[1])
	if err != nil {
		return choice{}, err
	}
	if args[0] != "" && args[0] != ChoiceOf(list.Groups) {
		return choice{}, ErrChoiceChanged
	}
	chosen := choice{groups: list.Groups, moderated: map[string]bool{}, hierarchy: proposals.Hierarchy(args[1]), like: args[1]}
	for _, group := range list.Groups {
		chosen.moderated[group.Name] = group.Moderated || group.MaybeModerated
	}
	return chosen, nil
}

// createTries is how often create chooses again.
const createTries = 5

// create creates what choose finds in a view of the unknown groups. Every article
// takes groupsMu, so the view, which takes long, is made without it. Under the
// lock only the chosen groups are looked at again. If one has changed meanwhile,
// everything starts anew, so that choose compares what is new with what the
// operator was shown.
func (a *Service) create(ctx context.Context, choose func(unknownView) (choice, error)) (string, error) {
	for range createTries {
		view, err := a.viewUnknown(ctx)
		if err != nil {
			return "", err
		}
		chosen, err := choose(view)
		if err != nil {
			return "", err
		}
		if len(chosen.groups) == 0 {
			return chosen.settled, nil
		}
		created, err := a.createChosen(ctx, view, chosen)
		if !errors.Is(err, ErrChoiceChanged) {
			return chosen.settled + created, err
		}
	}
	return "", ErrChoiceChanged
}

// checkChosen returns ErrChoiceChanged if something that a choice depends on is no
// longer as in the view that it was made from. The caller holds groupsMu, so that
// only the counts can change after that.
func (a *Service) checkChosen(ctx context.Context, chosen choice) error {
	names := make([]string, len(chosen.groups))
	for i, group := range chosen.groups {
		names[i] = group.Name
	}
	waiting, err := a.controls.PendingNewgroupsFor(ctx, names)
	if err != nil {
		return err
	}
	ids := make(map[string]string, len(waiting))
	for _, control := range waiting {
		ids[control.Scope] = control.MessageID
	}
	junk, keys := a.currentJunkList(), a.currentControlChecks().Keys
	for _, group := range chosen.groups {
		id := ""
		if group.Newgroup != nil {
			id = group.Newgroup.MessageID
		}
		_, key := keys.PatternFor(group.Name)
		if proposals.Undecided(a.groups, junk, group.Name) != nil || key != group.Key || ids[group.Name] != id {
			return ErrChoiceChanged
		}
		if group.MaybeModerated {
			if articles, approved := a.unknown.Counts(group.Name); approved < articles {
				return ErrChoiceChanged
			}
		}
	}
	if chosen.hierarchy == "" {
		return nil
	}
	proposed, err := a.proposed(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		delete(proposed, name)
	}
	for name := range proposed {
		if proposals.Hierarchy(name) == chosen.hierarchy {
			if _, key := keys.PatternFor(name); !key {
				return ErrChoiceChanged
			}
		}
	}
	return nil
}

// createChosen writes the group file once with all the groups, or returns the error
// of checkChosen. After that they are created, and a newgroup that cannot be
// resolved is only named.
func (a *Service) createChosen(ctx context.Context, view unknownView, chosen choice) (string, error) {
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	if err := a.checkChosen(ctx, chosen); err != nil {
		return "", err
	}
	entries := a.groups.Entries()
	var text strings.Builder
	var names []string
	var resolved []metadata.PendingControl
	for _, group := range chosen.groups {
		created := groups.Group{Name: group.Name, Moderated: chosen.moderated[group.Name]}
		// Cleaning can leave a text that is no description.
		if group.Newgroup != nil && groups.CheckDescription(group.Newgroup.Description) == nil {
			created.Description = group.Newgroup.Description
		}
		if err := checkAddable(created.Name); err != nil {
			return "", err
		}
		entries, names = append(entries, created), append(names, created.Name)
		if control, waits := view.waiting[group.Name]; waits {
			resolved = append(resolved, control)
		}
		fmt.Fprintf(&text, "created %s", created.Name)
		if created.Moderated {
			text.WriteString(", moderated")
		}
		if group.Similar != "" {
			fmt.Fprintf(&text, " (the site also carries %s)", group.Similar)
		}
		text.WriteByte('\n')
	}
	next, err := groups.NewCatalogue(entries)
	if err != nil {
		return "", err
	}
	if err := a.saveGroups(next); err != nil {
		return "", err
	}
	if chosen.hierarchy != "" { // The arguments have only one of them.
		control.NameThings(ctx, slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == chosen.like }))
	}
	a.recordGroupChanges(names, nil, metadata.CreatorOperator)
	if err := a.resolveNewgroups(context.WithoutCancel(ctx), resolved); err != nil {
		slog.Warn("remove the pending newgroups of groups that were created", "error", err)
		fmt.Fprintf(&text, "the newgroups that waited for them could not all be resolved: %v\n", err)
	}
	return text.String(), nil
}

// resolveNewgroups takes newgroups that were followed off the review list, and
// remembers those with a good signature as an approval does. The caller holds
// groupsMu.
func (a *Service) resolveNewgroups(ctx context.Context, controls []metadata.PendingControl) error {
	var ids []string
	for _, control := range controls {
		ids = append(ids, control.MessageID)
	}
	if err := a.dismissControls(ctx, ids); err != nil {
		return err
	}
	for _, control := range controls {
		if !control.Signed.IsZero() {
			if err := a.recordAppliedControl(ctx, control, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Service) dismissControls(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if !a.state.WritesStores() {
		return errors.New(a.state.Snapshot().Reason)
	}
	err := a.controls.DeletePendingControls(ctx, ids)
	a.state.ControlWrite(err)
	return err
}

// DismissJunked takes the newgroups for groups that the junk list has off the
// review list, and returns their number. After PublishJunkList no new ones come,
// except genuine ones, which take effect.
func (a *Service) DismissJunked(ctx context.Context) (int, error) {
	if a.controls == nil {
		return 0, nil
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	pending, err := a.controls.PendingNewgroups(ctx)
	if err != nil {
		return 0, err
	}
	junk := a.currentJunkList()
	var ids []string
	for _, control := range pending {
		if decidedAgainst(junk, a.groups, control.Kind, control.Scope) {
			ids = append(ids, control.MessageID)
		}
	}
	if err := a.dismissControls(ctx, ids); err != nil {
		return 0, err
	}
	return len(ids), nil
}
