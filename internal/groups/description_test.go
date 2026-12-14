package groups_test

import (
	"strings"
	"testing"

	"gonn/internal/groups"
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
