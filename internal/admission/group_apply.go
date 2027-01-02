package admission

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

// groupChange is one line of a group apply batch.
type groupChange struct {
	command     string // "add", "remove", "moderate" or "describe"
	name        string
	moderated   bool
	submission  groups.Submission // Of add and moderate; empty when not given.
	description string            // Of add and describe.
}

// ApplyGroups applies a batch of catalogue changes, the text of the group
// apply command: one change per line,
// `add <name> [moderated|moderated:plain|moderated:wrapped|unmoderated] [<description>]`,
// `remove <name>`, `moderate <name> true|false`,
// `moderate <name> true plain|wrapped` or `describe <name> [<description>]`,
// which without a description clears it. A moderate true without a form
// keeps the form the group has. A group may be named on one line, or on one
// moderate and one describe line. Blank lines and comments, as
// splitGroupChange reads them, are ignored, but a describe line may not hold
// a comment. It checks every line against the catalogue first and changes
// nothing if any line fails, naming each failing line. Otherwise it saves groups.yaml once and publishes the new
// catalogue once, as the single group commands do for one change, and
// records the groups added with the creator operator.
func (a *Service) ApplyGroups(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected the change lines as one argument")
	}
	a.groupsMu.Lock()
	defer a.groupsMu.Unlock()
	change, problems, err := changeGroups(a.groups, args[0])
	if len(problems) > 0 {
		return "", fmt.Errorf("%d invalid lines, nothing applied:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	if err != nil {
		return "", err
	}
	if change.lines == 0 {
		return "no changes\n", nil
	}
	if err := a.saveGroups(change.next); err != nil {
		return "", err
	}
	logRemoved(change.removed)
	a.recordGroupChanges(change.added, change.removed, metadata.CreatorOperator)
	return fmt.Sprintf("applied %d changes: %d added, %d removed, %d moderation set, %d descriptions set\n",
		change.lines, len(change.added), len(change.removed), len(change.moderated), len(change.described)), nil
}

// catalogueChange is a catalogue with changes made to it, and the names of the
// groups they are about.
type catalogueChange struct {
	next groups.Catalogue
	// lines is the number of lines of a group apply batch.
	lines                                int
	added, removed, moderated, described []string
}

// names returns all the groups, removed ones first, each once.
func (c catalogueChange) names() []string {
	return slices.Concat(c.removed, c.added, c.changed())
}

// maxNamesLine is about how many bytes of names a line of the log has. journald
// splits a line at 48 KiB, in the middle of a name.
const maxNamesLine = 8 << 10

// logRemoved writes the names of all groups that a batch removed to the log. The
// journal of changes has only the first ones, and nothing else tells which groups to
// add again if the removal was wrong.
func logRemoved(names []string) {
	for rest := names; len(rest) > 0; {
		end, size := 0, 0
		for end < len(rest) && (end == 0 || size+len(rest[end]) <= maxNamesLine) {
			size += len(rest[end]) + 1
			end++
		}
		slog.Info("groups removed", "groups", strings.Join(rest[:end], " "), "count", end, "of", len(names))
		rest = rest[end:]
	}
}

// changed returns the groups that stay with another moderation state or
// description, sorted.
func (c catalogueChange) changed() []string {
	names := slices.Concat(c.moderated, c.described)
	slices.Sort(names)
	return slices.Compact(names)
}

// changeGroups makes the changes of a group apply batch to a catalogue. It
// saves nothing. With problems, one for each failing line, there is no change.
func changeGroups(catalogue groups.Catalogue, text string) (change catalogueChange, problems []string, err error) {
	changes, problems := parseGroupChanges(text, catalogue)
	if len(problems) > 0 || len(changes) == 0 {
		return catalogueChange{next: catalogue}, problems, nil
	}
	change.lines = len(changes)
	carried := make(map[string]groups.Group, len(changes))
	for _, group := range catalogue.Entries() {
		carried[group.Name] = group
	}
	for _, line := range changes {
		switch line.command {
		case "add":
			change.added = append(change.added, line.name)
			carried[line.name] = groups.Group{Name: line.name, Moderated: line.moderated,
				Submission: line.submission, Description: line.description}
		case "moderate":
			change.moderated = append(change.moderated, line.name)
			group := carried[line.name].WithModeration(line.moderated)
			if line.submission != "" {
				group.Submission = line.submission
			}
			carried[line.name] = group
		case "describe":
			change.described = append(change.described, line.name)
			group := carried[line.name]
			group.Description = line.description
			carried[line.name] = group
		case "remove":
			change.removed = append(change.removed, line.name)
			delete(carried, line.name)
		}
	}
	entries := make([]groups.Group, 0, len(carried))
	for _, group := range carried {
		entries = append(entries, group)
	}
	// One catalogue from the whole list: applying each change through
	// WithGroup would copy the catalogue once per line.
	change.next, err = groups.NewCatalogue(entries)
	return change, nil, err
}

// GroupsRemovedBy returns the groups the remove lines of a group apply
// batch name, in order, read as parseGroupChanges reads them. It does not
// check the lines; the client uses it to ask before a batch removes groups.
func GroupsRemovedBy(text string) []string {
	var removed []string
	for line := range strings.Lines(text) {
		if fields, _ := splitGroupChange(strings.TrimSuffix(line, "\n")); len(fields) == 2 && fields[0] == "remove" {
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
	// firstLine holds a group's first line, and firstCommand its change.
	firstLine := map[string]int{}
	firstCommand := map[string]string{}
	for i, line := range strings.Split(text, "\n") {
		number := i + 1
		fields, description := splitGroupChange(line)
		if len(fields) == 0 {
			continue
		}
		change := groupChange{command: fields[0], description: description}
		switch {
		case fields[0] == "add" && len(fields) == 2:
		case fields[0] == "add" && len(fields) == 3 && isAddFlag(fields[2]):
			change.moderated = fields[2] != "unmoderated"
			if form, given := strings.CutPrefix(fields[2], formFlag); given {
				var err error
				if change.submission, err = groups.ParseSubmission(form); err != nil {
					fail(number, "%v", err)
					continue
				}
			}
		case fields[0] == "add":
			fail(number, "want add <name> [moderated|moderated:plain|moderated:wrapped|unmoderated] [<description>]")
			continue
		case fields[0] == "remove" && len(fields) == 2:
		case fields[0] == "remove":
			fail(number, "want remove <name>")
			continue
		case fields[0] == "moderate" && len(fields) == 3 && (fields[2] == "true" || fields[2] == "false"):
			change.moderated = fields[2] == "true"
		case fields[0] == "moderate" && len(fields) == 4 && fields[2] == "true" &&
			(fields[3] == string(groups.SubmissionPlain) || fields[3] == string(groups.SubmissionWrapped)):
			change.moderated = true
			change.submission = groups.Submission(fields[3])
		case fields[0] == "moderate":
			fail(number, "want moderate <name> true|false, or moderate <name> true plain|wrapped")
			continue
		case fields[0] == "describe" && len(fields) == 2 && description == "" && strings.Contains(line, "#"):
			// Read as a comment, it would clear the description.
			fail(number, "describe text cannot start with #; set such a description with gonn group describe")
			continue
		case fields[0] == "describe" && len(fields) == 2:
		case fields[0] == "describe":
			fail(number, "want describe <name> [<description>]")
			continue
		default:
			fail(number, "unknown change %q, want add, remove, moderate or describe", fields[0])
			continue
		}
		change.name = fields[1]
		if !groups.ValidName(change.name) {
			fail(number, "invalid newsgroup name %q", change.name)
			continue
		}
		check := checkChangeable
		if change.command == "add" {
			check = checkAddable
		}
		if err := check(change.name); err != nil {
			fail(number, "%v", err)
			continue
		}
		if err := groups.CheckDescription(change.description); err != nil {
			fail(number, "group %q: %v", change.name, err)
			continue
		}
		if first, seen := firstLine[change.name]; seen && !moderateAndDescribe(firstCommand[change.name], change.command) {
			fail(number, "group %q is already changed on line %d", change.name, first)
			continue
		} else if seen {
			// The pair is complete: a third line is a repeat.
			firstCommand[change.name] = ""
		} else {
			firstLine[change.name] = number
			firstCommand[change.name] = change.command
		}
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

// moderateAndDescribe reports whether two changes of one group are one
// moderate and one describe, which a batch may hold together.
func moderateAndDescribe(first, second string) bool {
	return first == "moderate" && second == "describe" || first == "describe" && second == "moderate"
}

// formFlag starts the flag of an add line for a moderated group with a
// submission form, moderated:plain or moderated:wrapped. Any other form is
// refused, since reading it as a description would add an unmoderated group.
const formFlag = "moderated:"

// isAddFlag reports whether word, after the name on an add line, is the
// moderation flag; any other word starts the description.
func isAddFlag(word string) bool {
	return word == "moderated" || word == "unmoderated" || strings.HasPrefix(word, formFlag)
}

// splitGroupChange splits a group apply line into its words, separated by
// spaces and TABs, and the description of an add or describe line. The
// description is the rest of the line after the name and an add's flag,
// without the blanks around it; inside it, # is text, so that
// "C# language" stays whole. Elsewhere, text from # to the end of the line
// is a comment, so a description cannot start with #;
// parseGroupChanges refuses a describe line that has only a comment.
func splitGroupChange(line string) (fields []string, description string) {
	const blanks = " \t\r"
	rest := line
	for {
		rest = strings.TrimLeft(rest, blanks)
		if rest == "" || rest[0] == '#' {
			return fields, ""
		}
		end := strings.IndexAny(rest, blanks)
		if end < 0 {
			end = len(rest)
		}
		word := rest[:end]
		if len(fields) >= 2 && (fields[0] == "add" || fields[0] == "describe") {
			flag, _, _ := strings.Cut(word, "#")
			if fields[0] == "describe" || len(fields) == 3 || !isAddFlag(flag) {
				return fields, strings.TrimRight(rest, blanks)
			}
		}
		word, _, comment := strings.Cut(word, "#")
		if word != "" {
			fields = append(fields, word)
		}
		if comment {
			return fields, ""
		}
		rest = rest[end:]
	}
}
