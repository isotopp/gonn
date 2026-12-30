package adminapi

import (
	"encoding/json"
	"strconv"
)

// carriedGroups are the groups of the catalogue. The state of one is its entry in gonn
// group list. Where its articles go and who gets them comes from GET
// /groups/{group}/uses: nobody changes that here, so a new peer must not refuse a
// change of the description.
var carriedGroups = kind{name: "group", actions: []string{"group.list"}, state: func(c *call, name string) (any, error) {
	data, err := c.run("group.list", name)
	if err != nil {
		return nil, err
	}
	var list struct {
		Groups []json.RawMessage `json:"groups"`
	}
	if err := json.Unmarshal(data, &list); err != nil || len(list.Groups) == 0 {
		return nil, err
	}
	return list.Groups[0], nil
}}

func registerGroups(s *Service) {
	handle(s, "GET /groups", act("group.find", foundGroups))
	handle(s, "GET /groups/{group}", show(carriedGroups))
	handle(s, "GET /groups/{group}/uses", act("group.show", groupName))
	handle(s, "GET /groups/{group}/removal", act("group.remove.plan", groupName))

	handle(s, "POST /groups/{group}", act("group.add", addedGroup), changes(carriedGroups))
	handle(s, "POST /groups/{group}/description", act("group.describe", func(c *call, in newDescription) []string {
		return []string{c.PathValue("group"), in.Description}
	}), changes(carriedGroups))
	handle(s, "POST /groups/{group}/moderation", act("group.moderate", func(c *call, in moderation) []string {
		return withForm(in.Submission, c.PathValue("group"), strconv.FormatBool(in.Moderated))
	}), changes(carriedGroups))
	handle(s, "DELETE /groups/{group}", act("group.remove", groupName), changes(carriedGroups))
}

func groupName(c *call, _ none) []string { return []string{c.PathValue("group")} }

// groupFilter asks for the groups that the filter finds, from the one after After.
type groupFilter struct {
	Filter string `json:"filter"`
	After  string `json:"after"`
	Limit  *int   `json:"limit"` // 200 if it is left out.
}

func foundGroups(_ *call, in groupFilter) []string {
	limit := 200
	if in.Limit != nil {
		limit = *in.Limit
	}
	return []string{in.Filter, in.After, strconv.Itoa(limit)}
}

// moderation is what gonn group moderate takes. A moderated group without a submission
// form keeps the one that it has.
type moderation struct {
	Moderated  bool   `json:"moderated"`
	Submission string `json:"submission"`
}

type newGroup struct {
	Moderated   bool   `json:"moderated"`
	Submission  string `json:"submission"`
	Description string `json:"description"`
}

func addedGroup(c *call, in newGroup) []string {
	return withForm(in.Submission, c.PathValue("group"), strconv.FormatBool(in.Moderated), in.Description)
}

func withForm(submission string, arguments ...string) []string {
	if submission != "" {
		arguments = append(arguments, submission)
	}
	return arguments
}

type newDescription struct {
	Description string `json:"description"`
}
