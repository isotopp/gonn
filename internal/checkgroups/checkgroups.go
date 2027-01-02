// Package checkgroups reads a checkgroups control message (RFC 5537
// §5.2.3), compares it with the carried catalogue inside its scope, and
// writes the shell script that brings the catalogue in line with it.
//
// It only parses and renders. Admission decides what becomes pending, the
// metadata store keeps it, and the script changes the catalogue through
// `gonn group apply`, so nothing here changes the site.
package checkgroups

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/logtext"
)

const (
	// DefaultMaxBodyBytes and DefaultMaxBodyLines are the default limits
	// of a body that is listed, GONN_CHECKGROUPS_MAX_BYTES and
	// GONN_CHECKGROUPS_MAX_LINES. An alt-wide checkgroups exceeds them.
	DefaultMaxBodyBytes = 1 << 20
	DefaultMaxBodyLines = 20000
)

// MaxHierarchies is the most hierarchies that a checkgroups may be for, those that it
// excludes included. A real one is for a few.
const MaxHierarchies = 1000

// maxSenderBytes is what the script shows of a sender.
const maxSenderBytes = 512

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
	include hierarchies
	exclude hierarchies
}

// hierarchies is a set of hierarchies that finds the one a group is in with a binary
// search: a stranger decides how many there are, and how many groups are looked up.
type hierarchies struct {
	names []string // sorted
	// tops are the names that are not below another one, in the order of
	// byComponents. So the last one that is not after a group is the only one that
	// can hold it.
	tops []string
}

func newHierarchies(names map[string]struct{}) hierarchies {
	h := hierarchies{names: slices.Sorted(maps.Keys(names))}
	for _, name := range slices.SortedFunc(slices.Values(h.names), byComponents) {
		if n := len(h.tops); n == 0 || !isWithin(name, h.tops[n-1]) {
			h.tops = append(h.tops, name)
		}
	}
	return h
}

// hold reports whether name is one of the hierarchies or below one.
func (h hierarchies) hold(name string) bool {
	after, found := slices.BinarySearchFunc(h.tops, name, byComponents)
	return found || after > 0 && isWithin(name, h.tops[after-1])
}

// isWithin reports whether name is the hierarchy or below it.
func isWithin(name, hierarchy string) bool {
	rest, found := strings.CutPrefix(name, hierarchy)
	return found && (rest == "" || rest[0] == '.')
}

// byComponents compares two names as strings.Compare does, but with the dot before
// every other character. So all that is below a hierarchy comes right after it.
func byComponents(a, b string) int {
	for i := range min(len(a), len(b)) {
		switch {
		case a[i] == b[i]:
		case a[i] == '.':
			return -1
		case b[i] == '.':
			return 1
		default:
			return cmp.Compare(a[i], b[i])
		}
	}
	return cmp.Compare(len(a), len(b))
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
			return Scope{}, fmt.Errorf("invalid checkgroups scope %q", logtext.Value(token))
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
	return Scope{include: newHierarchies(include), exclude: newHierarchies(exclude)}, nil
}

// Contains reports whether the group name is inside the scope: equal to an
// included hierarchy or below it, and neither equal to nor below an
// excluded one.
func (s Scope) Contains(name string) bool {
	return s.include.hold(name) && !s.exclude.hold(name)
}

// SelectedBy reports whether policy selects every group that there can be
// inside the scope, so that a checkgroups cannot touch any other. Groups named
// like an included hierarchy itself are not looked at. The zero Scope has no
// groups, and no policy selects it.
func (s Scope) SelectedBy(policy groups.Policy) bool {
	return len(s.include.names) > 0 && !slices.ContainsFunc(s.include.names, func(hierarchy string) bool {
		return !policy.SelectsBelow(hierarchy, s.exclude.hold)
	})
}

// Hierarchies returns the included hierarchies, sorted.
func (s Scope) Hierarchies() []string {
	return slices.Clone(s.include.names)
}

// String is the canonical form of the scope, its tokens sorted and
// separated by a space. It is the scope's key: one checkgroups is pending
// per scope.
func (s Scope) String() string {
	tokens := make([]string, 0, len(s.include.names)+len(s.exclude.names))
	for _, name := range s.exclude.names {
		tokens = append(tokens, "!"+name)
	}
	tokens = append(tokens, s.include.names...)
	slices.Sort(tokens)
	return strings.Join(tokens, " ")
}

// Message is what a checkgroups says: its scope, its serial number, the
// groups it lists inside its scope, sorted by name, with their
// descriptions, the number of body lines skipped, and the number of
// descriptions not used.
type Message struct {
	Scope Scope
	// Serial is the serial number's decimal digits without leading
	// zeros, of any length, or empty without one.
	Serial string
	Groups []groups.Group
	// Skipped counts the body lines not used.
	Skipped int
	// InvalidDescriptions counts the listed groups whose description
	// broke the character rules and was dropped; the groups are kept.
	InvalidDescriptions int
}

// Parse reads a checkgroups from its Control header value and its body,
// an application/news-checkgroups entity (RFC 5537 §4.3) that the caller
// has taken out of any MIME structure. The header is
// `checkgroups [scope…] [#serial]`; without a scope, the scope is the
// top-level hierarchies of the listed groups. The serial may have any
// number of digits (§5.2.3). Each body line is a newsgroups line: a group
// name, blanks, and a description, whose " (Moderated)" suffix marks a
// moderated group. A description that breaks the character rules is
// dropped and counted, and the group kept. Lines whose name breaks the
// group-name rules, that repeat an earlier group, or whose group lies
// outside the scope are skipped and counted. Blank lines are ignored. A
// body over the limits is ErrTooLarge, and a scope of more than MaxHierarchies is
// another error.
func Parse(control string, body []byte, limits Limits) (Message, error) {
	limits = limits.orDefaults()
	fields := strings.Fields(control)
	if len(fields) == 0 || !strings.EqualFold(fields[0], "checkgroups") {
		return Message{}, errors.New("not a checkgroups control message")
	}
	var message Message
	args := fields[1:]
	if n := len(args); n > 0 && strings.HasPrefix(args[n-1], "#") {
		digits := args[n-1][1:]
		if len(digits) == 0 || strings.Trim(digits, "0123456789") != "" {
			return Message{}, fmt.Errorf("invalid checkgroups serial number %q", logtext.Value(args[n-1]))
		}
		message.Serial = strings.TrimLeft(digits, "0")
		if message.Serial == "" {
			message.Serial = "0"
		}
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
			name, description, moderated := groups.ParseNewsgroupsLine(line)
			_, repeated := seen[name]
			if !groups.ValidName(name) || repeated {
				message.Skipped++
				continue
			}
			seen[name] = struct{}{}
			if groups.CheckDescription(description) != nil {
				message.InvalidDescriptions++
				description = ""
			}
			listed = append(listed, groups.Group{Name: name, Moderated: moderated, Description: description})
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
	if n := len(message.Scope.include.names) + len(message.Scope.exclude.names); n > MaxHierarchies {
		return Message{}, fmt.Errorf("a scope of %d hierarchies, more than %d", n, MaxHierarchies)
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

// Command is what a line of a group apply batch does, and its first word.
type Command string

const (
	Add      Command = "add"
	Remove   Command = "remove"
	Moderate Command = "moderate"
	Describe Command = "describe"
)

// Change is one line of a group apply batch. Description is that of an add or
// describe.
type Change struct {
	Command     Command
	Name        string
	Moderated   bool
	Description string
	// Before is the group as the site carries it. An add has none.
	Before groups.Group
}

// String is the change as a group apply line. An add with a description
// always writes its moderation flag first, so a description that starts
// with "moderated" is not read as the flag. A checkgroups says nothing
// about the submission form, so no line names one: a moderate line keeps
// the form the group has, and an added group gets the default.
func (c Change) String() string {
	switch c.Command {
	case Add:
		switch {
		case c.Description != "" && c.Moderated:
			return "add " + c.Name + " moderated " + c.Description
		case c.Description != "":
			return "add " + c.Name + " unmoderated " + c.Description
		case c.Moderated:
			return "add " + c.Name + " moderated"
		}
		return "add " + c.Name
	case Moderate:
		return "moderate " + c.Name + " " + strconv.FormatBool(c.Moderated)
	case Describe:
		return "describe " + c.Name + " " + c.Description
	default:
		return string(c.Command) + " " + c.Name
	}
}

// Changes compares the listed groups with the carried catalogue inside
// the scope. It returns the adds of listed groups not carried, with their
// descriptions, then the removals of carried groups in the scope that are
// not listed, then the moderation changes, then the description changes,
// each sorted by name. A listed group without a description changes no
// description. Groups outside the scope are never named, nor are those with
// reserved names, which are not the hierarchies' to change. listed must be inside
// the scope, as Parse returns it.
func Changes(carried groups.Catalogue, scope Scope, listed []groups.Group) []Change {
	var adds, removes, moderates, describes []Change
	wanted := make(map[string]bool, len(listed))
	for _, group := range listed {
		if groups.IsReserved(group.Name) {
			continue
		}
		wanted[group.Name] = true
		current, found := carried.Lookup(group.Name)
		if !found {
			adds = append(adds, Change{Command: Add, Name: group.Name, Moderated: group.Moderated,
				Description: group.Description})
			continue
		}
		if current.Moderated != group.Moderated {
			moderates = append(moderates, Change{Command: Moderate, Name: group.Name, Moderated: group.Moderated, Before: current})
		}
		if group.Description != "" && current.Description != group.Description {
			describes = append(describes, Change{Command: Describe, Name: group.Name, Description: group.Description, Before: current})
		}
	}
	for _, group := range carried.Entries() {
		if scope.Contains(group.Name) && !wanted[group.Name] && !groups.IsReserved(group.Name) {
			removes = append(removes, Change{Command: Remove, Name: group.Name, Before: group})
		}
	}
	byName := func(a, b Change) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(adds, byName)
	slices.SortFunc(moderates, byName)
	slices.SortFunc(describes, byName)
	return slices.Concat(adds, removes, moderates, describes)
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

// Holds reports whether the site carries a group in the hierarchy.
func (c CarriedSet) Holds(hierarchy string) bool {
	_, carried := c.prefixes[hierarchy]
	return carried
}

// NewIn returns the included hierarchies of a scope in which the site carries no group,
// in the order of the text, which is as Scope.String writes it. It does not check the
// text again: a list has many of them.
func (c CarriedSet) NewIn(scope string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for name := range Included(scope) {
			if !c.Holds(name) && !yield(name) {
				return
			}
		}
	}
}

// Included returns the hierarchies that a scope includes, in the order of the text, which
// is as Scope.String writes it. It does not check the text.
func Included(scope string) iter.Seq[string] {
	return tokens(scope, false)
}

// IncludedFirst returns the tokens of a scope as Scope.String writes it, but those that
// it excludes at the end.
func IncludedFirst(scope string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, excluded := range []bool{false, true} {
			for name := range tokens(scope, excluded) {
				if !yield(name) {
					return
				}
			}
		}
	}
}

// tokens returns those tokens of a scope that it excludes, or else the others.
func tokens(scope string, excluded bool) iter.Seq[string] {
	return func(yield func(string) bool) {
		for token := range strings.SplitSeq(scope, " ") {
			if token != "" && (token[0] == '!') == excluded && !yield(token) {
				return
			}
		}
	}
}

// ScriptInput is what Script writes about one pending checkgroups.
type ScriptInput struct {
	// Site and Binary are the site directory and the gonn binary the
	// script uses unless GONN_SITE and GONN override them.
	Site, Binary string
	MessageID    string
	Scope        Scope
	// Serial is empty without a serial number.
	Serial string
	Date   time.Time
	Sender string
	// Signature says what the check of the signature found.
	Signature string
	Skipped   int
	// New lists the scope hierarchies the site carries no group in.
	New        []string
	Comparison Comparison
}

// Applicable returns the changes as group apply takes them, and the groups whose
// description it leaves out. group apply's request is JSON, which cannot carry
// a description that is not UTF-8, and group apply reads a "#" where a
// description starts as a comment. One with a character that acts without being seen
// could make a line look like another one to the operator who reads the script. An add
// goes without such a description, and a describe is dropped.
func Applicable(all []Change) (changes []Change, leftOut []string) {
	for _, change := range all {
		if change.Description != "" && (!utf8.ValidString(change.Description) ||
			change.Description[0] == '#' || articletext.HidesText(change.Description)) {
			leftOut = append(leftOut, change.Name)
			if change.Command == Describe {
				continue
			}
			change.Description = ""
		}
		changes = append(changes, change)
	}
	return changes, leftOut
}

// Comparison is what a checkgroups would change in a catalogue. The script and the
// page of the web admin interface are both made from it.
type Comparison struct {
	// Changes are as Applicable gives them, in the order of the function Changes.
	Changes []Change
	// LeftOut has the groups whose listed description cannot be used.
	LeftOut []string
}

// Compare compares the listed groups with the carried catalogue inside the scope, as
// Changes does, and keeps what group apply can do.
func Compare(carried groups.Catalogue, scope Scope, listed []groups.Group) Comparison {
	changes, leftOut := Applicable(Changes(carried, scope, listed))
	return Comparison{Changes: changes, LeftOut: leftOut}
}

// Counts are the numbers of changes of each command.
type Counts struct {
	Add      int `json:"add"`
	Remove   int `json:"remove"`
	Moderate int `json:"moderate"`
	Describe int `json:"describe"`
}

// CountsOf counts changes.
func CountsOf(changes []Change) Counts {
	var counts Counts
	for _, change := range changes {
		switch change.Command {
		case Add:
			counts.Add++
		case Remove:
			counts.Remove++
		case Moderate:
			counts.Moderate++
		case Describe:
			counts.Describe++
		}
	}
	return counts
}

// Choice says which changes of a Comparison are to be made, by their command.
type Choice struct {
	Add      Part `json:"add"`
	Remove   Part `json:"remove"`
	Moderate Part `json:"moderate"`
	Describe Part `json:"describe"`
}

// Part is the choice among the changes of one command, by the names of their groups:
// Only those, or all Except those. One of the two is there, and it may be empty.
// Whoever chooses sends the shorter one.
type Part struct {
	Only   []string `json:"only,omitzero"`
	Except []string `json:"except,omitzero"`
}

// Choose returns the chosen changes, in their order. A name without a change of that
// command, or one that comes twice, is an error.
func (c Comparison) Choose(choice Choice) ([]Change, error) {
	type part struct {
		named  map[string]bool
		except bool
	}
	parts := map[Command]part{}
	for command, given := range map[Command]Part{Add: choice.Add, Remove: choice.Remove, Moderate: choice.Moderate, Describe: choice.Describe} {
		if (given.Only == nil) == (given.Except == nil) {
			return nil, fmt.Errorf("the choice of groups to %s must say either which ones, or which ones not", command)
		}
		names := slices.Concat(given.Only, given.Except)
		named := make(map[string]bool, len(names))
		for _, name := range names {
			if named[name] {
				return nil, fmt.Errorf("the choice names %q twice among the groups to %s", name, command)
			}
			named[name] = true
		}
		parts[command] = part{named, given.Except != nil}
	}
	var chosen []Change
	for _, change := range c.Changes {
		part := parts[change.Command]
		if part.named[change.Name] != part.except {
			chosen = append(chosen, change)
		}
		delete(part.named, change.Name)
	}
	for command, part := range parts {
		for name := range part.named {
			return nil, fmt.Errorf("the choice names %q, which is not among the groups to %s", name, command)
		}
	}
	return chosen, nil
}

// Script writes the POSIX shell script that applies the changes with one
// group apply command and then dismisses the pending entry. Every value on
// a command line is single-quoted. The changes go in a heredoc with a
// quoted delimiter, so nothing in it expands; each of its lines starts
// with a change keyword and a validated group name, and a description
// holds no line end, so none can end it early. A header line names the
// groups whose description is left out (Applicable). Text from the message
// (the sender) appears only in comments, as one line that is safe to show on a
// terminal.
func Script(in ScriptInput) string {
	changes, leftOut, counts := in.Comparison.Changes, in.Comparison.LeftOut, CountsOf(in.Comparison.Changes)
	serial := "none"
	if in.Serial != "" {
		serial = in.Serial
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
	s.WriteString("# then run it with sh. The last command records the serial as applied\n")
	s.WriteString("# and dismisses the pending entry.\n")
	s.WriteString("#\n")
	comment(&s, "Scope", in.Scope.String())
	comment(&s, "Serial", serial)
	comment(&s, "Date", date)
	comment(&s, "Sender", articletext.SafeLine(in.Sender, maxSenderBytes))
	comment(&s, "Signature", in.Signature)
	comment(&s, "Message-ID", in.MessageID)
	comment(&s, "Skipped lines", fmt.Sprintf("%d (invalid group names, repeats, or groups outside the scope)", in.Skipped))
	if len(in.New) > 0 {
		comment(&s, "WARNING", "this site carries no group in "+strings.Join(in.New, ", ")+
			"; applying this script adds the whole hierarchy")
	}
	if len(leftOut) > 0 {
		comment(&s, "Descriptions left out, not UTF-8, starting with #, or with characters that cannot be seen", strings.Join(leftOut, ", "))
	}
	comment(&s, "Changes", fmt.Sprintf("%d to add, %d to remove, %d to re-moderate, %d to describe",
		counts.Add, counts.Remove, counts.Moderate, counts.Describe))
	s.WriteString("\n")
	s.WriteString("\"$GONN\" group apply --site \"$SITE\" <<'EOF'\n")
	for _, change := range changes {
		s.WriteString(change.String())
		s.WriteByte('\n')
	}
	s.WriteString("EOF\n")
	fmt.Fprintf(&s, "\"$GONN\" group control approve --applied --site \"$SITE\" %s\n", quote(in.MessageID))
	return s.String()
}

// OlderSerial reports whether a checkgroups with serial is older than one
// with the serial than: smaller as a decimal number of any length, or
// without one (RFC 5537 §5.2.3). Nothing is older than an empty than.
func OlderSerial(serial, than string) bool {
	if serial == "" || than == "" {
		return than != ""
	}
	serial, than = strings.TrimLeft(serial, "0"), strings.TrimLeft(than, "0")
	if len(serial) != len(than) {
		return len(serial) < len(than)
	}
	return serial < than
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
