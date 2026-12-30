package adminapi

import "encoding/json"

// registerMaintenance has the jobs that somebody runs now and then, and what the page
// says before.
func registerMaintenance(s *Service) {
	handle(s, "GET /maintenance", do(getMaintenance, "search.status", "admin.log"))
	// After a stop, the next expiry goes on where this one ended.
	handle(s, "POST /maintenance/expiry", stoppableJob("operator.expire", noArguments), unmarked("it removes what is past its time, which is no matter of what a page showed"))
	// It only reads.
	handle(s, "POST /maintenance/check", stoppableJob("storage.check", noArguments))
	// The action ends when the work begins. search.status has how far that is.
	handle(s, "POST /maintenance/header-file", job("search.rebuild", noArguments), unmarked("the new file has what the articles have, whatever was in the old one"))
}

// maintenance is the answer of GET /maintenance.
type maintenance struct {
	// Search is the reply of search.status.
	Search json.RawMessage `json:"search"`
	// Last has the latest entry of the journal for each job that has one, whoever
	// ran it, as GET /journal gives it. What gonn did itself is not there.
	Last map[string]json.RawMessage `json:"last"`
	// LastError is why the journal could not be read. It is in one of the stores that
	// may be damaged, and the page must work then too.
	LastError *errorDetails `json:"last_error,omitempty"`
}

func getMaintenance(c *call, _ none) (any, error) {
	search, err := c.run("search.status")
	if err != nil {
		return nil, err
	}
	out := maintenance{Search: search, Last: map[string]json.RawMessage{}}
	for _, action := range []string{"operator.expire", "storage.check", "search.rebuild"} {
		data, err := c.run("admin.log", "", "", "1", "kind", "change", "action", action)
		if err != nil {
			reply := describeError(c.Pattern, err)
			out.LastError = &errorDetails{reply.code, reply.text}
			break
		}
		var log struct {
			Entries []json.RawMessage `json:"entries"`
		}
		if err := json.Unmarshal(data, &log); err != nil {
			return nil, err
		}
		if len(log.Entries) > 0 {
			out.Last[action] = log.Entries[0]
		}
	}
	return out, nil
}
