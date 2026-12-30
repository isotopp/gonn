package articletext

import (
	"encoding/json"
	"os"
	"testing"
)

// What the browser marks too (web/admin/src/logic/control.test.ts).
func TestVisibleAsInTheBrowser(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("testdata/visible.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ About, Text, Shown string }
	if err := json.Unmarshal(text, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if HidesText(c.Text) != (c.Text != c.Shown) {
			t.Errorf("%s: hides text is %v", c.About, HidesText(c.Text))
		}
		if got, whole := VisibleText(c.Text, 1000); got != c.Shown || !whole {
			t.Errorf("%s: %q; want %q", c.About, got, c.Shown)
		}
	}
}

func TestVisible(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, want string
		size       int
		whole      bool
	}{
		{"a\tb\nc", "a\tb\nc", 100, true},
		{"\u202Egnp.exe\u202C \x1b[31m\x00\u0085\u200B\u2066\uFEFF\u2028\U000E0041", "[U+202E]gnp.exe[U+202C] [U+001B][31m[U+0000][U+0085][U+200B][U+2066][U+FEFF][U+2028][U+E0041]", 1000, true},
		{"שלום a\u200Db", "שלום a\u200Db", 100, true},
		{"aé", "aé", 3, true},
		{"aé", "a", 2, false},             // Not half of a character,
		{"a\u202Eb", "a", 8, false},       // nor of what stands for one.
		{"a\xffb", "a\uFFFDb", 100, true}, // Broken text is still text.
	} {
		if got, whole := VisibleText(c.text, c.size); got != c.want || whole != c.whole {
			t.Errorf("%q in %d bytes: %q, %v; want %q, %v", c.text, c.size, got, whole, c.want, c.whole)
		}
	}
	if got, _ := VisibleLine("a\r\nb", 100); got != "a[U+000D][U+000A]b" {
		t.Errorf("a line: %q", got)
	}
}
