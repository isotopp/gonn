// Package checkgroups reads a checkgroups control message (RFC 5537
// §5.2.4), compares it with the carried catalogue inside its scope, and
// writes the shell script that brings the catalogue in line with it.
//
// It only parses and renders. Admission decides what becomes pending, the
// metadata store keeps it, and the script changes the catalogue through
// `gonn operator group apply`, so nothing here changes the site.
package checkgroups

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gonn/internal/groups"
)

const (
	// DefaultMaxBodyBytes and DefaultMaxBodyLines are the default limits
	// of a body that is listed, GONN_CHECKGROUPS_MAX_BYTES and
	// GONN_CHECKGROUPS_MAX_LINES. An alt-wide checkgroups exceeds them.
	DefaultMaxBodyBytes = 1 << 20
	DefaultMaxBodyLines = 20000
	// maxSerialDigits is the longest serial number RFC 5537 allows.
	maxSerialDigits = 10
)

// ErrTooLarge is returned for a body over the limits.
var ErrTooLarge = errors.New("checkgroups body exceeds its byte or line limit")

// Limits bound a body that is listed: its bytes and its lines. A zero
// field selects its default.
type Limits struct {
	Bytes int
	Lines int
}

// orDefaults returns the limits with each zero field set to its default.
func (l Limits) orDefaults() Limits {
	if l.Bytes <= 0 {
		l.Bytes = DefaultMaxBodyBytes
	}
	if l.Lines <= 0 {
		l.Lines = DefaultMaxBodyLines
	}
	return l
}

// Scope is the set of hierarchies a checkgroups applies to: the included
// hierarchies, less the excluded ones (written with a leading "!").
type Scope struct {
	include []string
	exclude []string
}

// ParseScope reads a scope as String writes it, or as a Control header
// lists it: hierarchy names, each optionally preceded by "!", separated
// by blanks. At least one hierarchy must be included.
func ParseScope(text string) (Scope, error) {
	include := map[string]struct{}{}
	exclude := map[string]struct{}{}
	for _, token := range strings.Fields(text) {
		name, excluded := strings.CutPrefix(token, "!")
		if !groups.ValidName(name) {
			return Scope{}, fmt.Errorf("invalid checkgroups scope %q", token)
		}
		if excluded {
			exclude[name] = struct{}{}
		} else {
			include[name] = struct{}{}
		}
	}
	if len(include) == 0 {
		return Scope{}, errors.New("checkgroups scope includes no hierarchy")
	}
	return Scope{include: slices.Sorted(maps.Keys(include)), exclude: slices.Sorted(maps.Keys(exclude))}, nil
}

// Contains reports whether the group name is inside the scope: equal to an
// included hierarchy or below it, and neither equal to nor below an
// excluded one.
func (s Scope) Contains(name string) bool {
	return within(name, s.include) && !within(name, s.exclude)
}

func within(name string, hierarchies []string) bool {
	for _, hierarchy := range hierarchies {
		if name == hierarchy || strings.HasPrefix(name, hierarchy) && name[len(hierarchy)] == '.' {
			return true
		}
	}
	return false
}

// Hierarchies returns the included hierarchies, sorted.
func (s Scope) Hierarchies() []string {
	return slices.Clone(s.include)
}

// String is the canonical form of the scope, its tokens sorted and
// separated by a space. It is the scope's key: one checkgroups is pending
// per scope.
func (s Scope) String() string {
	tokens := make([]string, 0, len(s.include)+len(s.exclude))
	for _, name := range s.exclude {
		tokens = append(tokens, "!"+name)
	}
	tokens = append(tokens, s.include...)
	slices.Sort(tokens)
	return strings.Join(tokens, " ")
}

// Message is what a checkgroups says: its scope, its serial number (-1
// without one), the groups it lists inside the scope, sorted by name, and
// the number of body lines skipped.
type Message struct {
	Scope   Scope
	Serial  int64
	Groups  []groups.Group
	Skipped int
}

// Parse reads a checkgroups from its Control header value and its body.
// The header is `checkgroups [scope…] [#serial]`; without a scope, the
// scope is the top-level hierarchies of the listed groups. Each body line
// is a group name, blanks, and a description, whose " (Moderated)" suffix
// marks a moderated group; the rest of the description is not used. Lines
// whose name breaks the group-name rules, that repeat an earlier group, or
// whose group lies outside the scope are skipped and counted. Blank lines
// are ignored. A body over the limits is ErrTooLarge.
// A MIME body is not decoded: its structure lines are skipped too.
func Parse(control string, body []byte, limits Limits) (Message, error) {
	limits = limits.orDefaults()
	fields := strings.Fields(control)
	if len(fields) == 0 || !strings.EqualFold(fields[0], "checkgroups") {
		return Message{}, errors.New("not a checkgroups control message")
	}
	message := Message{Serial: -1}
	args := fields[1:]
	if n := len(args); n > 0 && strings.HasPrefix(args[n-1], "#") {
		digits := args[n-1][1:]
		serial, err := strconv.ParseInt(digits, 10, 64)
		if len(digits) == 0 || len(digits) > maxSerialDigits || strings.Trim(digits, "0123456789") != "" || err != nil {
			return Message{}, fmt.Errorf("invalid checkgroups serial number %q", args[n-1])
		}
		message.Serial = serial
		args = args[:n-1]
	}
	if len(body) > limits.Bytes {
		return Message{}, ErrTooLarge
	}
	text := strings.TrimSuffix(string(body), "\n")
	if text != "" && strings.Count(text, "\n")+1 > limits.Lines {
		return Message{}, ErrTooLarge
	}

	var listed []groups.Group
	seen := map[string]struct{}{}
	if text != "" {
		for line := range strings.SplitSeq(text, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if strings.TrimSpace(line) == "" {
				continue
			}
			name, description := line, ""
			if i := strings.IndexAny(line, " \t"); i >= 0 {
				name, description = line[:i], line[i:]
			}
			_, repeated := seen[name]
			if !groups.ValidName(name) || repeated {
				message.Skipped++
				continue
			}
			seen[name] = struct{}{}
			listed = append(listed, groups.Group{Name: name, Moderated: moderated(description)})
		}
	}

	scope := strings.Join(args, " ")
	if len(args) == 0 {
		tops := map[string]struct{}{}
		for _, group := range listed {
			top, _, _ := strings.Cut(group.Name, ".")
			tops[top] = struct{}{}
		}
		scope = strings.Join(slices.Collect(maps.Keys(tops)), " ")
	}
	var err error
	if message.Scope, err = ParseScope(scope); err != nil {
		return Message{}, err
	}
	for _, group := range listed {
		if message.Scope.Contains(group.Name) {
			message.Groups = append(message.Groups, group)
		} else {
			message.Skipped++
		}
	}
	slices.SortFunc(message.Groups, func(a, b groups.Group) int { return strings.Compare(a.Name, b.Name) })
	return message, nil
}

// moderated reports whether a description ends in "(Moderated)", after
// a blank or as the whole description.
func moderated(description string) bool {
	description = strings.TrimRight(description, " \t")
	rest, found := strings.CutSuffix(description, "(Moderated)")
	return found && (rest == "" || strings.HasSuffix(rest, " ") || strings.HasSuffix(rest, "\t"))
}

// Change is one line of a group apply batch: add, remove or moderate.
type Change struct {
	Command   string
	Name      string
	Moderated bool
}

// String is the change as a group apply line.
func (c Change) String() string {
	switch c.Command {
	case "add":
		if c.Moderated {
			return "add " + c.Name + " moderated"
		}
		return "add " + c.Name
	case "moderate":
		return "moderate " + c.Name + " " + strconv.FormatBool(c.Moderated)
	default:
		return c.Command + " " + c.Name
	}
}

// Changes compares the listed groups with the carried catalogue inside
// the scope. It returns the adds of listed groups not carried, then the
// removals of carried groups in the scope that are not listed, then the
// moderation changes, each sorted by name. Groups outside the scope are
// never named. listed must be inside the scope, as Parse returns it.
func Changes(carried groups.Catalogue, scope Scope, listed []groups.Group) []Change {
	var adds, removes, moderates []Change
	wanted := make(map[string]bool, len(listed))
	for _, group := range listed {
		wanted[group.Name] = true
		current, found := carried.Lookup(group.Name)
		switch {
		case !found:
			adds = append(adds, Change{Command: "add", Name: group.Name, Moderated: group.Moderated})
		case current.Moderated != group.Moderated:
			moderates = append(moderates, Change{Command: "moderate", Name: group.Name, Moderated: group.Moderated})
		}
	}
	for _, group := range carried.Entries() {
		if scope.Contains(group.Name) && !wanted[group.Name] {
			removes = append(removes, Change{Command: "remove", Name: group.Name})
		}
	}
	byName := func(a, b Change) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(adds, byName)
	slices.SortFunc(moderates, byName)
	return slices.Concat(adds, removes, moderates)
}

// CarriedSet answers which hierarchies the site carries a group in.
type CarriedSet struct {
	prefixes map[string]struct{}
}

// NewCarriedSet indexes every hierarchy that holds a carried group: each
// group name and each of its leading components.
func NewCarriedSet(carried groups.Catalogue) CarriedSet {
	set := CarriedSet{prefixes: map[string]struct{}{}}
	for _, group := range carried.Entries() {
		name := group.Name
		for {
			set.prefixes[name] = struct{}{}
			i := strings.LastIndexByte(name, '.')
			if i < 0 {
				break
			}
			name = name[:i]
		}
	}
	return set
}

// NewHierarchies returns the scope's included hierarchies in which the
// site carries no group, sorted.
func (c CarriedSet) NewHierarchies(scope Scope) []string {
	var fresh []string
	for _, hierarchy := range scope.include {
		if _, carried := c.prefixes[hierarchy]; !carried {
			fresh = append(fresh, hierarchy)
		}
	}
	return fresh
}

// ScriptInput is what Script writes about one pending checkgroups.
type ScriptInput struct {
	// Site and Binary are the site directory and the gonn binary the
	// script uses unless GONN_SITE and GONN override them.
	Site, Binary string
	MessageID    string
	Scope        Scope
	// Serial is -1 without a serial number.
	Serial  int64
	Date    time.Time
	Sender  string
	Skipped int
	// New lists the scope hierarchies the site carries no group in.
	New     []string
	Changes []Change
}

// Script writes the POSIX shell script that applies the changes with one
// group apply command and then dismisses the pending entry. Every value on
// a command line is single-quoted. The changes go in a heredoc with a
// quoted delimiter, so nothing in it expands; each of its lines starts
// with a change keyword and holds only a validated group name, so none
// can end it early. Text from the message (the sender) appears only in
// comments, with control characters replaced.
func Script(in ScriptInput) string {
	var adds, removes, moderates int
	for _, change := range in.Changes {
		switch change.Command {
		case "add":
			adds++
		case "remove":
			removes++
		case "moderate":
			moderates++
		}
	}
	serial := "none"
	if in.Serial >= 0 {
		serial = strconv.FormatInt(in.Serial, 10)
	}
	date := "unknown"
	if !in.Date.IsZero() {
		date = in.Date.UTC().Format(time.RFC1123Z)
	}

	var s strings.Builder
	s.WriteString("set -eu\n")
	fmt.Fprintf(&s, "SITE=${GONN_SITE:-%s}\n", quote(in.Site))
	fmt.Fprintf(&s, "GONN=${GONN:-%s}\n", quote(in.Binary))
	s.WriteString("\n")
	s.WriteString("# gonn checkgroups script: brings the carried groups inside the scope in line\n")
	s.WriteString("# with the message. Edit the change lines between <<'EOF' and EOF as needed,\n")
	s.WriteString("# then run it with sh. The last command dismisses the pending entry.\n")
	s.WriteString("#\n")
	comment(&s, "Scope", in.Scope.String())
	comment(&s, "Serial", serial)
	comment(&s, "Date", date)
	comment(&s, "Sender", in.Sender)
	comment(&s, "Message-ID", in.MessageID)
	comment(&s, "Skipped lines", fmt.Sprintf("%d (invalid group names, repeats, or groups outside the scope)", in.Skipped))
	if len(in.New) > 0 {
		comment(&s, "WARNING", "this site carries no group in "+strings.Join(in.New, ", ")+
			"; applying this script adds the whole hierarchy")
	}
	comment(&s, "Changes", fmt.Sprintf("%d to add, %d to remove, %d to re-moderate", adds, removes, moderates))
	s.WriteString("\n")
	s.WriteString("\"$GONN\" operator group apply --site \"$SITE\" <<'EOF'\n")
	for _, change := range in.Changes {
		s.WriteString(change.String())
		s.WriteByte('\n')
	}
	s.WriteString("EOF\n")
	fmt.Fprintf(&s, "\"$GONN\" operator controlmsg ignore --site \"$SITE\" %s\n", quote(in.MessageID))
	return s.String()
}

// quote single-quotes a value for the shell.
func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// comment writes a header line, with control characters replaced so the
// value cannot end the comment.
func comment(s *strings.Builder, label, value string) {
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '?'
		}
		return r
	}, value)
	fmt.Fprintf(s, "# %s: %s\n", label, value)
}
