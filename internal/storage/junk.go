package storage

import (
	"errors"
	"fmt"

	"gonn/internal/groups"
)

var errNoJunkBuffer = errors.New("article storage has no metabuf junk with an active buffer")

// JunkOff says why the group groups.Junk has no place to be stored, or nil if
// it has one: the metabuf of the same name. No storage rule may use that, since
// what strangers send for unknown groups would push out the articles there.
func (s Snapshot) JunkOff() error {
	if len(s.activeMembers(groups.Junk)) == 0 {
		return errNoJunkBuffer
	}
	return s.junkRule()
}

// junkRule returns an error if a rule uses the metabuf junk.
func (s Snapshot) junkRule() error {
	for _, rule := range s.Config.Rules {
		if rule.Destination == groups.Junk {
			return fmt.Errorf("storage rule %q uses the metabuf junk, which the group junk needs for itself", rule.Name)
		}
	}
	return nil
}

// OnlyJunk reports whether a cycbuff can hold no articles but those of
// groups.Junk, whether or not that is switched on.
func (s Snapshot) OnlyJunk(buffer string) bool {
	return s.metabufOf(buffer) == groups.Junk && s.junkRule() == nil
}
