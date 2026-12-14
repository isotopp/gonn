package article

import "bytes"

// HeaderKind is the kind of a raw header line, as EncodedHeader finds it.
type HeaderKind uint8

const (
	HeaderContinuation HeaderKind = iota
	HeaderOther
	HeaderPath
	HeaderXref
)

// EncodedHeader identifies a raw header line without changing its bytes. The
// returned offset is immediately after the colon, or zero if there is none.
// Names match exactly, ignoring case: Parse refuses a blank before the colon,
// so "Path : x" is not a Path field here.
func EncodedHeader(line []byte) (HeaderKind, int) {
	if len(line) == 0 || line[0] == ' ' || line[0] == '\t' {
		return HeaderContinuation, 0
	}
	name, _, found := bytes.Cut(line, []byte(":"))
	offset := 0
	if found {
		offset = len(name) + 1
	}
	switch {
	case bytes.EqualFold(name, []byte("Xref")):
		return HeaderXref, offset
	case bytes.EqualFold(name, []byte("Path")):
		return HeaderPath, offset
	default:
		return HeaderOther, offset
	}
}
