package admission_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// differingSite carries groups that differ in every way from the checkgroups that waits
// there, <cg@example.net>.
func differingSite(t *testing.T) *reviewSite {
	t.Helper()
	s := newReviewSite(t, 100)
	for _, args := range [][]string{
		{"comp.lang.c", "true", "The C language", "plain"},
		{"comp.lang.go", "false", "Go"},
		{"comp.lang.same", "true", "As it is", "plain"},
		{"comp.latin", "false", "Old"},
		{"comp.bare", "false", "Stays"},
		{"comp.old", "true", "Gone <b>soon</b>"},
		{"comp.older", "false"},
		{"comp.sys.kept", "false"},
		{"misc.kept", "false"},
	} {
		if _, err := s.service.SetGroup(args, true); err != nil {
			t.Fatal(err)
		}
	}
	s.acceptCheckgroups("<cg@example.net>", "checkgroups comp de !comp.sys #0042", time.Unix(1740000000, 0), strings.Join([]string{
		"comp.lang.c\tC, no longer moderated",
		"comp.lang.go\tGo, \u202Ereviewed (Moderated)",
		"comp.lang.same\tAs it is (Moderated)",
		"comp.latin\tCaf\xe9",
		"comp.bare",
		"comp.new\tmoderated by nobody, $(touch owned) 'quoted'",
		"comp.hash\t#1 group (Moderated)",
		"de.neu\tStra\u00dfe (Moderated)",
		"de.leer",
		"comp.sys.other\tOutside",
		"comp..broken\tx",
		"",
	}, "\r\n"))
	return s
}

// The whole script, byte for byte.
func TestCheckgroupsScriptIsAsItWas(t *testing.T) {
	s := differingSite(t)
	site, err := filepath.Abs(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "checkgroups.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(s.script("<cg@example.net>"), site, "/site"); got != string(want) {
		t.Errorf("the script is\n%s\nand not\n%s", got, want)
	}
}
