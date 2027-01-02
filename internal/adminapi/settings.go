package adminapi

import (
	"encoding/json"

	"github.com/isotopp/gonn/internal/site"
)

// registerSettings has the calls for the settings of site.yaml and for a reload. The
// daemon refuses to change a setting that ADR 0003 keeps for the commands.
func registerSettings(s *Service) {
	handle(s, "GET /settings", do(listSettings, "config.sources"))
	handle(s, "GET /settings/{setting}", show(settings))
	handle(s, "PUT /settings/{setting}", act("config.set", func(c *call, in settingInput) []string {
		return []string{c.PathValue("setting"), in.Value}
	}), changes(settings))
	handle(s, "POST /reload", act("reload", noArguments), unmarked("it takes what the files have by then, which no page shows in full"))
	handle(s, "GET /connected", do(getConnected))
}

type settingInput struct {
	Value string `json:"value"` // As config set takes it.
}

// settings is the kind of the settings. Its state is that of site.State.
var settings = kind{name: "setting", actions: []string{"config.sources"}, state: func(c *call, key string) (any, error) {
	all, err := readSettings(c)
	if err != nil {
		return nil, err
	}
	for _, setting := range all.Settings {
		if setting.Key == key {
			return setting, nil
		}
	}
	return nil, nil
}}

// settingsData is the reply of config.sources.
type settingsData struct {
	Settings      []site.State `json:"settings"`
	Paths         []site.State `json:"paths"`
	SiteYAMLError string       `json:"site_yaml_error"`
}

// readSettings returns all settings, without what could be a secret.
func readSettings(c *call) (settingsData, error) {
	data, err := c.run("config.sources")
	if err != nil {
		return settingsData{}, err
	}
	var all settingsData
	if err := json.Unmarshal(data, &all); err != nil {
		return settingsData{}, err
	}
	for i := range all.Settings {
		if setting := &all.Settings[i]; setting.Secret {
			setting.Value = onlyWhether(setting.Value)
			if setting.Waiting != nil {
				waiting := onlyWhether(*setting.Waiting)
				setting.Waiting = &waiting
			}
		}
	}
	return all, nil
}

// onlyWhether stands for the value of a setting that is not shown: "set", or empty.
func onlyWhether(value string) string {
	if value == "" {
		return ""
	}
	return "set"
}

func listSettings(c *call, _ none) (any, error) {
	all, err := readSettings(c)
	if err != nil {
		return nil, err
	}
	answer := struct {
		Settings []marked `json:"settings"`
		// Paths have no mark, since no call changes them.
		Paths         []site.State `json:"paths"`
		SiteYAMLError string       `json:"site_yaml_error,omitempty"`
	}{Settings: []marked{}, Paths: all.Paths, SiteYAMLError: all.SiteYAMLError}
	for _, setting := range all.Settings {
		one, err := settings.mark(setting.Key, setting)
		if err != nil {
			return nil, err
		}
		answer.Settings = append(answer.Settings, one)
	}
	return answer, nil
}

func getConnected(c *call, _ none) (any, error) {
	now := c.service.options.Connected()
	now.Admins = c.service.sessions.count("")
	return now, nil
}
