package adminapi

import (
	"encoding/json"
	"slices"
	"strings"
)

// readersAtOnce is how many accounts an answer of GET /reader-accounts has.
const readersAtOnce = 100

// postLimits are the most posts in an hour, and 0 is no limit. An own limit of an account
// that is nil is that of the site.
type postLimits struct {
	Posts     *int `json:"posts_per_hour,omitempty"`
	Moderated *int `json:"moderated_posts_per_hour,omitempty"`
}

// readerAccount is an account in the reply of user.list. The app gets these fields and no
// others, so a verifier would not get out if the action had one some day.
type readerAccount struct {
	Username  string `json:"username"`
	Enabled   bool   `json:"enabled"`
	Groups    string `json:"groups"`
	Moderates string `json:"moderates"`
	postLimits
}

// readerState is an account as it is marked. The limits of the site apply if it has none
// of its own, so they belong to what somebody decides by.
type readerState struct {
	readerAccount
	SiteLimits postLimits `json:"site_limits"`
}

type readerList struct {
	Readers    []readerAccount `json:"readers"`
	SiteLimits postLimits      `json:"site_limits"`
}

func listReaders(c *call) (readerList, error) {
	var list readerList
	data, err := c.run("user.list")
	if err != nil {
		return list, err
	}
	return list, json.Unmarshal(data, &list)
}

var readerAccounts = kind{name: "reader", actions: []string{"user.list"}, state: func(c *call, name string) (any, error) {
	list, err := listReaders(c)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(list.Readers, func(reader readerAccount) bool { return reader.Username == name })
	if at < 0 {
		return nil, nil
	}
	return readerState{list.Readers[at], list.SiteLimits}, nil
}}

func registerReaders(s *Service) {
	named := func(c *call, _ none) []string { return []string{c.PathValue("reader")} }
	handle(s, "GET /reader-accounts", do(findReaders, "user.list"))
	handle(s, "GET /reader-accounts/{reader}", show(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}", act("user.add", newReader), changes(readerAccounts))
	handle(s, "DELETE /reader-accounts/{reader}", act("user.remove", named), changes(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}/password", act("user.rotate", func(c *call, in passwordInput) []string {
		return []string{c.PathValue("reader"), in.Password}
	}), changes(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}/groups", act("user.groups", func(c *call, in readerGroups) []string {
		return []string{c.PathValue("reader"), in.Groups}
	}), changes(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}/moderates", act("user.moderates", func(c *call, in readerModerates) []string {
		return []string{c.PathValue("reader"), in.Moderates}
	}), changes(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}/limits", act("user.limit", func(c *call, in readerLimits) []string {
		return []string{c.PathValue("reader"), in.Posts, in.Moderated}
	}), changes(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}/enable", act("user.enable", named), changes(readerAccounts))
	handle(s, "POST /reader-accounts/{reader}/disable", act("user.disable", named), changes(readerAccounts))
}

type passwordInput struct {
	Password string `json:"password"`
}

type readerGroups struct {
	Groups string `json:"groups"`
}

type readerModerates struct {
	Moderates string `json:"moderates"`
}

// readerLimits has the limits as user.limit takes them: a number, 0 for no limit, "site"
// for that of the site, or nothing to leave it as it is.
type readerLimits struct {
	Posts     string `json:"posts"`
	Moderated string `json:"moderated_posts"`
}

type readerInput struct {
	Groups    string `json:"groups"`
	Moderates string `json:"moderates"`
	Password  string `json:"password"`
}

func newReader(c *call, in readerInput) []string {
	args := []string{c.PathValue("reader"), in.Groups}
	if in.Moderates != "" {
		args = append(args, in.Moderates)
	}
	return append(args, in.Password)
}

type readerSearch struct {
	// Filter has words, which an account must all have in its name or patterns, in any
	// case.
	Filter string `json:"filter"`
	// State is enabled, disabled, or empty for both.
	State  string `json:"state"`
	Offset int    `json:"offset"`
}

// readersFound is a part of the accounts that were looked for, by name.
type readersFound struct {
	Readers []readerAccount `json:"readers"`
	// Offset is the number of accounts found before these. It is less than was asked for
	// if there are no longer so many.
	Offset int `json:"offset"`
	// AtOnce is the most that an answer has, Found the number of all that match, and All
	// that of all accounts.
	AtOnce     int        `json:"at_once"`
	Found      int        `json:"found"`
	All        int        `json:"all"`
	SiteLimits postLimits `json:"site_limits"`
}

func findReaders(c *call, in readerSearch) (any, error) {
	if in.Offset < 0 {
		return nil, badRequest("The field \"offset\" must not be negative.")
	}
	if in.State != "" && in.State != "enabled" && in.State != "disabled" {
		return nil, badRequest("The field \"state\" must be enabled or disabled, or left out.")
	}
	list, err := listReaders(c)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(in.Filter))
	found := slices.DeleteFunc(slices.Clone(list.Readers), func(reader readerAccount) bool {
		if in.State != "" && reader.Enabled != (in.State == "enabled") {
			return true
		}
		text := strings.ToLower(reader.Username + "\n" + reader.Groups + "\n" + reader.Moderates)
		return slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) })
	})
	offset := in.Offset - in.Offset%readersAtOnce
	if offset >= len(found) {
		offset = max(len(found)-1, 0) / readersAtOnce * readersAtOnce
	}
	return readersFound{
		Readers: append([]readerAccount{}, found[offset:min(offset+readersAtOnce, len(found))]...),
		Offset:  offset, AtOnce: readersAtOnce, Found: len(found), All: len(list.Readers), SiteLimits: list.SiteLimits,
	}, nil
}
