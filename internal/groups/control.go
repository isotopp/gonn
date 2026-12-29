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

// Readable is Lookup for readers, who find the control groups too. If the
// catalogue names a control group, that gives it another description and
// nothing else.
func (c Catalogue) Readable(name string) (Group, bool) {
	if i := controlIndex(name); i >= 0 {
		return c.controlGroup(controlGroups[i]), true
	}
	return c.Lookup(name)
}

// ReadableEntries is Entries for readers, with the control groups.
func (c Catalogue) ReadableEntries() []Group {
	entries := c.Entries()
	for _, group := range controlGroups {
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

// controlGroup returns a control group with the description that the
// catalogue has for it, if any.
func (c Catalogue) controlGroup(group Group) Group {
	if own := c.groups[group.Name]; own.Description != "" {
		group.Description = own.Description
	}
	return group
}
