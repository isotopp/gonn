package tests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Whether signatures can be checked is in the log at the start and after a
// change, and in gonn stats, with the reason. A stand-in for GnuPG that knows
// its version is enough here.
func TestStatsSayWhetherControlMessagesAreChecked(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "gpg1")
	writeFile(t, program, "#!/bin/sh\necho 'gpg (GnuPG) 1.4.23'\n")
	if err := os.Chmod(program, 0700); err != nil {
		t.Fatal(err)
	}
	const missing = "/nowhere/gpg1"
	s := startControlSite(t, func(site string) {
		path := filepath.Join(site, "site.yaml")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, string(data)+"\ncontrols:\n  gpg: "+missing+"\n")
	})
	const notChecked = "WARN signatures of control messages are not checked"
	if lines := waitLogLines(t, s.log, notChecked); len(lines) != 1 || !strings.Contains(lines[0], missing) {
		t.Fatalf("at the start: %q", lines)
	}
	says := func(want string) {
		t.Helper()
		if stats := s.command("stats"); !strings.Contains(stats, "\ncontrol message check: "+want) {
			t.Fatalf("stats lack %q:\n%s", want, stats)
		}
	}
	says("not ready; reason: ")
	s.command("config", "set", "controls.gpg", program)
	waitLogLines(t, s.log, "INFO signatures of control messages are checked gnupg=1.4.23")
	says("ready; GnuPG 1.4.23\n")
	// Another setting changes nothing here, and is not worth a line.
	s.command("config", "set", "articles.expire-at", "04:00")
	s.command("reload")
	s.command("group", "control", "key", "disable", "16262825")
	says("ready; GnuPG 1.4.23\n")
	s.command("group", "control", "key", "disable", "0C18C8B7")
	waitLogLines(t, s.log, `are not checked reason="no key is switched on"`)
	says("not ready; reason: no key is switched on\n")
	s.command("group", "control", "key", "enable", "0C18C8B7")
	if lines := waitLogged(t, s.log, "signatures of control messages are checked", 2); len(lines) != 2 {
		t.Fatalf("logged %q", lines)
	}
	if stats := s.command("stats", "--output", "json"); !strings.Contains(stats, `"gnupg_version": "1.4.23"`) {
		t.Fatalf("stats as JSON:\n%s", stats)
	}
	s.command("config", "set", "controls.gpg", "off")
	waitLogLines(t, s.log, `INFO signatures of control messages are not checked reason="the check of signatures is switched off"`)
	says("not ready; reason: the check of signatures is switched off\n")
}

// Real control messages of de.* and the Big 8 pass through a daemon with the
// real GnuPG and the keys of a new site. The review list has the state of each
// but the forged one, which is accepted all the same.
func TestReviewListWithRealSignatures(t *testing.T) {
	t.Parallel()
	program := os.Getenv("GONN_TEST_GPG1")
	if program == "" {
		var err error
		if program, err = exec.LookPath("gpg1"); err != nil {
			t.Skip("no gpg1 in PATH, and GONN_TEST_GPG1 is not set")
		}
	}
	s := startControlSite(t, nil)
	s.command("config", "set", "controls.gpg", program)
	// The messages keep their dates, which are signed.
	s.command("config", "set", "articles.history-window", "876000h")
	for _, group := range []string{"de.admin.news.announce", "de.admin.net-abuse.announce"} {
		s.command("group", "add", group)
	}
	s.command("group", "add", "comp.lang.go", "--moderated")

	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	messageID := regexp.MustCompile(`(?m)^Message-ID: (<.*>)\r$`)
	send := func(name string, change ...string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "internal", "pgpcontrol", "testdata", name+".article"))
		if err != nil {
			t.Fatal(err)
		}
		raw := strings.NewReplacer(append(change, "\n", "\r\n")...).Replace(string(data))
		id := messageID.FindStringSubmatch(raw)
		if id == nil {
			t.Fatalf("%s has no Message-ID", name)
		}
		if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
			t.Fatal(err)
		}
		offerArticle(t, conn, reader, id[1], raw, 235)
		return id[1]
	}
	const deKey, big8Key = "5BB05288BF55194F667DC2AE16262825", "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"
	listed := func(id, want string) {
		t.Helper()
		for line := range strings.Lines(s.pending()) {
			if strings.HasPrefix(line, id+"\t") {
				if fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t"); fields[2] != want {
					t.Fatalf("%s is listed as %q, want %q", id, fields[2], want)
				}
				return
			}
		}
		t.Fatalf("%s is not listed:\n%s", id, s.pending())
	}

	forged := send("de-newgroup", "20260618@dana.de>", "20260619@dana.de>")
	if lines := waitLogLines(t, s.log, "group control message with a bad signature, not listed"); len(lines) != 1 ||
		!strings.Contains(lines[0], "WARN ") || !strings.Contains(lines[0], forged) {
		t.Fatalf("logged %q", lines)
	}
	if got := s.pending(); !strings.HasPrefix(got, "pending: 0 of ") {
		t.Fatalf("a forged message is listed:\n%s", got)
	}
	genuine := send("de-newgroup")
	listed(genuine, "good signature: key "+deKey)
	// A stranger does not get its place.
	const stranger = "<stranger@example.net>"
	offerArticle(t, conn, reader, stranger, ihaveArticle(stranger, "local.admin", time.Now(),
		"Approved: moderator@dana.de\r\nControl: newgroup de.comp.hardware.massenspeicher moderated\r\n", "control\r\n"), 235)
	listed(genuine, "good signature: key "+deKey)

	listed(send("big8-newgroup-old-key"), "unknown key: no key C25D3AD3B88DA9C1")
	listed(send("big8-newgroup"), "good signature: key "+big8Key)
	// A key that is off or narrowed does not count from the next message on.
	s.command("group", "control", "key", "disable", deKey)
	listed(send("de-rmgroup"), fmt.Sprintf("key switched off: key %s is switched off", deKey))
	s.command("group", "control", "key", "enable", deKey)
	s.command("group", "control", "key", "pattern", deKey, "de.comp.*")
	checkgroups := send("de-checkgroups")
	listed(checkgroups, fmt.Sprintf("wrong hierarchy: key %s is only for de.comp.*", deKey))
	if script := s.command("group", "control", "checkgroups", checkgroups); !strings.Contains(script, "\n# Signature: wrong hierarchy: key "+deKey) {
		t.Fatalf("the script does not name the signature:\n%.1000s", script)
	}
	s.command("group", "control", "approve", genuine)
	if got := s.command("group", "list"); !strings.Contains(got, "de.comp.hardware.massenspeicher\t") {
		t.Fatalf("approved, but not carried:\n%s", got)
	}

	stats := s.command("stats")
	for _, want := range []string{
		"control message check: ready; GnuPG 1.4.", "control messages good signature: 2\n", "control messages key switched off: 1\n",
		"control messages wrong hierarchy: 1\n", "control messages unknown key: 1\n", "control messages cannot be checked: 0\n",
		"control messages unsigned: 1\n", "control messages bad signature: 1\n", "articles accepted: 7\n",
	} {
		if !strings.Contains(stats, "\n"+want) {
			t.Errorf("stats lack %q:\n%s", want, stats)
		}
	}
}
