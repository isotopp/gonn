package site

import (
	"fmt"
	"time"

	"go.yaml.in/yaml/v3"
)

// Keys is the set of dotted keys a site.yaml file holds, such as
// articles.max-bytes, sections (articles) included. It sits beside a
// Config, not in it, so Config stays comparable with ==. A nil Keys holds
// none.
type Keys map[string]bool

// Has reports whether the file holds key.
func (k Keys) Has(key string) bool {
	return k[key]
}

// KeysOf returns the keys of site.yaml once cfg is saved to it: the keys
// Config always writes, and the runtime settings cfg sets. A save replaces
// the file's keys with these (sitefile.UpdateYAML), so config set uses it
// in place of reading the file again.
func KeysOf(cfg Config) (Keys, error) {
	var document yaml.Node
	if err := document.Encode(cfg); err != nil {
		return nil, err
	}
	return keysOf(&document), nil
}

// keysOf collects the dotted keys of the mappings in a YAML node tree.
func keysOf(node *yaml.Node) Keys {
	keys := Keys{}
	var walk func(prefix string, node *yaml.Node)
	walk = func(prefix string, node *yaml.Node) {
		switch node.Kind {
		case yaml.DocumentNode:
			for _, child := range node.Content {
				walk(prefix, child)
			}
		case yaml.MappingNode:
			for i := 0; i+1 < len(node.Content); i += 2 {
				key := prefix + node.Content[i].Value
				keys[key] = true
				walk(key+".", node.Content[i+1])
			}
		}
	}
	walk("", node)
	return keys
}

// Origin is a setting's effective value and the source it came from.
type Origin struct {
	Key    string
	Value  string
	Source Source
}

// source is where the setting's effective value comes from: its flag, else
// its variable, else site.yaml when the file holds the key, else the
// default.
func (s Setting) source(keys Keys, flags, env Lookup) Source {
	if _, source, given := s.given(flags, env); given {
		return source
	}
	if keys.Has(s.Key) {
		return FromSiteYAML
	}
	return FromDefault
}

// SiteSources returns the settings of the site configuration, in table
// order, each with its value in cfg, the effective configuration, and its
// source. keys are the keys site.yaml holds, and flags and env the
// lookups cfg was made with. A setting from the default has the value cfg
// runs with, which for some keys differs from the Default gonn init
// writes (nntp.enabled is false when site.yaml omits it). A duration
// that is 0 in cfg, such as an absent login.deadline, runs as its Default,
// and so does an absent controls.gpg.
func SiteSources(cfg Config, keys Keys, flags, env Lookup) []Origin {
	origins := make([]Origin, 0, len(siteTable))
	for _, setting := range siteTable {
		value, _ := setting.fileText(&cfg)
		if d, ok := setting.place(&cfg).(*time.Duration); ok && *d == 0 {
			value = setting.Default
		}
		if text, ok := setting.place(&cfg).(*Text); ok && *text == "" {
			value = setting.Default
		}
		origins = append(origins, Origin{Key: setting.Key, Value: value, Source: setting.source(keys, flags, env)})
	}
	return origins
}

// RuntimeSources returns the runtime settings, in table order, each with
// its value in settings, the runtime settings in use, as the
// runtime-settings log line gives it, and its source. keys are the keys
// of the site.yaml settings came from, and flags and env the lookups.
func RuntimeSources(settings Runtime, keys Keys, flags, env Lookup) []Origin {
	origins := make([]Origin, 0, len(runtimeTable))
	for _, setting := range runtimeTable {
		origins = append(origins, Origin{Key: setting.Key, Value: fmt.Sprint(setting.Value(settings)), Source: setting.source(keys, flags, env)})
	}
	return origins
}

// SourcesLogArgs are the sources of origins as slog key-value pairs, each
// named by its key, for the daemon's settings-sources line.
func SourcesLogArgs(origins []Origin) []any {
	args := make([]any, 0, 2*len(origins))
	for _, origin := range origins {
		args = append(args, origin.Key, origin.Source.String())
	}
	return args
}
