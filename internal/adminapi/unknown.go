package adminapi

import "encoding/json"

// The calls for unknown groups run the actions of gonn group unknown review. **A
// decision counts only for what the page showed.** A mark shows what has changed since
// then, and creating also passes on the choice that was shown, which the action
// compares under its own lock.

// seenFields are the fields of a proposal that change with each article. The page gets
// them beside the state. All others are what somebody decides by.
var seenFields = []string{"articles", "approved", "authors", "or_more_authors", "first", "last", "peers", "message_id", "subject"}

// proposal is an unknown group, or why there is nothing to decide about it.
type proposal struct {
	*marked
	Seen    map[string]json.RawMessage `json:"seen,omitempty"`
	Shown   string                     `json:"shown,omitempty"` // For the call that creates it.
	Settled string                     `json:"settled,omitempty"`
}

func lookUpProposal(c *call, name string) (state any, found proposal, err error) {
	data, err := c.run("group.unknown.show", name)
	if err != nil {
		return nil, proposal{}, err
	}
	var answer struct {
		Group          map[string]json.RawMessage
		Shown, Settled string
	}
	if err := json.Unmarshal(data, &answer); err != nil || answer.Group == nil {
		return nil, proposal{Settled: answer.Settled}, err
	}
	seen := map[string]json.RawMessage{}
	for _, field := range seenFields {
		if value, there := answer.Group[field]; there {
			seen[field] = value
			delete(answer.Group, field)
		}
	}
	return answer.Group, proposal{Seen: seen, Shown: answer.Shown}, nil
}

var unknownGroups = kind{name: "proposal", actions: []string{"group.unknown.show"}, state: func(c *call, name string) (any, error) {
	state, _, err := lookUpProposal(c, name)
	return state, err
}}

func getProposal(c *call, _ none) (any, error) {
	name := c.PathValue("proposal")
	state, found, err := lookUpProposal(c, name)
	if err != nil || state == nil {
		return found, err
	}
	mark, err := unknownGroups.mark(name, state)
	found.marked = &mark
	return found, err
}

// likeProposal are a proposal and all others in its hierarchy: those that are created
// together, and those that a decision against the hierarchy covers.
type likeProposal struct {
	Mark   string      `json:"mark"`  // For the call that puts the hierarchy on the junk list.
	Shown  string      `json:"shown"` // For the call that creates all.
	Groups []likeGroup `json:"groups"`
	names  []string
}

type likeGroup struct {
	Name           string `json:"name"`
	Moderated      bool   `json:"moderated,omitempty"`
	MaybeModerated bool   `json:"maybe_moderated,omitempty"`
	Similar        string `json:"similar,omitempty"`
	Description    string `json:"description,omitempty"`
}

func lookUpLike(c *call, name string) (likeProposal, error) {
	data, err := c.run("group.unknown.like", name)
	if err != nil {
		return likeProposal{}, err
	}
	var answer struct {
		Shown  string
		Groups []struct {
			likeGroup
			Newgroup struct{ Description string }
		}
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return likeProposal{}, err
	}
	like := likeProposal{Shown: answer.Shown, Groups: []likeGroup{}, names: []string{}}
	for _, group := range answer.Groups {
		group.Description = group.Newgroup.Description
		like.Groups, like.names = append(like.Groups, group.likeGroup), append(like.names, group.Name)
	}
	return like, nil
}

// unknownHierarchies are the proposals in the hierarchy of a proposal, whose name is the key.
// The state has only their names: the junk list gets all of them, whatever a newgroup
// says of one.
var unknownHierarchies = kind{name: "proposal", actions: []string{"group.unknown.like"}, state: func(c *call, name string) (any, error) {
	like, err := lookUpLike(c, name)
	return like.names, err
}}

func getLikeProposal(c *call, _ none) (any, error) {
	name := c.PathValue("proposal")
	like, err := lookUpLike(c, name)
	if err != nil {
		return nil, err
	}
	mark, err := unknownHierarchies.mark(name, like.names)
	like.Mark = mark.Mark
	return like, err
}

func registerUnknownGroups(s *Service) {
	handle(s, "GET /unknown", do(listProposals, "group.unknown.list", "group.junk.list"))
	handle(s, "GET /unknown/{proposal}", do(getProposal, unknownGroups.actions...))
	handle(s, "GET /unknown/{proposal}/like", do(getLikeProposal, unknownHierarchies.actions...))

	handle(s, "POST /unknown/{proposal}/create", do(createProposal, "group.unknown.create"), changes(unknownGroups))
	handle(s, "POST /unknown/{proposal}/create-like", do(createLike, "group.unknown.create-like"),
		unmarked("the action compares the groups with those that were shown"))
	handle(s, "POST /unknown/{proposal}/junk", act("group.unknown.junk", func(c *call, _ none) []string {
		return []string{"group", c.PathValue("proposal")}
	}), changes(unknownGroups))
	handle(s, "POST /unknown/{proposal}/junk-hierarchy", act("group.unknown.junk", func(c *call, _ none) []string {
		return []string{"hierarchy", c.PathValue("proposal")}
	}), changes(unknownHierarchies))

	handle(s, "GET /junk-list", act("group.junk.list", noArguments))
	handle(s, "POST /junk-list/add", act("group.junk.add", func(_ *call, in junkPatterns) []string { return []string{in.Patterns} }),
		unmarked("it adds lines, and refuses one that contradicts another; the rest of the list stays"))
	handle(s, "POST /junk-list/remove", act("group.junk.remove", func(_ *call, in junkPatterns) []string { return []string{in.Patterns} }),
		unmarked("it takes away the lines that it names, and refuses if one is gone; the rest of the list stays"))
}

// proposalList has little of each proposal, since there can be 9,000.
type proposalList struct {
	// NotKept says why gonn does not keep articles for unknown groups. It counts them
	// all the same, so there are proposals.
	NotKept string           `json:"not_kept,omitempty"`
	Groups  []listedProposal `json:"groups"`
}

type listedProposal struct {
	Name     string `json:"name"`
	Default  string `json:"default"`
	Articles int64  `json:"articles"`
}

func listProposals(c *call, _ none) (any, error) {
	var list struct{ Groups []listedProposal }
	var junk struct {
		NotKept string `json:"not_kept"`
	}
	for _, from := range []struct {
		action string
		to     any
	}{{"group.unknown.list", &list}, {"group.junk.list", &junk}} {
		data, err := c.run(from.action)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, from.to); err != nil {
			return nil, err
		}
	}
	if list.Groups == nil {
		list.Groups = []listedProposal{}
	}
	return proposalList{junk.NotKept, list.Groups}, nil
}

// creation has the choice that the page showed. Without Moderated, the newgroup that
// waits decides, and if none does, the action refuses a group that may be moderated.
type creation struct {
	Shown     string `json:"shown"`
	Moderated *bool  `json:"moderated"`
}

func createProposal(c *call, in creation) (any, error) {
	if in.Shown == "" {
		return nil, errNotShown // The action would take it for a command without a question.
	}
	name := c.PathValue("proposal")
	if in.Moderated != nil {
		name += map[bool]string{true: " moderated", false: " unmoderated"}[*in.Moderated]
	}
	return c.run("group.unknown.create", in.Shown, name)
}

type creationLike struct {
	Shown string `json:"shown"`
}

func createLike(c *call, in creationLike) (any, error) {
	if in.Shown == "" {
		return nil, errNotShown
	}
	return c.run("group.unknown.create-like", in.Shown, c.PathValue("proposal"))
}

// junkPatterns are one or more patterns, with commas between them.
type junkPatterns struct {
	Patterns string `json:"patterns"`
}
