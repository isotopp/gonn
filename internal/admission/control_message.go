package admission

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"gonn/internal/article"
	"gonn/internal/groups"
	"gonn/internal/sitefile"
)

// groupFile holds the carried catalogue and the pending group control
// messages, relative to the site directory.
const groupFile = "groups.yaml"

// ControlMessage is a pending newgroup or rmgroup control message, waiting
// for the operator's review.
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

// ReadGroups reads the site's carried catalogue and pending group control
// messages. A missing group file is an empty catalogue.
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
	service  *Service
	groups   groups.Catalogue
	controls []ControlMessage
	done     bool
}

// PrepareGroupsReload reads the group file again. On success it returns
// with the groups lock held, so no control message is remembered between
// the read and the publication; the caller commits or discards the
// reload.
func (a *Service) PrepareGroupsReload() (*GroupsReload, error) {
	a.groupsMu.Lock()
	catalogue, pending, err := ReadGroups(a.site)
	if err != nil {
		a.groupsMu.Unlock()
		return nil, err
	}
	return &GroupsReload{service: a, groups: catalogue, controls: pending}, nil
}

// Commit publishes the reloaded catalogue and pending control messages and
// releases the lock.
func (r *GroupsReload) Commit() {
	if r.done {
		return
	}
	r.done = true
	r.service.groups = r.groups
	r.service.controls = r.controls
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

// ListGroups lists the carried groups and their moderation state, one per
// line.
func (a *Service) ListGroups() string {
	var output strings.Builder
	for _, group := range a.Groups().Entries() {
		state := "unmoderated"
		if group.Moderated {
			state = "moderated"
		}
		fmt.Fprintf(&output, "%s\t%s\n", group.Name, state)
	}
	return output.String()
}

// SetGroup carries the group args name with the moderation state args
// give, as the group add (create) and group moderate commands. It checks
// the catalogue and saves the change in one step under the groups lock.
func (a *Service) SetGroup(args []string, create bool) (string, error) {
	if len(args) != 2 {
		return "", errors.New("expected a group name and a moderation state")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	name := args[0]
	catalogue := a.groups
	_, found := catalogue.Lookup(name)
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
	next, err := catalogue.WithGroup(groups.Group{Name: name, Moderated: moderated})
	if err != nil {
		return "", err
	}
	if err := a.saveGroupReview(next, a.controls); err != nil {
		return "", err
	}
	return name + "\n", nil
}

// RemoveGroup stops carrying the group args name. It checks the catalogue
// and saves the change in one step under the groups lock.
func (a *Service) RemoveGroup(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a group name")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	name := args[0]
	if _, found := a.groups.Lookup(name); !found {
		return "", fmt.Errorf("group %q is not carried", name)
	}
	if err := a.saveGroupReview(a.groups.WithoutGroup(name), a.controls); err != nil {
		return "", err
	}
	return name + "\n", nil
}

// rememberGroupControl runs only after ordinary admission has succeeded. A
// review-store write error leaves acceptance and downstream relay intact.
func (a *Service) rememberGroupControl(parsed article.Parsed) {
	message, ok := groupControlFromArticle(parsed)
	if !ok {
		return
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	current, exists := a.groups.Lookup(message.Group)
	if message.Command == "newgroup" && exists && current.Moderated == message.Moderated ||
		message.Command == "rmgroup" && !exists ||
		slices.ContainsFunc(a.controls, func(pending ControlMessage) bool {
			return pending.MessageID == message.MessageID
		}) {
		return
	}
	pending := append(slices.Clone(a.controls), message)
	if err := a.saveGroupReview(a.groups, pending); err != nil {
		slog.Warn("save pending group control after article acceptance", "message-id", message.MessageID, "error", err)
	}
}

// saveGroupReview publishes the catalogue and pending approvals in a single
// atomic replacement. The caller holds groupsMu.
func (a *Service) saveGroupReview(catalogue groups.Catalogue, pending []ControlMessage) error {
	contents := groupFileContents{Groups: catalogue.Entries(), Pending: pending}
	if err := sitefile.ReplaceYAML(sitefile.Path(a.site, groupFile), contents); err != nil {
		return err
	}
	a.groups = catalogue
	a.controls = pending
	return nil
}

// ListControls lists the pending group control messages, one per line.
func (a *Service) ListControls() string {
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	var output strings.Builder
	for _, message := range a.controls {
		fmt.Fprintf(&output, "%s\t%s %s", message.MessageID, message.Command, message.Group)
		if message.Moderated {
			output.WriteString(" moderated")
		}
		output.WriteByte('\n')
	}
	return output.String()
}

// ReviewControl approves or ignores the pending control message args
// names. Approving applies it to the catalogue; either way it is no longer
// pending.
func (a *Service) ReviewControl(args []string, approve bool) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected one pending control Message-ID")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	id := args[0]
	index := slices.IndexFunc(a.controls, func(message ControlMessage) bool {
		return message.MessageID == id
	})
	if index < 0 {
		return "", fmt.Errorf("no pending group control message %q", id)
	}

	catalogue := a.groups
	message := a.controls[index]
	if approve {
		if message.Command == "newgroup" {
			next, err := catalogue.WithGroup(groups.Group{Name: message.Group, Moderated: message.Moderated})
			if err != nil {
				return "", err
			}
			catalogue = next
		} else {
			catalogue = catalogue.WithoutGroup(message.Group)
		}
	}
	pending := slices.Delete(slices.Clone(a.controls), index, index+1)
	if err := a.saveGroupReview(catalogue, pending); err != nil {
		return "", err
	}
	return id + "\n", nil
}
