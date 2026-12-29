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

	"gonn/internal/groups"
	"gonn/internal/junklist"
	"gonn/internal/metadata"
	"gonn/internal/proposals"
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
	Group   *UnknownGroup `json:"group,omitempty"`
	Settled string        `json:"settled,omitempty"`
}

// LookUpUnknownGroup returns what gonn knows of a group now.
func (a *Service) LookUpUnknownGroup(ctx context.Context, name string) (UnknownAnswer, error) {
	view, err := a.viewUnknown(ctx, a.published)
	if err != nil {
		return UnknownAnswer{}, err
	}
	group, err := view.group(name)
	if err != nil {
		return UnknownAnswer{Settled: err.Error()}, nil
	}
	return UnknownAnswer{Group: &group}, nil
}

// GroupsLike returns the groups that CreateGroupsLike would create for name.
func (a *Service) GroupsLike(ctx context.Context, name string) (UnknownGroups, error) {
	view, err := a.viewUnknown(ctx, a.published)
	if err != nil {
		return UnknownGroups{}, err
	}
	return view.like(name)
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

// locked is the catalogue and the junk list for viewUnknown, for a caller that
// holds groupsMu.
func (a *Service) locked() (groups.Catalogue, junklist.List) {
	return a.groups, a.currentJunkList()
}

// CreateUnknownGroups creates groups that gonn knows of, all or none. args are the
// ChoiceOf that the operator was shown, or "" without a question, and the groups,
// each alone or with the word moderated or unmoderated after it. Without a word,
// the newgroup that waits decides; if none does and all articles of the group are
// approved, the operator has to say it. A group that is carried meanwhile is named
// and left as it is. Its newgroup is resolved with each group.
func (a *Service) CreateUnknownGroups(ctx context.Context, args []string) (string, error) {
	if len(args) < 2 {
		return "", errors.New("expected at least one group")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	view, err := a.viewUnknown(ctx, a.locked)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	var chosen []UnknownGroup
	moderated := map[string]bool{}
	named := map[string]bool{}
	for _, arg := range args[1:] {
		name, state, stated := strings.Cut(arg, " ")
		if stated && state != "moderated" && state != "unmoderated" {
			return "", fmt.Errorf("%q: want moderated or unmoderated after the name", arg)
		}
		if named[name] {
			continue
		}
		named[name] = true
		if !groups.ValidName(name) {
			return "", fmt.Errorf("invalid newsgroup name %q", name)
		}
		if err := checkAddable(name); err != nil {
			return "", err
		}
		group, err := view.group(name)
		switch {
		case errors.Is(err, proposals.ErrCarried):
			fmt.Fprintf(&text, "%s: %v already\n", name, err)
			continue
		case errors.Is(err, proposals.ErrJunkList), errors.Is(err, errNeverSeen):
			return "", fmt.Errorf("%s: %w; create it with gonn group add; nothing was created", name, err)
		case err != nil:
			return "", err
		}
		moderated[name] = group.Moderated
		if stated {
			moderated[name] = state == "moderated"
		} else if group.MaybeModerated {
			return "", fmt.Errorf("%s: all articles are approved, so the group may be moderated; say --moderated or --moderated=false; nothing was created", name)
		}
		chosen = append(chosen, group)
	}
	if len(chosen) == 0 {
		return text.String(), nil
	}
	if args[0] != "" && args[0] != ChoiceOf(chosen) {
		return "", ErrChoiceChanged
	}
	created, err := a.createChosen(ctx, view, chosen, moderated)
	return text.String() + created, err
}

// CreateGroupsLike creates the groups of GroupsLike, all or none. args are their
// ChoiceOf, or "" without a question, and the name. A group with nothing but
// approved articles is moderated, as the question said.
func (a *Service) CreateGroupsLike(ctx context.Context, args []string) (string, error) {
	if len(args) != 2 {
		return "", errors.New("expected one group")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	view, err := a.viewUnknown(ctx, a.locked)
	if err != nil {
		return "", err
	}
	list, err := view.like(args[1])
	if err != nil {
		return "", err
	}
	if args[0] != "" && args[0] != ChoiceOf(list.Groups) {
		return "", ErrChoiceChanged
	}
	moderated := map[string]bool{}
	for _, group := range list.Groups {
		moderated[group.Name] = group.Moderated || group.MaybeModerated
	}
	return a.createChosen(ctx, view, list.Groups, moderated)
}

// createChosen writes the group file once with all the groups. After that they
// are created, and a newgroup that cannot be resolved is only named. The caller
// holds groupsMu.
func (a *Service) createChosen(ctx context.Context, view unknownView, chosen []UnknownGroup, moderated map[string]bool) (string, error) {
	entries := a.groups.Entries()
	var text strings.Builder
	var names []string
	var resolved []metadata.PendingControl
	for _, group := range chosen {
		created := groups.Group{Name: group.Name, Moderated: moderated[group.Name]}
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
