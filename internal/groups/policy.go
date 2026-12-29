package groups

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Policy matches subscription and reader access patterns. An empty policy
// selects no groups.
type Policy struct {
	patterns []pattern
}

type pattern struct {
	name        string
	descendants bool
	deny        bool
	specificity int
}

// Compile parses a comma-separated policy. A pattern is an exact name,
// a hierarchy followed by ".*", or "*" for all groups. A leading "!"
// excludes matching groups.
func Compile(expression string) (Policy, error) {
	if strings.TrimSpace(expression) == "" {
		return Policy{}, nil
	}
	var policy Policy
	for token := range strings.SplitSeq(expression, ",") {
		token = strings.TrimSpace(token)
		name, deny := strings.CutPrefix(token, "!")
		if name == "*" {
			policy.patterns = append(policy.patterns, pattern{descendants: true, deny: deny})
			continue
		}
		name, descendants := strings.CutSuffix(name, ".*")
		if !ValidName(name) {
			return Policy{}, fmt.Errorf("invalid group pattern %q", token)
		}
		specificity := 1 + strings.Count(name, ".")
		if descendants {
			name += "."
		}
		policy.patterns = append(policy.patterns, pattern{name: name, descendants: descendants, deny: deny, specificity: specificity})
	}
	return policy, nil
}

// Match reports whether the policy selects name. The matching pattern with
// the most literal group components wins, with exclusion breaking a tie.
func (p Policy) Match(name string) bool {
	best := -1
	allowed := false
	for _, candidate := range p.patterns {
		if candidate.specificity < best || !candidate.matches(name) {
			continue
		}
		if candidate.specificity > best || candidate.deny {
			best = candidate.specificity
			allowed = !candidate.deny
		}
	}
	return allowed
}

// Wildmat returns a wildmat (RFC 3977 §4) that selects the same groups, or
// "" if the policy can select none. In a wildmat the last matching term
// counts, so the terms go from the least to the most specific, exclusions
// last among equals. A wildmat cannot start with an exclusion, and one at
// the start has nothing to exclude, so those are left out.
func (p Policy) Wildmat() string {
	ordered := slices.Clone(p.patterns)
	slices.SortStableFunc(ordered, func(a, b pattern) int {
		if order := cmp.Compare(a.specificity, b.specificity); order != 0 || a.deny == b.deny {
			return order
		}
		if a.deny {
			return 1
		}
		return -1
	})
	var terms []string
	for _, pattern := range ordered {
		term := pattern.name
		if pattern.descendants {
			term += "*"
		}
		if pattern.deny {
			if len(terms) == 0 {
				continue
			}
			term = "!" + term
		}
		terms = append(terms, term)
	}
	return strings.Join(terms, ",")
}

func (p pattern) matches(name string) bool {
	if p.descendants {
		return len(name) > len(p.name) && strings.HasPrefix(name, p.name)
	}
	return name == p.name
}

// MatchAny reports whether at least one group in a crosspost matches.
func (p Policy) MatchAny(names []string) bool {
	for _, name := range names {
		if p.Match(name) {
			return true
		}
	}
	return false
}

// names reports whether a pattern is name itself and does not exclude it.
func (p Policy) names(name string) bool {
	return slices.ContainsFunc(p.patterns, func(candidate pattern) bool {
		return candidate.name == name && !candidate.descendants && !candidate.deny
	})
}

// mentions reports whether a pattern other than "*" selects or excludes name.
func (p Policy) mentions(name string) bool {
	return slices.ContainsFunc(p.patterns, func(candidate pattern) bool {
		return candidate.specificity > 0 && candidate.matches(name)
	})
}

// StorageRule applies one group policy to the whole crosspost.
type StorageRule struct {
	Groups      Policy
	Destination string
}

// SelectStorageDestination evaluates rules in the given configuration order.
func SelectStorageDestination(rules []StorageRule, names []string) (string, bool) {
	for _, rule := range rules {
		if rule.Groups.MatchAny(names) {
			return rule.Destination, true
		}
	}
	return "", false
}

// SelectControlDestination is SelectStorageDestination for a control message
// that is filed in controlGroup instead of the groups it names. A rule with a
// pattern for the control group, such as control.cancel or control.*, takes
// or excludes the message by that pattern. Any other rule goes by names, also
// one with the pattern "*". So rules that do not mention control groups store
// a control message where they store other articles in the same groups. If no
// rule takes the message that way, names alone decide.
func SelectControlDestination(rules []StorageRule, controlGroup string, names []string) (string, bool) {
	for _, rule := range rules {
		filed := names
		if rule.Groups.mentions(controlGroup) {
			filed = []string{controlGroup}
		}
		if rule.Groups.MatchAny(filed) {
			return rule.Destination, true
		}
	}
	return SelectStorageDestination(rules, names)
}

// SelectsBelow reports whether the policy selects every group that there can
// be below hierarchy, apart from those that excepted reports. The group named
// like the hierarchy itself is not below it.
func (p Policy) SelectsBelow(hierarchy string, excepted func(name string) bool) bool {
	// Groups that the same patterns match are alike, so one name for each
	// exclusion, and one that no pattern below the hierarchy matches, stand
	// for all. No pattern has a component "*".
	const other = "*"
	prefix := hierarchy + "."
	names := []string{prefix + other}
	for _, candidate := range p.patterns {
		if candidate.deny && strings.HasPrefix(candidate.name, prefix) {
			name := candidate.name
			if candidate.descendants {
				name += other
			}
			names = append(names, name)
		}
	}
	return !slices.ContainsFunc(names, func(name string) bool { return !excepted(name) && !p.Match(name) })
}
