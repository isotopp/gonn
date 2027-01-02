package groups_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

// The character rules of a group description: RFC 5537 §4.2
// eightbit-utext words (visible characters and 8-bit bytes) separated by
// spaces or TABs, at most 512 bytes, and no "(Moderated)" (US-07).
func TestCheckDescription(t *testing.T) {
	for _, valid := range []string{
		"",
		"The Go programming language",
		"C# and .NET",
		"Words\tseparated  by\t \tblanks",
		"Deutsch: \xc3\x9cber Gruppen",
		"Latin-1 \xdcber",
		"DEL \x7f and \xff",
		"(moderated) is not the flag",
		strings.Repeat("x", 512),
	} {
		if err := groups.CheckDescription(valid); err != nil {
			t.Errorf("CheckDescription(%q) = %v, want nil", valid, err)
		}
	}
	for _, invalid := range []struct{ text, want string }{
		{strings.Repeat("x", 513), "513 bytes"},
		{" leading", "blank"},
		{"trailing\t", "blank"},
		{"line\nbreak", "control character"},
		{"carriage\rreturn", "control character"},
		{"nul\x00byte", "control character"},
		{"Discussion (Moderated)", "(Moderated)"},
		{"(Moderated) inside", "(Moderated)"},
	} {
		err := groups.CheckDescription(invalid.text)
		if err == nil || !strings.Contains(err.Error(), invalid.want) {
			t.Errorf("CheckDescription(%q) = %v, want an error naming %q", invalid.text, err, invalid.want)
		}
	}
}

// A catalogue refuses an invalid description and names the group.
func TestCatalogueChecksDescriptions(t *testing.T) {
	if _, err := groups.NewCatalogue([]groups.Group{{Name: "local.ok", Description: "Fine"}}); err != nil {
		t.Fatal(err)
	}
	_, err := groups.NewCatalogue([]groups.Group{{Name: "local.bad", Description: "bad\nline"}})
	if err == nil || !strings.Contains(err.Error(), `"local.bad"`) {
		t.Errorf("NewCatalogue with a bad description = %v, want an error naming local.bad", err)
	}
	var empty groups.Catalogue
	_, err = empty.WithGroup(groups.Group{Name: "local.bad", Description: "x (Moderated)"})
	if err == nil || !strings.Contains(err.Error(), `"local.bad"`) {
		t.Errorf("WithGroup with a bad description = %v, want an error naming local.bad", err)
	}
}

// LIST NEWSGROUPS shows " (Moderated)" after the description of a
// moderated group (RFC 3977 §7.6.6, RFC 5537 §4.2); it is never stored.
func TestNewsgroupsDescription(t *testing.T) {
	for _, test := range []struct {
		group groups.Group
		want  string
	}{
		{groups.Group{Name: "local.open", Description: "Open talk"}, "Open talk"},
		{groups.Group{Name: "local.mod", Moderated: true, Description: "Announcements"}, "Announcements (Moderated)"},
		{groups.Group{Name: "local.none"}, ""},
		{groups.Group{Name: "local.none.mod", Moderated: true}, ""},
	} {
		if got := test.group.NewsgroupsDescription(); got != test.want {
			t.Errorf("%s: NewsgroupsDescription() = %q, want %q", test.group.Name, got, test.want)
		}
	}
}

// A newsgroups line (RFC 5537 §4.2 newsgroups-line) is a group name,
// blanks, the description, and " (Moderated)" at the end for a moderated
// group. The description is returned unchecked, without blanks around it.
func TestParseNewsgroupsLine(t *testing.T) {
	for _, test := range []struct {
		line, name, description string
		moderated               bool
	}{
		{"comp.lang.go\tThe Go language.", "comp.lang.go", "The Go language.", false},
		{"comp.lang.c\t\tThe C language. (Moderated)", "comp.lang.c", "The C language.", true},
		{"comp.std.c\t(Moderated)", "comp.std.c", "", true},
		{"comp.os.linux   Spaces as separator  \r", "comp.os.linux", "Spaces as separator", false},
		{"comp.bare", "comp.bare", "", false},
		{"comp.bare\t \t", "comp.bare", "", false},
		{"comp.mod\tNot moderated (moderated)", "comp.mod", "Not moderated (moderated)", false},
		{"comp.glued\tFlag glued on(Moderated)", "comp.glued", "Flag glued on(Moderated)", false},
		{"comp.inner\t(Moderated) in front", "comp.inner", "(Moderated) in front", false},
		{"comp.tab\tFlag after a TAB\t(Moderated)", "comp.tab", "Flag after a TAB", true},
		{"comp.latin\tCaf\xe9 \xff (Moderated)", "comp.latin", "Caf\xe9 \xff", true},
		{"", "", "", false},
	} {
		name, description, moderated := groups.ParseNewsgroupsLine(test.line)
		if name != test.name || description != test.description || moderated != test.moderated {
			t.Errorf("ParseNewsgroupsLine(%q) = %q, %q, %v; want %q, %q, %v", test.line,
				name, description, moderated, test.name, test.description, test.moderated)
		}
	}
}
