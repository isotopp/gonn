package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/controlkeys"
)

// The keys of group control messages on a running daemon: a new site has the
// default ones, the commands change them, the files hold them, an edited file
// applies on reload, and a broken one stops reload and the start.
func TestControlKeyCommandsAndReload(t *testing.T) {
	t.Parallel()
	const (
		big8 = "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"
		de   = "5BB05288BF55194F667DC2AE16262825"
		deID = de + " (de.admin.news.announce, <moderator@dana.de>) for "
	)
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	stop := startControlTestDaemon(t, binary, siteDir)
	defer func() { stop() }()
	key := func(success bool, args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, success, append([]string{"group", "control", "key"}, args...)...)
	}
	gives := func(want string, args ...string) {
		t.Helper()
		if got := key(true, args...); got != want {
			t.Fatalf("key %q: %s\nwant %s", args, got, want)
		}
	}
	fails := func(reason string, args ...string) {
		t.Helper()
		if got := key(false, args...); !strings.Contains(got, reason) {
			t.Fatalf("key %q: %s; want %q", args, got, reason)
		}
	}
	const deRest = "\tRSA 1024\t1996-05-18\tde.admin.news.announce, <moderator@dana.de>\n"
	const big8Line = big8 + "\ton\tcomp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*\tRSA 4096\t2021-03-14\tnews.announce.newgroups\n"
	// The other keys that come with gonn are off, and only in the way here.
	off := 0
	for line := range strings.Lines(key(true, "list")) {
		if fingerprint, rest, _ := strings.Cut(line, "\t"); strings.HasPrefix(rest, "off\t") {
			key(true, "remove", fingerprint)
			off++
		}
	}
	if off != 4 {
		t.Fatalf("a new site has %d keys that are off, want 4", off)
	}
	gives(de+"\ton\tde.*"+deRest+big8Line, "list")
	if got := key(true, "list", "--output", "json"); !strings.Contains(got, `"fingerprint": "`+de+`"`) || !strings.Contains(got, `"enabled": true`) {
		t.Fatalf("list as JSON: %s", got)
	}

	gives("disabled "+deID+"de.*, off\n", "disable", "16262825")
	gives("changed "+deID+"de.comp.*, off\n", "pattern", "0xD3033C99", "de.comp.*")
	fails("all groups", "pattern", de, "*")
	fails("no key 12345678", "enable", "12345678")
	gives("removed "+big8+" (news.announce.newgroups) for comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*, on\n", "remove", big8)
	gives(de+"\toff\tde.comp.*"+deRest, "list")

	file := filepath.Join("..", "internal", "controlkeys", "keys", "big8.asc")
	gives("imported "+big8+" (news.announce.newgroups) for news.*, on\n", "import", file, "--pattern", "news.*")
	fails("there already", "import", file, "--pattern", "comp.*")
	gives("removed "+big8+" (news.announce.newgroups) for news.*, on\n", "remove", big8)
	const fr = "D5F369B297573622015354E7FA423E89970EB10B (control@usenet-fr.news.eu.org) for fr.*, off\n"
	if got := key(true, "defaults"); !strings.Contains(got, "installed "+big8) || !strings.Contains(got, "kept "+deID+"de.comp.*, off") || !strings.Contains(got, "installed "+fr) {
		t.Fatalf("defaults: %s", got)
	}
	for line := range strings.Lines(key(true, "list")) {
		if fingerprint, rest, _ := strings.Cut(line, "\t"); strings.HasPrefix(rest, "off\t") && fingerprint != de {
			key(true, "remove", fingerprint)
		}
	}
	gives(de+"\toff\tde.comp.*"+deRest+big8Line, "list")

	// An edited file applies on reload, and the keys are there after a start.
	path := filepath.Join(siteDir, controlkeys.SettingsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "pattern: de.comp.*\n    enabled: false", "pattern: de.*\n    enabled: true", 1)
	writeFile(t, path, edited)
	controlTestCommand(t, binary, siteDir, true, "reload")
	gives(de+"\ton\tde.*"+deRest+big8Line, "list")
	stop()
	stop = startControlTestDaemon(t, binary, siteDir)
	gives(de+"\ton\tde.*"+deRest+big8Line, "list")

	writeFile(t, path, strings.Replace(edited, "pattern: de.*", "pattern: de*", 1))
	const reason = controlkeys.SettingsFile + ": key " + de + `: invalid group pattern "de*"`
	if output := controlTestCommand(t, binary, siteDir, false, "reload"); !strings.Contains(output, reason) {
		t.Fatalf("reload with a broken file: %s; want %q", output, reason)
	}
	gives(de+"\ton\tde.*"+deRest+big8Line, "list")
	stop()
	stop = func() {}
	if output := controlTestCommand(t, binary, siteDir, false, "serve"); !strings.Contains(output, reason) {
		t.Fatalf("serve with a broken file: %s; want %q", output, reason)
	}
}
