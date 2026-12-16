package articletext

import (
	"bytes"
	"iter"
	"strings"
)

// header is the header of an article or body part, with its line ends.
type header []byte

// splitHeader splits an article or body part into header and body. The
// header ends at an empty line, or where a line cannot be part of it: such
// a line belongs to the body, since nothing may be lost.
func splitHeader(raw []byte) (header, []byte) {
	for at := 0; at < len(raw); {
		line := raw[at:]
		if end := bytes.IndexByte(line, '\n'); end >= 0 {
			line = line[:end+1]
		}
		content := bytes.TrimRight(line, "\r\n")
		if len(content) == 0 {
			return header(raw[:at]), raw[at+len(line):]
		}
		folded := at > 0 && (content[0] == ' ' || content[0] == '\t')
		if !folded && fieldName(content) == nil {
			return header(raw[:at]), raw[at:]
		}
		at += len(line)
	}
	return header(raw), nil
}

// fieldName gives the name of the field that starts with line, or nil.
func fieldName(line []byte) []byte {
	name, _, found := bytes.Cut(line, []byte(":"))
	if !found || len(name) == 0 {
		return nil
	}
	for _, c := range name {
		if c <= ' ' || c > '~' {
			return nil
		}
	}
	return name
}

// all gives the names and values of the fields. A value is still folded.
func (h header) all() iter.Seq2[[]byte, []byte] {
	return func(yield func(name, value []byte) bool) {
		for rest := []byte(h); len(rest) > 0; {
			end := 0
			for {
				next := bytes.IndexByte(rest[end:], '\n')
				if next < 0 {
					end = len(rest)
					break
				}
				end += next + 1
				if end == len(rest) || rest[end] != ' ' && rest[end] != '\t' {
					break
				}
			}
			name := fieldName(rest[:end])
			if !yield(name, rest[len(name)+1:end]) {
				return
			}
			rest = rest[end:]
		}
	}
}

// get gives the unfolded value of the first field of a name.
func (h header) get(name string) []byte {
	for found, value := range h.all() {
		if strings.EqualFold(string(found), name) {
			return unfold(value)
		}
	}
	return nil
}

// unfold takes the line ends out of a value.
func unfold(value []byte) []byte {
	unfolded := make([]byte, 0, len(value))
	for _, c := range value {
		if c != '\r' && c != '\n' {
			unfolded = append(unfolded, c)
		}
	}
	return bytes.TrimSpace(unfolded)
}
