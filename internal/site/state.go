package site

import (
	"fmt"
)

// How a change of a setting takes effect, as the reference docs say it.
const (
	ChangeLive    = "live"    // With config set, or a reload.
	ChangeReload  = "reload"  // Edited in site.yaml, and reloaded.
	ChangeRestart = "restart" // Edited in site.yaml, and applied at the next start.
)

// Change says how a change of the setting takes effect.
func (s Setting) Change() string {
	switch {
	case !s.Reload:
		return ChangeRestart
	case s.InPair:
		return ChangeReload
	}
	return ChangeLive
}

// State is a setting with its value in use, as gonn config show --sources gives it.
type State struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Default     string `json:"default"`
	Description string `json:"description"`
	// Value is the one in use. A size is in bytes.
	Value  string `json:"value"`
	Source string `json:"source"`
	// SetBy names the flag or variable that gives the value, and is empty if neither
	// does.
	SetBy  string `json:"set_by,omitempty"`
	Change string `json:"change"`
	// Waiting is the value in site.yaml, if that is not the one in use: a flag or a
	// variable comes before it, or it needs a reload or a restart.
	Waiting *string `json:"waiting,omitempty"`
	// Secret is Setting.Secret.
	Secret bool `json:"secret"`
	// Web says whether the web may change the setting, and WebRefusal why not.
	Web        bool   `json:"web"`
	WebRefusal string `json:"web_refusal,omitempty"`
}

// computedDefault stands for a default that follows from other values, in
// State.Waiting.
const computedDefault = "default"

// States describes the settings of origins, in their order. flags and env are the
// lookups that the daemon was started with, and waiting comes from Waiting, or is nil.
func States(origins []Origin, flags, env Lookup, waiting map[string]string) []State {
	states := make([]State, 0, len(origins))
	for _, origin := range origins {
		setting, found := lookupSetting(origin.Key)
		if !found {
			panic("site: " + origin.Key + " is not a setting")
		}
		refusal := setting.Web.Refusal()
		state := State{
			Key: setting.Key, Kind: setting.Kind.String(), Default: setting.Default, Description: setting.Description,
			Value: origin.Value, Source: origin.Source.String(), SetBy: Override(setting.Key, flags, env), Change: setting.Change(),
			Secret: setting.Secret, Web: refusal == "", WebRefusal: refusal,
		}
		if value, waits := waiting[setting.Key]; waits {
			state.Waiting = &value
		}
		states = append(states, state)
	}
	return states
}

// Waiting returns the values of site.yaml that are not in use, by key, in the form of
// Origin.Value. running is the effective configuration in use, and file is site.yaml as
// it is now, with its keys. A setting that a flag or a variable gives waits only if the
// file has its key. A default that follows from other values is "default".
func Waiting(running, file Config, keys Keys, flags, env Lookup) (map[string]string, error) {
	runningSettings, err := RuntimeFrom(running, nil, nil)
	if err != nil {
		return nil, err
	}
	fileSettings, err := RuntimeFrom(file, nil, nil)
	if err != nil {
		return nil, err
	}
	waiting := map[string]string{}
	wait := func(setting Setting, value string) {
		if _, _, given := setting.given(flags, env); !given || keys.Has(setting.Key) {
			waiting[setting.Key] = value
		}
	}
	before := SiteSources(running, nil, nil, nil)
	for i, after := range SiteSources(file, nil, nil, nil) {
		if after.Value != before[i].Value {
			wait(siteTable[i], after.Value)
		}
	}
	for _, setting := range runtimeTable {
		after := setting.Value(fileSettings)
		if after == setting.Value(runningSettings) {
			continue
		}
		if _, set := setting.fileText(&file); !set && setting.Default == "" {
			wait(setting, computedDefault)
		} else {
			wait(setting, fmt.Sprint(after))
		}
	}
	return waiting, nil
}

// PathStates describes the keys below paths, which are not in the settings table, since
// only site.yaml has them. running is the configuration in use, and file is site.yaml as
// it is now, or nil if nobody can read it.
func PathStates(running Config, file *Config) []State {
	defaults := defaultConfig().Paths
	var states []State
	for _, path := range []struct {
		key, description string
		of               func(DataPaths) string
	}{
		{"paths.storage", "Directory for all data: buffers, article store, metadata, the peers' queues, the header file and the web readers' databases.",
			func(p DataPaths) string { return p.Storage }},
		{"paths.peers", "Directory with one subdirectory for each peer, for its settings.", func(p DataPaths) string { return p.Peers }},
		{"paths.nnrp", "Directory for readers: accounts, message of the day, moderators list.", func(p DataPaths) string { return p.NNRP }},
		{"paths.control-socket", "Socket on which the gonn commands reach the daemon.", func(p DataPaths) string { return p.Control }},
	} {
		state := State{
			Key: path.key, Kind: "path", Default: path.of(defaults), Description: path.description,
			Value: path.of(running.Paths), Source: FromSiteYAML.String(), Change: ChangeRestart, WebRefusal: WebNamesFile.Refusal(),
		}
		if file != nil && path.of(file.Paths) != state.Value {
			waiting := path.of(file.Paths)
			state.Waiting = &waiting
		}
		states = append(states, state)
	}
	return states
}
