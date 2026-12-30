package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The message of TestCheckgroupsScriptAppliesTheMessage, applied in the web: it gives the
// same catalogue and the same serial. Before that, a command changes a group between
// looking and applying, and an edit by hand is not loaded.
func TestCheckgroupsOnTheWeb(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.carry("add local.old", "add local.mod moderated", "add other.kept", "add localx.kept", "add local.extra")
	const id = "<cg/'$x@example.net>"
	s.feedCheckgroups(id, "checkgroups local #7", "Hierarchy Admin <admin@example.net>", localCheckgroups)
	kris := s.openWebAdmin()
	path := "/admin/api/control-messages/" + url.PathEscape(id) + "/checkgroups"

	type named struct{ Name string }
	compare := func() (mark string, counts [4]int) {
		t.Helper()
		var comparison struct {
			Mark                            string
			Add, Remove, Moderate, Describe []named
		}
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", path, "")), &comparison); err != nil {
			t.Fatal(err)
		}
		return comparison.Mark, [4]int{len(comparison.Add), len(comparison.Remove), len(comparison.Moderate), len(comparison.Describe)}
	}
	all := func(mark string, counts [4]int) string {
		return fmt.Sprintf(`{"mark":%q,"choice":{"add":{"except":[]},"remove":{"except":[]},"moderate":{"except":[]},"describe":{"except":[]}},`+
			`"counts":{"add":%d,"remove":%d,"moderate":%d,"describe":%d,"left_out":0}}`, mark, counts[0], counts[1], counts[2], counts[3])
	}
	old, counts := compare()
	if counts != [4]int{1, 2, 1, 2} {
		t.Fatalf("the comparison has %v", counts)
	}
	s.command("group", "remove", "local.extra", "--yes")
	before := s.groups()
	if text := kris.call(http.StatusUnprocessableEntity, "POST", path, all(old, counts)); !strings.Contains(text, "has changed since the page showed it; nothing was changed") {
		t.Errorf("an old comparison: %s", text)
	}
	file, _ := s.groupFile()
	name := filepath.Join(s.site, "groups.yaml")
	writeFile(t, name, file+"  - name: local.edited\n")
	mark, counts := compare()
	if text := kris.call(http.StatusUnprocessableEntity, "POST", path, all(mark, counts)); !strings.Contains(text, "run gonn reload") {
		t.Errorf("an edit that is not loaded: %s", text)
	}
	writeFile(t, name, file)
	if got := s.groups(); got != before || !strings.Contains(s.pending(), id) {
		t.Fatalf("a refused change changed something: %s", got)
	}

	kris.call(http.StatusOK, "POST", path, all(mark, counts))
	if got := s.groups(); got != localAfterCheckgroups {
		t.Errorf("the catalogue is %q; the script gives %q", got, localAfterCheckgroups)
	}
	if got := s.pending(); got != "pending: 0 of at most 10000\napplied checkgroups local #7\n" {
		t.Errorf("afterwards, pending = %q", got)
	}
	if text := kris.call(http.StatusUnprocessableEntity, "POST", path, all(mark, counts)); !strings.Contains(text, "no longer waits") {
		t.Errorf("a second time: %s", text)
	}
	kris.call(http.StatusNotFound, "GET", path, "")
	if list := kris.call(http.StatusOK, "GET", "/admin/api/control-messages", ""); !strings.Contains(list, `"applied_checkgroups":[{"scope":"local","serial":"7"`) {
		t.Errorf("the page has another list than the command: %s", list)
	}

	type entry struct {
		By, Action, Details, Error string
		About                      []string
	}
	var journal struct{ Entries []entry }
	answer := kris.call(http.StatusOK, "GET", "/admin/api/journal?about="+url.QueryEscape(id), "")
	if err := json.Unmarshal([]byte(answer), &journal); err != nil || len(journal.Entries) != 4 {
		t.Fatalf("the journal is %s, %v", answer, err)
	}
	done := slices.DeleteFunc(journal.Entries, func(e entry) bool { return e.Error != "" })
	if len(done) != 1 || done[0].Action != "controlmsg.apply-checkgroups" || !strings.Contains(done[0].By, "kris") ||
		done[0].Details != "add=1 remove=1 moderate=1 describe=2 left-out=0" || !slices.Equal(done[0].About, []string{id, "local.old", "local.new", "local.admin", "local.mod"}) {
		t.Errorf("the journal is %s", answer)
	}
	// Who asks about a group that is gone finds who removed it.
	if got := s.command("admin", "log", "--about", "local.old", "--action", "controlmsg.apply-checkgroups"); !strings.Contains(got, "\tkris\t") {
		t.Errorf("the journal about a removed group is %q", got)
	}
}
