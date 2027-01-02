package groups_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

// A moderated group's submissions are wrapped unless it says plain (RFC
// 5537 §3.5.1, ADR 0001 of the moderated-groups epic). wrapped, as a hand
// may write it, is the same as none. An unmoderated group has no form, and
// one given to it is refused, as is an unknown one.
func TestSubmissionForm(t *testing.T) {
	for _, test := range []struct {
		name  string
		group groups.Group
		want  groups.Submission
		err   string
	}{
		{"absent", groups.Group{Name: "local.test", Moderated: true}, groups.SubmissionWrapped, ""},
		{"wrapped", groups.Group{Name: "local.test", Moderated: true, Submission: "wrapped"}, groups.SubmissionWrapped, ""},
		{"plain", groups.Group{Name: "local.test", Moderated: true, Submission: "plain"}, groups.SubmissionPlain, ""},
		{"unmoderated", groups.Group{Name: "local.test"}, "", ""},
		{"unknown", groups.Group{Name: "local.test", Moderated: true, Submission: "Plain"}, "", `"Plain"`},
		{"plain, unmoderated", groups.Group{Name: "local.test", Submission: "plain"}, "", "not moderated"},
		{"wrapped, unmoderated", groups.Group{Name: "local.test", Submission: "wrapped"}, "", "not moderated"},
	} {
		t.Run(test.name, func(t *testing.T) {
			read, readErr := groups.NewCatalogue([]groups.Group{test.group})
			set, setErr := groups.Catalogue{}.WithGroup(test.group)
			for _, err := range []error{readErr, setErr} {
				if test.err == "" && err != nil || test.err != "" && (err == nil ||
					!strings.Contains(err.Error(), test.err) || !strings.Contains(err.Error(), `"local.test"`)) {
					t.Fatalf("error = %v, want one with %q", err, test.err)
				}
			}
			if test.err != "" {
				return
			}
			group, _ := read.Lookup("local.test")
			if got := group.SubmissionForm(); got != test.want {
				t.Errorf("form = %q, want %q", got, test.want)
			}
			if !read.Equal(set) {
				t.Errorf("read as %+v, set as %+v", read.Entries(), set.Entries())
			}
			if group.Submission == groups.SubmissionWrapped {
				t.Error("the default form is stored, want none")
			}
		})
	}
}
