package groups

import (
	"fmt"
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
