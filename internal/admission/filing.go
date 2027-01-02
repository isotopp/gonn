package admission

import (
	"strings"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/groups"
)

// controlCommand returns the command of the article's one Control header, in
// lower case, or "" for an article without one.
func controlCommand(parsed article.Parsed) string {
	values := parsed.Headers.Values("Control")
	if len(values) != 1 {
		return ""
	}
	for command := range strings.FieldsSeq(values[0]) {
		return strings.ToLower(command)
	}
	return ""
}

// place returns where an accepted article goes: the groups it is filed in and
// its storage destination, which is not found if no rule matches. carried are
// the carried groups that it names. A cancel, newgroup, rmgroup or checkgroups
// is filed in the control group of its command instead (RFC 5537 section 3.7),
// well formed or not. Other control messages are filed like any article, and
// so is a Supersedes, which is an article of its groups.
func place(rules []groups.StorageRule, parsed article.Parsed, carried []string) (filed []string, destination string, found bool) {
	if group, ok := groups.ControlGroup(controlCommand(parsed)); ok {
		destination, found = groups.SelectControlDestination(rules, group, parsed.Newsgroups)
		return []string{group}, destination, found
	}
	destination, found = groups.SelectStorageDestination(rules, parsed.Newsgroups)
	return carried, destination, found
}
