package admission

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"gonn/internal/article"
	"gonn/internal/checkgroups"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/sitefile"
)

// groupFile holds the carried catalogue, relative to the site directory.
// Before pending control messages moved to the metadata store, it held
// them too, under pending.
const groupFile = "groups.yaml"

// ControlMessage is a newgroup or rmgroup control message, as an older
// group file lists it pending.
type ControlMessage struct {
	MessageID string `yaml:"message-id"`
	Command   string `yaml:"command"`
	Group     string `yaml:"group"`
	Moderated bool   `yaml:"moderated,omitempty"`
}

type groupFileContents struct {
	Groups  []groups.Group   `yaml:"groups"`
	Pending []ControlMessage `yaml:"pending,omitempty"`
}

// ReadGroups reads the site's carried catalogue, and the group control
// messages the file still lists pending, which MovePendingControls moves
// to the metadata store. A missing group file is an empty catalogue.
func ReadGroups(site string) (groups.Catalogue, []ControlMessage, error) {
	filename := sitefile.Path(site, groupFile)
	f, err := os.Open(filename)
	if errors.Is(err, os.ErrNotExist) {
		return groups.Catalogue{}, nil, nil
	}
	if err != nil {
		return groups.Catalogue{}, nil, err
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	var contents groupFileContents
	if err := decoder.Decode(&contents); err != nil {
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected one YAML document")
		}
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	catalogue, err := groups.NewCatalogue(contents.Groups)
	if err != nil {
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	if err := validateGroupControlMessages(contents.Pending); err != nil {
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	return catalogue, contents.Pending, nil
}

func groupControlFromArticle(parsed article.Parsed) (ControlMessage, bool) {
	message := ControlMessage{MessageID: parsed.MessageID}
	values := parsed.Headers.Values("Control")
	if len(values) != 1 {
		return message, false
	}
	args := strings.FieldsFunc(values[0], func(r rune) bool { return r == ' ' || r == '\t' })
	if len(args) < 2 || len(args) > 3 {
		return message, false
	}
	message.Command = strings.ToLower(args[0])
	message.Group = args[1]
	if len(args) == 3 {
		if message.Command != "newgroup" || !strings.EqualFold(args[2], "moderated") {
			return message, false
		}
		message.Moderated = true
	}
	return message, message.valid()
}

func (m ControlMessage) valid() bool {
	return article.ValidMessageID(m.MessageID) && groups.ValidName(m.Group) &&
		(m.Command == "newgroup" || m.Command == "rmgroup" && !m.Moderated)
}

func validateGroupControlMessages(messages []ControlMessage) error {
	seen := make(map[string]struct{}, len(messages))
	for _, message := range messages {
		if !message.valid() {
			return fmt.Errorf("invalid pending group control message %q", message.MessageID)
		}
		if _, exists := seen[message.MessageID]; exists {
			return fmt.Errorf("duplicate pending group control Message-ID %q", message.MessageID)
		}
		seen[message.MessageID] = struct{}{}
	}
	return nil
}

// Groups returns the carried catalogue.
func (a *Service) Groups() groups.Catalogue {
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	return a.groups
}

// GroupsReload is a reload of the group file, prepared but not yet
// published.
type GroupsReload struct {
	service *Service
	groups  groups.Catalogue
	done    bool
}

// PrepareGroupsReload reads the group file again, and moves the control
// messages it lists pending to the metadata store, as at start. On
// success it returns with the groups lock held, so no control message is
// judged against the old catalogue between the read and the publication;
// the caller commits or discards the reload.
func (a *Service) PrepareGroupsReload() (*GroupsReload, error) {
	a.groupsMu.Lock()
	catalogue, pending, err := ReadGroups(a.site)
	if err == nil {
		err = movePendingControls(context.Background(), a.site, a.controls, catalogue, pending, a.now())
	}
	if err != nil {
		a.groupsMu.Unlock()
		return nil, err
	}
	return &GroupsReload{service: a, groups: catalogue}, nil
}

// Commit publishes the reloaded catalogue, records the creation of the
// groups it adds, and releases the lock.
func (r *GroupsReload) Commit() {
	if r.done {
		return
	}
	r.done = true
	r.service.groups = r.groups
	r.service.reconcileGroupCreations(r.groups)
	r.service.groupsMu.Unlock()
}

// Discard releases the lock without changing the groups. It does nothing
// after Commit.
func (r *GroupsReload) Discard() {
	if r.done {
		return
	}
	r.done = true
	r.service.groupsMu.Unlock()
}

// MovePendingControls moves the control messages pending lists, which an
// older group file kept, to the metadata store, in their order and
// without the limit. Once the store has synced them, it rewrites the group
// file once with catalogue alone. With nothing pending it does nothing.
// If it stops before the rewrite, the next start moves the same messages
// again, which changes nothing in the store.
func MovePendingControls(ctx context.Context, site string, store *metadata.Store, catalogue groups.Catalogue, pending []ControlMessage) error {
	return movePendingControls(ctx, site, store, catalogue, pending, time.Now())
}

func movePendingControls(ctx context.Context, site string, store *metadata.Store, catalogue groups.Catalogue,
	pending []ControlMessage, now time.Time) error {
	if len(pending) == 0 {
		return nil
	}
	controls := make([]metadata.PendingControl, len(pending))
	for i, message := range pending {
		controls[i] = metadata.PendingControl{
			Kind: message.Command, Scope: message.Group, MessageID: message.MessageID, Moderated: message.Moderated,
			// A nanosecond apart keeps the file's order.
			Received: now.Add(time.Duration(i)),
		}
	}
	if err := store.ImportPendingControls(ctx, controls); err != nil {
		return fmt.Errorf("move pending control messages to the metadata database: %w", err)
	}
	if err := store.Sync(ctx); err != nil {
		return fmt.Errorf("move pending control messages to the metadata database: %w", err)
	}
	if err := writeGroups(site, catalogue); err != nil {
		return err
	}
	slog.Info("moved pending control messages from groups.yaml to metadata.sqlite", "count", len(pending))
	return nil
}

// GroupList is the reply of group list: the carried groups by name.
type GroupList struct {
	Groups []ListedGroup `json:"groups"`
}

// ListedGroup is a carried group, its moderation state, the submission
// form of a moderated group and its description. The JSON leaves out the
// form of an unmoderated group and a description it does not have.
type ListedGroup struct {
	Name        string            `json:"name"`
	Moderated   bool              `json:"moderated"`
	Submission  groups.Submission `json:"submission,omitempty"`
	Description string            `json:"description,omitempty"`
}

// Text lists the groups and their moderation state, one per line, with
// the submission form after "moderated" and the description as a third
// field when the group has one.
func (l GroupList) Text() string {
	var output strings.Builder
	for _, group := range l.Groups {
		state := "unmoderated"
		if group.Moderated {
			state = fmt.Sprintf("moderated (%s)", group.Submission)
		}
		fmt.Fprintf(&output, "%s\t%s", group.Name, state)
		if group.Description != "" {
			fmt.Fprintf(&output, "\t%s", group.Description)
		}
		output.WriteByte('\n')
	}
	return output.String()
}

// ListGroups lists the carried groups by name.
func (a *Service) ListGroups() GroupList {
	list := GroupList{Groups: []ListedGroup{}}
	for _, group := range a.Groups().Entries() {
		list.Groups = append(list.Groups, ListedGroup{
			Name: group.Name, Moderated: group.Moderated, Submission: group.SubmissionForm(),
			Description: group.Description,
		})
	}
	return list
}

// checkChangeable refuses a command that would change a control group.
func checkChangeable(name string) error {
	if groups.IsControlGroup(name) {
		return fmt.Errorf("%s is a control group, which every site has; it cannot be added, changed or removed", name)
	}
	return nil
}

// SetGroup carries the group args name with the moderation state args
// give, as the group add (create) and group moderate commands. A group
// add may give a description as a third argument and a submission form as
// a fourth; group moderate may give a form as a third. Without one, a
// group that stays moderated keeps its form, and group moderate always
// keeps the description. It checks the catalogue and saves the change in
// one step under the groups lock.
func (a *Service) SetGroup(args []string, create bool) (string, error) {
	formArg := 2
	if create {
		formArg = 3
	}
	if len(args) < 2 || len(args) > formArg+1 {
		if create {
			return "", errors.New("expected a group name, a moderation state, an optional description and an optional submission form")
		}
		return "", errors.New("expected a group name, a moderation state and an optional submission form")
	}
	name := args[0]
	if err := checkChangeable(name); err != nil {
		return "", err
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	catalogue := a.groups
	current, found := catalogue.Lookup(name)
	if create && found {
		return "", fmt.Errorf("group %q is already carried", name)
	}
	if !create && !found {
		return "", fmt.Errorf("group %q is not carried", name)
	}
	moderated, err := strconv.ParseBool(args[1])
	if err != nil {
		return "", fmt.Errorf("moderation state must be a boolean: %w", err)
	}
	group := current.WithModeration(moderated)
	group.Name = name
	if create && len(args) > 2 {
		group.Description = args[2]
	}
	if len(args) > formArg {
		if group.Submission, err = groups.ParseSubmission(args[formArg]); err != nil {
			return "", err
		}
	}
	next, err := catalogue.WithGroup(group)
	if err != nil {
		return "", err
	}
	if err := a.saveGroups(next); err != nil {
		return "", err
	}
	if create {
		a.recordGroupChanges([]string{name}, nil, metadata.CreatorOperator)
	}
	return name + "\n", nil
}

// DescribeGroup sets the description of the carried group args name to
// the text args give, as the group describe command; an empty text
// clears it. It checks the catalogue and saves the change in one step
// under the groups lock.
func (a *Service) DescribeGroup(args []string) (string, error) {
	if len(args) != 2 {
		return "", errors.New("expected a group name and a description")
	}
	if err := checkChangeable(args[0]); err != nil {
		return "", err
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	group, found := a.groups.Lookup(args[0])
	if !found {
		return "", fmt.Errorf("group %q is not carried", args[0])
	}
	group.Description = args[1]
	next, err := a.groups.WithGroup(group)
	if err != nil {
		return "", err
	}
	if err := a.saveGroups(next); err != nil {
		return "", err
	}
	return group.Name + "\n", nil
}

// RemoveGroup stops carrying the group args name. It checks the catalogue
// and saves the change in one step under the groups lock.
func (a *Service) RemoveGroup(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a group name")
	}
	name := args[0]
	if err := checkChangeable(name); err != nil {
		return "", err
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	if _, found := a.groups.Lookup(name); !found {
		return "", fmt.Errorf("group %q is not carried", name)
	}
	if err := a.saveGroups(a.groups.WithoutGroup(name)); err != nil {
		return "", err
	}
	a.recordGroupChanges(nil, []string{name}, "")
	return name + "\n", nil
}

// rememberGroupControl runs only after ordinary admission has succeeded.
// A control that would change the catalogue becomes pending, in place of
// a pending control of the same command for the same group, while the
// list has room. A newgroup changes the catalogue when the group is not
// carried, or its moderation or its description differs; it is stored
// with the description newgroupDescription finds. A newgroup or rmgroup for
// a control group is never pending. A checkgroups becomes pending for its
// scope, as rememberCheckgroups decides. A write error leaves acceptance
// and downstream relay intact, and is logged.
func (a *Service) rememberGroupControl(ctx context.Context, parsed article.Parsed, raw []byte) {
	if isCheckgroups(parsed) {
		a.rememberCheckgroups(ctx, parsed, raw)
		return
	}
	message, ok := groupControlFromArticle(parsed)
	if !ok || groups.IsControlGroup(message.Group) {
		return
	}
	description := ""
	if message.Command == "newgroup" {
		description = newgroupDescription(parsed, articleBody(raw), message)
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	current, exists := a.groups.Lookup(message.Group)
	if message.Command == "newgroup" && exists && current.Moderated == message.Moderated &&
		(description == "" || description == current.Description) ||
		message.Command == "rmgroup" && !exists {
		return
	}
	a.putPendingControl(ctx, metadata.PendingControl{
		Kind: message.Command, Scope: message.Group, MessageID: message.MessageID, Moderated: message.Moderated,
		Description: description, Sender: controlSender(parsed),
	}, "group", message.Group)
}

// putPendingControl stores a pending control, received now, and logs a
// failed write and, at most once a minute each, a full list and a full
// checkgroups size cap. scopeKey and
// scope name the control's scope in the log. The caller holds groupsMu.
func (a *Service) putPendingControl(ctx context.Context, control metadata.PendingControl, scopeKey, scope string) {
	if !a.state.WritesStores() {
		slog.Warn("save pending group control after article acceptance", "message-id", control.MessageID,
			"error", a.state.Snapshot().Reason)
		return
	}
	now := a.now()
	control.Received = now
	// The session may end before the write; the article is already filed.
	result, err := a.controls.PutPendingControl(context.WithoutCancel(ctx), control, a.maxPending, a.maxCheckgroupsBytes)
	a.state.ControlWrite(err)
	if err != nil {
		slog.Warn("save pending group control after article acceptance", "message-id", control.MessageID, "error", err)
		return
	}
	switch {
	case result == metadata.PendingFull && (a.fullWarned.IsZero() || now.Sub(a.fullWarned) >= time.Minute):
		a.fullWarned = now
		slog.Warn("pending control list full, control messages are not listed", "limit", a.maxPending,
			"message-id", control.MessageID, "command", control.Kind, scopeKey, scope)
	case result == metadata.PendingSizeFull && (a.sizeWarned.IsZero() || now.Sub(a.sizeWarned) >= time.Minute):
		a.sizeWarned = now
		slog.Warn("pending checkgroups exceed their size cap, checkgroups are not listed",
			"cap-bytes", a.maxCheckgroupsBytes, "message-id", control.MessageID, scopeKey, scope)
	}
}

// saveGroups publishes the catalogue in a single atomic replacement of the
// group file. The caller holds groupsMu.
func (a *Service) saveGroups(catalogue groups.Catalogue) error {
	if err := writeGroups(a.site, catalogue); err != nil {
		return err
	}
	a.groups = catalogue
	return nil
}

func writeGroups(site string, catalogue groups.Catalogue) error {
	return sitefile.UpdateYAML(sitefile.Path(site, groupFile), groupFileContents{Groups: catalogue.Entries()})
}

// ControlList is the reply of group control list: the pending controls,
// oldest first, and the serials of the checkgroups applied.
type ControlList struct {
	// Count is the number pending, of which a limit may leave some out of
	// Pending, and Limit the most that may be pending.
	Count   int             `json:"pending_count"`
	Limit   int             `json:"pending_limit"`
	Pending []ListedControl `json:"pending"`
	// Applied holds the serial of the last checkgroups applied for each
	// scope, by scope.
	Applied []ListedSerial `json:"applied_checkgroups"`
}

// ListedControl is a pending control message. The fields it does not have
// are left out of the JSON.
type ListedControl struct {
	MessageID   string `json:"message_id"`
	Command     string `json:"command"`
	Scope       string `json:"scope"`
	Moderated   bool   `json:"moderated"`
	Description string `json:"description,omitempty"`
	// Serial is the serial of a checkgroups, decimal digits of any length.
	Serial string `json:"serial,omitempty"`
	// NewHierarchies are the scope hierarchies of a checkgroups in which
	// the site carries no group.
	NewHierarchies []string `json:"new_hierarchies,omitempty"`
}

// ListedSerial is the serial of the last checkgroups applied for a scope.
type ListedSerial struct {
	Scope  string `json:"scope"`
	Serial string `json:"serial"`
}

// Text lists the pending controls, one per line, after a line with their
// number and the limit, a newgroup with its description as a further
// TAB-separated field. The applied serials follow, one per line.
func (l ControlList) Text() string {
	var output strings.Builder
	fmt.Fprintf(&output, "pending: %d of at most %d", l.Count, l.Limit)
	if len(l.Pending) < l.Count {
		fmt.Fprintf(&output, ", listing the oldest %d", len(l.Pending))
	}
	output.WriteByte('\n')
	for _, control := range l.Pending {
		fmt.Fprintf(&output, "%s\t%s %s", control.MessageID, control.Command, control.Scope)
		if control.Moderated {
			output.WriteString(" moderated")
		}
		if control.Description != "" {
			output.WriteString("\t" + control.Description)
		}
		if control.Serial != "" {
			output.WriteString(" #" + control.Serial)
		}
		if len(control.NewHierarchies) > 0 {
			output.WriteString(" (new to this site: " + strings.Join(control.NewHierarchies, " ") + ")")
		}
		output.WriteByte('\n')
	}
	for _, applied := range l.Applied {
		fmt.Fprintf(&output, "applied checkgroups %s #%s\n", applied.Scope, applied.Serial)
	}
	return output.String()
}

// ListControls lists the pending group control messages, oldest first,
// and the applied checkgroups serials. args may hold a positive number of
// messages to list.
func (a *Service) ListControls(ctx context.Context, args []string) (ControlList, error) {
	limit := 0
	switch len(args) {
	case 0:
	case 1:
		n, err := strconv.Atoi(args[0])
		if err != nil || n <= 0 {
			return ControlList{}, fmt.Errorf("the limit must be a positive number, not %q", args[0])
		}
		limit = n
	default:
		return ControlList{}, errors.New("expected at most a limit")
	}
	count, err := a.controls.CountPendingControls(ctx)
	if err != nil {
		return ControlList{}, err
	}
	controls, err := a.controls.PendingControls(ctx, limit)
	if err != nil {
		return ControlList{}, err
	}
	applied, err := a.controls.AppliedCheckgroups(ctx)
	if err != nil {
		return ControlList{}, err
	}
	list := ControlList{Count: count, Limit: a.maxPending, Pending: []ListedControl{}, Applied: []ListedSerial{}}
	var carried *checkgroups.CarriedSet
	for _, control := range controls {
		listed := ListedControl{MessageID: control.MessageID, Command: control.Kind, Scope: control.Scope,
			Moderated: control.Moderated, Description: control.Description}
		if cg := control.Checkgroups; cg != nil {
			if carried == nil {
				set := checkgroups.NewCarriedSet(a.Groups())
				carried = &set
			}
			listed.Serial = cg.Serial
			if scope, err := checkgroups.ParseScope(control.Scope); err == nil {
				listed.NewHierarchies = carried.NewHierarchies(scope)
			}
		}
		list.Pending = append(list.Pending, listed)
	}
	for _, entry := range applied {
		list.Applied = append(list.Applied, ListedSerial{Scope: entry.Scope, Serial: entry.Serial})
	}
	return list, nil
}

// RecordAppliedCheckgroups dismisses the pending checkgroups args names as
// applied, and records its serial, so an older one for its scope is not
// listed later. It changes no group: the checkgroups script, whose last
// command calls this, did so with group apply.
func (a *Service) RecordAppliedCheckgroups(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	id := args[0]
	control, found, err := a.controls.PendingControl(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no pending group control message %q", id)
	}
	if control.Checkgroups == nil {
		return "", fmt.Errorf("%s is a %s, not a checkgroups; approve it without --applied", id, control.Kind)
	}
	_, err = a.controls.ApplyPendingCheckgroups(ctx, id)
	a.state.ControlWrite(err)
	if err != nil {
		return "", err
	}
	return id + "\n", nil
}

// ForgetAppliedCheckgroups forgets the applied serial of the scope args
// name, as one argument or several, so a checkgroups for it with any
// serial is listed again. It changes no group and no pending entry.
func (a *Service) ForgetAppliedCheckgroups(ctx context.Context, args []string) (string, error) {
	scope, err := checkgroups.ParseScope(strings.Join(args, " "))
	if err != nil {
		return "", err
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	serial, err := a.controls.ForgetAppliedCheckgroups(ctx, scope.String())
	a.state.ControlWrite(err)
	if err != nil {
		return "", err
	}
	if serial == "" {
		return "", fmt.Errorf("no applied checkgroups serial for %s; gonn group control list shows the recorded ones", scope)
	}
	return fmt.Sprintf("forgot checkgroups %s #%s\n", scope, serial), nil
}

// ReviewControl approves or ignores the pending control message args
// names. Approving applies it to the catalogue; either way it is no longer
// pending. Approving a checkgroups is refused: its script applies it, and
// then calls RecordAppliedCheckgroups. The catalogue is saved first, so an
// approval that fails to remove the entry leaves it pending, to be approved
// again with the same effect.
func (a *Service) ReviewControl(ctx context.Context, args []string, approve bool) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	id := args[0]
	control, found, err := a.controls.PendingControl(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no pending group control message %q", id)
	}

	if approve {
		// An older gonn listed controls for the control groups too.
		if err := checkChangeable(control.Scope); err != nil {
			return "", err
		}
		catalogue := a.groups
		_, carried := catalogue.Lookup(control.Scope)
		var added, removed []string
		switch control.Kind {
		case "newgroup":
			// The newgroup's description replaces the group's (RFC 5537
			// §5.2.1); without one, a carried group keeps its own. It
			// also keeps its submission form while it is moderated.
			current, _ := catalogue.Lookup(control.Scope)
			group := current.WithModeration(control.Moderated)
			group.Name = control.Scope
			if control.Description != "" {
				group.Description = control.Description
			}
			next, err := catalogue.WithGroup(group)
			if err != nil {
				return "", err
			}
			catalogue = next
			// A newgroup for a carried group only changes its moderation
			// and description.
			if !carried {
				added = []string{control.Scope}
			}
		case "rmgroup":
			catalogue = catalogue.WithoutGroup(control.Scope)
			if carried {
				removed = []string{control.Scope}
			}
		case "checkgroups":
			return "", fmt.Errorf("approving a checkgroups changes no group; print its script with "+
				"gonn group control checkgroups %s, review it and run it", id)
		default:
			return "", fmt.Errorf("cannot approve a pending %s control message", control.Kind)
		}
		if err := a.saveGroups(catalogue); err != nil {
			return "", err
		}
		creator := control.Sender
		if creator == "" {
			// Pending since before the sender was kept.
			creator = metadata.CreatorGonn
		}
		a.recordGroupChanges(added, removed, creator)
	}
	_, err = a.controls.DeletePendingControl(ctx, id)
	a.state.ControlWrite(err)
	if err != nil {
		return "", err
	}
	return id + "\n", nil
}
