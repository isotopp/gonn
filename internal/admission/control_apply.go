package admission

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

const (
	// maxLoggedNames is how many names one attribute of a log line has. For
	// more there is their number, and also if they have more than maxLoggedName
	// bytes each on average.
	maxLoggedNames = 20
	maxLoggedName  = 50
	// manyRemoved is how many groups a checkgroups removes at least for its
	// log line to be a warning. It also is one if they are more than half of
	// those that the site carries in the scope.
	manyRemoved = 10
)

// controlChange makes the change that a newgroup or rmgroup asks for to a
// catalogue. The newgroup's description replaces the group's (RFC 5537
// §5.2.1); without one, a carried group keeps its own. It also keeps its
// submission form while it is moderated.
func controlChange(catalogue groups.Catalogue, control metadata.PendingControl) (catalogueChange, error) {
	current, carried := catalogue.Lookup(control.Scope)
	name := []string{control.Scope}
	switch control.Kind {
	case "newgroup":
		group := proposedGroup(current, control)
		next, err := catalogue.WithGroup(group)
		if err != nil {
			return catalogueChange{}, err
		}
		change := catalogueChange{next: next}
		if !carried {
			change.added = name
			return change, nil
		}
		if group.Moderated != current.Moderated {
			change.moderated = name
		}
		if group.Description != current.Description {
			change.described = name
		}
		return change, nil
	case "rmgroup":
		change := catalogueChange{next: catalogue.WithoutGroup(control.Scope)}
		if carried {
			change.removed = name
		}
		return change, nil
	default:
		return catalogueChange{}, fmt.Errorf("cannot approve a pending %s control message", control.Kind)
	}
}

// proposedGroup is the group that a newgroup asks for. current is the one that is
// carried, or none.
func proposedGroup(current groups.Group, control metadata.PendingControl) groups.Group {
	group := current.WithModeration(control.Moderated)
	group.Name = control.Scope
	if control.Description != "" {
		group.Description = control.Description
	}
	return group
}

// controlCreator is the creator of the groups that a control message adds: its
// sender, or gonn for one that waits since before the sender was kept.
func controlCreator(control metadata.PendingControl) string {
	if control.Sender == "" {
		return metadata.CreatorGonn
	}
	return control.Sender
}

// errNotNewer is the answer of genuineChange for a message that is not newer
// than what was applied for the groups that it would change.
var errNotNewer = errors.New("not newer than the last one applied")

// applyGenuine applies a genuine message as an approval by hand or the
// checkgroups script does, remembers when it was signed, and drops the pending
// controls that it overtakes. A message that is not newer than the last one is
// logged and has no effect. A doubt keeps any other from being applied. selects
// says which groups the key is good for. An error means that nothing changed,
// and that the operator should look at the message. The caller holds groupsMu.
func (a *Service) applyGenuine(ctx context.Context, control metadata.PendingControl, doubt error, selects func(group string) bool) error {
	if ahead := a.now().Add(maxDateAhead); control.Signed.After(ahead) {
		// It would hold back every message until then.
		return fmt.Errorf("it was signed at %s, which is more than 24 hours ahead", control.Signed.UTC().Format(time.RFC3339))
	}
	if !a.state.WritesStores() {
		return errors.New(a.state.Snapshot().Reason)
	}
	change, err := a.genuineChange(ctx, control, doubt, selects)
	if errors.Is(err, errNotNewer) {
		a.inbound.ControlOlder()
		slog.Info("genuine group control message not applied, a newer one was", "message-id", control.MessageID,
			describeControl(control), "signed", control.Signed.UTC().Format(time.RFC3339),
			"key", control.Signature.Key)
		return nil
	}
	if err != nil {
		return err
	}
	before := a.groups
	changed := !change.next.Equal(before)
	if changed {
		if err := a.saveGroups(change.next); err != nil {
			return err
		}
	}
	overtaken := a.overtakenControls(ctx, control, change.added)
	if changed {
		a.recordGroupChanges(change.added, change.removed, controlCreator(control))
		if a.groupsChanged != nil {
			a.groupsChanged()
		}
	}
	if err := a.recordAppliedControl(ctx, control, overtaken); err != nil {
		slog.Warn("remember an applied group control message", "message-id", control.MessageID, "error", err)
		overtaken = nil // They wait as before.
	}
	a.inbound.ControlApplied()
	logApplied(control, change, before, overtaken)
	a.enterApplied(control, change, before)
	return nil
}

// genuineChange returns the change that a genuine message makes, or errNotNewer.
//
// A newgroup or rmgroup counts if it was signed after the last one applied for
// its group, and after the last checkgroups applied for a scope with the group.
// A checkgroups counts if its serial is not older and it was signed after the
// last one for the same scope. It leaves alone the groups for which something
// else was applied that was signed at the same time or later, and a group that
// selects does not name: a key for de.* may bring the scope de in line, but a
// group that is called just de is not its own.
func (a *Service) genuineChange(ctx context.Context, control metadata.PendingControl, doubt error, selects func(group string) bool) (catalogueChange, error) {
	newer, err := a.appliedNotBefore(ctx, control.Signed)
	if err != nil {
		return catalogueChange{}, err
	}
	cg := control.Checkgroups
	if cg == nil && newer.has(control.Scope) || cg != nil && newer.scopes[control.Scope] {
		return catalogueChange{}, errNotNewer
	}
	if cg != nil {
		older, err := a.olderThanApplied(ctx, control)
		if err != nil {
			return catalogueChange{}, err
		}
		if older {
			return catalogueChange{}, errNotNewer
		}
	}
	// The article's own date need not be signed, so an old message can come
	// with a new one when the history has forgotten it.
	if window := a.historyWindow(); control.Signed.Before(a.now().Add(-window)) {
		return catalogueChange{}, fmt.Errorf("it was signed at %s, longer ago than articles.history-window",
			control.Signed.UTC().Format(time.RFC3339))
	}
	if doubt != nil {
		return catalogueChange{}, doubt
	}
	if cg == nil {
		return controlChange(a.groups, control)
	}
	if len(cg.Groups) == 0 {
		return catalogueChange{}, errors.New("it lists no group")
	}
	scope, err := checkgroups.ParseScope(control.Scope)
	if err != nil {
		return catalogueChange{}, err
	}
	all, _ := checkgroups.Applicable(checkgroups.Changes(a.groups, scope, cg.Groups))
	all = slices.DeleteFunc(all, func(change checkgroups.Change) bool { return !selects(change.Name) })
	var lines strings.Builder
	left := 0
	for _, change := range all {
		if !newer.has(change.Name) {
			lines.WriteString(change.String() + "\n")
			left++
		}
	}
	if len(all) > 0 && left == 0 {
		return catalogueChange{}, errNotNewer
	}
	change, problems, err := changeGroups(a.groups, lines.String())
	if len(problems) > 0 {
		return catalogueChange{}, fmt.Errorf("%d invalid changes, the first: %s", len(problems), problems[0])
	}
	return change, err
}

// historyWindow is articles.history-window as it is now. State would take the
// groups lock, which the caller holds.
func (a *Service) historyWindow() time.Duration {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.articles.HistoryWindow
}

// appliedControls are the groups and scopes with a control message applied
// that is as new as another one or newer.
type appliedControls struct {
	groups map[string]bool
	scopes map[string]bool
	parsed []checkgroups.Scope
}

// appliedNotBefore returns what was applied that was signed at the time given
// or later.
func (a *Service) appliedNotBefore(ctx context.Context, signed time.Time) (appliedControls, error) {
	names, scopes, err := a.controls.ControlsNotBefore(ctx, signed)
	if err != nil {
		return appliedControls{}, fmt.Errorf("read the applied control messages: %w", err)
	}
	applied := appliedControls{groups: map[string]bool{}, scopes: map[string]bool{}}
	for _, name := range names {
		applied.groups[name] = true
	}
	for _, text := range scopes {
		scope, err := checkgroups.ParseScope(text)
		if err != nil {
			return appliedControls{}, err
		}
		applied.scopes[text] = true
		applied.parsed = append(applied.parsed, scope)
	}
	return applied, nil
}

// has reports whether one of them is about the group.
func (c appliedControls) has(group string) bool {
	return c.groups[group] || slices.ContainsFunc(c.parsed, func(scope checkgroups.Scope) bool { return scope.Contains(group) })
}

// overtakenControls returns the Message-IDs of the pending controls that an
// applied message leaves without a point: those for the same group, or the same
// scope, that are older, and those for its groups that would change nothing
// any more. With them go the newgroups that dropCarried removes for the groups
// added. An error is logged, and they stay. The caller holds groupsMu.
//
// Others are not read, since a list can be long. A newgroup for a group that is not
// carried always has a point, so for a checkgroups the carried groups of its scope and those
// with an rmgroup are enough.
func (a *Service) overtakenControls(ctx context.Context, applied metadata.PendingControl, added []string) []string {
	covers := controlCovers(applied)
	pending, err := a.controlsWithin(ctx, applied, covers)
	if err != nil {
		slog.Warn("look for overtaken pending control messages", "message-id", applied.MessageID, "error", err)
		return nil
	}
	created := make(map[string]bool, len(added))
	for _, name := range added {
		created[name] = true
	}
	var overtaken []string
	for _, control := range pending {
		cg := control.Checkgroups
		same := (cg != nil) == (applied.Checkgroups != nil) && control.Scope == applied.Scope
		older := writtenAt(control).Before(applied.Signed) ||
			cg != nil && same && checkgroups.OlderSerial(cg.Serial, applied.Checkgroups.Serial)
		if same && older || cg == nil && covers(control.Scope) && !a.matters(ctx, control) ||
			cg == nil && control.Yields > 0 && created[control.Scope] {
			overtaken = append(overtaken, control.MessageID)
		}
	}
	return overtaken
}

// controlsWithin returns the pending controls that overtakenControls has to look at.
func (a *Service) controlsWithin(ctx context.Context, applied metadata.PendingControl, covers func(group string) bool) ([]metadata.PendingControl, error) {
	if applied.Checkgroups == nil {
		return a.controls.PendingControlsFor(ctx, []string{applied.Scope}, "")
	}
	names, err := a.controls.PendingRmgroupNames(ctx)
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(append(names, groupNames(a.groups)...), func(name string) bool { return !covers(name) })
	return a.controls.PendingControlsFor(ctx, names, applied.Scope)
}

// writtenAt is the best that is known of when a pending control was written:
// when it was signed, else its Date, else when it came.
func writtenAt(control metadata.PendingControl) time.Time {
	for _, at := range []time.Time{control.Signed, control.Posted} {
		if !at.IsZero() {
			return at
		}
	}
	return control.Received
}

// controlCovers returns which groups a control message is about.
func controlCovers(control metadata.PendingControl) func(group string) bool {
	if control.Checkgroups == nil {
		return func(group string) bool { return group == control.Scope }
	}
	scope, err := checkgroups.ParseScope(control.Scope)
	if err != nil {
		return func(string) bool { return false }
	}
	return scope.Contains
}

// recordAppliedControl remembers that a control message was applied, and
// removes the pending controls with the Message-IDs dismissed. A time in the
// future, which only an approval by hand can bring, counts as now: it would
// hold back every message until then. The caller holds groupsMu.
func (a *Service) recordAppliedControl(ctx context.Context, control metadata.PendingControl, dismissed []string) error {
	applied := metadata.AppliedControl{Scope: control.Scope, Signed: control.Signed}
	if now := a.now(); applied.Signed.After(now.Add(maxDateAhead)) {
		applied.Signed = now
	}
	if control.Checkgroups != nil {
		applied.Checkgroups, applied.Serial = true, control.Checkgroups.Serial
	}
	err := a.controls.RecordAppliedControl(ctx, applied, controlCovers(control), dismissed)
	a.state.ControlWrite(err)
	return err
}

// logApplied writes the one line of a genuine message that was applied to the
// catalogue before.
func logApplied(control metadata.PendingControl, change catalogueChange, before groups.Catalogue, overtaken []string) {
	args := []any{describeControl(control)}
	changed := change.changed()
	if len(change.added)+len(changed)+len(change.removed) == 0 {
		args = append(args, "changes", "none")
	}
	for _, list := range []struct {
		key   string
		names []string
	}{{"added", change.added}, {"changed", changed}, {"removed", change.removed}, {"no-longer-pending", overtaken}} {
		if len(list.names) > 0 {
			args = append(args, list.key, someNames(list.names))
		}
	}
	args = append(args, "message-id", control.MessageID, "key", control.Signature.Key)
	if removesMany(control, len(change.removed), before) {
		slog.Warn("genuine group control message applied, it removed many groups", args...)
		return
	}
	slog.Info("genuine group control message applied", args...)
}

// someNames is the names for the log, or their number if there are many or they
// are long.
func someNames(names []string) string {
	if len(names) > maxLoggedNames {
		return fmt.Sprint(len(names))
	}
	joined := strings.Join(names, ",")
	if len(joined) > maxLoggedNames*maxLoggedName {
		return fmt.Sprint(len(names))
	}
	return joined
}

// removesMany reports whether a checkgroups removed so many groups that the
// operator should know.
func removesMany(control metadata.PendingControl, removed int, before groups.Catalogue) bool {
	if control.Checkgroups == nil || removed == 0 {
		return false
	}
	carried := 0
	covers := controlCovers(control)
	for _, group := range before.Entries() {
		if covers(group.Name) {
			carried++
		}
	}
	return removed >= manyRemoved || 2*removed > carried
}
