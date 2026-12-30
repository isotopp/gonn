package article

import (
	"bytes"
	"errors"
	"maps"
	"strings"
)

// RelayPath returns the article as a relaying agent stores it once it has
// accepted it (RFC 5537 section 3.2.1): Path starts with identity, the
// site's own, and a Path diagnostic. The diagnostic is "!" (giving "!!")
// when the leftmost Path identity is one of source, the identities the
// sending peer is expected to use, compared without case; otherwise it is
// ".MISMATCH." and the first of them. Only the start of the Path value
// changes: the other fields, the folding of Path and the body keep their
// bytes. A Path field with no blank after the colon gets one.
//
// parsed is Parse's result for raw; the Parsed returned matches the new
// bytes, and parsed itself is not changed.
func RelayPath(raw []byte, parsed Parsed, identity string, source []string) ([]byte, Parsed, error) {
	if len(source) == 0 {
		return nil, Parsed{}, errors.New("relaying needs the source's Path identities")
	}
	diagnostic := ".MISMATCH." + source[0]
	if len(parsed.Path) > 0 {
		for _, expected := range source {
			if strings.EqualFold(parsed.Path[0], expected) {
				diagnostic = ""
				break
			}
		}
	}
	prefix := identity + "!" + diagnostic + "!"

	end := bytes.Index(raw, []byte("\r\n\r\n"))
	if end < 0 {
		return nil, Parsed{}, errors.New("missing header and body separator")
	}
	at, blank := pathValueStart(raw[:end+2])
	if at < 0 {
		return nil, Parsed{}, errors.New("article has no Path header")
	}
	result := make([]byte, 0, len(raw)+len(prefix)+1)
	result = append(result, raw[:at]...)
	if blank {
		result = append(result, ' ')
	}
	result = append(result, prefix...)
	result = append(result, raw[at:]...)

	relayed := parsed
	relayed.Headers = maps.Clone(parsed.Headers)
	relayed.Headers.Set("Path", prefix+parsed.Headers.Get("Path"))
	relayed.Path = append([]string{identity}, parsed.Path...)
	return result, relayed, nil
}

// pathValueStart returns the offset in a header block, each line ending in
// CRLF, of the first byte of the Path field's value that is not white
// space, which may be on a continuation line. blank reports that the value
// starts right after the colon, so a blank must be inserted. The offset is
// -1 when there is no Path field.
func pathValueStart(block []byte) (at int, blank bool) {
	line, pending := 0, false
	for line < len(block) {
		next := bytes.Index(block[line:], []byte("\r\n")) + line
		kind, offset := EncodedHeader(block[line:next])
		switch {
		case kind == HeaderPath:
			pending = true
			start := line + offset
			value := start
			for value < next && (block[value] == ' ' || block[value] == '\t') {
				value++
			}
			if value < next {
				return value, value == start
			}
		case pending && kind == HeaderContinuation:
			value := line
			for value < next && (block[value] == ' ' || block[value] == '\t') {
				value++
			}
			if value < next {
				return value, false
			}
		case pending:
			return -1, false // Parse refuses an empty Path.
		}
		line = next + 2
	}
	return -1, false
}

// BeforeRelay returns the result of Parse for an article that this site stored as
// it was before RelayPath: Path does not begin with identity, the site's own, and
// the diagnostic. Any other article stays as it is. parsed itself is not changed.
func BeforeRelay(parsed Parsed, identity string) Parsed {
	first, rest, _ := strings.Cut(parsed.Headers.Get("Path"), "!")
	diagnostic, rest, found := strings.Cut(rest, "!")
	if !found || len(parsed.Path) == 0 || !strings.EqualFold(strings.TrimSpace(first), identity) ||
		diagnostic != "" && !strings.HasPrefix(diagnostic, ".MISMATCH.") {
		return parsed
	}
	parsed.Headers = maps.Clone(parsed.Headers)
	parsed.Headers.Set("Path", rest)
	parsed.Path = parsed.Path[1:]
	return parsed
}
