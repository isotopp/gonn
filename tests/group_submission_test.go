package tests

import (
	"strings"
	"testing"
)

// A group's submission form (US-04 of the moderated-groups epic; RFC 5537
// §3.5.1) set by command survives a checkgroups script that changes the
// description, and a restart. group list shows it.
func TestSubmissionFormSurvivesScriptAndRestart(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.command("group", "add", "local.added", "--moderated", "--submission", "plain")
	s.command("group", "add", "local.set", "--moderated")
	s.command("group", "moderate", "local.set", "true", "--submission", "plain")
	s.feedCheckgroups("<cg@example.net>", "checkgroups local", "admin@example.net",
		"local.admin\tAdministration\r\nlocal.added\tNew text (Moderated)\r\nlocal.set\tplain text (Moderated)\r\n")
	s.runScript(s.command("group", "control", "checkgroups", "<cg@example.net>"))

	want := "local.added\tmoderated (plain)\tNew text\nlocal.admin\tunmoderated\tAdministration\n" +
		"local.set\tmoderated (plain)\tplain text\n"
	if got := s.groups(); got != want {
		t.Errorf("after the script group list = %q, want %q", got, want)
	}
	s.stopDaemon()
	s.start()
	if got := s.groups(); got != want {
		t.Errorf("after a restart group list = %q, want %q", got, want)
	}
	if json := s.command("group", "list", "--output", "json"); strings.Count(json, `"submission": "plain"`) != 2 {
		t.Errorf("group list JSON lacks the forms:\n%s", json)
	}
}
