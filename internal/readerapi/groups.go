package readerapi

import (
	"context"

	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/userdb"
)

// groupInfo is what the lists of groups have in common.
type groupInfo struct {
	Name string `json:"name"`
	// Description is empty for a group without one.
	Description string `json:"description"`
	// Posting is "open", "moderated" or "closed".
	Posting string `json:"posting"`
}

func describeGroup(group reader.Group) groupInfo {
	posting := "open"
	switch group.Posting() {
	case reader.PostingModerated:
		posting = "moderated"
	case reader.PostingClosed:
		posting = "closed"
	}
	return groupInfo{Name: group.Name, Description: group.Description, Posting: posting}
}

// subscribedGroup is a group in the answer to GET /groups.
type subscribedGroup struct {
	groupInfo
	Unread int64 `json:"unread"`
}

// listedGroup is a group in the answer to GET /groups?all=1.
type listedGroup struct {
	groupInfo
	Subscribed bool `json:"subscribed"`
}

// groupsAnswer is the answer to GET /groups, which has two forms: without
// all=1 and with it. One of them is set.
type groupsAnswer struct {
	subscribed *subscribedGroups
	all        *allGroups
}

type subscribedGroups struct {
	Version string            `json:"version"`
	Groups  []subscribedGroup `json:"groups"`
}

type allGroups struct {
	Groups []listedGroup `json:"groups"`
}

// getGroups lists the groups the user subscribes to, or with all=1 every
// group the account may see.
func (s *service) getGroups(c *call, _ none) (groupsAnswer, error) {
	query := c.URL.Query()
	all := query.Has("all")
	if all && query.Get("all") != "1" {
		return groupsAnswer{}, badRequest(`"all" can only be 1.`)
	}
	stored, err := c.DB.Subscriptions(c.Context())
	if err != nil {
		return groupsAnswer{}, err
	}
	if all {
		return groupsAnswer{all: listAll(c.View, stored.Groups)}, nil
	}
	shown, groups := visibleSubscriptions(c.View, stored)
	unread, err := unreadCounts(c.Context(), c.DB, groups)
	if err != nil {
		return groupsAnswer{}, err
	}
	list := make([]subscribedGroup, len(groups))
	for i, group := range groups {
		list[i] = subscribedGroup{describeGroup(group), unread[i]}
	}
	return groupsAnswer{subscribed: &subscribedGroups{shown.Version, list}}, nil
}

func listAll(view *reader.View, subscribed []string) *allGroups {
	has := make(map[string]bool, len(subscribed))
	for _, name := range subscribed {
		has[name] = true
	}
	list := []listedGroup{}
	for group := range view.Groups() {
		list = append(list, listedGroup{describeGroup(group), has[group.Name]})
	}
	return &allGroups{list}
}

// unreadCounts returns how many articles of each group are unread, in the
// order of groups. It takes one call of the article store for each group and
// one of the user's database for all.
func unreadCounts(ctx context.Context, db *userdb.DB, groups []reader.Group) ([]int64, error) {
	numbers := make([]userdb.Group, len(groups))
	for i, group := range groups {
		marks, err := group.Watermarks(ctx)
		if err != nil {
			return nil, err
		}
		numbers[i] = userdb.Group{Name: group.Name, Low: int64(marks.Low()), High: marks.High}
	}
	return db.UnreadCounts(ctx, numbers)
}
