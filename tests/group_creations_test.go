package tests

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
)

// Carried groups get a creation time and a creator in metadata.sqlite,
// for NEWGROUPS and LIST ACTIVE.TIMES (RFC 3977 sections 7.3 and 7.6.4;
// T-05 of the protocol-conformance epic, US-02).

// creations reads the creation times once the daemon has stopped.
func (s *controlSite) creations() map[string]metadata.GroupCreation {
	s.t.Helper()
	history, err := metadata.Open(s.t.Context(), filepath.Join(s.site, "storage", metadata.Filename))
	if err != nil {
		s.t.Fatal(err)
	}
	defer history.Close()
	list, err := history.GroupCreations(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	creations := make(map[string]metadata.GroupCreation, len(list))
	for _, creation := range list {
		creations[creation.Name] = creation
	}
	return creations
}

// window is the time a step ran in: the time recorded for it lies inside.
type window struct{ from, to time.Time }

func timed(step func()) window {
	from := time.Now()
	step()
	return window{from: from, to: time.Now()}
}

func (w window) holds(t time.Time) bool { return !t.Before(w.from) && !t.After(w.to) }

// A group added by command, by group apply, by a checkgroups script, by
// an approved newgroup and by a reload each has its creator, and keeps
// its time across a restart. Removing a group deletes its row.
func TestGroupCreationTimesAndCreators(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	added := timed(func() { s.command("group", "add", "local.added") })
	applied := timed(func() { s.carry("add local.applied", "add local.dropped") })
	s.command("group", "remove", "local.dropped")

	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	newgroup := func(id, group, extra string) {
		raw := ihaveArticle(id, "local.admin", time.Now(),
			"Approved: admin@example.net\r\n"+extra+"Control: newgroup "+group+"\r\n", "newgroup\r\n")
		offerArticle(t, conn, reader, id, raw, 235)
	}
	newgroup("<sent@example.net>", "local.sent", "Sender: Hierarchy Admin <admin@example.net>\r\n")
	newgroup("<from@example.net>", "local.from", "")
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
	conn.Close()
	approved := timed(func() {
		s.command("group", "control", "approve", "<sent@example.net>")
		s.command("group", "control", "approve", "<from@example.net>")
	})

	s.feedCheckgroups("<cg@example.net>", "checkgroups local", "Hierarchy Admin <admin@example.net>",
		"local.admin\tx\r\nlocal.added\tx\r\nlocal.applied\tx\r\nlocal.sent\tx\r\nlocal.from\tx\r\nlocal.scripted\tx\r\n")
	scripted := timed(func() { s.runScript(s.command("group", "control", "checkgroups", "<cg@example.net>")) })

	file := "groups:\n"
	for _, name := range []string{"local.admin", "local.added", "local.applied", "local.sent", "local.from",
		"local.scripted", "local.reloaded"} {
		file += "  - name: " + name + "\n"
	}
	if err := os.WriteFile(filepath.Join(s.site, "groups.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded := timed(func() { s.command("reload") })
	s.stopDaemon()

	wants := map[string]struct {
		when    window
		creator string
	}{
		"local.added":    {added, metadata.CreatorOperator},
		"local.applied":  {applied, metadata.CreatorOperator},
		"local.sent":     {approved, "Hierarchy Admin <admin@example.net>"},
		"local.from":     {approved, "Poster <poster@example.net>"},
		"local.scripted": {scripted, metadata.CreatorOperator},
		"local.reloaded": {reloaded, metadata.CreatorOperator},
	}
	first := s.creations()
	if len(first) != len(wants)+1 {
		t.Errorf("creation times = %v, want local.admin and %d more", first, len(wants))
	}
	if got := first["local.admin"].Creator; got != metadata.CreatorOperator {
		t.Errorf("local.admin creator = %q, want operator", got)
	}
	for name, want := range wants {
		got, found := first[name]
		if !found || got.Creator != want.creator || !want.when.holds(got.Created) {
			t.Errorf("%s = %+v, %v; want creator %q, time in [%v, %v]", name, got, found, want.creator, want.when.from, want.when.to)
		}
	}

	s.start()
	s.stopDaemon()
	again := s.creations()
	for name, creation := range first {
		if again[name] != creation {
			t.Errorf("%s after restart = %+v, want %+v", name, again[name], creation)
		}
	}
	if len(again) != len(first) {
		t.Errorf("after restart %d creation times, want %d", len(again), len(first))
	}
}

// A site whose metadata database was deleted, as when an old one is refused,
// starts with every carried group timed at that start, with the creator gonn.
func TestANewDatabaseTimesEveryCarriedGroup(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.carry("add local.one", "add local.two moderated")
	s.stopDaemon()
	if err := os.Remove(filepath.Join(s.site, "storage", metadata.Filename)); err != nil {
		t.Fatal(err)
	}

	started := timed(func() {
		s.start()
		s.command("group", "list")
	})
	s.stopDaemon()
	creations := s.creations()
	for _, name := range []string{"local.admin", "local.one", "local.two"} {
		got, found := creations[name]
		if !found || got.Creator != metadata.CreatorGonn || !started.holds(got.Created) {
			t.Errorf("%s = %+v, %v; want creator gonn, time in [%v, %v]", name, got, found, started.from, started.to)
		}
	}
	if len(creations) != 3 {
		t.Errorf("creation times = %v, want three", creations)
	}
}
