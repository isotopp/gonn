package article

import (
	"bytes"
	"strings"
)

// Fault is the part of an article that Parse refused it for.
type Fault int

const (
	// FaultHeader means that the header cannot be read at all: it has no
	// end, or lines that do not end in CRLF.
	FaultHeader Fault = iota
	// FaultMessageID means that the article has no Message-ID, several, or
	// an invalid one.
	FaultMessageID
	// FaultPath means that the Message-ID is good, and Path is missing,
	// repeated or invalid. Each site's copy of an article has its own Path.
	FaultPath
	// FaultField means that Message-ID and Path are good, and something
	// else in the header is not.
	FaultField
)

// ParseError is the error of Parse. Its text is the first fault found. An
// article with several faults has the Fault that comes first in the list
// above, so FaultField says that nothing is wrong with the other two.
type ParseError struct {
	Fault Fault
	// MessageID is the article's, with FaultPath and FaultField.
	MessageID string
	err       error
}

func (e *ParseError) Error() string { return e.err.Error() }
func (e *ParseError) Unwrap() error { return e.err }

// parseError finds the fault of an article that Parse refused with err. It
// reads the lines itself, since textproto stops at the first line it does
// not take, and Message-ID or Path may come after that.
func parseError(raw []byte, err error) *ParseError {
	block, _, found := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !found {
		return &ParseError{Fault: FaultHeader, err: err}
	}
	// The fields without their folding, with a line feed between them, which no line has.
	var unfolded strings.Builder
	for i, line := range strings.Split(string(block), "\r\n") {
		switch {
		case strings.ContainsAny(line, "\r\n"):
			return &ParseError{Fault: FaultHeader, err: err}
		case i > 0 && line != "" && (line[0] == ' ' || line[0] == '\t'):
			unfolded.WriteString(" " + strings.TrimSpace(line))
			continue
		case i > 0:
			unfolded.WriteByte('\n')
		}
		unfolded.WriteString(line)
	}
	fields := strings.Split(unfolded.String(), "\n")
	id, ok := soleField(fields, "Message-ID")
	if !ok || !ValidMessageID(id) {
		return &ParseError{Fault: FaultMessageID, err: err}
	}
	path, ok := soleField(fields, "Path")
	if ok {
		_, pathErr := parsePath(path)
		ok = pathErr == nil
	}
	if !ok {
		return &ParseError{Fault: FaultPath, MessageID: id, err: err}
	}
	return &ParseError{Fault: FaultField, MessageID: id, err: err}
}

// soleField returns the value of the one field called name. It is not ok if
// there is none or a second one, or if a blank precedes the colon.
func soleField(fields []string, name string) (value string, ok bool) {
	count := 0
	for _, field := range fields {
		written, rest, _ := strings.Cut(field, ":")
		if !strings.EqualFold(strings.Trim(written, " \t"), name) {
			continue
		}
		count++
		value, ok = strings.TrimSpace(rest), len(written) == len(name)
	}
	return value, ok && count == 1
}
