// Package proposals says what gonn proposes to do with a group that the site does
// not carry, and why. It decides nothing: only the operator does.
package proposals

import (
	"errors"
	"fmt"
	"strings"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/junklist"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// Default is the decision that gonn proposes.
type Default string

const (
	// Create creates the group.
	Create Default = "create"
	// Junk puts the group alone on the junk list.
	Junk Default = "junk"
	// JunkHierarchy puts the whole hierarchy of the group on the junk list.
	JunkHierarchy Default = "junk_hierarchy"
)

// There is nothing to propose for a group that the site carries, or that the
// operator decided against.
var (
	ErrCarried  = errors.New("the site carries the group")
	ErrJunkList = errors.New("the junk list has the group")
)

// Newgroup is a newgroup message that waits for the operator.
type Newgroup struct {
	Moderated bool
	// Good is whether it has a good signature. It waits all the same if it could
	// not be applied.
	Good bool
}

// Proposal is what gonn proposes for a group.
type Proposal struct {
	Default Default
	// Reason is why, for the operator.
	Reason string
	// Hierarchy is the first part of the name, or the pattern of Key.
	Hierarchy string
	// Key is whether a key that is on signs the messages for the group.
	Key bool
	// Similar is a carried group whose name differs only in case or in one
	// letter, or empty.
	Similar string
	// Moderated is whether the group is to be moderated. MaybeModerated says
	// that no message tells, but that all articles are approved: ask then.
	Moderated, MaybeModerated bool
}

// Site is what the proposals depend on. It can be used concurrently.
type Site struct {
	carried     groups.Catalogue
	junk        junklist.List
	keyFor      func(group string) (pattern string, on bool)
	hierarchies map[string]struct{}
	names       nameIndex
}

// NewSite prepares for many calls of Propose. keyFor returns the pattern of a key
// that is on and is good for the group (controlkeys.Set.PatternFor).
func NewSite(carried groups.Catalogue, junk junklist.List, keyFor func(group string) (pattern string, on bool)) *Site {
	site := &Site{carried: carried, junk: junk, keyFor: keyFor, hierarchies: Hierarchies(carried), names: newNameIndex()}
	for _, group := range carried.Entries() {
		site.names.add(group.Name)
	}
	return site
}

// Undecided returns an error if the site carries the group or if the junk list
// has it.
func Undecided(carried groups.Catalogue, junk junklist.List, group string) error {
	if _, found := carried.Lookup(group); found {
		return ErrCarried
	}
	if junk.Match(group) {
		return ErrJunkList
	}
	return nil
}

// Propose returns the proposal for a group, or the error of Undecided. seen is
// its row in the table of unknown groups, and zero without one. newgroup is nil
// if none waits.
//
// The first reason that fits counts. A signed list says which groups exist, so in
// a hierarchy with a key the group is likely an invention, and an unsigned
// newgroup likely forged. A similar name is likely an error. With neither, a
// newgroup is a reason to create the group, and so is a hierarchy that the site
// carries.
func (s *Site) Propose(group string, seen unknowngroups.Group, newgroup *Newgroup) (Proposal, error) {
	if err := Undecided(s.carried, s.junk, group); err != nil {
		return Proposal{}, err
	}
	p := Proposal{Hierarchy: Hierarchy(group)}
	var caseOnly bool
	p.Similar, caseOnly = s.names.similar(group)
	if newgroup != nil {
		p.Moderated = newgroup.Moderated
	} else {
		p.MaybeModerated = seen.Articles > 0 && seen.Approved == seen.Articles
	}
	_, carried := s.hierarchies[p.Hierarchy]
	pattern, key := s.keyFor(group)
	switch {
	case key:
		p.Default, p.Hierarchy, p.Key = Junk, pattern, true
		p.Reason = fmt.Sprintf("the key for %s is on, and its signed list says which groups exist", pattern)
		switch {
		case newgroup != nil && newgroup.Good:
			p.Reason = fmt.Sprintf("the key for %s is on, but the signed newgroup could not be applied", pattern)
		case newgroup != nil:
			p.Reason += "; the newgroup without a good signature is likely forged"
		}
	case p.Similar != "" && caseOnly:
		p.Default, p.Reason = Junk, fmt.Sprintf("the name differs only in case from %s, which the site carries", p.Similar)
	case p.Similar != "":
		p.Default, p.Reason = Junk, fmt.Sprintf("the name differs only in one letter from %s, which the site carries", p.Similar)
	case newgroup != nil:
		p.Default, p.Reason = Create, "a newgroup waits for review"
	case carried:
		p.Default, p.Reason = Create, fmt.Sprintf("the site carries groups in %s", p.Hierarchy)
	default:
		p.Default, p.Reason = JunkHierarchy, fmt.Sprintf("the site carries no group in %s", p.Hierarchy)
	}
	return p, nil
}

// Hierarchies returns the hierarchies in which the site carries a group.
func Hierarchies(carried groups.Catalogue) map[string]struct{} {
	set := map[string]struct{}{}
	for _, group := range carried.Entries() {
		set[Hierarchy(group.Name)] = struct{}{}
	}
	return set
}

// Hierarchy returns the first part of a name.
func Hierarchy(group string) string {
	first, _, _ := strings.Cut(group, ".")
	return first
}
