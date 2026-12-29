package groups

import (
	"slices"
	"strings"
)

// controlGroups are the groups for control messages, by name. Every site has
// them, whether or not its catalogue names them.
var controlGroups = []Group{
	{Name: "control.cancel", Description: "Cancel messages."},
	{Name: "control.checkgroups", Description: "Checkgroups control messages."},
	{Name: "control.newgroup", Description: "Newgroup control messages."},
	{Name: "control.rmgroup", Description: "Rmgroup control messages."},
}

// ControlGroup returns the group that a control message with the command, in
// lower case, is filed in, or false for a command without one.
func ControlGroup(command string) (string, bool) {
	name := "control." + command
	return name, IsControlGroup(name)
}

// IsControlGroup reports whether name is one of the control groups. They take
// no posts, and no command or control message adds, changes or removes them.
func IsControlGroup(name string) bool {
	return controlIndex(name) >= 0
}

func controlIndex(name string) int {
	return slices.IndexFunc(controlGroups, func(group Group) bool { return group.Name == name })
}

// Readable is Lookup for a reader with the policy, who finds the groups that it
// lets them see, the control groups and Junk among them. If the catalogue names
// a control group, that gives it another description and nothing else.
//
// What an account may see is decided here and in ReadableEntries alone.
func (c Catalogue) Readable(policy Policy, name string) (Group, bool) {
	group, found := c.readable(name)
	if !found || !c.shows(policy, name) {
		return Group{}, false
	}
	return group, true
}

func (c Catalogue) readable(name string) (Group, bool) {
	if i := controlIndex(name); i >= 0 {
		return c.controlGroup(controlGroups[i]), true
	}
	if name == Junk && c.junk {
		return Group{Name: Junk, Description: junkDescription}, true
	}
	return c.Lookup(name)
}

// ReadableEntries is Entries for a reader with the policy, as Readable finds
// them.
func (c Catalogue) ReadableEntries(policy Policy) []Group {
	return slices.DeleteFunc(c.readableEntries(), func(group Group) bool { return !c.shows(policy, group.Name) })
}

func (c Catalogue) readableEntries() []Group {
	entries := c.Entries()
	own := controlGroups
	if c.junk {
		own = append(slices.Clone(own), Group{Name: Junk, Description: junkDescription})
	}
	for _, group := range own {
		i, named := slices.BinarySearchFunc(entries, group.Name, func(entry Group, name string) int {
			return strings.Compare(entry.Name, name)
		})
		if !named {
			entries = slices.Insert(entries, i, group)
		}
		entries[i] = c.controlGroup(group)
	}
	return entries
}

// controlGroup returns a control group, or Junk, with the description that the
// catalogue has for it, if any.
func (c Catalogue) controlGroup(group Group) Group {
	if own := c.groups[group.Name]; own.Description != "" {
		group.Description = own.Description
	}
	return group
}
