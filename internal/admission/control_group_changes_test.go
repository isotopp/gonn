package admission_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/admission"
)

// No command and no control message changes a control group, also if
// groups.yaml names it. That entry loads and stays in the file.
func TestControlGroupsCannotBeChanged(t *testing.T) {
	s := openReviewSite(t, t.TempDir())
	const file = "groups:\n    - name: control.cancel\n      moderated: false\n      description: Ours\n"
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	s.start(10)
	for _, name := range []string{"control.cancel", "control.newgroup"} {
		for what, change := range map[string]func() (string, error){
			"add":      func() (string, error) { return s.service.SetGroup([]string{name, "false"}, true) },
			"moderate": func() (string, error) { return s.service.SetGroup([]string{name, "true"}, false) },
			"describe": func() (string, error) { return s.service.DescribeGroup([]string{name, "Text"}) },
			"remove":   func() (string, error) { return s.service.RemoveGroup([]string{name}) },
			"apply":    func() (string, error) { return s.service.ApplyGroups([]string{"remove " + name}) },
		} {
			if _, err := change(); err == nil || !strings.Contains(err.Error(), name+" is a control group") {
				t.Errorf("%s %s: %v", what, name, err)
			}
		}
		s.accept("<new."+name+"@example.net>", "newgroup "+name+" moderated")
		s.accept("<rm."+name+"@example.net>", "rmgroup "+name)
	}
	if got := s.list(); got != "pending: 0 of at most 10\n" {
		t.Errorf("listed for review:\n%s", got)
	}
	if got := s.groupFile(); got != file {
		t.Errorf("groups.yaml is now\n%s", got)
	}

	// An entry that an older gonn left on the review list.
	pending := []admission.ControlMessage{{MessageID: "<old@example.net>", Command: "rmgroup", Group: "control.cancel"}}
	if err := admission.MovePendingControls(t.Context(), s.dir, s.controls, s.service.Groups(), pending); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.ReviewControl(t.Context(), []string{"<old@example.net>"}, true); err == nil {
		t.Error("an rmgroup for a control group was approved")
	}
	if _, err := s.service.ReviewControl(t.Context(), []string{"<old@example.net>"}, false); err != nil {
		t.Error(err)
	}
	s.carry("local.test")
	if got := s.groupFile(); !strings.Contains(got, "description: Ours") || strings.Contains(got, "control.newgroup") {
		t.Errorf("groups.yaml after another change:\n%s", got)
	}
}
