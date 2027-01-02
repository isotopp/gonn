package admission_test

import (
	"net/textproto"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metadata"
)

func (s *reviewSite) creations() map[string]metadata.GroupCreation {
	s.t.Helper()
	list, err := s.controls.GroupCreations(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	creations := make(map[string]metadata.GroupCreation, len(list))
	for _, creation := range list {
		creations[creation.Name] = creation
	}
	return creations
}

func (s *reviewSite) wantCreation(name string, created time.Time, creator string) {
	s.t.Helper()
	want := metadata.GroupCreation{Name: name, Created: created, Creator: creator}
	if got := s.creations()[name]; !reflect.DeepEqual(got, want) {
		s.t.Errorf("creation of %s = %+v, want %+v", name, got, want)
	}
}

// acceptNewgroup finishes an accepted newgroup with the extra headers
// given.
func (s *reviewSite) acceptNewgroup(id, group string, headers textproto.MIMEHeader) {
	headers.Set("Control", "newgroup "+group)
	parsed := article.Parsed{MessageID: id, Headers: headers}
	s.service.Finish(s.t.Context(), admission.Article{Parsed: parsed}, admission.Committed{Result: counters.TransferAccepted})
}

// group add and group apply record the creator operator; removal deletes
// the row; adding again records the new time; moderation keeps the time.
func TestGroupCommandsRecordCreationTimes(t *testing.T) {
	s := newReviewSite(t, 10)
	added := s.clock()
	s.carry("local.a")
	s.wantCreation("local.a", added, metadata.CreatorOperator)

	s.advance(time.Minute)
	applied := s.clock()
	if _, err := s.service.ApplyGroups([]string{"add local.b\nmoderate local.a true\n"}); err != nil {
		t.Fatal(err)
	}
	s.wantCreation("local.a", added, metadata.CreatorOperator)
	s.wantCreation("local.b", applied, metadata.CreatorOperator)
	if _, err := s.service.SetGroup([]string{"local.a", "false"}, false); err != nil {
		t.Fatal(err)
	}
	s.wantCreation("local.a", added, metadata.CreatorOperator)

	s.advance(time.Minute)
	if _, err := s.service.RemoveGroup([]string{"local.a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.ApplyGroups([]string{"remove local.b\n"}); err != nil {
		t.Fatal(err)
	}
	if got := s.creations(); len(got) != 0 {
		t.Fatalf("removed groups kept their times: %v", got)
	}

	s.advance(time.Minute)
	again := s.clock()
	s.carry("local.a")
	s.wantCreation("local.a", again, metadata.CreatorOperator)
}

// An approved newgroup records its Sender, else its From. A newgroup that
// only changes the moderation of a carried group keeps its time, and an
// approved rmgroup deletes the row.
func TestApprovedNewgroupRecordsItsSender(t *testing.T) {
	s := newReviewSite(t, 10)
	s.acceptNewgroup("<sender@example.net>", "local.sent", textproto.MIMEHeader{
		"Sender": {"Hierarchy Admin <admin@example.net>"}, "From": {"Poster <poster@example.net>"}})
	s.acceptNewgroup("<from@example.net>", "local.from", textproto.MIMEHeader{"From": {"Poster <poster@example.net>"}})
	s.advance(time.Hour)
	approved := s.clock()
	for _, id := range []string{"<sender@example.net>", "<from@example.net>"} {
		if _, err := s.service.ReviewControl(t.Context(), []string{id}, true); err != nil {
			t.Fatal(err)
		}
	}
	s.wantCreation("local.sent", approved, "Hierarchy Admin <admin@example.net>")
	s.wantCreation("local.from", approved, "Poster <poster@example.net>")

	s.advance(time.Hour)
	parsed := article.Parsed{MessageID: "<moderate@example.net>", Headers: textproto.MIMEHeader{
		"Control": {"newgroup local.sent moderated"}, "From": {"Other <other@example.net>"}}}
	s.service.Finish(t.Context(), admission.Article{Parsed: parsed}, admission.Committed{Result: counters.TransferAccepted})
	if _, err := s.service.ReviewControl(t.Context(), []string{"<moderate@example.net>"}, true); err != nil {
		t.Fatal(err)
	}
	s.wantCreation("local.sent", approved, "Hierarchy Admin <admin@example.net>")

	s.accept("<rm@example.net>", "rmgroup local.from")
	if _, err := s.service.ReviewControl(t.Context(), []string{"<rm@example.net>"}, true); err != nil {
		t.Fatal(err)
	}
	if _, found := s.creations()["local.from"]; found {
		t.Fatal("an approved rmgroup kept the group's time")
	}
}

// A groups reload keeps the times of groups that stay, records the
// groups the file adds with the creator operator, and deletes the rows
// of groups it drops. A start times groups without a row with the
// creator gonn and keeps the others.
func TestGroupsReloadAndStartKeepTimes(t *testing.T) {
	s := newReviewSite(t, 10)
	added := s.clock()
	s.carry("local.kept")
	s.carry("local.dropped")
	s.advance(time.Hour)
	reloaded := s.clock()
	file := "groups:\n  - name: local.kept\n  - name: local.new\n"
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.creations(); len(got) != 2 {
		t.Fatalf("a prepared reload changed the times: %v", got)
	}
	reload.Commit()
	s.wantCreation("local.kept", added, metadata.CreatorOperator)
	s.wantCreation("local.new", reloaded, metadata.CreatorOperator)
	if _, found := s.creations()["local.dropped"]; found {
		t.Fatal("a reload kept the time of a group it dropped")
	}

	// A discarded reload changes nothing.
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte("groups: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if reload, err = s.service.PrepareGroupsReload(); err != nil {
		t.Fatal(err)
	}
	reload.Discard()
	if got := s.creations(); len(got) != 2 {
		t.Fatalf("a discarded reload changed the times: %v", got)
	}

	// The file changes while stopped: the start times the new group with
	// the creator gonn.
	file += "  - name: local.offline\n"
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	s.advance(time.Hour)
	started := s.clock()
	s.start(10)
	s.wantCreation("local.kept", added, metadata.CreatorOperator)
	s.wantCreation("local.new", reloaded, metadata.CreatorOperator)
	s.wantCreation("local.offline", started, metadata.CreatorGonn)
}
