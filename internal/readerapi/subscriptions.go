package readerapi

import (
	"errors"
	"slices"

	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/userdb"
)

var (
	errUnknownGroup = &apiError{code: codeNotFound,
		text: "The list has a group that does not exist or that you may not see."}
)

// subscriptionList is the list of groups in the user's order. A client sends
// it with the version its change is based on.
type subscriptionList struct {
	Version string   `json:"version"`
	Groups  []string `json:"groups"`
}

// putSubscriptions replaces the user's list, if it is still the one the
// client's change is based on. Subscriptions the account may not see now are
// kept.
func (s *service) putSubscriptions(c *call, in subscriptionList) (subscriptionList, error) {
	if in.Groups == nil {
		// Not taken for an empty list, which would delete the present one.
		return subscriptionList{}, badRequest(`The field "groups" is missing.`)
	}
	stored, err := c.DB.Subscriptions(c.Context())
	if err != nil {
		return subscriptionList{}, err
	}
	present, _ := visibleSubscriptions(c.View, stored)
	switch {
	case slices.Equal(in.Groups, present.Groups):
		// The client may send a list again whose answer was lost.
		return subscriptionList{present.Version, present.Groups}, nil
	case in.Version != present.Version:
		return subscriptionList{}, conflict(present)
	}
	for _, name := range in.Groups {
		if _, ok := c.View.Group(name); !ok {
			return subscriptionList{}, errUnknownGroup
		}
	}
	stored, err = c.DB.Subscribe(c.Context(), keepHidden(c.View, stored.Groups, in.Groups), stored.Version)
	present, _ = visibleSubscriptions(c.View, stored)
	switch {
	case errors.Is(err, userdb.ErrSubscriptionsChanged):
		return subscriptionList{}, conflict(present)
	case errors.Is(err, userdb.ErrInvalidSubscriptions):
		return subscriptionList{}, badRequest("The list has a group twice, or too many groups.")
	case err != nil:
		return subscriptionList{}, err
	}
	return subscriptionList{present.Version, present.Groups}, nil
}

// conflict is the error with the present list beside it, so that the client
// can make its change again without another request.
func conflict(present userdb.Subscriptions) *apiError {
	return &apiError{code: codeChanged, text: "The subscriptions were changed since.",
		present: &subscriptionList{present.Version, present.Groups}}
}

// keepHidden returns the new list with the stored groups that the view does
// not show. Each comes after the group it followed in the stored list, or
// the nearest one before it that is still there, and else at the beginning.
func keepHidden(view *reader.View, stored, list []string) []string {
	listed := make(map[string]bool, len(list))
	for _, name := range list {
		listed[name] = true
	}
	followers := make(map[string][]string) // Under "", those at the beginning.
	last := ""
	for _, name := range stored {
		if _, ok := view.Group(name); !ok {
			followers[last] = append(followers[last], name)
		} else if listed[name] {
			last = name
		}
	}
	result := slices.Clone(followers[""])
	for _, name := range list {
		result = append(append(result, name), followers[name]...)
	}
	return result
}

// visibleSubscriptions returns the part of a stored list that the view
// shows, and its groups.
//
// Its version is made from this part alone. So it changes when a group is
// hidden or comes back, and a client cannot drop a group that came back
// without having seen it. It also does not tell that there are hidden ones.
func visibleSubscriptions(view *reader.View, stored userdb.Subscriptions) (userdb.Subscriptions, []reader.Group) {
	names := []string{}
	var groups []reader.Group
	for _, name := range stored.Groups {
		if group, ok := view.Group(name); ok {
			names = append(names, name)
			groups = append(groups, group)
		}
	}
	return userdb.NewSubscriptions(names), groups
}
