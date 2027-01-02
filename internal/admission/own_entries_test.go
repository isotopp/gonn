package admission_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/metadata"
)

// A control message that took effect is in the journal as something that gonn did, with
// what it replaced. One without an effect, or that waits, is not.
func TestAppliedControlsAreInTheJournal(t *testing.T) {
	s := newSignedSite(t, "local.a", "de.old", "de.talk")
	made := s.send(1, "newgroup de.new moderated", "For your newsgroups file:\nde.new\tNew things (Moderated)\n")
	changed := s.send(2, "newgroup de.new", "For your newsgroups file:\nde.new\tOther things\n")
	s.send(3, "newgroup de.new", "For your newsgroups file:\nde.new\tOther things\n")
	removed := s.send(4, "rmgroup de.old", "")
	list := s.send(5, "checkgroups de", "de.new\tOther things\nde.more\tMore\n")
	s.journal.Start()()
	entries, err := s.controls.Journal(t.Context(), metadata.JournalFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var got [][]string
	for _, entry := range entries {
		if entry.Kind != metadata.OwnEntry || entry.By != "gonn" || entry.Error != "" || !strings.Contains(entry.Details, " key=") {
			t.Errorf("%+v", entry)
		}
		details, _, _ := strings.Cut(entry.Details, " key=")
		got = append(got, []string{entry.Action, strings.Join(entry.About, " "), details, entry.Old, entry.New})
	}
	want := [][]string{
		{"controlmsg.apply-checkgroups", list + " de.talk de.more", "add=1 remove=1 change=0", "", ""},
		{"controlmsg.approve", removed + " de.old", "command=rmgroup", `moderated=false description=""`, ""},
		{"controlmsg.approve", changed + " de.new", "command=newgroup", `moderated=true description="New things"`, `moderated=false description="Other things"`},
		{"controlmsg.approve", made + " de.new", "command=newgroup", "", `moderated=true description="New things"`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entered\n%q; want\n%q", got, want)
	}
}
