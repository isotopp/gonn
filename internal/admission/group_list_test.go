package admission_test

import (
	"encoding/json"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
)

// group list carries the groups by name with their moderation state as a
// boolean; its text is one tab-separated line per group, as before it
// carried structured data. A site without groups lists [], not null.
func TestGroupList(t *testing.T) {
	s := newReviewSite(t, 1)
	if got, _ := json.Marshal(s.listGroups()); string(got) != `{"groups":[]}` {
		t.Errorf("empty group list JSON = %s", got)
	}
	s.carry("local.test")
	if _, err := s.service.SetGroup([]string{"local.review", "true"}, true); err != nil {
		t.Fatal(err)
	}
	listed := s.listGroups()
	got, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"groups":[{"name":"local.review","moderated":true,"submission":"wrapped"},{"name":"local.test","moderated":false}]}`; string(got) != want {
		t.Errorf("group list JSON = %s\nwant %s", got, want)
	}
	var decoded admission.GroupList
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatal(err)
	}
	if text := decoded.Text(); text != "local.review\tmoderated (wrapped)\nlocal.test\tunmoderated\n" {
		t.Errorf("group list text = %q", text)
	}
}
