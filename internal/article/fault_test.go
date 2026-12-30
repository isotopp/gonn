package article

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// faultPlainly says what parseError must say, and puts the lines of a field together
// one after another.
func faultPlainly(raw []byte) (Fault, string) {
	block, _, found := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !found {
		return FaultHeader, ""
	}
	var fields []string
	for line := range strings.SplitSeq(string(block), "\r\n") {
		switch {
		case strings.ContainsAny(line, "\r\n"):
			return FaultHeader, ""
		case len(fields) > 0 && line != "" && (line[0] == ' ' || line[0] == '\t'):
			fields[len(fields)-1] += " " + strings.TrimSpace(line)
		default:
			fields = append(fields, line)
		}
	}
	id, ok := soleField(fields, "Message-ID")
	if !ok || !ValidMessageID(id) {
		return FaultMessageID, ""
	}
	if path, ok := soleField(fields, "Path"); ok {
		if _, err := parsePath(path); err == nil {
			return FaultField, id
		}
	}
	return FaultPath, id
}

// FuzzFault compares the fault of a refused article with one that is found plainly.
func FuzzFault(f *testing.F) {
	const id, path = "Message-ID: <x@example.org>\r\n", "Path: a!not-for-mail\r\n"
	for _, header := range []string{
		"", "\r\n", "\r\n folded\r\n", " \r\n", " folded\r\n" + id + path, id + path, path + id, id + path + " \r\n", id + path + "\r\n",
		"Message-ID:\r\n <x@example.org>\r\nPath:\r\n a\r\n\t!b\r\n \t \r\n !c\r\n", "Path\r\n : x\r\n" + id, id + "Path: a!\r\n" + strings.Repeat(" b!\r\n", 20) + " c\r\n",
		id + path + "path : x\r\n", id + id + path, "X: a\r\n\u00a0b\r\n" + id + path, id + path + "X: a\nb\r\n",
	} {
		f.Add([]byte(header + "\r\nbody\r\n"))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		fault, id := faultPlainly(raw)
		if got := parseError(raw, errors.New("refused")); got.Fault != fault || got.MessageID != id {
			t.Errorf("fault %d of %q in %q, want %d of %q", got.Fault, got.MessageID, raw, fault, id)
		}
	})
}
