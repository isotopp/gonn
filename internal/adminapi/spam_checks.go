package adminapi

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/isotopp/gonn/internal/control"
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
	settings, err := readSpamSettings(c)
	return settings.spamSettingsState, err
}}

// spamSettingsState are the settings themselves.
type spamSettingsState struct {
	Values   map[string]string `json:"values"`
	Defaults map[string]string `json:"defaults"`
	SetBy    map[string]string `json:"set_by"`
}

type spamSettingsNow struct {
	spamSettingsState
	// WithoutCopies is what drops articles while there is no place for the copies, or nil.
	// It is not a part of the state, since it can come from a rule.
	WithoutCopies *uncopiedDrop `json:"without_copies"`
}

type uncopiedDrop struct {
	Check  string `json:"check"` // Or empty, with Rule.
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
}

func readSpamSettings(c *call) (settings spamSettingsNow, err error) {
	data, err := c.run("spam.settings")
	if err != nil {
		return settings, err
	}
	return settings, json.Unmarshal(data, &settings)
}

func getSpamSettings(c *call, _ none) (any, error) {
	settings, err := readSpamSettings(c)
	if err != nil {
		return nil, err
	}
	present, err := spamSettings.mark("", settings.spamSettingsState)
	return struct {
		marked
		WithoutCopies *uncopiedDrop `json:"without_copies"`
	}{present, settings.WithoutCopies}, err
}

func registerSpamChecks(s *Service) {
	handle(s, "GET /spam/settings", do(getSpamSettings, "spam.settings"))
	// To drop is refused here while there is no buffer for the copies.
	handle(s, "POST /spam/settings/{setting}", do(setSpamSetting, "config.set"), changes(spamSettings))
	handle(s, "GET /spam/settings/{setting}/limit", do(trySpamLimit, "spam.limit"))
	// What a drop needs besides, with the question before a buffer is made. The other two
	// calls, and the one that saves a rule, take the yes to that question (agreedBuffer).
	handle(s, "GET /spam/drop", act("spam.drop.plan", noArguments))
	handle(s, "POST /spam/checks/{check}/drop", do(dropByCheck, "spam.drop"), changes(spamSettings))
	handle(s, "POST /spam/buffer", do(makeSpamBuffer, "spam.settings", "spam.drop"), changes(spamSettings))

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

// agreedBuffer is what the user said yes to before the first drop: the size in the answer
// of GET /spam/drop, or 0 if there was no question.
type agreedBuffer struct {
	BufferBytes int64 `json:"buffer_bytes"`
}

// setToDrop runs an action that sets a check or a rule to drop, with spam.drop, which makes
// the buffer for the copies first. The daemon refuses to make one that nobody agreed to.
// It allocates 64 MiB in about 20 ms, so this is no job.
func setToDrop(c *call, agreed agreedBuffer, action string, args ...string) (any, error) {
	return c.run("spam.drop", append([]string{strconv.FormatInt(agreed.BufferBytes, 10), action}, args...)...)
}

func dropByCheck(c *call, in agreedBuffer) (any, error) {
	check := c.PathValue("check")
	if !slices.Contains(spamChecks, check) {
		return nil, errNotFound
	}
	return setCheckToDrop(c, in, check)
}

func setCheckToDrop(c *call, agreed agreedBuffer, check string) (any, error) {
	return setToDrop(c, agreed, "config.set", "spam."+check, "drop")
}

// makeSpamBuffer makes the buffer for the copies while something drops articles without
// it. As the daemon tells the operator to do, it sets that to drop once more.
func makeSpamBuffer(c *call, in agreedBuffer) (any, error) {
	settings, err := readSpamSettings(c)
	if err != nil {
		return nil, err
	}
	switch drop := settings.WithoutCopies; {
	case drop == nil:
		return nil, &control.Refusal{Words: "nothing drops articles without copies any more"}
	case drop.Rule != "":
		return setToDrop(c, in, "spam.rule.set", drop.Rule, "action=drop")
	default:
		return setCheckToDrop(c, in, drop.Check)
	}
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
