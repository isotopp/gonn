// Package junklist holds the patterns of the groups that the operator decided
// against. gonn keeps no article that names only such groups, and does not
// propose to create them. Whoever asks the list has to look for a carried group
// first: that one is never affected.
package junklist

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/sitefile"
)

const (
	// File is the file in the site directory that holds the list.
	File = "junk-groups.txt"
	// MaxPatterns is how many patterns the list has at most.
	MaxPatterns = groups.MaxUnknown
	// MaxPattern is the longest pattern in bytes.
	MaxPattern = groups.MaxNameBytes
	// MaxBytes bounds the file, with its comments.
	MaxBytes = 1 << 20

	what = "junk list"
)

// header begins a file that gonn makes.
const header = `# The junk list: unknown groups that gonn neither keeps articles for nor
# proposes, one pattern per line. A pattern with ! is an exception.
# "gonn group junk add" and "remove" change it. After a change by hand, run
# "gonn reload".
`

// List is a junk list. The zero List is empty. A List does not change: Add and
// Remove return a new one.
type List struct {
	// text is the file, with the comments of the operator.
	text string
	// patterns are the patterns in the order of the file, each once.
	patterns []string
	// names and hierarchies have the patterns by their name, for hierarchies
	// without the ".*". The value is false for an exception. all is for "*".
	names, hierarchies map[string]bool
	all                *bool
	// depth is the number of components of the longest name in hierarchies.
	depth int
}

// Parse reads a list: one group pattern per line, blank lines, and lines that
// start with "#". An error names the line.
func Parse(data []byte) (List, error) {
	text, err := sitefile.ParseText(what, MaxBytes, data)
	if err != nil {
		return List{}, err
	}
	list := List{text: text, names: map[string]bool{}, hierarchies: map[string]bool{}}
	for i, line := range strings.Split(text, "\n") {
		if line = pattern(line); line == "" {
			continue
		}
		if err := list.put(line); err != nil {
			return List{}, fmt.Errorf("line %d of the %s: %w", i+1, what, err)
		}
	}
	return list, nil
}

// pattern returns the pattern in a line of the file, or "" if it has none.
func pattern(line string) string {
	if line = strings.Trim(line, " \t"); strings.HasPrefix(line, "#") {
		return ""
	}
	return line
}

// Load reads the list in the site directory. Without the file it is empty.
func Load(site string) (List, error) {
	path := filepath.Join(site, File)
	data, found, err := sitefile.ReadText(path, what, MaxBytes)
	if err != nil || !found {
		return List{}, err
	}
	list, err := Parse(data)
	if err != nil {
		return List{}, fmt.Errorf("%s: %w", path, err)
	}
	return list, nil
}

// Save writes the list to the site directory.
func (l List) Save(site string) error {
	return sitefile.ReplaceFile(filepath.Join(site, File), []byte(l.text))
}

// SameText reports whether both lists have the same file, comments included.
func (l List) SameText(other List) bool { return l.text == other.text }

// put adds a pattern to a list that is being made. One that is there already
// changes nothing.
func (l *List) put(pattern string) error {
	if len(pattern) > MaxPattern {
		return fmt.Errorf("the pattern has more than %d bytes", MaxPattern)
	}
	if strings.Contains(pattern, ",") {
		return fmt.Errorf("%q: want one pattern", pattern)
	}
	if _, err := groups.Compile(pattern); err != nil {
		return err
	}
	name, exception := strings.CutPrefix(pattern, "!")
	junk, there := l.lookup(name)
	if there {
		if junk == exception {
			return fmt.Errorf("%s contradicts %s, which is on the list", pattern, opposite(pattern))
		}
		return nil
	}
	if len(l.patterns) == MaxPatterns {
		return fmt.Errorf("the list has more than %d patterns; use one for a whole hierarchy, such as alt.example.*", MaxPatterns)
	}
	l.patterns = append(l.patterns, pattern)
	junk = !exception
	if name == "*" {
		l.all = &junk
	} else if hierarchy, ok := strings.CutSuffix(name, ".*"); ok {
		l.hierarchies[hierarchy] = junk
		l.depth = max(l.depth, 1+strings.Count(hierarchy, "."))
	} else {
		l.names[name] = junk
	}
	return nil
}

// lookup finds a pattern, given without its "!".
func (l List) lookup(name string) (junk, there bool) {
	if name == "*" {
		return l.all != nil && *l.all, l.all != nil
	}
	if hierarchy, ok := strings.CutSuffix(name, ".*"); ok {
		junk, there = l.hierarchies[hierarchy]
		return junk, there
	}
	junk, there = l.names[name]
	return junk, there
}

func opposite(pattern string) string {
	if name, exception := strings.CutPrefix(pattern, "!"); exception {
		return name
	}
	return "!" + pattern
}

// Patterns returns the patterns, in the order of the file.
func (l List) Patterns() []string { return slices.Clone(l.patterns) }

// Match reports whether the list has the group. As with every list of group
// patterns, the one with the most components counts. It looks up the name and
// the hierarchies above it, so its time does not depend on the length of the
// list.
func (l List) Match(group string) bool {
	junk, _ := l.match(group)
	return junk
}

// match also returns the pattern that decides, without its "!", or "".
func (l List) match(group string) (junk bool, by string) {
	if len(l.patterns) == 0 {
		return false, ""
	}
	if junk, there := l.names[group]; there {
		return junk, group
	}
	if l.all != nil {
		junk, by = *l.all, "*"
	}
	end := 0
	for range l.depth {
		dot := strings.IndexByte(group[end:], '.')
		if dot < 0 {
			break
		}
		if found, there := l.hierarchies[group[:end+dot]]; there {
			junk, by = found, group[:end+dot]+".*"
		}
		end += dot + 1
	}
	return junk, by
}

// Split returns the patterns in arguments, each of which can have several with
// commas between them, as in a subscription.
func Split(args []string) ([]string, error) {
	var patterns []string
	for _, arg := range args {
		for pattern := range strings.SplitSeq(arg, ",") {
			if pattern = strings.TrimSpace(pattern); pattern == "" {
				return nil, fmt.Errorf("%q has an empty pattern", arg)
			}
			patterns = append(patterns, pattern)
		}
	}
	if len(patterns) == 0 {
		return nil, errors.New("expected at least one group pattern, such as alt.example or alt.example.*")
	}
	return patterns, nil
}

// Add returns the list with the patterns, and those that were not there. It adds
// all or none.
func (l List) Add(patterns []string) (next List, added []string, err error) {
	next = l.clone()
	for _, pattern := range patterns {
		before := len(next.patterns)
		if err := next.put(pattern); err != nil {
			return l, nil, err
		}
		if len(next.patterns) > before {
			added = append(added, pattern)
		}
	}
	if len(added) == 0 {
		return l, nil, nil
	}
	if next.text == "" {
		next.text = header
	}
	next.text += strings.Join(added, "\n") + "\n"
	// What cannot be read again must not be written.
	if len(next.text) > MaxBytes {
		return l, nil, fmt.Errorf("the %s would be larger than %d KiB", what, MaxBytes>>10)
	}
	return next, added, nil
}

// Remove returns the list without the patterns. All must be there. Comments
// stay.
func (l List) Remove(patterns []string) (List, error) {
	gone := map[string]bool{}
	for _, pattern := range patterns {
		if !slices.Contains(l.patterns, pattern) {
			err := fmt.Errorf("%s is not on the %s", pattern, what)
			if junk, by := l.match(pattern); junk {
				err = fmt.Errorf("%w; %s covers it, and !%s would be an exception", err, by, pattern)
			}
			return l, err
		}
		gone[pattern] = true
	}
	var text strings.Builder
	for line := range strings.Lines(l.text) {
		if !gone[pattern(strings.TrimSuffix(line, "\n"))] {
			text.WriteString(line)
		}
	}
	return Parse([]byte(text.String()))
}

func (l List) clone() List {
	next := List{text: l.text, patterns: slices.Clone(l.patterns), names: map[string]bool{}, hierarchies: map[string]bool{}, all: l.all, depth: l.depth}
	for name, junk := range l.names {
		next.names[name] = junk
	}
	for name, junk := range l.hierarchies {
		next.hierarchies[name] = junk
	}
	return next
}

// widerMatch reports whether the list would have the groups of a pattern, given
// without its "!", if it had no pattern with as many components.
func (l List) widerMatch(name string) bool {
	if name == "*" {
		return false
	}
	for name = strings.TrimSuffix(name, ".*"); ; {
		dot := strings.LastIndexByte(name, '.')
		if dot < 0 {
			return l.all != nil && *l.all
		}
		name = name[:dot]
		if junk, there := l.hierarchies[name]; there {
			return junk
		}
	}
}

// Subscription returns the list as the end of a subscription at a peer that
// sends articles to this site: what the list has is excluded, and its exceptions
// are not. The carried groups that it excludes are named after that, because the
// peer does not know that they are carried. A carried group that is on the list
// by its own name alone is not in the line: neither its exclusion, nor the name,
// which would ask for the group.
//
// In gonn the pattern with the most components counts, wherever it is, and in the
// newsfeeds file of INN the last one that matches. So the terms go from the least
// to the most components, and mean the same in both, at the end of a
// subscription.
func (l List) Subscription(carried []string) string {
	type term struct {
		text  string
		depth int
	}
	var terms []term
	for _, pattern := range l.patterns {
		name, exception := strings.CutPrefix(pattern, "!")
		if exception && !l.widerMatch(name) {
			continue // It would add a group to the subscription.
		}
		depth := 0
		if name != "*" {
			depth = 1 + strings.Count(strings.TrimSuffix(name, ".*"), ".")
		}
		terms = append(terms, term{opposite(pattern), depth})
	}
	slices.SortStableFunc(terms, func(a, b term) int { return cmp.Or(a.depth-b.depth, strings.Compare(a.text, b.text)) })
	matched := slices.DeleteFunc(slices.Clone(carried), func(name string) bool { return !l.Match(name) })
	slices.Sort(matched)
	var out []string
	for _, term := range terms {
		// A pattern that is just one carried group excludes nothing else.
		if name, excludes := strings.CutPrefix(term.text, "!"); excludes {
			if _, found := slices.BinarySearch(matched, name); found {
				continue
			}
		}
		out = append(out, term.text)
	}
	for _, name := range matched {
		if _, by := l.match(name); by != name || l.widerMatch(name) {
			out = append(out, name)
		}
	}
	return strings.Join(out, ",")
}
