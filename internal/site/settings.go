package site

import (
	"fmt"
	"strings"
)

// Set changes the setting name, a key of the settings table that reload
// applies, such as nntp.implicit-tls, to value. It checks that value
// has the setting's syntax; Validate checks the result. It refuses a key
// that is not in the table and a key that takes effect only at a restart.
func (cfg *Config) Set(name, value string) error {
	setting, ok := lookupSetting(name)
	if !ok {
		if err := removedKey(name); err != nil {
			return err
		}
		if strings.HasPrefix(name, "paths.") {
			return fmt.Errorf("%s takes effect at a restart; edit site.yaml", name)
		}
		return fmt.Errorf("%q is not a setting; gonn config set --help lists them", name)
	}
	if !setting.Reload {
		return fmt.Errorf("%s takes effect at a restart; edit site.yaml, or use %s or %s", name, setting.Env, setting.Flag())
	}
	parsed, err := setting.parse(name, value)
	if err != nil {
		return err
	}
	setting.store(cfg, value, parsed)
	return nil
}

// ValueOf returns the value of a setting as cfg has it, or its default if cfg does not set
// it. known is false if there is no such setting.
func (cfg Config) ValueOf(name string) (value string, known bool) {
	setting, known := lookupSetting(name)
	if !known {
		return "", false
	}
	value, _ = setting.resolve(&cfg, nil, nil)
	return value, true
}

// Section is a site.yaml section of settings that reload applies, as
// gonn config set --help lists them. The top-level keys have the section
// "".
type Section struct {
	Name string
	Keys []string
}

// SettableSections lists the settings that config set takes, by section,
// in the order of the settings table.
func SettableSections() []Section {
	var sections []Section
	for _, setting := range settingsTable {
		if !setting.Reload {
			continue
		}
		section, key, nested := strings.Cut(setting.Key, ".")
		if !nested {
			section, key = "", setting.Key
		}
		if len(sections) == 0 || sections[len(sections)-1].Name != section {
			sections = append(sections, Section{Name: section})
		}
		last := &sections[len(sections)-1]
		last.Keys = append(last.Keys, key)
	}
	return sections
}
