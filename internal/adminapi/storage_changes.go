package adminapi

import (
	"encoding/json"
	"slices"

	"gonn/internal/storage"
)

// The staged changes of the storage, and what is done with a buffer at once. Rules and
// metabufs are marked as they are staged, since the actions change them there. Nothing
// here is for more than one thing at a time.
var (
	stagedRules = kind{name: "rule", actions: []string{"storage.rule.list"}, state: func(c *call, name string) (any, error) {
		_, staged, err := listStorage(c)
		if err != nil {
			return nil, err
		}
		for i, rule := range staged.Rules {
			if rule.Name == name {
				state := ruleState{ListedRule: rule}
				if i+1 < len(staged.Rules) {
					state.Before = staged.Rules[i+1].Name
				}
				return state, nil
			}
		}
		return nil, nil
	}}
	stagedMetabufs = kind{name: "metabuf", actions: []string{"storage.rule.list"}, state: func(c *call, name string) (any, error) {
		_, staged, err := listStorage(c)
		if err != nil {
			return nil, err
		}
		for _, metabuf := range staged.Metabufs {
			if metabuf.Name == name {
				return metabuf, nil
			}
		}
		return nil, nil
	}}
	storageBuffers = kind{name: "buffer", actions: []string{"storage.rule.list"}, state: func(c *call, name string) (any, error) {
		active, staged, err := listStorage(c)
		if err != nil {
			return nil, err
		}
		for _, where := range []storage.ListedConfiguration{active, staged} {
			for _, buffer := range where.Buffers {
				if buffer.Name == name {
					return bufferSettings{buffer, metabufOf(where, name)}, nil
				}
			}
		}
		return nil, nil
	}}
)

// ruleState is a rule with its place: Before is the rule after it, or empty for the last.
type ruleState struct {
	storage.ListedRule
	Before string `json:"before"`
}

// bufferSettings is what is decided about a buffer. How many articles it has changes by
// itself.
type bufferSettings struct {
	storage.ConfiguredBuffer
	Metabuf string `json:"metabuf"`
}

func metabufOf(all storage.ListedConfiguration, buffer string) string {
	for _, metabuf := range all.Metabufs {
		if slices.Contains(metabuf.Members, buffer) {
			return metabuf.Name
		}
	}
	return ""
}

// listStorage returns the storage in effect, and as it is staged.
func listStorage(c *call) (active, staged storage.ListedConfiguration, err error) {
	data, err := c.run("storage.rule.list")
	if err != nil {
		return active, staged, err
	}
	var list storage.RuleList
	if err := json.Unmarshal(data, &list); err != nil {
		return active, staged, err
	}
	if list.Proposed == nil {
		return list.Active, list.Active, nil
	}
	return list.Active, *list.Proposed, nil
}

func registerStorageChanges(s *Service) {
	handle(s, "GET /storage/plan", act("storage.sync.plan", noArguments))
	const compares = "the action compares what was shown with what is staged, with its lock"
	handle(s, "POST /storage/apply", do(applyStorage, "storage.sync"), unmarked(compares))
	handle(s, "POST /storage/discard", do(discardStorage, "storage.discard"), unmarked(compares))

	handle(s, "GET /storage/rules/{rule}", show(stagedRules))
	handle(s, "PUT /storage/rules/{rule}", act("storage.rule.set", func(c *call, in newRule) []string {
		return []string{c.PathValue("rule"), in.Groups, in.To, in.Before}
	}), changes(stagedRules))
	handle(s, "DELETE /storage/rules/{rule}", act("storage.rule.remove", theNamed("rule")), changes(stagedRules))

	handle(s, "GET /storage/metabufs/{metabuf}", show(stagedMetabufs))
	handle(s, "POST /storage/metabufs/{metabuf}", act("storage.metabuf.add", theNamed("metabuf")), changes(stagedMetabufs))
	handle(s, "DELETE /storage/metabufs/{metabuf}", act("storage.metabuf.remove", theNamed("metabuf")), changes(stagedMetabufs))

	handle(s, "GET /storage/buffers/{buffer}", do(showBuffer, "storage.rule.list", "stats"))
	handle(s, "POST /storage/buffers/{buffer}", act("storage.buffer.add", func(c *call, in newBuffer) []string {
		return []string{c.PathValue("buffer"), in.Size, in.Metabuf}
	}), changes(storageBuffers))
	handle(s, "POST /storage/buffers/{buffer}/retire", act("storage.buffer.retire", theNamed("buffer")), changes(storageBuffers))
	handle(s, "POST /storage/buffers/{buffer}/drain", job("storage.buffer.drain", theNamed("buffer")), changes(storageBuffers))
	handle(s, "POST /storage/buffers/{buffer}/remove", job("storage.buffer.remove", theNamed("buffer")), changes(storageBuffers))
	handle(s, "POST /storage/buffers/{buffer}/remove-when-empty", job("storage.buffer.autoremove", theNamed("buffer")), changes(storageBuffers))
}

// theNamed gives an action the thing that the path names, and nothing else.
func theNamed(wildcard string) func(*call, none) []string {
	return func(c *call, _ none) []string { return []string{c.PathValue(wildcard)} }
}

// newRule is what gonn storage rule set takes. Before is the rule that it goes before.
// Without one, a new rule goes before the last one, and another stays where it is.
type newRule struct {
	Groups string `json:"groups"`
	To     string `json:"to"`
	Before string `json:"before"`
}

// newBuffer is what gonn storage buffer add takes. Without a metabuf, the buffer goes to
// the one of its own name, which is staged too if there is none.
type newBuffer struct {
	Size    string `json:"size"`
	Metabuf string `json:"metabuf"`
}

// shownStorage has the field shown of the plan that somebody has looked at.
type shownStorage struct {
	Shown string `json:"shown"`
}

var errNotShown = badRequest("The request does not say what plan was shown.")

func applyStorage(c *call, in shownStorage) (any, error) {
	if in.Shown == "" {
		return nil, errNotShown
	}
	return c.start("storage.sync", false, in.Shown)
}

func discardStorage(c *call, in shownStorage) (any, error) {
	if in.Shown == "" {
		return nil, errNotShown
	}
	return c.run("storage.discard", in.Shown)
}

// shownBuffer is the answer for one buffer: its mark, and what is in it now.
type shownBuffer struct {
	marked
	// Now is null for a buffer that is only staged.
	Now *bufferNow `json:"now"`
}

type bufferNow struct {
	// Articles is null until gonn has counted. It counts anew now and then.
	Articles *int64 `json:"articles"`
	// ReadyForRemoval says whether nothing refers to the buffer, or is null if gonn cannot
	// say.
	ReadyForRemoval *bool `json:"ready_for_removal"`
	Current         bool  `json:"current"`
}

func showBuffer(c *call, _ none) (any, error) {
	name := c.PathValue("buffer")
	present, err := storageBuffers.present(c, name)
	if err != nil {
		return nil, err
	}
	if present.Mark == noMark {
		return nil, errNotFound
	}
	data, err := c.run("stats")
	if err != nil {
		return nil, err
	}
	var stats siteStats
	if err := json.Unmarshal(data, &stats); err != nil {
		return nil, err
	}
	answer := shownBuffer{marked: present}
	for _, buffer := range stats.Storage.Buffers {
		if buffer.Name == name {
			answer.Now = &bufferNow{buffer.Articles, buffer.ReadyForRemoval, buffer.Current}
		}
	}
	return answer, nil
}
