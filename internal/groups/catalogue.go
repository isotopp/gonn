package groups

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
)

// Group describes a carried newsgroup. Description is the text LIST
// NEWSGROUPS shows, empty for none; it follows CheckDescription.
// Submission is plain or empty in a catalogue, which stores the default,
// wrapped, as empty; SubmissionForm returns the form to use.
type Group struct {
	Name        string     `yaml:"name"`
	Moderated   bool       `yaml:"moderated"`
	Submission  Submission `yaml:"submission,omitempty"`
	Description string     `yaml:"description,omitempty"`
}

// Catalogue is an immutable snapshot of the site's carried groups, as
// groups.yaml names them. The control groups, which every site has, and the own groups are
// only in what Readable and ReadableEntries return. The zero Catalogue represents
// a site with no carried groups.
type Catalogue struct {
	groups map[string]Group
	// own is set by WithOwn. A changed copy of the catalogue is without it.
	own []Group
}

func NewCatalogue(entries []Group) (Catalogue, error) {
	catalogue := Catalogue{groups: make(map[string]Group, len(entries))}
	for _, group := range entries {
		group, err := group.checked()
		if err != nil {
			return Catalogue{}, err
		}
		if _, exists := catalogue.groups[group.Name]; exists {
			return Catalogue{}, fmt.Errorf("duplicate group %q", group.Name)
		}
		catalogue.groups[group.Name] = group
	}
	return catalogue, nil
}

func (c Catalogue) Lookup(name string) (Group, bool) {
	group, found := c.groups[name]
	return group, found
}

// Equal reports whether two snapshots have the same carried groups,
// moderation states, submission forms and descriptions.
func (c Catalogue) Equal(other Catalogue) bool {
	return maps.Equal(c.groups, other.groups)
}

func (c Catalogue) Entries() []Group {
	entries := make([]Group, 0, len(c.groups))
	for _, name := range slices.Sorted(maps.Keys(c.groups)) {
		entries = append(entries, c.groups[name])
	}
	return entries
}

// Matching returns the number of carried groups for which match is true, and the
// first limit of them by name.
func (c Catalogue) Matching(match func(name string) bool, limit int) (first []string, count int) {
	names := []string{}
	for name := range c.groups {
		if match(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names[:min(limit, len(names))], len(names)
}

// Len is the number of carried groups.
func (c Catalogue) Len() int { return len(c.groups) }

// Having returns the carried groups, in no order, whose name or description has each
// of the words, in any case.
func (c Catalogue) Having(words []string) iter.Seq[Group] {
	lower := make([]string, len(words))
	for i, word := range words {
		lower[i] = strings.ToLower(word)
	}
	return func(yield func(Group) bool) {
		for _, group := range c.groups {
			if group.has(lower) && !yield(group) {
				return
			}
		}
	}
}

// has reports whether the name or the description has each word, which is in lower case.
func (g Group) has(words []string) bool {
	if len(words) == 0 {
		return true
	}
	name, description := strings.ToLower(g.Name), strings.ToLower(g.Description)
	for _, word := range words {
		if !strings.Contains(name, word) && !strings.Contains(description, word) {
			return false
		}
	}
	return true
}

func (c Catalogue) WithGroup(group Group) (Catalogue, error) {
	group, err := group.checked()
	if err != nil {
		return Catalogue{}, err
	}
	next := make(map[string]Group, len(c.groups)+1)
	maps.Copy(next, c.groups)
	next[group.Name] = group
	return Catalogue{groups: next}, nil
}

func (c Catalogue) WithoutGroup(name string) Catalogue {
	next := maps.Clone(c.groups)
	delete(next, name)
	return Catalogue{groups: next}
}

// MaxNameBytes is the longest name of a group that gonn takes from strangers.
// No command of NNTP can have a longer argument (RFC 3977 section 3.1), so
// nobody could select a group with a longer one.
const MaxNameBytes = 497

// ValidName reports whether a group name follows the RFC 5536 component
// syntax. Names of existing groups may include digits and uppercase letters.
func ValidName(name string) bool {
	componentStart := true
	for _, ch := range name {
		switch {
		case ch == '.':
			if componentStart {
				return false
			}
			componentStart = true
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9',
			ch == '+', ch == '-', ch == '_':
			componentStart = false
		default:
			return false
		}
	}
	return !componentStart
}
