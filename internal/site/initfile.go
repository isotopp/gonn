package site

import (
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/sitefile"

	"go.yaml.in/yaml/v3"
)

// initYAML is site.yaml as Init writes it: cfg, and every setting of the
// table that cfg leaves out as a commented-out key with its default, after
// a comment with its description, under its section. A section cfg leaves
// out is commented out as a whole, so taking a default means removing the
// "# " before its key and section lines:
//
//	# login:
//	#   # How long a login failure count lasts after its latest failure.
//	#   window: 10m
//
// The comments hang on keys that cfg sets and every save keeps: commented
// keys go before the next key cfg sets in the same mapping, as its head
// comment, or after the mapping's last key, as that key's foot comment.
// sitefile.UpdateYAML keeps both when it saves another value.
func initYAML(cfg Config) ([]byte, error) {
	var root yaml.Node
	if err := root.Encode(cfg); err != nil {
		return nil, err
	}
	// layout is cfg with every setting set, for the keys and their order.
	layout := cfg
	for _, setting := range settingsTable {
		switch place := setting.place(&layout).(type) {
		case *Text:
			if *place == "" {
				*place = "unset"
			}
		case *string:
			if *place == "" {
				*place = "unset"
			}
		case *time.Duration:
			if *place == 0 {
				*place = 1
			}
		case *int:
			if *place == 0 {
				*place = 1
			}
		}
	}
	var full yaml.Node
	if err := full.Encode(layout); err != nil {
		return nil, err
	}
	commentOut(&root, &full, "")
	return sitefile.MarshalYAML(&root)
}

// commentOut adds to mapping, the encoded configuration under the dotted
// prefix, the keys of layout that it lacks, commented out.
func commentOut(mapping, layout *yaml.Node, prefix string) {
	keys := make(map[string]int, len(mapping.Content)/2)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		keys[mapping.Content[i].Value] = i
	}
	var pending []string
	var last *yaml.Node
	for i := 0; i+1 < len(layout.Content); i += 2 {
		name := layout.Content[i].Value
		at, ok := keys[name]
		if !ok {
			for _, line := range commentedOut(layout.Content[i+1], prefix+name, name) {
				if !strings.HasPrefix(line, "#") {
					line = "# " + line
				}
				pending = append(pending, line)
			}
			continue
		}
		key, value := mapping.Content[at], mapping.Content[at+1]
		if value.Kind == yaml.MappingNode {
			commentOut(value, layout.Content[i+1], prefix+name+".")
		}
		if len(pending) > 0 {
			key.HeadComment = strings.Join(pending, "\n")
			pending = nil
		}
		last = key
	}
	if len(pending) > 0 && last != nil {
		last.FootComment = strings.Join(pending, "\n")
	}
}

// commentedOut is the YAML of the key name, the dotted key, with its
// default and a comment with its description, or the section name with
// every key in it.
func commentedOut(layout *yaml.Node, key, name string) []string {
	if layout.Kind == yaml.MappingNode {
		lines := []string{name + ":"}
		for i := 0; i+1 < len(layout.Content); i += 2 {
			child := layout.Content[i].Value
			for _, line := range commentedOut(layout.Content[i+1], key+"."+child, child) {
				lines = append(lines, "  "+line)
			}
		}
		return lines
	}
	setting, ok := lookupSetting(key)
	if !ok {
		return nil
	}
	return []string{"# " + setting.Description, strings.TrimRight(name+": "+setting.defaultYAML(), " ")}
}

// defaultYAML is the setting's default as a YAML value: quoted where a
// string needs it, and empty for a runtime setting whose default follows
// from other values.
func (s Setting) defaultYAML() string {
	if s.Kind != String && s.Kind != Address {
		return s.Default
	}
	data, err := yaml.Marshal(s.Default)
	if err != nil {
		return s.Default
	}
	return strings.TrimSpace(string(data))
}
