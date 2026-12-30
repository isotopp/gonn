package groups

import "slices"

// The own groups. gonn has them by itself, beside the control groups, where they
// have a buffer (storage.Snapshot.NoPlaceFor), and they are not in the catalogue.
// Nobody can post there, and nothing in them is passed on. An older site may
// carry an ordinary group with such a name, and keeps it.
const (
	// Junk is the group for the articles of peers that name no carried group.
	Junk = "junk"
	// Spam is the group for copies of the articles that the spam filter dropped.
	Spam = "spam"
)

// ownGroups are the own groups by name.
var ownGroups = []Group{
	{Name: Junk, Description: "Articles for groups that this site does not carry."},
	{Name: Spam, Description: "Articles that the spam filter dropped."},
}

// MaxUnknown is how many unknown groups gonn counts, and how many patterns the
// junk list has at most, so that the operator can decide against all of them.
const MaxUnknown = 10_000

// IsOwn reports whether name is an own group: Junk or Spam.
func IsOwn(name string) bool {
	return slices.ContainsFunc(ownGroups, func(group Group) bool { return group.Name == name })
}

// IsReserved reports whether name is a control group or an own group. No control
// message adds, changes or removes a group with such a name.
func IsReserved(name string) bool {
	return IsOwn(name) || IsControlGroup(name)
}

// WithOwn returns the catalogue with these own groups for readers (Readable), and
// no others. A group of that name that the catalogue carries stays as it is.
func (c Catalogue) WithOwn(names ...string) Catalogue {
	c.own = nil
	for _, group := range ownGroups {
		if _, carried := c.groups[group.Name]; !carried && slices.Contains(names, group.Name) {
			c.own = append(c.own, group)
		}
	}
	return c
}

// ownGroup returns an own group that WithOwn added.
func (c Catalogue) ownGroup(name string) (Group, bool) {
	for _, group := range c.own {
		if group.Name == name {
			return group, true
		}
	}
	return Group{}, false
}

// shows reports whether an account with the policy may see a group that
// readable or readableEntries gave. Strangers decide what comes into an own
// group, so a pattern has to name it: "*" is not enough.
func (c Catalogue) shows(policy Policy, name string) bool {
	if !policy.Match(name) {
		return false
	}
	_, own := c.ownGroup(name)
	return !own || policy.names(name)
}
