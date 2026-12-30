package spamrules

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Literal returns a pattern that means exactly this text, in any case. What nobody
// sees in a text, such as a character that turns the direction of writing, is
// written as its number, so that a rule shows all that it has.
func Literal(text string) string {
	var pattern strings.Builder
	for _, r := range text {
		switch {
		case r != ' ' && !unicode.IsGraphic(r), r != ' ' && unicode.IsSpace(r), unicode.Is(unicode.Cf, r):
			fmt.Fprintf(&pattern, `\x{%X}`, r)
		default:
			pattern.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return pattern.String()
}

// LiteralLine is Literal for a text that is the whole field, or a whole line of a
// field with several.
func LiteralLine(text string) string { return "^" + Literal(text) + "$" }
