package articletext

import (
	"fmt"
	"strings"
	"unicode"
)

// WriteVisible writes a character of a text for somebody who judges it: one that has
// an effect and is not seen is written as its number, such as [U+202E]. These are the
// control characters but the tab, those that change the direction of writing, and
// other invisible ones. Some scripts need U+200C and U+200D, and U+00AD is common, so
// they stay.
func WriteVisible(out *strings.Builder, r rune) {
	switch {
	case r == '\t', r == '\u00AD', r == '\u200C', r == '\u200D':
		out.WriteRune(r)
	case unicode.IsControl(r), r == '\u2028', r == '\u2029', unicode.Is(unicode.Cf, r):
		fmt.Fprintf(out, "[U+%04X]", r)
	default:
		out.WriteRune(r)
	}
}

// VisibleText returns text as WriteVisible writes it, but with its line feeds. It ends
// before the first character for which size bytes are not enough, and whole says
// whether there is none.
func VisibleText(text string, size int) (shown string, whole bool) {
	var out strings.Builder
	for _, r := range text {
		before := out.Len()
		if r == '\n' {
			out.WriteByte('\n')
		} else {
			WriteVisible(&out, r)
		}
		if out.Len() > size {
			return out.String()[:before], false
		}
	}
	return out.String(), true
}

// VisibleLine is VisibleText for one line, in which a line feed is visible too.
func VisibleLine(text string, size int) (shown string, whole bool) {
	return VisibleText(strings.ReplaceAll(text, "\n", "[U+000A]"), size)
}
