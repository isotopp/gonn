package sitefile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"go.yaml.in/yaml/v3"
)

// UpdateYAML publishes value as the new contents of the YAML file at path
// and keeps the operator's comments, key order and formatting choices
// wherever the values did not change. See StageUpdateYAML for the rules.
func UpdateYAML(path string, value any) error {
	file, err := StageUpdateYAML(path, value)
	if err != nil {
		return err
	}
	defer file.Discard()
	return file.Publish()
}

// StageUpdateYAML stages value for path, merged into the file there, as
// StageYAML stages a complete file. It decodes the existing file into a
// node tree, encodes value into a second tree and merges the second into
// the first:
//
//   - A mapping key present in both keeps its key node, with its comments
//     and position. A key only in value is appended in value's order, with its
//     comments if value is a *yaml.Node; a key only in the file is dropped with
//     its comments.
//   - A scalar whose value and tag did not change is kept as written. A
//     changed scalar takes the new value, tag and style and keeps its
//     comments.
//   - A sequence whose items are all mappings with a scalar name key, in
//     the file and in value, matches items by name; failing that, by a
//     scalar username key on every item (reader and management logins);
//     otherwise items match by position. The result has value's items in
//     value's order; a matched item is merged and keeps its comments.
//   - A node whose kind changed (a scalar became a mapping, say) is
//     replaced and keeps the old node's comments.
//
// The output is laid out as MarshalYAML lays it out, so a file indented
// otherwise is re-indented to two spaces. A missing file, or one with no
// document, is staged as StageYAML stages it. A file that does not parse,
// or holds more than one document, is refused and left as it is.
func StageUpdateYAML(path string, value any) (StagedFile, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return StageYAML(path, value)
	}
	if err != nil {
		return StagedFile{}, err
	}
	merged, err := MergeYAML(data, value)
	if err != nil {
		return StagedFile{}, fmt.Errorf("update %s: %w", path, err)
	}
	return stageFile(path, merged)
}

// MergeYAML returns data, the contents of a YAML file, with value merged into it,
// as StageUpdateYAML does.
func MergeYAML(data []byte, value any) ([]byte, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := decoder.Decode(&document); errors.Is(err, io.EOF) {
		// The file is empty or holds only comments; keep them on top.
		encoded, err := MarshalYAML(value)
		if err != nil {
			return nil, err
		}
		comments := bytes.TrimSpace(data)
		if len(comments) == 0 {
			return encoded, nil
		}
		return append(append(comments, '\n'), encoded...), nil
	} else if err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("the file holds more than one YAML document")
	}

	// Encode would drop the comments of a node.
	next, isNode := value.(*yaml.Node)
	if !isNode {
		next = new(yaml.Node)
		if err := next.Encode(value); err != nil {
			return nil, err
		}
	}
	if len(document.Content) == 0 {
		document.Content = []*yaml.Node{next}
	} else {
		document.Content[0] = mergeNode(document.Content[0], next)
	}
	return MarshalYAML(&document)
}

// mergeNode returns next merged into old, reusing old's nodes where it can.
func mergeNode(old, next *yaml.Node) *yaml.Node {
	if old.Kind != next.Kind || old.Kind == yaml.AliasNode || old.Anchor != "" {
		keepComments(next, old)
		return next
	}
	switch old.Kind {
	case yaml.ScalarNode:
		if old.Value != next.Value || old.ShortTag() != next.ShortTag() {
			old.Value, old.Tag, old.Style = next.Value, next.Tag, next.Style
		}
	case yaml.MappingNode:
		if len(old.Content) == 0 {
			// {} can only be written in this style, so it says nothing about
			// what the operator wants for the entries.
			old.Style = next.Style
		}
		old.Content = mergeMapping(old.Content, next.Content)
	case yaml.SequenceNode:
		old.Content = mergeSequence(old.Content, next.Content)
	default:
		keepComments(next, old)
		return next
	}
	return old
}

// mergeMapping merges the key and value pairs of next into old.
func mergeMapping(old, next []*yaml.Node) []*yaml.Node {
	nextValue := make(map[string]*yaml.Node, len(next)/2)
	for i := 0; i+1 < len(next); i += 2 {
		nextValue[next[i].Value] = next[i+1]
	}
	merged := make([]*yaml.Node, 0, len(next))
	kept := make(map[string]bool, len(old)/2)
	for i := 0; i+1 < len(old); i += 2 {
		key := old[i]
		value, ok := nextValue[key.Value]
		if !ok || key.Kind != yaml.ScalarNode || kept[key.Value] {
			continue
		}
		kept[key.Value] = true
		merged = append(merged, key, mergeNode(old[i+1], value))
	}
	for i := 0; i+1 < len(next); i += 2 {
		if !kept[next[i].Value] {
			merged = append(merged, next[i], next[i+1])
		}
	}
	return merged
}

// mergeSequence merges the items of next into old: by name or username
// when every item has one, otherwise by position.
func mergeSequence(old, next []*yaml.Node) []*yaml.Node {
	merged := make([]*yaml.Node, len(next))
	if key := identityKey(old, next); key != "" {
		byKey := make(map[string][]*yaml.Node)
		for _, item := range old {
			id := itemKey(item, key)
			byKey[id] = append(byKey[id], item)
		}
		for i, item := range next {
			id := itemKey(item, key)
			if candidates := byKey[id]; len(candidates) > 0 {
				merged[i] = mergeNode(candidates[0], item)
				byKey[id] = candidates[1:]
			} else {
				merged[i] = item
			}
		}
		return merged
	}
	for i, item := range next {
		if i < len(old) {
			merged[i] = mergeNode(old[i], item)
		} else {
			merged[i] = item
		}
	}
	return merged
}

// identityKey returns the first of name and username that every item of
// old and next has, or "" when neither does.
func identityKey(old, next []*yaml.Node) string {
	for _, key := range []string{"name", "username"} {
		if allHave(old, key) && allHave(next, key) {
			return key
		}
	}
	return ""
}

// allHave reports whether every item is a mapping with a scalar key.
func allHave(items []*yaml.Node, key string) bool {
	for _, item := range items {
		if itemKey(item, key) == "" {
			return false
		}
	}
	return true
}

// itemKey returns the value of item's key, or "" when item is not a
// mapping with a non-empty scalar value for key.
func itemKey(item *yaml.Node, key string) string {
	if item.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(item.Content); i += 2 {
		k, value := item.Content[i], item.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == key && value.Kind == yaml.ScalarNode {
			return value.Value
		}
	}
	return ""
}

// keepComments copies old's comments to next.
func keepComments(next, old *yaml.Node) {
	next.HeadComment, next.LineComment, next.FootComment = old.HeadComment, old.LineComment, old.FootComment
}
