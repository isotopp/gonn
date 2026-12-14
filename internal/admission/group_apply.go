package admission

import (
	"errors"
	"fmt"
	"strings"

	"gonn/internal/groups"
	"gonn/internal/metadata"
)

// groupChange is one line of a group apply batch.
type groupChange struct {
	command   string // "add", "remove" or "moderate"
	name      string
	moderated bool
}

// ApplyGroups applies a batch of catalogue changes, the text of the group
// apply command: one change per line, `add <name> [moderated]`,
// `remove <name>` or `moderate <name> true|false`. Blank lines and text
// from `#` to the end of a line are ignored. It checks every line against
// the catalogue first and changes nothing if any line fails, naming each
// failing line. Otherwise it saves groups.yaml once and publishes the new
// catalogue once, as the single group commands do for one change, and
// records the groups added with the creator operator.
func (a *Service) ApplyGroups(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected the change lines as one argument")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	changes, problems := parseGroupChanges(args[0], a.groups)
	if len(problems) > 0 {
		return "", fmt.Errorf("%d invalid lines, nothing applied:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	if len(changes) == 0 {
		return "no changes\n", nil
	}

	carried := make(map[string]groups.Group, len(changes))
	for _, group := range a.groups.Entries() {
		carried[group.Name] = group
	}
	var added, removed []string
	var moderated int
	for _, change := range changes {
		switch change.command {
		case "add":
			added = append(added, change.name)
			carried[change.name] = groups.Group{Name: change.name, Moderated: change.moderated}
		case "moderate":
			moderated++
			carried[change.name] = groups.Group{Name: change.name, Moderated: change.moderated}
		case "remove":
			removed = append(removed, change.name)
			delete(carried, change.name)
		}
	}
	entries := make([]groups.Group, 0, len(carried))
	for _, group := range carried {
		entries = append(entries, group)
	}
	// One catalogue from the whole list: applying each change through
	// WithGroup would copy the catalogue once per line.
	next, err := groups.NewCatalogue(entries)
	if err != nil {
		return "", err
	}
	if err := a.saveGroups(next); err != nil {
		return "", err
	}
	a.recordGroupChanges(added, removed, metadata.CreatorOperator)
	return fmt.Sprintf("applied %d changes: %d added, %d removed, %d moderation set\n",
		len(changes), len(added), len(removed), moderated), nil
}

// GroupsRemovedBy returns the groups the remove lines of a group apply
// batch name, in order, read as parseGroupChanges reads them. It does not
// check the lines; the client uses it to ask before a batch removes groups.
func GroupsRemovedBy(text string) []string {
	var removed []string
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(line, "#")
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == "remove" {
			removed = append(removed, fields[1])
		}
	}
	return removed
}

// parseGroupChanges parses and checks the lines of text against catalogue.
// It returns the changes, or a problem for each failing line.
func parseGroupChanges(text string, catalogue groups.Catalogue) ([]groupChange, []string) {
	var changes []groupChange
	var problems []string
	fail := func(line int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, args...))
	}
	firstLine := map[string]int{}
	for i, line := range strings.Split(text, "\n") {
		number := i + 1
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		change := groupChange{command: fields[0]}
		switch {
		case fields[0] == "add" && len(fields) == 2:
		case fields[0] == "add" && len(fields) == 3 && fields[2] == "moderated":
			change.moderated = true
		case fields[0] == "add":
			fail(number, "want add <name> [moderated]")
			continue
		case fields[0] == "remove" && len(fields) == 2:
		case fields[0] == "remove":
			fail(number, "want remove <name>")
			continue
		case fields[0] == "moderate" && len(fields) == 3 && (fields[2] == "true" || fields[2] == "false"):
			change.moderated = fields[2] == "true"
		case fields[0] == "moderate":
			fail(number, "want moderate <name> true|false")
			continue
		default:
			fail(number, "unknown change %q, want add, remove or moderate", fields[0])
			continue
		}
		change.name = fields[1]
		if !groups.ValidName(change.name) {
			fail(number, "invalid newsgroup name %q", change.name)
			continue
		}
		if first, seen := firstLine[change.name]; seen {
			fail(number, "group %q is already changed on line %d", change.name, first)
			continue
		}
		firstLine[change.name] = number
		_, found := catalogue.Lookup(change.name)
		switch {
		case change.command == "add" && found:
			fail(number, "group %q is already carried", change.name)
		case change.command != "add" && !found:
			fail(number, "group %q is not carried", change.name)
		default:
			changes = append(changes, change)
		}
	}
	return changes, problems
}
