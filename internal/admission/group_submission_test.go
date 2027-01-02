package admission_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/groups"
)

// plainGroup carries local.test, moderated, described and with plain
// submissions.
func (s *reviewSite) plainGroup() {
	s.t.Helper()
	if _, err := s.service.SetGroup([]string{"local.test", "true", "Kept", "plain"}, true); err != nil {
		s.t.Fatal(err)
	}
}

// The submission form (US-04; RFC 5537 §3.5.1) set by group add, kept by
// group moderate true without a form, changed by one with a form, and lost
// when the group stops being moderated. groups.yaml names only plain.
func TestSetGroupSubmission(t *testing.T) {
	s := newReviewSite(t, 1)
	s.plainGroup()
	for _, step := range []struct {
		args []string
		want groups.Submission
	}{
		{[]string{"local.test", "true"}, groups.SubmissionPlain},
		{[]string{"local.test", "true", "wrapped"}, groups.SubmissionWrapped},
		{[]string{"local.test", "true"}, groups.SubmissionWrapped},
		{[]string{"local.test", "true", "plain"}, groups.SubmissionPlain},
		{[]string{"local.test", "false"}, ""},
		{[]string{"local.test", "true"}, groups.SubmissionWrapped},
	} {
		if _, err := s.service.SetGroup(step.args, false); err != nil {
			t.Fatalf("moderate %q: %v", step.args, err)
		}
		s.start(1)
		got := s.lookup("local.test")
		if got.SubmissionForm() != step.want || got.Description != "Kept" {
			t.Errorf("after moderate %q the group is %+v, want the form %q", step.args, got, step.want)
		}
		file := s.groupFile()
		if plain := step.want == groups.SubmissionPlain; strings.Contains(file, "submission: plain") != plain ||
			!plain && strings.Contains(file, "submission") {
			t.Errorf("after moderate %q groups.yaml is\n%s", step.args, file)
		}
	}
}

// A form for an unmoderated group, and an unknown form, are refused and
// change nothing.
func TestSubmissionRefused(t *testing.T) {
	s := newReviewSite(t, 1)
	s.plainGroup()
	before := s.groupFile()
	for _, call := range []struct {
		args   []string
		create bool
		want   string
	}{
		{[]string{"local.new", "false", "", "plain"}, true, "not moderated"},
		{[]string{"local.new", "false", "", "wrapped"}, true, "not moderated"},
		{[]string{"local.new", "true", "", "mime"}, true, "wrapped or plain"},
		{[]string{"local.new", "true", "", ""}, true, "wrapped or plain"},
		{[]string{"local.test", "false", "plain"}, false, "not moderated"},
		{[]string{"local.test", "true", "mime"}, false, "wrapped or plain"},
		{[]string{"local.test", "true", ""}, false, "wrapped or plain"},
	} {
		if _, err := s.service.SetGroup(call.args, call.create); err == nil || !strings.Contains(err.Error(), call.want) {
			t.Errorf("SetGroup(%q) = %v, want an error with %q", call.args, err, call.want)
		}
	}
	if after := s.groupFile(); after != before {
		t.Errorf("a refused form changed groups.yaml:\n%s", after)
	}
}

// Changes that do not name the form keep it: a description, an approved
// newgroup with or without a description, and a checkgroups script. A
// newgroup or a checkgroups that ends the moderation drops it.
func TestSubmissionKeptByOtherChanges(t *testing.T) {
	const info = "For your newsgroups file:\r\nlocal.test\tNew text (Moderated)\r\n"
	approve := func(s *reviewSite) {
		s.t.Helper()
		if _, err := s.service.ReviewControl(s.t.Context(), []string{"<c@example.net>"}, true); err != nil {
			s.t.Fatal(err)
		}
	}
	script := func(s *reviewSite) {
		s.t.Helper()
		_, batch, _ := strings.Cut(s.script("<c@example.net>"), "<<'EOF'\n")
		batch, _, _ = strings.Cut(batch, "EOF\n")
		if _, err := s.service.ApplyGroups([]string{batch}); err != nil {
			s.t.Fatal(err)
		}
	}
	for _, test := range []struct {
		name   string
		change func(s *reviewSite)
		want   groups.Group
	}{
		{"describe", func(s *reviewSite) {
			if _, err := s.service.DescribeGroup([]string{"local.test", "New text"}); err != nil {
				s.t.Fatal(err)
			}
		}, groups.Group{Name: "local.test", Moderated: true, Description: "New text", Submission: "plain"}},
		{"newgroup with a description", func(s *reviewSite) {
			s.acceptControl("<c@example.net>", "newgroup local.test moderated", nil, info)
			approve(s)
		}, groups.Group{Name: "local.test", Moderated: true, Description: "New text", Submission: "plain"}},
		{"newgroup, unmoderated", func(s *reviewSite) {
			s.acceptControl("<c@example.net>", "newgroup local.test", nil, "")
			approve(s)
		}, groups.Group{Name: "local.test", Description: "Kept"}},
		{"checkgroups", func(s *reviewSite) {
			s.acceptControl("<c@example.net>", "checkgroups local", nil, "local.test\tNew text (Moderated)\r\n")
			script(s)
		}, groups.Group{Name: "local.test", Moderated: true, Description: "New text", Submission: "plain"}},
		{"checkgroups, unmoderated", func(s *reviewSite) {
			s.acceptControl("<c@example.net>", "checkgroups local", nil, "local.test\tNew text\r\n")
			script(s)
		}, groups.Group{Name: "local.test", Description: "New text"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newReviewSite(t, 10)
			s.plainGroup()
			test.change(s)
			if got := s.lookup("local.test"); got != test.want {
				t.Errorf("local.test = %+v, want %+v", got, test.want)
			}
		})
	}
}

// The forms in a group apply batch: add takes moderated:plain or
// moderated:wrapped as its flag,
// and moderate true a form after it. A description may start with the word
// plain or wrapped, and an add without a flag may start its description
// with any other word, as before.
func TestApplyGroupSubmission(t *testing.T) {
	s := newReviewSite(t, 1)
	s.plainGroup()
	for _, name := range []string{"local.keep", "local.lose", "local.wrap"} {
		if _, err := s.service.SetGroup([]string{name, "true", "", "plain"}, true); err != nil {
			t.Fatal(err)
		}
	}
	s.carry("local.set")
	newmod := checkgroups.Change{Command: "add", Name: "local.script", Moderated: true, Description: "plain talk"}
	if _, err := s.service.ApplyGroups([]string{strings.Join([]string{
		"add local.a moderated:plain",
		"add local.b moderated:plain plain text only",
		"add local.c moderated plain text only",
		"add local.d plain text only",
		"add local.e moderated:plain# a comment",
		"add local.f unmoderated moderated:plain is a flag",
		"add local.g moderated wrapped gifts",
		"add local.h moderated:wrapped gifts",
		newmod.String(),
		"moderate local.keep true",
		"moderate local.lose false",
		"moderate local.wrap true wrapped",
		"moderate local.set true plain # a comment",
		"describe local.set plain text",
	}, "\n")}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []groups.Group{
		{Name: "local.a", Moderated: true, Submission: "plain"},
		{Name: "local.b", Moderated: true, Submission: "plain", Description: "plain text only"},
		{Name: "local.c", Moderated: true, Description: "plain text only"},
		{Name: "local.d", Description: "plain text only"},
		{Name: "local.e", Moderated: true, Submission: "plain"},
		{Name: "local.f", Description: "moderated:plain is a flag"},
		{Name: "local.g", Moderated: true, Description: "wrapped gifts"},
		{Name: "local.h", Moderated: true, Description: "gifts"},
		{Name: "local.script", Moderated: true, Description: "plain talk"},
		{Name: "local.keep", Moderated: true, Submission: "plain"},
		{Name: "local.lose"},
		{Name: "local.wrap", Moderated: true},
		{Name: "local.set", Moderated: true, Submission: "plain", Description: "plain text"},
		{Name: "local.test", Moderated: true, Submission: "plain", Description: "Kept"},
	} {
		if got := s.lookup(want.Name); got != want {
			t.Errorf("after apply %s = %+v, want %+v", want.Name, got, want)
		}
	}

	before := s.groupFile()
	if _, err := s.service.ApplyGroups([]string{"add local.x moderated:plian Typo"}); err == nil || !strings.Contains(err.Error(), `line 1: the submission form is "plian"`) {
		t.Errorf("a form with a typo: %v, want it refused", err)
	}
	_, err := s.service.ApplyGroups([]string{strings.Join([]string{
		"moderate local.a false plain",
		"moderate local.b true mime",
		"moderate local.c true plain text",
	}, "\n")})
	for _, want := range []string{"line 1: ", "line 2: ", "line 3: "} {
		if err == nil || !strings.Contains(err.Error(), want+"want moderate <name> true|false") {
			t.Errorf("apply error = %v, want %q refused", err, want)
		}
	}
	if after := s.groupFile(); after != before {
		t.Errorf("a refused batch changed groups.yaml:\n%s", after)
	}
}

// group list shows the form of moderated groups only.
func TestGroupListSubmission(t *testing.T) {
	s := newReviewSite(t, 1)
	s.plainGroup()
	s.carry("local.open")
	if _, err := s.service.SetGroup([]string{"local.wrap", "true"}, true); err != nil {
		t.Fatal(err)
	}
	listed := s.listGroups()
	if want := "local.open\tunmoderated\nlocal.test\tmoderated (plain)\tKept\nlocal.wrap\tmoderated (wrapped)\n"; listed.Text() != want {
		t.Errorf("group list = %q, want %q", listed.Text(), want)
	}
	got, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"groups":[{"name":"local.open","moderated":false},` +
		`{"name":"local.test","moderated":true,"submission":"plain","description":"Kept"},` +
		`{"name":"local.wrap","moderated":true,"submission":"wrapped"}]}`; string(got) != want {
		t.Errorf("group list JSON = %s\nwant %s", got, want)
	}
}

// A form edited in groups.yaml is read on reload; an invalid one fails the
// reload, naming the group, and the old catalogue stays.
func TestReloadSubmission(t *testing.T) {
	s := newReviewSite(t, 1)
	s.plainGroup()
	path := filepath.Join(s.dir, "groups.yaml")
	for _, test := range []struct {
		entry string
		want  groups.Submission
		ok    bool
	}{
		{"moderated: true\n    submission: wrapped", groups.SubmissionWrapped, true},
		{"moderated: true\n    submission: plain", groups.SubmissionPlain, true},
		{"moderated: true\n    submission: mime", groups.SubmissionPlain, false},
		{"moderated: false\n    submission: plain", groups.SubmissionPlain, false},
	} {
		if err := os.WriteFile(path, []byte("groups:\n  - name: local.test\n    "+test.entry+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		reload, err := s.service.PrepareGroupsReload()
		if err == nil {
			reload.Commit()
		}
		if (err == nil) != test.ok || err != nil && !strings.Contains(err.Error(), `"local.test"`) {
			t.Errorf("reload of %q = %v", test.entry, err)
		}
		if got := s.lookup("local.test").SubmissionForm(); got != test.want {
			t.Errorf("after the reload of %q the form is %q, want %q", test.entry, got, test.want)
		}
	}
}
