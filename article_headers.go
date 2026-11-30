package main

import "bytes"

type encodedHeaderKind uint8

const (
	headerContinuation encodedHeaderKind = iota
	headerOther
	headerPath
	headerXref
)

// encodedHeader identifies a raw header line without changing its bytes. The
// returned offset is immediately after the colon, or zero if there is none.
func encodedHeader(line []byte) (encodedHeaderKind, int) {
	if len(line) == 0 || line[0] == ' ' || line[0] == '\t' {
		return headerContinuation, 0
	}
	name, _, found := bytes.Cut(line, []byte(":"))
	offset := 0
	if found {
		offset = len(name) + 1
	}
	switch {
	case bytes.EqualFold(bytes.TrimRight(name, " \t"), []byte("Xref")):
		// Legacy transit headers can contain spaces before the colon.
		return headerXref, offset
	case bytes.EqualFold(name, []byte("Path")):
		return headerPath, offset
	default:
		return headerOther, offset
	}
}
