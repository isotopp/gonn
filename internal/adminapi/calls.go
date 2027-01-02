package adminapi

import (
	"net/http"
	"strconv"

	"github.com/isotopp/gonn/internal/admins"
)

// register has all calls of the interface. What the web can do is this list. It has
// nothing that ADR 0003 of the epic web-admin keeps for the commands.
func register(s *Service) {
	handleLogin(s, "POST /session")
	handle(s, "GET /session", do(getSession), forReadOnly)
	handle(s, "DELETE /session", do(logOut), forReadOnly)

	handle(s, "GET /site", do(getSite), forReadOnly)
	handle(s, "GET /attention", do(getAttention), forReadOnly)
	handle(s, "GET /overview", do(getOverview), forReadOnly)
	handle(s, "GET /stats", do(getStats, "stats"), forReadOnly)
	handle(s, "GET /metrics/history", do(getHistory), forReadOnly)
	handle(s, "GET /journal", act("admin.log", journalArguments))

	handle(s, "POST /patterns/try", act("group.try", triedPatterns))

	registerControlKeys(s)
	registerSettings(s)
	registerMaintenance(s)

	handle(s, "GET /jobs", do(listJobs))
	handle(s, "GET /jobs/{id}", do(getJob))
	handle(s, "DELETE /jobs/{id}", do(stopJob))

	registerGroups(s)
	registerControlMessages(s)
	registerModerators(s)
	registerMotd(s)
	registerReaders(s)
	registerPeers(s)
	registerStorage(s)
	registerUnknownGroups(s)
	registerSpam(s)
	registerSpamChecks(s)
	registerSpamHits(s)
	registerSpamRules(s)
}

// sessionInfo is the answer to a login and to GET /session.
type sessionInfo struct {
	Name   string        `json:"name"`
	Access admins.Access `json:"access"`
}

func getSession(c *call, _ none) (any, error) { return sessionInfo{c.Name, c.Access}, nil }

func logOut(c *call, _ none) (any, error) {
	c.service.sessions.remove(c.session)
	c.service.options.Journal.AdminLogout(c.Name, loginService, c.service.options.Logins.ClientAddress(c.Request))
	return loggedOut{}, nil
}

// loggedOut is the answer to a logout: nothing, but without the cookie.
type loggedOut struct{}

func (loggedOut) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	setCookie(w, "")
	w.WriteHeader(http.StatusNoContent)
}

func getSite(c *call, _ none) (any, error) { return c.service.options.Site(), nil }

func getAttention(c *call, _ none) (any, error) {
	list, err := c.service.options.Attention(c.Context())
	if err == nil && c.Access != admins.Full {
		list = list.ForReadOnly()
	}
	return list, err
}

func getOverview(c *call, _ none) (any, error) { return c.service.options.Overview(c.Context()), nil }

func noArguments(*call, none) []string { return nil }

// journalFilter is that of gonn admin log.
type journalFilter struct {
	Kind   string `json:"kind"`
	By     string `json:"by"`
	About  string `json:"about"`
	Action string `json:"action"`
	Since  string `json:"since"` // As in RFC 3339, like Until.
	Until  string `json:"until"`
	Before string `json:"before"` // The id of an entry.
	Limit  *int   `json:"limit"`  // 50 if it is left out.
}

func journalArguments(_ *call, in journalFilter) []string {
	limit := 50
	if in.Limit != nil {
		limit = *in.Limit
	}
	args := []string{in.By, in.About, strconv.Itoa(limit)}
	for _, option := range [][]string{{"kind", in.Kind}, {"action", in.Action}, {"since", in.Since}, {"until", in.Until}, {"before", in.Before}} {
		if option[1] != "" {
			args = append(args, option...)
		}
	}
	return args
}

// patternTrial is a group pattern that somebody types.
type patternTrial struct {
	Patterns string `json:"patterns"`
	// Also, if it is there, are patterns that a group must match too.
	Also *string `json:"also"`
}

func triedPatterns(_ *call, in patternTrial) []string {
	if in.Also != nil {
		return []string{in.Patterns, *in.Also}
	}
	return []string{in.Patterns}
}
