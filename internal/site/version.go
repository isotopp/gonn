package site

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/isotopp/gonn/internal/sitefile"

	"go.yaml.in/yaml/v3"
)

// CurrentVersion is the format of site.yaml that this gonn reads and
// writes, in the file's top-level key version. A file without the key is
// version 1. The version describes the file's format, not gonn's release.
const CurrentVersion = 3

const versionKey = "version"

// migrationSteps[v] brings the top-level mapping of a site.yaml of version
// v to version v+1 and returns the changes it made, one line per key. It
// returns an error, and the caller writes nothing, when it cannot decide
// something the operator must choose.
var migrationSteps = map[int]func(root *yaml.Node) ([]string, error){
	1: toVersion2,
	2: toVersion3,
}

// Migration is what Migrate did to bring site.yaml to CurrentVersion.
type Migration struct {
	// From is the version the file had.
	From int
	// Changes are the changes, one line per key, the version included.
	// None when the file was current.
	Changes []string
	// Backup is the copy of the original, site.yaml.v1 for version 1, or
	// "" when the file was current.
	Backup string
	// BackupKept is true when Backup was there already and was left as
	// it was, since an older copy is never overwritten.
	BackupKept bool
}

// MarshalYAML writes the configuration with the current format version
// first, so that gonn init and every save write it.
func (cfg Config) MarshalYAML() (any, error) {
	type fields Config
	return struct {
		Version int `yaml:"version"`
		fields  `yaml:",inline"`
	}{CurrentVersion, fields(cfg)}, nil
}

// Migrate brings site.yaml in the directory site to CurrentVersion, as
// gonn serve and config set do. An older file is migrated as ReadKeys reads
// it; the original is kept next to it as site.yaml.v<version> unless that
// copy exists, and the result is written atomically. A current file is
// left as it is, and not decoded: Migrate leaves it to ReadKeys or the
// save that follows. An older file that ReadKeys would refuse, or whose
// migration can't decide something, is refused, and Migrate changes
// nothing.
func Migrate(site string) (Migration, error) {
	file, document, err := loadSiteFile(site)
	if err != nil {
		return Migration{}, err
	}
	migration := Migration{From: file.from, Changes: file.changes}
	if file.from == CurrentVersion {
		return migration, nil
	}
	if err := file.decode(document); err != nil {
		return Migration{}, err
	}
	migration.Backup = file.name + ".v" + strconv.Itoa(file.from)
	if err := sitefile.CreateFile(migration.Backup, file.original); errors.Is(err, fs.ErrExist) {
		migration.BackupKept = true
	} else if err != nil {
		return migration, fmt.Errorf("keep the original %s: %w", file.name, err)
	}
	if err := sitefile.ReplaceFile(file.name, file.data); err != nil {
		return migration, err
	}
	return migration, nil
}

// migrateDocument brings a site.yaml document to CurrentVersion in place
// and returns the version it had and the changes. A document that is not a
// mapping is left to the decoder, which says what is wrong with it.
func migrateDocument(document *yaml.Node) (from int, changes []string, err error) {
	if document.Kind != yaml.DocumentNode || len(document.Content) == 0 || document.Content[0].Kind != yaml.MappingNode {
		return CurrentVersion, nil, nil
	}
	root := document.Content[0]
	from, err = fileVersion(root)
	if err != nil {
		return 0, nil, err
	}
	for version := from; version < CurrentVersion; version++ {
		step, err := migrationSteps[version](root)
		if err != nil {
			return from, nil, fmt.Errorf("cannot migrate it from version %d to %d: %w", version, version+1, err)
		}
		changes = append(changes, step...)
	}
	if from < CurrentVersion {
		changes = append(changes, setVersion(root, from))
	}
	return from, changes, nil
}

// fileVersion is the version of the top-level mapping root: its key
// version, or 1 without it.
func fileVersion(root *yaml.Node) (int, error) {
	at := keyIndex(root, versionKey)
	if at < 0 {
		return 1, nil
	}
	value := root.Content[at+1]
	version, err := strconv.Atoi(value.Value)
	if value.Kind != yaml.ScalarNode || err != nil {
		return 0, fmt.Errorf("version must be a whole number, not %q", value.Value)
	}
	if version < 1 || version > CurrentVersion {
		return 0, fmt.Errorf("version %d is not a format of site.yaml that this gonn knows; it reads versions 1 to %d, and a newer gonn may have written it", version, CurrentVersion)
	}
	return version, nil
}

// setVersion sets the version of root to CurrentVersion, as its first key
// if it has none, and returns the change.
func setVersion(root *yaml.Node, from int) string {
	if at := keyIndex(root, versionKey); at >= 0 {
		value := root.Content[at+1]
		value.Value, value.Tag, value.Style = strconv.Itoa(CurrentVersion), "!!int", 0
		return fmt.Sprintf("version: %d, was %d", CurrentVersion, from)
	}
	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: versionKey}
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(CurrentVersion)}
	root.Content = append([]*yaml.Node{key, value}, root.Content...)
	return fmt.Sprintf("version: %d, added; a file without a version is version %d", CurrentVersion, from)
}

// keyIndex is the index in mapping.Content of the key node key, or -1.
func keyIndex(mapping *yaml.Node, key string) int {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return -1
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if k := mapping.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			return i
		}
	}
	return -1
}

// sectionOf is the mapping of the top-level key name, or nil when root has
// none. A section that is not a mapping is left to the decoder.
func sectionOf(root *yaml.Node, name string) *yaml.Node {
	at := keyIndex(root, name)
	if at < 0 || root.Content[at+1].Kind != yaml.MappingNode {
		return nil
	}
	return root.Content[at+1]
}

// oldKey is a key of a version 1 section that the step from 1 to 2 reads.
type oldKey struct {
	name    string // the dotted key, such as transit.starttls
	section *yaml.Node
	key     *yaml.Node
	value   *yaml.Node
}

// findOld finds the key name of section, the mapping of the top-level key
// prefix, or returns nil.
func findOld(section *yaml.Node, prefix, name string) *oldKey {
	at := keyIndex(section, name)
	if at < 0 {
		return nil
	}
	return &oldKey{name: prefix + "." + name, section: section, key: section.Content[at], value: section.Content[at+1]}
}

func (k *oldKey) text() (string, error) {
	if k.value.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("%s must be an address, host:port", k.name)
	}
	var text string
	if err := k.value.Decode(&text); err != nil {
		return "", fmt.Errorf("%s must be an address, host:port, not %q", k.name, k.value.Value)
	}
	return text, nil
}

func (k *oldKey) bool() (bool, error) {
	var on bool
	if err := k.value.Decode(&on); err != nil || k.value.Kind != yaml.ScalarNode {
		return false, fmt.Errorf("%s must be true or false, not %q", k.name, k.value.Value)
	}
	return on, nil
}

// newKey is a key of the nntp section that the step from 1 to 2 writes,
// with the comments of the keys it replaces.
type newKey struct {
	name     string
	value    any
	comments []string
	line     string
}

// takeComments moves the comments that describe the old keys to k: their
// head comments, and their line comments, which stay line comments if
// only one key had any.
func (k *newKey) takeComments(old ...*oldKey) {
	var lines []string
	for _, o := range old {
		k.comments = append(k.comments, nonEmpty(o.key.HeadComment, o.value.HeadComment)...)
		lines = append(lines, nonEmpty(o.key.LineComment, o.value.LineComment)...)
	}
	if len(lines) == 1 {
		k.line = lines[0]
	} else {
		k.comments = append(k.comments, lines...)
	}
}

func nonEmpty(comments ...string) []string {
	var kept []string
	for _, comment := range comments {
		if comment != "" {
			kept = append(kept, comment)
		}
	}
	return kept
}

// toVersion2 is the step from version 1 to 2 (US-07): the listener pairs
// of the transit and reader services become the one NNTP listener pair,
// and the session limit, which counted each service's sessions, doubles.
func toVersion2(root *yaml.Node) ([]string, error) {
	transit, reader, nntp := sectionOf(root, "transit"), sectionOf(root, "reader"), sectionOf(root, "nntp")
	var changes []string
	var written []newKey
	var removed []*oldKey

	// A version 1 file that already holds a key of the listener pair can't
	// say which of the two the operator meant.
	conflict := func(name string, old ...*oldKey) error {
		if keyIndex(nntp, name) < 0 {
			return nil
		}
		var names []string
		for _, o := range old {
			if o != nil {
				names = append(names, o.name)
			}
		}
		return fmt.Errorf("it has both nntp.%s and %s; keep one of them, or remove the version 1 keys and add version: 2", name, strings.Join(names, " and "))
	}

	// nntp.enabled is on if either service was: readers need the
	// listeners too. Version 1 read a missing transit.enabled as off, as
	// version 2 reads a missing nntp.enabled, so the key is written only
	// when transit.enabled was there or the result is on.
	transitEnabled, readerEnabled := findOld(transit, "transit", "enabled"), findOld(reader, "reader", "enabled")
	if transitEnabled != nil || readerEnabled != nil {
		on := false
		var from []string
		for _, o := range []*oldKey{transitEnabled, readerEnabled} {
			if o == nil {
				continue
			}
			value, err := o.bool()
			if err != nil {
				return nil, err
			}
			on = on || value
			from = append(from, fmt.Sprintf("%s %v", o.name, value))
		}
		if transitEnabled != nil || on {
			if err := conflict("enabled", transitEnabled); err != nil {
				return nil, err
			}
			key := newKey{name: "enabled", value: on}
			if transitEnabled != nil {
				key.takeComments(transitEnabled)
				removed = append(removed, transitEnabled)
			}
			written = append(written, key)
			changes = append(changes, fmt.Sprintf("nntp.enabled: %v, from %s; the listeners serve peers and readers", on, strings.Join(from, " and ")))
		}
	}

	// Each listener address is the one that is set, and the reader's if
	// both are set and differ: there are many readers and few peers.
	for _, name := range []string{"implicit-tls", "starttls"} {
		peers, readers := findOld(transit, "transit", name), findOld(reader, "reader", name)
		if peers == nil && readers == nil {
			continue
		}
		if err := conflict(name, peers, readers); err != nil {
			return nil, err
		}
		var peerAddress, readerAddress string
		var err error
		if peers != nil {
			if peerAddress, err = peers.text(); err != nil {
				return nil, err
			}
		}
		if readers != nil {
			if readerAddress, err = readers.text(); err != nil {
				return nil, err
			}
		}
		key := newKey{name: name}
		var change string
		switch {
		case peerAddress != "" && readerAddress != "" && peerAddress != readerAddress:
			key.value = readerAddress
			change = fmt.Sprintf("nntp.%s: %s, from %s; %s %s is no longer used, and peers that connected there must use %s",
				name, readerAddress, readers.name, peers.name, peerAddress, readerAddress)
		case peerAddress != "" && readerAddress != "":
			key.value = readerAddress
			change = fmt.Sprintf("nntp.%s: %s, from %s and %s", name, readerAddress, peers.name, readers.name)
		case readerAddress != "":
			key.value = readerAddress
			change = fmt.Sprintf("nntp.%s: %s, from %s", name, readerAddress, readers.name)
		case peerAddress != "":
			key.value = peerAddress
			change = fmt.Sprintf("nntp.%s: %s, from %s", name, peerAddress, peers.name)
		default:
			key.value = ""
			var from []string
			for _, o := range []*oldKey{peers, readers} {
				if o != nil {
					from = append(from, o.name)
				}
			}
			change = fmt.Sprintf(`nntp.%s: "", none, from %s`, name, strings.Join(from, " and "))
		}
		for _, o := range []*oldKey{peers, readers} {
			if o != nil {
				key.takeComments(o)
				removed = append(removed, o)
			}
		}
		written = append(written, key)
		changes = append(changes, change)
	}

	// The session limit counted each service; now one pool holds both.
	if limit := findOld(sectionOf(root, "concurrency"), "concurrency", "max-sessions"); limit != nil && limit.value.Tag != "!!null" && limit.value.Value != "" {
		old, err := strconv.Atoi(limit.value.Value)
		if limit.value.Kind != yaml.ScalarNode || err != nil || old <= 0 {
			return nil, fmt.Errorf("%s is %q; version 2 doubles it, since peers and readers now share one pool of sessions, but it is not a positive whole number; correct it or remove it", limit.name, limit.value.Value)
		}
		limit.value.Value = strconv.Itoa(2 * old)
		changes = append(changes, fmt.Sprintf("%s: %d, twice %d, since peers and readers now share one pool of sessions", limit.name, 2*old, old))
	}

	if len(written) == 0 {
		return changes, nil
	}
	if err := writeNNTP(root, nntp, written); err != nil {
		return nil, err
	}
	for _, o := range removed {
		removeOld(root, o)
	}
	return changes, nil
}

// toVersion3 is the step from version 2 to 3: gonn checks the signatures of
// control messages itself, so of controls.gpg only the word off still says
// something.
func toVersion3(root *yaml.Node) ([]string, error) {
	controls := sectionOf(root, "controls")
	old := findOld(controls, "controls", "gpg")
	if old == nil {
		return nil, nil
	}
	const replacement = "check-signatures"
	if keyIndex(controls, replacement) >= 0 {
		return nil, fmt.Errorf("it has both controls.%s and %s; remove %s", replacement, old.name, old.name)
	}
	if old.value.Kind == yaml.ScalarNode && old.value.Value == "off" {
		old.key.Value = replacement
		old.value.SetString("false")
		old.value.Tag, old.value.Style = "!!bool", 0
		return []string{"controls." + replacement + ": false, from controls.gpg off"}, nil
	}
	was := old.value.Value
	removeOld(root, old)
	return []string{fmt.Sprintf("controls.gpg: removed, was %s; gonn checks signatures itself and needs no GnuPG", was)}, nil
}

// writeNNTP adds the keys to the nntp section, which it makes in front of
// the transit section, or the reader section without one, if root has
// none.
func writeNNTP(root, nntp *yaml.Node, keys []newKey) error {
	if nntp == nil {
		nntp = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		at := keyIndex(root, "transit")
		if at < 0 {
			at = keyIndex(root, "reader")
		}
		if at < 0 {
			at = len(root.Content)
		}
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "nntp"}
		root.Content = slices.Insert(root.Content, at, key, nntp)
	}
	for _, k := range keys {
		var value yaml.Node
		if err := value.Encode(k.value); err != nil {
			return err
		}
		value.LineComment = k.line
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k.name, HeadComment: strings.Join(k.comments, "\n")}
		nntp.Content = append(nntp.Content, key, &value)
	}
	return nil
}

// removeOld removes the old key from its section, and the section from
// root when it is left empty. The comments that describe the key went
// with its replacement (takeComments); those after it, such as gonn init's
// commented-out defaults, stay where they were. Those of an emptied
// section are kept as a commented-out section, as gonn init writes one.
func removeOld(root *yaml.Node, o *oldKey) {
	at := slices.Index(o.section.Content, o.key)
	if at < 0 {
		return
	}
	after := nonEmpty(o.key.FootComment, o.value.FootComment)
	o.section.Content = slices.Delete(o.section.Content, at, at+2)
	if len(o.section.Content) > 0 {
		placeComments(o.section, at, after)
		return
	}
	// The section is empty: remove it, and keep what it said.
	name, _, _ := strings.Cut(o.name, ".")
	sectionAt := keyIndex(root, name)
	if sectionAt < 0 {
		return
	}
	sectionKey := root.Content[sectionAt]
	o.section.FootComment = strings.Join(append(nonEmpty(o.section.FootComment), after...), "\n")
	var kept []string
	if inside := nonEmpty(o.section.HeadComment, o.section.FootComment); len(inside) > 0 {
		kept = append(kept, "# "+name+":")
		// A commented-out key stays commented out once, as gonn init
		// writes the keys of a commented-out section.
		for line := range strings.SplitSeq(strings.Join(inside, "\n"), "\n") {
			if m := commentedOutKey.FindStringSubmatch(line); m != nil {
				line = m[1]
			}
			kept = append(kept, "#   "+line)
		}
	}
	described := nonEmpty(sectionKey.HeadComment, sectionKey.LineComment, root.Content[sectionAt+1].LineComment)
	kept = append(kept, nonEmpty(sectionKey.FootComment)...)
	root.Content = slices.Delete(root.Content, sectionAt, sectionAt+2)
	// The comments above the section describe what took its place, the
	// nntp section, when that is there now.
	if sectionAt >= 2 && root.Content[sectionAt-2].Value == "nntp" && len(described) > 0 {
		nntpKey := root.Content[sectionAt-2]
		nntpKey.HeadComment = strings.Join(append(described, nonEmpty(nntpKey.HeadComment)...), "\n")
		described = nil
	}
	placeComments(root, sectionAt, append(described, kept...))
}

// commentedOutKey matches a comment that is a key and its value, such as
// "# outbound-window: 256", and not a description.
var commentedOutKey = regexp.MustCompile(`^# ([a-z][a-z-]*:(?: .*)?)$`)

// placeComments puts comments, which stood at index at of mapping before
// a key was removed there, on the key now at that index, above it, or
// below the one before it.
func placeComments(mapping *yaml.Node, at int, comments []string) {
	if len(comments) == 0 {
		return
	}
	text := strings.Join(comments, "\n")
	switch {
	case at < len(mapping.Content):
		key := mapping.Content[at]
		key.HeadComment = strings.Join(append([]string{text}, nonEmpty(key.HeadComment)...), "\n")
	case at >= 2:
		key := mapping.Content[at-2]
		key.FootComment = strings.Join(append(nonEmpty(key.FootComment), text), "\n")
	}
}

// RefuseRemovedVariables refuses the start while env sets a variable of a
// removed key, such as GONN_READER_IMPLICIT_TLS, naming the variable that
// replaces it. A variable can't be migrated, and without the refusal a
// site with an old unit would come up on the default ports without a
// word.
func RefuseRemovedVariables(env Lookup) error {
	for _, key := range slices.Sorted(maps.Keys(removedKeys)) {
		name := keyVariable(key)
		if _, set := env(name); !set {
			continue
		}
		replacement, _ := lookupSetting(removedKeys[key])
		return fmt.Errorf("%s is no longer read, since %s is no longer a setting; set %s instead", name, key, replacement.Env)
	}
	return nil
}

// keyVariable is the variable of a site.yaml key by the table's naming
// rule: GONN_ and the key in capitals, with underscores for dots and
// dashes.
func keyVariable(key string) string {
	return "GONN_" + strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(key))
}
