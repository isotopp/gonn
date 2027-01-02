package admission_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
)

// lookup returns the carried group name, failing the test without it.
func (s *reviewSite) lookup(name string) groups.Group {
	s.t.Helper()
	group, found := s.service.Groups().Lookup(name)
	if !found {
		s.t.Fatalf("group %s is not carried", name)
	}
	return group
}

// Descriptions set by group add and group describe are written to
// groups.yaml and read back at the next start, 8-bit bytes beyond UTF-8
// unchanged. A group without one has no description key, and an operator's
// comment in the file stays (US-07).
func TestGroupDescriptionRoundTrip(t *testing.T) {
	s := newReviewSite(t, 1)
	if _, err := s.service.SetGroup([]string{"local.go", "false", "The Go language"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.SetGroup([]string{"local.news", "true"}, true); err != nil {
		t.Fatal(err)
	}
	s.carry("local.plain")
	const latin1 = "\xdcber alles, C# and\ttabs"
	if _, err := s.service.DescribeGroup([]string{"local.news", latin1}); err != nil {
		t.Fatal(err)
	}
	file := s.groupFile()
	if strings.Count(file, "description:") != 2 {
		t.Errorf("groups.yaml has a description key for a group without one:\n%s", file)
	}
	commented := strings.Replace(file, "groups:", "# carried here\ngroups:", 1)
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(commented), 0o600); err != nil {
		t.Fatal(err)
	}

	s.start(1)
	for name, want := range map[string]groups.Group{
		"local.go":    {Name: "local.go", Description: "The Go language"},
		"local.news":  {Name: "local.news", Moderated: true, Description: latin1},
		"local.plain": {Name: "local.plain"},
	} {
		if got := s.lookup(name); got != want {
			t.Errorf("after a restart %s = %+v, want %+v", name, got, want)
		}
	}
	// Moderating keeps the description; an empty text clears it.
	if _, err := s.service.SetGroup([]string{"local.go", "true"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.DescribeGroup([]string{"local.news", ""}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.groupFile(), "# carried here") {
		t.Errorf("groups.yaml lost the operator's comment:\n%s", s.groupFile())
	}
	s.start(1)
	if got := s.lookup("local.go"); got != (groups.Group{Name: "local.go", Moderated: true, Description: "The Go language"}) {
		t.Errorf("after moderate local.go = %+v", got)
	}
	if got := s.lookup("local.news"); got.Description != "" {
		t.Errorf("after an empty describe local.news = %+v", got)
	}
}

// An operator's description that breaks the character rules is refused
// with a message naming the group, and changes nothing; so is one for a
// group not carried.
func TestGroupDescriptionRefused(t *testing.T) {
	s := newReviewSite(t, 1)
	s.carry("local.test")
	before := s.groupFile()
	for _, call := range []struct {
		name string
		run  func() (string, error)
		want string
	}{
		{"add", func() (string, error) {
			return s.service.SetGroup([]string{"local.new", "false", "two\nlines"}, true)
		}, `"local.new"`},
		{"describe", func() (string, error) {
			return s.service.DescribeGroup([]string{"local.test", "Talk (Moderated)"})
		}, `"local.test"`},
		{"describe a group not carried", func() (string, error) {
			return s.service.DescribeGroup([]string{"local.missing", "Talk"})
		}, "not carried"},
		{"describe without a text", func() (string, error) {
			return s.service.DescribeGroup([]string{"local.test"})
		}, "expected"},
	} {
		if _, err := call.run(); err == nil || !strings.Contains(err.Error(), call.want) {
			t.Errorf("%s: error %v, want one naming %s", call.name, err, call.want)
		}
	}
	if after := s.groupFile(); after != before {
		t.Errorf("a refused description changed groups.yaml:\n%s", after)
	}
}

// A groups.yaml edited by hand with a description that breaks the rules
// is refused on load and on reload, naming the group, and a reload keeps
// the catalogue it had.
func TestGroupFileDescriptionChecked(t *testing.T) {
	s := newReviewSite(t, 1)
	if _, err := s.service.SetGroup([]string{"local.test", "false", "Kept"}, true); err != nil {
		t.Fatal(err)
	}
	bad := "groups:\n  - name: local.test\n    moderated: false\n    description: \"bad\\x01byte\"\n"
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := admission.ReadGroups(s.dir); err == nil || !strings.Contains(err.Error(), `"local.test"`) {
		t.Errorf("ReadGroups = %v, want an error naming local.test", err)
	}
	if reload, err := s.service.PrepareGroupsReload(); err == nil {
		reload.Discard()
		t.Error("reload accepted an invalid description")
	}
	if got := s.lookup("local.test"); got.Description != "Kept" {
		t.Errorf("after a failed reload local.test = %+v", got)
	}

	good := "groups:\n  - name: local.test\n    moderated: false\n    description: Edited by hand\n"
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	reload.Commit()
	if got := s.lookup("local.test"); got.Description != "Edited by hand" {
		t.Errorf("after a reload local.test = %+v", got)
	}
}

// group list shows a description as a third field, and in JSON as a
// description field left out for a group without one.
func TestGroupListDescription(t *testing.T) {
	s := newReviewSite(t, 1)
	s.carry("local.plain")
	if _, err := s.service.SetGroup([]string{"local.review", "true", "Reviewed posts"}, true); err != nil {
		t.Fatal(err)
	}
	listed := s.listGroups()
	got, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"groups":[{"name":"local.plain","moderated":false},` +
		`{"name":"local.review","moderated":true,"submission":"wrapped","description":"Reviewed posts"}]}`
	if string(got) != want {
		t.Errorf("group list JSON = %s\nwant %s", got, want)
	}
	if text := listed.Text(); text != "local.plain\tunmoderated\nlocal.review\tmoderated (wrapped)\tReviewed posts\n" {
		t.Errorf("group list text = %q", text)
	}
}

// The group apply grammar with and without descriptions: add takes one
// after the name and the moderated or unmoderated flag, describe sets or clears one, and
// moderate keeps it. A description runs to the end of the line, # and
// inner blanks included; one that breaks the rules fails its line.
func TestApplyGroupDescriptions(t *testing.T) {
	s := newReviewSite(t, 1)
	if _, err := s.service.SetGroup([]string{"local.old", "false", "Old text"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.SetGroup([]string{"local.mod", "false", "Kept text"}, true); err != nil {
		t.Fatal(err)
	}
	s.carry("local.clear")
	if _, err := s.service.DescribeGroup([]string{"local.clear", "Going"}); err != nil {
		t.Fatal(err)
	}
	output, err := s.service.ApplyGroups([]string{strings.Join([]string{
		"add local.bare",
		"add local.flag moderated",
		"add local.flagged # a comment, no description",
		"add\tlocal.text\t\tThe C# language  \r",
		"add local.both moderated  Announcements, #1 source",
		"add local.word moderated#comment",
		"describe local.old New\ttext",
		"describe local.clear",
		"describe local.hash   # a comment",
		"moderate local.mod true",
		"",
	}, "\n")})
	if err == nil {
		t.Fatalf("apply described local.hash, which is not carried: %q", output)
	}
	if !strings.Contains(err.Error(), "line 9:") || strings.Count(err.Error(), "line ") != 1 {
		t.Fatalf("apply error = %v, want only line 9 refused", err)
	}

	output, err = s.service.ApplyGroups([]string{strings.Join([]string{
		"add local.bare",
		"add local.flag moderated",
		"add local.flagged # a comment, no description",
		"add\tlocal.text\t\tThe C# language  \r",
		"add local.both moderated  Announcements, #1 source",
		"add local.word moderated#comment",
		"add local.un unmoderated moderated by nobody",
		"describe local.old New\ttext",
		"describe local.clear",
		"moderate local.mod true",
	}, "\n")})
	if err != nil {
		t.Fatal(err)
	}
	if want := "applied 10 changes: 7 added, 0 removed, 1 moderation set, 2 descriptions set\n"; output != want {
		t.Errorf("apply output = %q, want %q", output, want)
	}
	for _, want := range []groups.Group{
		{Name: "local.bare"},
		{Name: "local.flag", Moderated: true},
		{Name: "local.flagged"},
		{Name: "local.text", Description: "The C# language"},
		{Name: "local.both", Moderated: true, Description: "Announcements, #1 source"},
		{Name: "local.word", Moderated: true},
		{Name: "local.un", Description: "moderated by nobody"},
		{Name: "local.old", Description: "New\ttext"},
		{Name: "local.clear"},
		{Name: "local.mod", Moderated: true, Description: "Kept text"},
	} {
		if got := s.lookup(want.Name); got != want {
			t.Errorf("after apply %s = %+v, want %+v", want.Name, got, want)
		}
	}

	// A describe line cannot end in a comment: read as one, text that
	// starts with # would clear the description.
	before := s.groupFile()
	for _, line := range []string{"describe local.old #1 fan club", "describe local.old # a comment", "describe local.old#1"} {
		_, err := s.service.ApplyGroups([]string{"add local.other\n" + line + "\n"})
		if err == nil || !strings.Contains(err.Error(), "line 2: ") || !strings.Contains(err.Error(), "cannot start with #") {
			t.Errorf("apply %q: error = %v, want line 2 refused for its #", line, err)
		}
	}
	if after := s.groupFile(); after != before {
		t.Errorf("a refused describe changed groups.yaml:\n%s", after)
	}

	_, err = s.service.ApplyGroups([]string{strings.Join([]string{
		"add local.newer Has (Moderated) inside",
		"describe local.bare " + strings.Repeat("x", 513),
		"describe local.flag Fine",
		"remove local.flag Unwanted",
		"moderate local.bare true Unwanted",
	}, "\n")})
	if err == nil {
		t.Fatal("apply accepted invalid descriptions")
	}
	for _, line := range []string{`line 1: group "local.newer"`, `line 2: group "local.bare"`,
		"line 4: want remove <name>", "line 5: want moderate <name> true|false"} {
		if !strings.Contains(err.Error(), line) {
			t.Errorf("apply error = %v, want %q", err, line)
		}
	}
	if strings.Contains(err.Error(), "line 3") {
		t.Errorf("apply error = %v names the valid line 3", err)
	}
	if after := s.groupFile(); after != before {
		t.Errorf("a refused batch changed groups.yaml:\n%s", after)
	}
}

// Approving a newgroup for a carried group keeps its description: the
// message only changes the moderation here.
func TestApproveNewgroupKeepsDescription(t *testing.T) {
	s := newReviewSite(t, 1)
	if _, err := s.service.SetGroup([]string{"local.test", "false", "Kept"}, true); err != nil {
		t.Fatal(err)
	}
	s.accept("<ng@example.net>", "newgroup local.test moderated")
	if _, err := s.service.ReviewControl(t.Context(), []string{"<ng@example.net>"}, true); err != nil {
		t.Fatal(err)
	}
	if got := s.lookup("local.test"); got != (groups.Group{Name: "local.test", Moderated: true, Description: "Kept"}) {
		t.Errorf("after the approval local.test = %+v", got)
	}
}
