package sitefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LineError is what is wrong in one line of a text. Its error names the line too.
type LineError struct {
	Line int // From 1.
	Err  error
}

func (e *LineError) Error() string { return e.Err.Error() }
func (e *LineError) Unwrap() error { return e.Err }

// ParseText checks a plain text file an operator writes: at most limit
// bytes of UTF-8 without control characters but TAB and line ends. A CRLF
// line end is read as LF, and a last line without a line end gets one.
// what names the text in errors. That for a line is a LineError.
func ParseText(what string, limit int, data []byte) (string, error) {
	if len(data) > limit {
		return "", fmt.Errorf("the %s is %d bytes, more than %d", what, len(data), limit)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	for i, line := range strings.Split(text, "\n") {
		if !utf8.ValidString(line) {
			return "", &LineError{i + 1, fmt.Errorf("line %d of the %s is not valid UTF-8", i+1, what)}
		}
		for _, r := range line {
			if r != '\t' && unicode.IsControl(r) {
				return "", &LineError{i + 1, fmt.Errorf("line %d of the %s has the control character %U", i+1, what, r)}
			}
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text, nil
}

// ReadText reads the text file path, which must be a regular file of at
// most limit bytes, for ParseText. A missing file is not an error: found
// is false. what names the text in errors.
func ReadText(path, what string, limit int) (data []byte, found bool, err error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return nil, false, err
	} else if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s must be a regular file", path)
	}
	data, err = io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > limit {
		return nil, false, fmt.Errorf("%s: the %s is more than %d bytes", path, what, limit)
	}
	return data, true, nil
}
