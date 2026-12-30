package admission_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const notLoaded = "groups.yaml has changes that are not loaded yet; run gonn reload, or undo them"

func (s *reviewSite) writeGroupFile(text string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *reviewSite) reload() {
	s.t.Helper()
	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		s.t.Fatal(err)
	}
	reload.Commit()
}

// No action that writes groups.yaml overwrites an edit that is not loaded, and a
// refused one changes nothing. After a reload each works, and the edit stays.
// Genuine messages are in TestGenuineControlsLeftForReview.
func TestGroupActionsKeepEditsThatAreNotLoaded(t *testing.T) {
	s := newReviewSite(t, 100)
	for _, name := range []string{"local.a", "local.b", "local.c"} {
		s.carry(name)
	}
	s.accept("<new@example.net>", "newgroup local.new")
	s.accept("<gone@example.net>", "rmgroup local.c")
	actions := []struct {
		name string
		run  func() (string, error)
	}{
		{"add", func() (string, error) { return s.service.SetGroup([]string{"local.added", "false"}, true) }},
		{"moderate", func() (string, error) { return s.service.SetGroup([]string{"local.a", "true"}, false) }},
		{"describe", func() (string, error) { return s.service.DescribeGroup([]string{"local.a", "Described"}) }},
		{"remove", func() (string, error) { return s.service.RemoveGroup([]string{"local.b"}) }},
		{"apply", func() (string, error) { return s.service.ApplyGroups([]string{"add local.applied\n"}) }},
		{"approve a newgroup", func() (string, error) {
			return s.service.ReviewControl(t.Context(), []string{"<new@example.net>"}, true)
		}},
		{"approve an rmgroup", func() (string, error) {
			return s.service.ReviewControl(t.Context(), []string{"<gone@example.net>"}, true)
		}},
	}
	for what, edited := range map[string]string{
		"an added group":         s.groupFile() + "  - name: local.edited\n",
		"a file with an error":   s.groupFile() + "  - name: local..edited\n",
		"a list of old controls": s.groupFile() + "pending:\n  - {message-id: <old@example.net>, command: newgroup, group: local.old}\n",
		"a file without groups":  "groups: []\n",
	} {
		groups, list, creations := s.service.Groups(), s.list(), s.creations()
		loaded := s.groupFile()
		s.writeGroupFile(edited)
		for _, action := range actions {
			if out, err := action.run(); err == nil || !strings.Contains(err.Error(), notLoaded) {
				t.Errorf("%s with %s: %q, %v", action.name, what, out, err)
			}
			if s.groupFile() != edited || !s.service.Groups().Equal(groups) || s.list() != list || !reflect.DeepEqual(s.creations(), creations) {
				t.Fatalf("%s with %s changed something:\n%s\n%s", action.name, what, s.groupFile(), s.list())
			}
		}
		s.writeGroupFile(loaded)
	}

	s.writeGroupFile(s.groupFile() + "  - name: local.edited\n")
	s.reload()
	for _, action := range actions {
		if _, err := action.run(); err != nil {
			t.Errorf("%s after a reload: %v", action.name, err)
		}
		if !strings.Contains(s.groupFile(), "local.edited") {
			t.Fatalf("%s lost the edit:\n%s", action.name, s.groupFile())
		}
	}
}

// Creating unknown groups writes the same file.
func TestCreatingUnknownGroupsKeepsEditsThatAreNotLoaded(t *testing.T) {
	s := newProposalSite(t)
	s.articles("local.new", "")
	if _, err := s.service.DescribeGroup([]string{transferGroup, "Saved"}); err != nil {
		t.Fatal(err)
	}
	loaded, proposed := s.groupFile(), s.proposed()
	edited := loaded + "  - name: local.edited\n"
	path := filepath.Join(s.dir, "groups.yaml")
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, create := range map[string]func(string) (string, error){
		"create":      func(name string) (string, error) { return s.create(name) },
		"create-like": func(name string) (string, error) { return s.service.CreateGroupsLike(t.Context(), []string{"", name}) },
	} {
		if out, err := create("local.new"); err == nil || !strings.Contains(err.Error(), notLoaded) {
			t.Errorf("%s: %q, %v", name, out, err)
		}
		s.wantNothingChanged(edited, proposed)
	}
	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	reload.Commit()
	if out, err := s.create("local.new"); err != nil || !strings.Contains(s.groupFile(), "local.edited") {
		t.Errorf("after a reload: %q, %v\n%s", out, err, s.groupFile())
	}
}

// Without the file there is nothing to lose: the first save makes it, and one
// after somebody deleted it makes it again. A comment is kept, so it needs no
// reload.
func TestGroupFileThatIsNotThereOrHasANewComment(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("local.first")
	s.writeGroupFile("# mine\n" + s.groupFile())
	s.carry("local.second")
	if file := s.groupFile(); !strings.HasPrefix(file, "# mine\n") {
		t.Errorf("the comment is gone:\n%s", file)
	}
	if err := os.Remove(filepath.Join(s.dir, "groups.yaml")); err != nil {
		t.Fatal(err)
	}
	s.carry("local.third")
	if file := s.groupFile(); strings.Count(file, "- name:") != 3 {
		t.Errorf("after the file was deleted, gonn saved\n%s", file)
	}
}
