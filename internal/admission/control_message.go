package admission

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"gonn/internal/article"
	"gonn/internal/articletext"
	"gonn/internal/checkgroups"
	"gonn/internal/control"
	"gonn/internal/controlkeys"
	"gonn/internal/groups"
	"gonn/internal/logtext"
	"gonn/internal/metadata"
	"gonn/internal/pgpcontrol"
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

// groupControlFromArticle reads a newgroup or rmgroup. The Control header can be
// as long as the article, so one with a longer name than groups.MaxNameBytes is
// not valid.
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
	return message, message.valid() && len(message.Group) <= groups.MaxNameBytes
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
		err = checkOwnNotAdded(a.groups, catalogue)
	}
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
	before := r.service.groups
	r.service.useGroups(r.groups)
	r.service.dropCarried(slices.DeleteFunc(groupNames(r.groups), func(name string) bool {
		_, had := before.Lookup(name)
		return had
	}))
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

// ListGroups lists the carried groups by name, or only the one that args name, if it
// is carried.
func (a *Service) ListGroups(args []string) (GroupList, error) {
	list := GroupList{Groups: []ListedGroup{}}
	switch len(args) {
	case 0:
		for _, group := range a.Groups().Entries() {
			list.Groups = append(list.Groups, listedGroup(group))
		}
	case 1:
		if group, found := a.carried.Load().Lookup(args[0]); found {
			list.Groups = append(list.Groups, listedGroup(group))
		}
	default:
		return GroupList{}, errors.New("expected at most one group")
	}
	return list, nil
}

// listedGroup is a group as the lists show it.
func listedGroup(group groups.Group) ListedGroup {
	return ListedGroup{Name: group.Name, Moderated: group.Moderated, Submission: group.SubmissionForm(), Description: group.Description}
}

// checkAddable refuses a command that would add a group with a reserved name. A
// site that carries a group called junk or spam from before may still change and remove
// it.
func checkAddable(name string) error {
	switch name {
	case groups.Junk:
		return errors.New("junk is the group for articles that name no carried group; it cannot be added")
	case groups.Spam:
		return errors.New("spam is the group for articles that the spam filter dropped; it cannot be added")
	}
	return checkChangeable(name)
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
	check := checkChangeable
	if create {
		check = checkAddable
	}
	if err := check(name); err != nil {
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
		return "", notCarried(name)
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
		return "", notCarried(args[0])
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
		return "", notCarried(name)
	}
	if err := a.saveGroups(a.groups.WithoutGroup(name)); err != nil {
		return "", err
	}
	a.recordGroupChanges(nil, []string{name}, "")
	return name + "\n", nil
}

// rememberGroupControl runs only after ordinary admission has succeeded.
// A genuine message takes effect at once. Any other that would change the
// catalogue becomes pending. A write error leaves acceptance and downstream
// relay intact, and is logged. All of this goes on when the session ends: the
// article is already filed, and will not come again. If it was checked before it
// was filed, it is not checked again.
func (a *Service) rememberGroupControl(ctx context.Context, incoming Article) {
	ctx = context.WithoutCancel(ctx)
	if incoming.checked != nil {
		a.takeGroupControl(ctx, *incoming.checked)
		return
	}
	if checked, ok := a.checkGroupControl(ctx, incoming); ok {
		a.takeGroupControl(ctx, checked)
	}
}

// checkedControl is a group control message with what the check of its
// signature found.
type checkedControl struct {
	control metadata.PendingControl
	names   controlkeys.Names
	// doubt, if set, is why the message must wait for review even if it is
	// genuine.
	doubt   error
	verdict controlkeys.Verdict
	// checked is false if there was nothing to check it with.
	checked bool
	// uncarried is set if the article names no carried group, genuine or not.
	uncarried bool
}

// checkGroupControl reads the group control message of a filed article and
// checks its signature. It changes nothing. ok is false if the article is no
// such message, or one that has no effect: an unsigned one that would change
// nothing, or a checkgroups with an old serial.
// A signed one that would change nothing is checked all the same, since older
// ones must not take effect after it.
//
// The check runs without a lock.
func (a *Service) checkGroupControl(ctx context.Context, incoming Article) (checked checkedControl, ok bool) {
	parsed, raw := incoming.Parsed, incoming.Raw
	checked, ok = a.readCoveredControl(slog.Default(), parsed, raw)
	if !ok {
		return checkedControl{}, false
	}
	a.groupsMu.Lock()
	matters := a.matters(ctx, checked.control)
	a.groupsMu.Unlock()
	if !matters && (checked.control.Checkgroups != nil || !signed(parsed)) {
		return checkedControl{}, false
	}
	checked.verdict, checked.checked = a.checkControl(raw, checked.names)
	return checked, true
}

// takeGroupControl applies a message that is genuine by the keys as they are
// now, and else makes it pending if it still matters. One with a bad signature
// is logged and not listed. A genuine one that cannot be applied becomes
// pending with the reason.
func (a *Service) takeGroupControl(ctx context.Context, checked checkedControl) {
	control := checked.control
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	genuine := false
	if checked.checked {
		verdict := checked.verdict
		if verdict.Genuine() {
			verdict = a.checkAgain(verdict, checked.names)
		}
		state := verdict.State()
		if state == controlkeys.BadSignature {
			slog.Warn("group control message with a bad signature, not listed", "message-id", control.MessageID,
				describeControl(control), "reason", verdict.Reason)
			return
		}
		control.Signature = metadata.Signature{State: string(state), Rank: state.Rank(), Key: verdict.Fingerprint, Reason: verdict.Reason}
		control.Signed = verdict.SignedAt
		if state == controlkeys.Unsigned {
			control.Signature.Reason = "" // It would say the same again.
		}
		if genuine = verdict.Genuine(); genuine {
			if verdict.KeyExpired {
				slog.Warn("group control message signed with a key past its expiry date, which is used all the same",
					"message-id", control.MessageID, describeControl(control), "key", verdict.Fingerprint)
			}
			err := a.applyGenuine(ctx, control, checked.doubt, func(group string) bool {
				return a.checkAgain(verdict, controlkeys.Names{Groups: []string{group}}).Covers
			})
			if err == nil {
				return
			}
			slog.Warn("genuine group control message not applied, left for review", "message-id", control.MessageID,
				describeControl(control), "key", verdict.Fingerprint, "reason", logtext.Error(err))
			control.Signature.Reason = fmt.Sprintf("key %s, but not applied: %s", verdict.Fingerprint, oneLine(err))
		}
	}
	if !a.belongsOnList(ctx, control, genuine) {
		return
	}
	// The groups can have changed if renewYields let go of groupsMu.
	if a.renewYields(ctx) && !a.belongsOnList(ctx, control, genuine) {
		return
	}
	a.putPendingControl(ctx, control, checked.uncarried)
}

// belongsOnList reports whether a message that did not take effect is for the review
// list. The caller holds groupsMu.
func (a *Service) belongsOnList(ctx context.Context, control metadata.PendingControl, genuine bool) bool {
	// The article was filed because it names a carried group too. The operator
	// decided against the group already, and only a genuine message counts more.
	if !genuine && decidedAgainst(a.currentJunkList(), a.groups, control.Kind, control.Scope) {
		slog.Debug("newgroup for a group on the junk list, not listed", "message-id", control.MessageID, describeControl(control))
		return false
	}
	return a.matters(ctx, control)
}

// oneLine is the text of an error without line ends and TABs, for the review
// list.
func oneLine(err error) string {
	return strings.Join(strings.Fields(err.Error()), " ")
}

// readGroupControl reads the group control message of an article as an entry
// for the review list, with the names that a key must be good for. It takes no
// lock. What it cannot use goes to log. A newgroup has the description that
// newgroupDescription finds. A newgroup or rmgroup for a reserved name is none.
func (a *Service) readGroupControl(log *slog.Logger, parsed article.Parsed, raw []byte) (metadata.PendingControl, controlkeys.Names, bool) {
	if isCheckgroups(parsed) {
		return a.readCheckgroups(log, parsed, raw)
	}
	message, ok := groupControlFromArticle(parsed)
	if !ok || groups.IsReserved(message.Group) {
		return metadata.PendingControl{}, controlkeys.Names{}, false
	}
	description := ""
	if message.Command == "newgroup" {
		description = newgroupDescription(log, parsed, articleBody(raw), message)
	}
	return metadata.PendingControl{
		Kind: message.Command, Scope: message.Group, MessageID: message.MessageID, Moderated: message.Moderated,
		Description: description, Sender: controlSender(parsed), Posted: parsed.PostedAt,
	}, controlkeys.Names{Groups: []string{message.Group}}, true
}

// readCoveredControl reads a control message as readGroupControl does, and
// finds out whether a stranger can change what it says. Content-Type and
// Content-Transfer-Encoding decide how the body is read, but the
// administrations do not sign them. So a signed message is read a second time
// without those of the two that its signature leaves out. If that gives
// something else, there is a doubt. A charset or 8bit makes no difference, nor
// does a type that says only what the body shows.
//
// A message that can be read only without them is taken as read so.
//
// A header that is missing leaves no second reading, and one that was replaced can
// give the same. So the body of a checkgroups is also looked at for a list that no
// header announces (readHiddenList). If there is another one, that is in doubt too,
// and is what the review list has.
func (a *Service) readCoveredControl(log *slog.Logger, parsed article.Parsed, raw []byte) (checkedControl, bool) {
	covered := parsed
	covered.Headers = maps.Clone(parsed.Headers)
	var open []string
	for _, name := range []string{"Content-Type", "Content-Transfer-Encoding"} {
		if signed(parsed) && len(parsed.Headers.Values(name)) > 0 && !pgpcontrol.Signs(raw, name) {
			covered.Headers.Del(name)
			open = append(open, name)
		}
	}
	var doubt error
	silent := slog.New(slog.DiscardHandler)
	if len(open) > 0 {
		as, _, readable := a.readGroupControl(silent, parsed, raw)
		without, _, coveredReadable := a.readGroupControl(silent, covered, raw)
		if readable != coveredReadable || !sameEffect(as, without) {
			doubt = fmt.Errorf("the signature leaves out %s, and without that the body says something else", strings.Join(open, " and "))
		}
		if !readable {
			parsed = covered
		}
	}
	if isCheckgroups(parsed) && signed(parsed) && article.ValidMessageID(parsed.MessageID) {
		shown, _, _ := a.readGroupControl(silent, parsed, raw)
		if list, names, why := a.readHiddenList(parsed, raw, shown); list.Checkgroups != nil {
			return checkedControl{control: list, names: names, doubt: why}, true
		} else if doubt == nil {
			doubt = why
		}
	}
	control, names, ok := a.readGroupControl(log, parsed, raw)
	return checkedControl{control: control, names: names, doubt: doubt}, ok
}

// sameEffect reports whether two readings of a message ask for the same.
func sameEffect(a, b metadata.PendingControl) bool {
	if (a.Checkgroups == nil) != (b.Checkgroups == nil) || a.Scope != b.Scope || a.Description != b.Description {
		return false
	}
	return a.Checkgroups == nil || slices.Equal(a.Checkgroups.Groups, b.Checkgroups.Groups)
}

// matters reports whether a control is of interest to the operator. A
// newgroup is when the group is not carried, or its moderation or its
// description differs, and an rmgroup when the group is carried. A checkgroups
// is unless it is known to be older than the one applied, even when it would
// change nothing, so the operator sees each one; its script then holds no
// change lines. The caller holds groupsMu.
func (a *Service) matters(ctx context.Context, control metadata.PendingControl) bool {
	if control.Checkgroups != nil {
		older, err := a.olderThanApplied(ctx, control)
		if err != nil {
			slog.Warn("a checkgroups may be older than the applied one", "message-id", control.MessageID, "error", err)
		}
		return !older
	}
	current, carried := a.groups.Lookup(control.Scope)
	if control.Kind == "rmgroup" {
		return carried
	}
	return !carried || current.Moderated != control.Moderated ||
		control.Description != "" && control.Description != current.Description
}

// describeControl is the command of a control and what it applies to, for the
// log: a group without a name is written as its two attributes. A scope can be as
// long as the article.
func describeControl(control metadata.PendingControl) slog.Attr {
	if control.Checkgroups != nil {
		return slog.Group("", "command", control.Kind, "scope", logtext.Value(control.Scope))
	}
	return slog.Group("", "command", control.Kind, "group", logtext.Value(control.Scope))
}

// outrankedLevel is the level of a message that is not listed because a better one
// waits. Anybody can send any number of uncarried ones.
func outrankedLevel(uncarried bool) slog.Level {
	if uncarried {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

// putPendingControl stores a pending control, received now, and logs a
// failed write, one that gives way to a better signature and, at most once a
// minute each, a full list and a full checkgroups size cap. uncarried is
// checkedControl.uncarried. The caller holds groupsMu, and has called renewYields.
func (a *Service) putPendingControl(ctx context.Context, control metadata.PendingControl, uncarried bool) {
	if !a.state.WritesStores() {
		slog.Warn("save pending group control after article acceptance", "message-id", control.MessageID,
			"error", a.state.Snapshot().Reason)
		return
	}
	now := a.now()
	control.Received, control.Yields = now, a.yieldRules.yields(control)
	result, err := a.controls.PutPendingControl(ctx, control, a.maxPending, a.maxCheckgroupsBytes)
	a.state.ControlWrite(err)
	if err != nil {
		slog.Warn("save pending group control after article acceptance", "message-id", control.MessageID, "error", err)
		return
	}
	switch {
	case result == metadata.PendingOutranked:
		slog.Log(ctx, outrankedLevel(uncarried), "group control message not listed, one with a better signature waits", "message-id", control.MessageID,
			describeControl(control), "signature", controlkeys.State(control.Signature.State))
	case (result == metadata.PendingFull || result == metadata.PendingMadeRoom) && a.fullWarned.due(now):
		if result == metadata.PendingMadeRoom {
			slog.Warn("pending control list full, one that anybody can have made up went for a control message",
				"limit", a.maxPending, "message-id", control.MessageID, describeControl(control))
		} else {
			slog.Warn("pending control list full, control messages are not listed",
				"limit", a.maxPending, "message-id", control.MessageID, describeControl(control))
		}
	case result == metadata.PendingMadeSpace && a.sizeWarned.due(now):
		slog.Warn("pending checkgroups exceed their size cap, one that anybody can have made up went for another",
			"cap-bytes", a.maxCheckgroupsBytes, "message-id", control.MessageID, "scope", logtext.Value(control.Scope))
	case result == metadata.PendingSizeFull && a.sizeWarned.due(now):
		slog.Warn("pending checkgroups exceed their size cap, checkgroups are not listed",
			"cap-bytes", a.maxCheckgroupsBytes, "message-id", control.MessageID, "scope", logtext.Value(control.Scope))
	}
}

// saveGroups publishes the catalogue in a single atomic replacement of the
// group file, unless the file has changes that are not loaded. The caller holds
// groupsMu.
func (a *Service) saveGroups(catalogue groups.Catalogue) error {
	if err := sitefile.CheckLoaded(sitefile.Path(a.site, groupFile), func() (bool, error) {
		file, pending, err := ReadGroups(a.site)
		return len(pending) == 0 && file.Equal(a.groups), err
	}); err != nil {
		return err
	}
	if err := writeGroups(a.site, catalogue); err != nil {
		return err
	}
	a.useGroups(catalogue)
	return nil
}

// useGroups makes the catalogue the one in use. The caller holds groupsMu, but
// New.
func (a *Service) useGroups(catalogue groups.Catalogue) {
	a.groups, a.yieldRules, a.yieldsRenewed = catalogue, newYieldRules(catalogue), false
	a.carried.Store(&catalogue)
}

func writeGroups(site string, catalogue groups.Catalogue) error {
	return sitefile.UpdateYAML(sitefile.Path(site, groupFile), groupFileContents{Groups: catalogue.Entries()})
}

// ControlList is the reply of group control list: the pending controls,
// as in metadata.Store.PendingControls, and what is remembered of the
// checkgroups applied.
type ControlList struct {
	// Count is the number pending, of which a limit may leave some out of
	// Pending, and Limit the most that may be pending.
	Count   int             `json:"pending_count"`
	Limit   int             `json:"pending_limit"`
	Pending []ListedControl `json:"pending"`
	// Applied holds the last checkgroups applied for each scope, by scope.
	Applied []ListedSerial `json:"applied_checkgroups"`
}

// ListedControl is a pending control message. The fields it does not have
// are left out of the JSON.
type ListedControl struct {
	MessageID string `json:"message_id"`
	Command   string `json:"command"`
	Scope     string `json:"scope"`
	// ScopeCount is the number of hierarchies in the scope of a checkgroups, if the
	// list has only the first ones in Scope, and else 0.
	ScopeCount  int    `json:"scope_count,omitempty"`
	Moderated   bool   `json:"moderated"`
	Description string `json:"description,omitempty"`
	// Serial is the serial of a checkgroups, decimal digits of any length. In the
	// list a very long one ends in "…".
	Serial string `json:"serial,omitempty"`
	// NewHierarchies are the scope hierarchies of a checkgroups in which
	// the site carries no group. NewCount is their number, if the list has only the
	// first ones, and else 0.
	NewHierarchies []string `json:"new_hierarchies,omitempty"`
	NewCount       int      `json:"new_hierarchies_count,omitempty"`
	// Signature is what the check of the signature found.
	Signature ListedSignature `json:"signature"`
	// Sender is the article's Sender, else its From, decoded, as one safe line.
	Sender string `json:"sender,omitempty"`
	// Posted is the article's Date, Received when gonn listed it, and Signed when
	// it was signed, if the signature is good.
	Posted   *time.Time `json:"posted,omitempty"`
	Received *time.Time `json:"received,omitempty"`
	Signed   *time.Time `json:"signed,omitempty"`
	// Effect is what approving it does now. A checkgroups has none.
	Effect *ControlEffect `json:"effect,omitempty"`
}

// ListedSignature is what the check of a pending control's signature found.
type ListedSignature struct {
	// State is that of controlkeys.State, or "not checked".
	State string `json:"state"`
	// Key is the fingerprint of the key of a good signature.
	Key string `json:"key,omitempty"`
	// Reason is what else the operator should know.
	Reason string `json:"reason,omitempty"`
}

func listedSignature(signature metadata.Signature) ListedSignature {
	return ListedSignature{State: controlkeys.State(signature.State).String(), Key: signature.Key, Reason: signature.Reason}
}

// String is the state, with the reason or else the key after a colon.
func (s ListedSignature) String() string {
	switch {
	case s.Reason != "":
		return s.State + ": " + s.Reason
	case s.Key != "":
		return s.State + ": key " + s.Key
	default:
		return s.State
	}
}

// ListedSerial is the last checkgroups applied for a scope: its serial, empty
// without one, and when it was signed, nil if that is not known.
type ListedSerial struct {
	Scope  string     `json:"scope"`
	Serial string     `json:"serial"`
	Signed *time.Time `json:"signed,omitempty"`
}

func listedSerial(applied metadata.AppliedCheckgroups) ListedSerial {
	listed := ListedSerial{Scope: applied.Scope, Serial: applied.Serial}
	if !applied.Signed.IsZero() {
		signed := applied.Signed.UTC().Truncate(time.Second)
		listed.Signed = &signed
	}
	return listed
}

// String is the scope with the serial and the time that there are.
func (l ListedSerial) String() string {
	text := l.Scope
	if l.Serial != "" {
		text += " #" + l.Serial
	}
	if l.Signed != nil {
		text += " signed " + l.Signed.Format(time.RFC3339)
	}
	return text
}

// Text lists the pending controls, one per line, after a line with their
// number and the limit. The signature is a TAB-separated field after the
// command, and the description of a newgroup another one after it: a stranger
// writes the description, so it must not be able to pass for the signature.
// The applied serials follow, one per line.
func (l ControlList) Text() string {
	var output strings.Builder
	fmt.Fprintf(&output, "pending: %d of at most %d", l.Count, l.Limit)
	if len(l.Pending) < l.Count {
		fmt.Fprintf(&output, ", listing the first %d", len(l.Pending))
	}
	output.WriteByte('\n')
	for _, control := range l.Pending {
		fmt.Fprintf(&output, "%s\t%s %s", control.MessageID, control.Command, control.Scope)
		output.WriteString(andMore(len(strings.Fields(control.Scope)), control.ScopeCount))
		if control.Moderated {
			output.WriteString(" moderated")
		}
		if control.Serial != "" {
			output.WriteString(" #" + control.Serial)
		}
		if len(control.NewHierarchies) > 0 {
			output.WriteString(" (new to this site: " + strings.Join(control.NewHierarchies, " ") +
				andMore(len(control.NewHierarchies), control.NewCount) + ")")
		}
		output.WriteString("\t" + control.Signature.String())
		if control.Description != "" {
			description := control.Description
			if utf8.ValidString(description) { // JSON replaces the bytes of any other.
				description = articletext.SafeLine(description, groups.MaxDescriptionBytes)
			}
			output.WriteString("\t" + description)
		}
		output.WriteByte('\n')
	}
	for _, applied := range l.Applied {
		fmt.Fprintf(&output, "applied checkgroups %s\n", applied)
	}
	return output.String()
}

// andMore says how many of count names are not shown. count is 0 if all are.
func andMore(shown, count int) string {
	if count <= shown {
		return ""
	}
	return fmt.Sprintf(" and %d more", count-shown)
}

// ListControls lists the pending group control messages, oldest first but
// those for groups that are not carried last, and the applied checkgroups serials. args may hold a positive number of
// messages to list. Strangers wrote them, so each entry is cut to a short one.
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
	catalogue := a.Groups()
	carried := sync.OnceValue(func() checkgroups.CarriedSet { return checkgroups.NewCarriedSet(catalogue) })
	for _, control := range controls {
		list.Pending = append(list.Pending, listControl(catalogue, carried, control, true))
	}
	for _, entry := range applied {
		list.Applied = append(list.Applied, listedSerial(entry))
	}
	return list, nil
}

// RecordAppliedCheckgroups dismisses the pending checkgroups args names as
// applied, and records its serial and when it was signed, so an older one for
// its scope is not listed or applied later. It changes no group: the checkgroups script, whose last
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
	if err := a.recordAppliedControl(ctx, control, []string{id}); err != nil {
		return "", err
	}
	return id + "\n", nil
}

// ForgetAppliedCheckgroups forgets the last checkgroups applied for the scope
// args name, as one argument or several, so one with any serial is listed
// again, and a genuine one signed at any time is applied. It changes no group and no pending entry.
func (a *Service) ForgetAppliedCheckgroups(ctx context.Context, args []string) (string, error) {
	scope, err := checkgroups.ParseScope(strings.Join(args, " "))
	if err != nil {
		return "", err
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	forgotten, found, err := a.controls.ForgetAppliedCheckgroups(ctx, scope.String())
	a.state.ControlWrite(err)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no applied checkgroups serial for %s; gonn group control list shows the recorded ones", scope)
	}
	return fmt.Sprintf("forgot checkgroups %s\n", listedSerial(forgotten)), nil
}

// checkApprovable refuses a control for a reserved name, which an older gonn listed
// too.
func checkApprovable(control metadata.PendingControl) error {
	if control.Kind == "newgroup" {
		return checkAddable(control.Scope)
	}
	return checkChangeable(control.Scope)
}

// ReviewControl approves or ignores the pending control message args
// names. Approving applies it to the catalogue; either way it is no longer
// pending. Approving a checkgroups is refused: its script applies it, and
// then calls RecordAppliedCheckgroups. An approval of a message with a good
// signature counts as the last one applied for its group. The catalogue is saved first, so an
// approval that fails to remove the entry leaves it pending, to be approved
// again with the same effect.
func (a *Service) ReviewControl(ctx context.Context, args []string, approve bool) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	id := args[0]
	message, found, err := a.controls.PendingControl(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no pending group control message %q", id)
	}

	if approve {
		if err := checkApprovable(message); err != nil {
			return "", err
		}
		if message.Checkgroups != nil {
			return "", fmt.Errorf("approving a checkgroups changes no group; print its script with "+
				"gonn group control checkgroups %s, review it and run it", id)
		}
		change, err := controlChange(a.groups, message)
		if err != nil {
			return "", err
		}
		if err := a.saveGroups(change.next); err != nil {
			return "", err
		}
		control.NameThings(ctx, change.names())
		a.recordGroupChanges(change.added, change.removed, controlCreator(message))
		if err := a.recordAppliedControl(ctx, message, []string{id}); err != nil {
			return "", err
		}
		return id + "\n", nil
	}
	_, err = a.controls.DeletePendingControl(ctx, id)
	a.state.ControlWrite(err)
	if err != nil {
		return "", err
	}
	return id + "\n", nil
}
