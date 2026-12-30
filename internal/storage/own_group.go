package storage

import "fmt"

// NoPlaceFor says why an own group (groups.IsOwn) has no place to be stored, or
// nil if it has one: the metabuf of the same name. No storage rule may use that,
// since what strangers send would push out the articles there.
func (s Snapshot) NoPlaceFor(group string) error {
	if len(s.activeMembers(group)) == 0 {
		return fmt.Errorf("article storage has no metabuf %s with an active buffer", group)
	}
	return s.ruleInto(group)
}

// ruleInto returns an error if a rule uses the metabuf of an own group.
func (s Snapshot) ruleInto(group string) error {
	for _, rule := range s.Config.Rules {
		if rule.Destination == group {
			return fmt.Errorf("storage rule %q uses the metabuf %[2]s, which the group %[2]s needs for itself", rule.Name, group)
		}
	}
	return nil
}

// HoldsOnly reports whether a cycbuff can hold no articles but those of an own
// group, whether or not gonn files articles there now.
func (s Snapshot) HoldsOnly(buffer, group string) bool {
	return s.metabufOf(buffer) == group && s.ruleInto(group) == nil
}
