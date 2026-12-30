package main

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	// newFile is the name of a file before it takes the place of the old one, as
	// sitefile makes it.
	newFile = regexp.MustCompile(`\.([^/\s"]+)\.tmp-[0-9]+`)
	// goType is the end of a line in which the YAML reader names a type of the program.
	goType = regexp.MustCompile(`(?m) not found in type .*$`)
	// openFile is the refusal of a file that others can read. It may be anywhere.
	openFile = regexp.MustCompile(`(^|[\s"])/[^\n:"]*/([^/\n:"]+ must be a private regular file)`)
	// errorText is a text in JSON under the name error, or one that ends in _error.
	errorText = regexp.MustCompile(`"(?:[a-z_]*_)?error":("(?:[^"\\]|\\.)*")`)
)

// withoutPaths returns text for the web: it names a file as the site does, and does not
// say where on this computer the site or its storage is. The log and gonn admin log have
// the whole text.
func (s *daemon) withoutPaths(text string) string {
	if !strings.ContainsRune(text, filepath.Separator) && !strings.Contains(text, " not found in type ") {
		return text
	}
	type place struct{ dir, name string }
	paths := s.config().Paths
	// Those in the site keep their names below it.
	places := []place{{paths.Storage, "the storage directory"}, {paths.Peers, "the directory of the peers"}, {paths.NNRP, "the directory of the readers"}}
	if whole, err := filepath.Abs(s.site); err == nil {
		places = append(places, place{whole, "the site directory"})
	}
	// One within another comes first.
	slices.SortStableFunc(places, func(a, b place) int { return cmp.Compare(len(b.dir), len(a.dir)) })
	for _, known := range places {
		if !filepath.IsAbs(known.dir) || known.dir == "/" {
			continue
		}
		dir := regexp.QuoteMeta(filepath.Clean(known.dir))
		text = regexp.MustCompile(dir+`/`).ReplaceAllLiteralString(text, "")
		text = regexp.MustCompile(dir+`($|[\s:;,"')])`).ReplaceAllString(text, known.name+"$1")
	}
	text = newFile.ReplaceAllString(text, "$1")
	text = openFile.ReplaceAllString(text, "$1$2")
	return goType.ReplaceAllString(text, " is not known")
}

// errorsWithoutPaths returns data, which is JSON, with each error in it as withoutPaths
// has it. All else stays, since a setting may name a file and the web shows it.
func (s *daemon) errorsWithoutPaths(data []byte) []byte {
	return errorText.ReplaceAllFunc(data, func(field []byte) []byte {
		at := slices.Index(field, ':') + 1
		var text string
		if json.Unmarshal(field[at:], &text) != nil {
			return field
		}
		short := s.withoutPaths(text)
		if short == text {
			return field
		}
		quoted, err := json.Marshal(short)
		if err != nil {
			return field
		}
		return append(slices.Clone(field[:at]), quoted...)
	})
}
