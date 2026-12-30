package moderators

import (
	netmail "net/mail"
	"strings"
	"testing"
)

// fieldPlainly says what field must write, and puts a line together word by word.
func fieldPlainly(name string, list []*netmail.Address) string {
	parts := make([]string, len(list))
	for i, address := range list {
		parts[i] = foldable(address)
	}
	var out strings.Builder
	line := name + ":"
	for _, word := range strings.Split(strings.Join(parts, ", "), " ") {
		if len(line)+1+len(word) > maxLine && word != "" && strings.ContainsRune(line, ' ') {
			out.WriteString(line + "\r\n")
			line = ""
		}
		line += " " + word
	}
	out.WriteString(line + "\r\n")
	return out.String()
}

// FuzzField compares a field with one that is written plainly.
func FuzzField(f *testing.F) {
	for _, name := range []string{"", "A", strings.Repeat("a ", 60), "a" + strings.Repeat(" ", 200) + "b", strings.Repeat("x", 61),
		strings.Repeat("x", 62), "  " + strings.Repeat("x", 61) + " ", strings.Repeat("ü", 90), strings.Repeat("abcdefg ", 20)} {
		f.Add(name, "a@example.org", "", "b@example.org")
		f.Add("B", strings.Repeat("a", 64)+"@example.org", name, "b@example.org")
	}
	f.Fuzz(func(t *testing.T, name, address, secondName, second string) {
		list := []*netmail.Address{{Name: name, Address: address}, {Name: secondName, Address: second}}
		for n := range len(list) + 1 {
			if got, want := field("Reply-To", list[:n]), fieldPlainly("Reply-To", list[:n]); got != want {
				t.Errorf("field %q, want %q", got, want)
			}
		}
	})
}
