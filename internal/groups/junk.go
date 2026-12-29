package groups

// Junk is the group for the articles of peers that name no carried group. gonn
// has it by itself, where it is switched on, and it is not in the catalogue. An
// older site may carry an ordinary group of that name, and keeps it.
const Junk = "junk"

const junkDescription = "Articles for groups that this site does not carry."

// MaxUnknown is how many unknown groups gonn counts, and how many patterns the
// junk list has at most, so that the operator can decide against all of them.
const MaxUnknown = 10_000

// IsReserved reports whether name is a control group or Junk. No control
// message adds, changes or removes a group with such a name.
func IsReserved(name string) bool {
	return name == Junk || IsControlGroup(name)
}

// WithJunk returns the catalogue with the group Junk for readers (Readable). A
// catalogue that carries a group of that name stays as it is.
func (c Catalogue) WithJunk() Catalogue {
	_, carried := c.groups[Junk]
	c.junk = !carried
	return c
}

// shows reports whether an account with the policy may see a group that
// readable or readableEntries gave. Anybody can put anything into Junk, so a
// pattern has to name it: "*" is not enough.
func (c Catalogue) shows(policy Policy, name string) bool {
	return policy.Match(name) && (name != Junk || !c.junk || policy.names(name))
}
