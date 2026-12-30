package admission

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gonn/internal/groups"
)

// MaxFound is the most groups that a GroupPage has.
const MaxFound = 1000

// GroupPage is the reply of group.find, which has no command, since gonn group list
// prints all groups: a part of the carried groups that a filter finds, by name.
type GroupPage struct {
	Groups []ListedGroup `json:"groups"`
	// Carried is the number of all carried groups, and Found that of those that the
	// filter finds. Before is how many of these come before the page.
	Carried int `json:"carried"`
	Found   int `json:"found"`
	Before  int `json:"before"`
}

// FindGroups returns the groups that args ask for: a filter, a name and a limit. The
// filter finds a group if its name or its description has each word of it, in any
// case. An empty one finds all. The page begins after the name, which need not be that
// of a group. So it stays right if groups come and go between two pages. FindGroups
// waits for no change of the groups.
func (a *Service) FindGroups(args []string) (GroupPage, error) {
	if len(args) != 3 {
		return GroupPage{}, errors.New("expected a filter, a name and a limit")
	}
	limit, err := strconv.Atoi(args[2])
	if err != nil || limit < 1 || limit > MaxFound {
		return GroupPage{}, fmt.Errorf("the limit must be from 1 to %d, not %q", MaxFound, args[2])
	}
	carried, after := a.carried.Load(), args[1]
	page := GroupPage{Groups: []ListedGroup{}, Carried: carried.Len()}
	var names []string
	for group := range carried.Having(strings.Fields(args[0])) {
		page.Found++
		if group.Name <= after {
			page.Before++
		} else {
			names = append(names, group.Name)
		}
	}
	slices.Sort(names)
	for _, name := range names[:min(limit, len(names))] {
		group, _ := carried.Lookup(name)
		page.Groups = append(page.Groups, listed(group))
	}
	return page, nil
}

// listed is a group as the lists show it.
func listed(group groups.Group) ListedGroup {
	return ListedGroup{Name: group.Name, Moderated: group.Moderated, Submission: group.SubmissionForm(), Description: group.Description}
}

// removalText says what RemoveGroup does. The command and the web admin interface show
// it before they ask.
const removalText = `New articles in the group go to the group junk or are rejected, unless they are also in another carried group.
Readers no longer see the group or its articles.
Articles that are stored stay until they are overwritten or expire. If you carry the group again before then, readers see them again.
`

// PlanRemoval says what RemoveGroup would do with the group args name, or why it would
// refuse. It changes nothing.
func (a *Service) PlanRemoval(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a group name")
	}
	if err := checkChangeable(args[0]); err != nil {
		return "", err
	}
	if _, found := a.carried.Load().Lookup(args[0]); !found {
		return "", notCarried(args[0])
	}
	return removalText, nil
}

func notCarried(name string) error { return fmt.Errorf("group %q is not carried", name) }

// CarriedGroup returns the carried group with the name, as group list has it.
func (a *Service) CarriedGroup(name string) (ListedGroup, error) {
	group, found := a.carried.Load().Lookup(name)
	if !found {
		return ListedGroup{}, notCarried(name)
	}
	return listed(group), nil
}
