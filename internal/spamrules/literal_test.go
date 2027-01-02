package spamrules

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/articletext"
)

func fits(t *testing.T, pattern, text string) bool {
	t.Helper()
	rules, err := Alone(Rule{Field: Subject, Pattern: pattern})
	if err != nil {
		t.Fatalf("%q: %v", pattern, err)
	}
	return len(rules.Search(Article{Text: func(Field) []byte { return []byte(text) }}).Rules) > 0
}

// Every character of ASCII, and others that a pattern or a reader could take for
// something else, stands for itself. This is asked of the rules themselves.
func TestLiteralMeansExactlyItsText(t *testing.T) {
	t.Parallel()
	var characters []string
	for r := ' '; r < 0x7F; r++ {
		characters = append(characters, string(r))
	}
	characters = append(characters, "\t", "\n", "\u0085", "\u00A0", "\u00AD", "\u200B", "\u2028", "\u202E", "\u2066", "\uFEFF", "\uFFFD", "ß", "ſ", "K", "é", "e\u0301", "語", "\U0001F600", "\U000E0041",
		"\u3164", "\u115F", "\u034F", "\u2800", "\uFFA0", "\u200D", "\u180B", "❤\uFE0F", "語\U000E0100")
	for _, c := range characters {
		text := "a" + c + "b"
		pattern := LiteralLine(text)
		if strings.ContainsFunc(pattern, func(r rune) bool { return articletext.Unseen(r) }) {
			t.Errorf("the pattern %q for %q hides something", pattern, text)
		}
		if !fits(t, pattern, text) {
			t.Errorf("%q does not fit its text %q", pattern, text)
		}
		for _, other := range []string{"ab", "a" + c + c + "b", "aXb", "a", "b", "a" + c, "x" + text, text + "x"} {
			if c == "\n" && (other == "a"+c) {
				continue
			}
			if !strings.EqualFold(other, text) && fits(t, pattern, other) {
				t.Errorf("%q for %q also fits %q", pattern, text, other)
			}
		}
	}
	for _, text := range []string{`(?-i)a|b`, `\Qa.*\E`, `[[:alpha:]]{2,3}`, `^$`, `C:\d+\x{41}`, `Win $1.000,00 (now!) *** [ad] {x} a+b=c?`} {
		if pattern := Literal(text); !fits(t, pattern, "so: "+text+", yes") || fits(t, pattern, "so: ab 12 A Win") {
			t.Errorf("%q is not %q", pattern, text)
		}
		if !fits(t, LiteralLine(text), strings.ToUpper(text)) {
			t.Errorf("case matters for %q", text)
		}
	}
}
