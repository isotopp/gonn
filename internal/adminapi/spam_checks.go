package adminapi

import (
	"slices"
	"strconv"
)

// The calls that set the checks of the spam filter, their limits, and what else its
// settings say. They take these settings and no others, so none of them can become a way
// to set anything of the site.

// spamChecks are the checks, whose modes are the settings spam.<check>.
var spamChecks = []string{"crosspost", "binary", "body", "sender", "host"}

// spamSettingNames are all settings that the calls take.
var spamSettingNames = []string{
	"spam.crosspost", "spam.crosspost-limit", "spam.binary", "spam.binary-groups", "spam.body", "spam.body-limit",
	"spam.body-followup-limit", "spam.sender", "spam.sender-limit", "spam.host", "spam.host-limit", "spam.exempt-moderated",
}

// spamSettings are all settings of the filter as one thing, since they are on one page.
var spamSettings = kind{name: "spam-settings", single: true, actions: []string{"spam.settings"}, state: func(c *call, _ string) (any, error) {
	return c.run("spam.settings")
}}

func registerSpamChecks(s *Service) {
	handle(s, "GET /spam/settings", show(spamSettings))
	// To drop is refused here while there is no buffer for the copies.
	handle(s, "POST /spam/settings/{setting}", do(setSpamSetting, "config.set"), changes(spamSettings))
	handle(s, "GET /spam/settings/{setting}/limit", do(trySpamLimit, "spam.limit"))
	handle(s, "GET /spam/checks/{check}/latest", do(latestOfCheck, "spam.list"))
	// What a drop needs besides, with the question before a buffer is made. The other
	// call is the yes to that question: it makes the buffer and sets the check to drop.
	handle(s, "GET /spam/drop", act("spam.drop.plan", noArguments))
	handle(s, "POST /spam/checks/{check}/drop", do(dropWithBuffer, "spam.drop"), changes(spamSettings))

	handle(s, "POST /peers/{peer}/spam", do(setPeerSpam, "peer.spam"), changes(peerKind))
}

// settingValue is a value as a text, as gonn config set takes it.
type settingValue struct {
	Value *string `json:"value"`
}

func setSpamSetting(c *call, in settingValue) (any, error) {
	name := c.PathValue("setting")
	if !slices.Contains(spamSettingNames, name) {
		return nil, errNotFound
	}
	if in.Value == nil {
		return nil, badRequest("The field \"value\" is missing.")
	}
	return c.run("config.set", name, *in.Value)
}

type limitValue struct {
	Value int `json:"value"`
}

// trySpamLimit says how many of the hits that gonn remembers are above a value.
func trySpamLimit(c *call, in limitValue) (any, error) {
	name := c.PathValue("setting")
	if !slices.Contains(spamSettingNames, name) {
		return nil, errNotFound
	}
	return c.run("spam.limit", name, strconv.Itoa(in.Value))
}

// latestHits is how many hits the page shows before a check goes to drop.
const latestHits = 5

func latestOfCheck(c *call, _ none) (any, error) {
	check := c.PathValue("check")
	if !slices.Contains(spamChecks, check) {
		return nil, errNotFound
	}
	return c.run("spam.list", "check="+check, "limit="+strconv.Itoa(latestHits))
}

func dropWithBuffer(c *call, _ none) (any, error) {
	check := c.PathValue("check")
	if !slices.Contains(spamChecks, check) {
		return nil, errNotFound
	}
	// It cannot be stopped: the disk allocates the buffer in one go.
	return c.start("spam.drop", false, "config.set", "spam."+check, "drop")
}

type peerSpamInput struct {
	ReportOnly *bool `json:"report_only"`
}

// setPeerSpam says whether the filter only reports the articles of a peer.
func setPeerSpam(c *call, in peerSpamInput) (any, error) {
	if in.ReportOnly == nil {
		return nil, badRequest("The field \"report_only\" is missing.")
	}
	mode := "check"
	if *in.ReportOnly {
		mode = "report"
	}
	return c.run("peer.spam", c.PathValue(peerKind.name), mode)
}
