package tests

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gonn/internal/articles/articlestest"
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

// realGnuPG returns the GnuPG 1.4 for the tests, or skips the test.
func realGnuPG(t *testing.T) string {
	t.Helper()
	program := findGnuPG()
	if program == "" {
		t.Skip("no gpg1 in PATH, and GONN_TEST_GPG1 is not set")
	}
	return program
}

// findGnuPG returns the GnuPG 1.4 for the tests, or "" if there is none.
func findGnuPG() string {
	if program := os.Getenv("GONN_TEST_GPG1"); program != "" {
		return program
	}
	program, _ := exec.LookPath("gpg1")
	return program
}

const deKey, big8Key = "5BB05288BF55194F667DC2AE16262825", "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"

// startSignedSite is a control site that checks signatures with the program
// and carries the groups. send passes on one of the real messages over IHAVE,
// with the replacements given, and returns its Message-ID.
func startSignedSite(t *testing.T, program string, carried ...string) (s *controlSite, send func(name string, change ...string) string) {
	t.Helper()
	s = startControlSite(t, nil)
	s.command("config", "set", "controls.gpg", program)
	// The messages keep their dates, which are signed.
	s.command("config", "set", "articles.history-window", "876000h")
	for _, group := range carried {
		s.command("group", "add", group)
	}
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	t.Cleanup(func() { _ = conn.Close() })
	return s, func(name string, change ...string) string {
		t.Helper()
		id, raw := signedMessage(t, name, change...)
		if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
			t.Fatal(err)
		}
		offerArticle(t, conn, reader, id, raw, 235)
		return id
	}
}

var messageIDLine = regexp.MustCompile(`(?m)^Message-ID: (<.*>)\r$`)

// signedMessage returns one of the real messages, with the replacements given,
// and its Message-ID.
func signedMessage(t *testing.T, name string, change ...string) (id, raw string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "internal", "pgpcontrol", "testdata", name+".article"))
	if err != nil {
		t.Fatal(err)
	}
	raw = strings.NewReplacer(append(change, "\n", "\r\n")...).Replace(string(data))
	found := messageIDLine.FindStringSubmatch(raw)
	if found == nil {
		t.Fatalf("%s has no Message-ID", name)
	}
	return found[1], raw
}

// Real control messages of de.* and the Big 8 pass through a daemon with the
// real GnuPG and the keys of a new site. The genuine ones have taken effect
// once they are accepted. The review list has the state of the others but the
// forged one, which is accepted all the same.
func TestRealSignatures(t *testing.T) {
	t.Parallel()
	s, send := startSignedSite(t, realGnuPG(t), "de.admin.news.announce", "de.admin.net-abuse.announce")
	s.command("group", "add", "comp.lang.go", "--moderated")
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
	nothingWaits := func() {
		t.Helper()
		if got := s.pending(); !strings.HasPrefix(got, "pending: 0 of ") {
			t.Fatalf("a message is listed:\n%s", got)
		}
	}
	carried := func(line string, want bool) {
		t.Helper()
		if got := s.command("group", "list"); strings.Contains("\n"+got, "\n"+line) != want {
			t.Fatalf("%q carried is not %v:\n%s", line, want, got)
		}
	}
	const storage = "de.comp.hardware.massenspeicher\tunmoderated"

	forged := send("de-newgroup", "20260618@dana.de>", "20260619@dana.de>")
	if lines := waitLogLines(t, s.log, "group control message with a bad signature, not listed"); len(lines) != 1 ||
		!strings.Contains(lines[0], "WARN ") || !strings.Contains(lines[0], forged) {
		t.Fatalf("logged %q", lines)
	}
	nothingWaits()
	carried(storage, false)
	genuine := send("de-newgroup")
	carried(storage, true)
	nothingWaits()
	if lines := waitLogLines(t, s.log, "INFO genuine group control message applied"); len(lines) != 1 ||
		!strings.Contains(lines[0], "command=newgroup group=de.comp.hardware.massenspeicher added=de.comp.hardware.massenspeicher") ||
		!strings.Contains(lines[0], genuine) || !strings.Contains(lines[0], deKey) {
		t.Fatalf("logged %q", lines)
	}

	// The Big 8 sign with an old key too, which the site does not have.
	listed(send("big8-newgroup-old-key"), "unknown key: no key C25D3AD3B88DA9C1")
	send("big8-newgroup")
	carried("comp.lang.go\tunmoderated\tThe Go programming language (Golang).\n", true)
	nothingWaits()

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
	carried("de.admin.net-abuse.announce\t", true)

	stats := s.command("stats")
	for _, want := range []string{
		"control message check: ready; GnuPG 1.4.", "control messages good signature: 2\n", "control messages key switched off: 1\n",
		"control messages wrong hierarchy: 1\n", "control messages unknown key: 1\n", "control messages cannot be checked: 0\n",
		"control messages unsigned: 0\n", "control messages bad signature: 1\n",
		"genuine control messages applied: 2\n", "articles accepted: 6\n",
	} {
		if !strings.Contains(stats, "\n"+want) {
			t.Errorf("stats lack %q:\n%s", want, stats)
		}
	}
}

// The real list of de.* brings a site with a part of the hierarchy in line,
// with the same groups.yaml as its script, and leaves the local groups alone.
// Older messages of de.* change nothing afterwards, and the list itself does
// not undo what the operator does.
func TestRealCheckgroupsTakesEffect(t *testing.T) {
	t.Parallel()
	program := realGnuPG(t)
	carried := []string{"de.admin.news.announce", "de.admin.net-abuse.announce", "de.alt.admin", "de.gone", "local.talk", "dev.local"}
	s, send := startSignedSite(t, program, carried...)
	id := send("de-checkgroups")
	if got := s.pending(); got != "pending: 0 of at most 10000\napplied checkgroups de signed 2026-12-04T19:53:52Z\n" {
		t.Fatalf("list:\n%s", got)
	}

	data, err := os.ReadFile(filepath.Join("..", "internal", "pgpcontrol", "testdata", "de-checkgroups.article"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(data), "\n\n")
	want := map[string]bool{"local.admin": true, "local.talk": true, "dev.local": true}
	for line := range strings.Lines(body) {
		name, _, _ := strings.Cut(line, "\t")
		want[name] = true
	}
	names := map[string]bool{}
	for line := range strings.Lines(s.command("group", "list")) {
		name, _, _ := strings.Cut(line, "\t")
		names[name] = true
	}
	if !maps.Equal(names, want) || len(want) < 200 {
		t.Fatalf("carried %d groups, want %d:\n%v", len(names), len(want), names)
	}
	lines := waitLogLines(t, s.log, "genuine group control message applied")
	if len(lines) != 1 || !strings.Contains(lines[0], "command=checkgroups scope=de added=") || !strings.Contains(lines[0], " message-id="+id+" key="+deKey) ||
		!strings.Contains(lines[0], " removed=de.admin.net-abuse.announce,de.gone ") {
		t.Fatalf("logged %q", lines)
	}

	// The newgroup and the rmgroup are half a year older.
	before, _ := s.groupFile()
	send("de-rmgroup")
	s.command("group", "remove", "de.comp.hardware.massenspeicher")
	send("de-newgroup")
	s.command("group", "add", "de.comp.hardware.massenspeicher")
	if after := s.command("group", "list"); strings.Contains(after, "de.admin.net-abuse.announce\t") {
		t.Fatalf("an older message took effect:\n%s", after)
	}
	if stats := s.command("stats"); !strings.Contains(stats, "\ngenuine control messages applied: 1\ngenuine control messages older than the last one applied: 2\n") {
		t.Fatalf("stats:\n%s", stats)
	}

	byHand, sendByHand := startSignedSite(t, program, carried...)
	byHand.command("group", "control", "key", "disable", deKey)
	byHand.runScript(byHand.command("group", "control", "checkgroups", sendByHand("de-checkgroups")))
	if file, _ := byHand.groupFile(); file != before {
		t.Fatalf("groups.yaml after the script\n%s\nand after the genuine message\n%s", file, before)
	}
	if got, want := byHand.pending(), s.pending(); got != want {
		t.Fatalf("list after the script\n%s\nand after the genuine message\n%s", got, want)
	}
}

// The real newgroup of comp.lang.go names only the group that it creates. A
// site that carries nothing of comp.* takes it from its feed, creates the group,
// files the message in control.newgroup and passes it on to its peer. With
// another Message-ID, or signed with a key that the site does not have, it is
// rejected as every article for a group that is not carried.
func TestRealNewgroupForAGroupNobodyCarries(t *testing.T) {
	t.Parallel()
	program := realGnuPG(t)
	downstream := newDownstreamFixture(t, false, nil)
	s, send := startSignedSite(t, program)
	setDownstream(t, s.binary, s.site, downstream.address, "--tls-ca", downstream.ca)
	subscribeDownstream(t, s.binary, s.site)
	const line = "comp.lang.go\tunmoderated\tThe Go programming language (Golang).\n"

	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	reject := func(name string, change ...string) {
		t.Helper()
		id, raw := signedMessage(t, name, change...)
		if got := tryArticle(t, conn, reader, id, raw); got != "437 Article rejected: article has no carried newsgroup\r\n" {
			t.Fatalf("%s: %q", id, got)
		}
		sendNNTPCommand(t, conn, reader, "CHECK "+id, 438)
	}
	reject("big8-newgroup-old-key")
	reject("big8-newgroup", "$0960@isc.org>", "$0961@isc.org>")
	if got := s.command("group", "list"); strings.Contains(got, "comp.") {
		t.Fatalf("a rejected message took effect:\n%s", got)
	}

	id := send("big8-newgroup")
	if got := s.command("group", "list"); !strings.Contains("\n"+got, "\n"+line) {
		t.Fatalf("the group is not carried:\n%s", got)
	}
	if got := s.pending(); !strings.HasPrefix(got, "pending: 0 of ") {
		t.Fatalf("a message is listed:\n%s", got)
	}
	_, raw := signedMessage(t, "big8-newgroup")
	delivered := downstream.receive(t)
	if delivered.kind != "article" || delivered.id != id || string(delivered.raw) != relayedArticle(raw, defaultPathIdentity) {
		t.Fatalf("the peer got %s %s:\n%s", delivered.kind, delivered.id, delivered.raw)
	}
	stats := s.command("stats")
	for _, want := range []string{"articles accepted: 1\n", "articles rejected: 2\n", "genuine control messages applied: 1\n",
		"control messages good signature: 1\n", "control messages unknown key: 1\n", "control messages bad signature: 1\n"} {
		if !strings.Contains(stats, "\n"+want) {
			t.Errorf("stats lack %q:\n%s", want, stats)
		}
	}
	s.stopDaemon()
	_, stored := articlestest.Lookup(t, openArticles(t, s.site).Store, id)
	if stored == nil || len(stored.Memberships) != 1 || stored.Memberships[0].Group != "control.newgroup" {
		t.Fatalf("filed as %+v", stored)
	}
}

// A key past its date counts, with a warning, and a revoked one does not,
// although it is past its date too. The list of keys says which is which.
func TestRevokedAndExpiredKeys(t *testing.T) {
	t.Parallel()
	s, send := startSignedSite(t, realGnuPG(t), "local.talk")
	const expired, revoked = "subkey-expired.gpg", "expired-revoked.gpg"
	for _, file := range []string{expired, revoked} {
		path := filepath.Join("..", "internal", "pgpcontrol", "testdata", "made", file)
		s.command("group", "control", "key", "import", path, "--pattern", "example.*", "--yes")
	}
	ends := map[string]int{}
	for line := range strings.Lines(s.command("group", "control", "key", "list")) {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		ends[strings.Join(fields[5:], ", ")]++
	}
	if ends["Subkey expires, expired"] != 1 || ends["Expires, revoked"] != 1 || len(ends) != 4 {
		t.Fatalf("keys %v", ends)
	}
	headers := []string{"From: ", "Path: a.example!b\r\nNewsgroups: local.talk\r\nFrom: "}
	send("made/primary", headers...)
	if lines := waitLogLines(t, s.log, "with a bad signature, not listed"); len(lines) != 1 || !strings.Contains(lines[0], `reason="the key is revoked"`) {
		t.Fatalf("logged %q", lines)
	}
	if got := s.command("group", "list"); strings.Contains(got, "example.test") {
		t.Fatalf("a revoked key took effect:\n%s", got)
	}
	send("made/subkey", headers...)
	waitLogLines(t, s.log, "signed with a key past its expiry date, which is used all the same")
	if got := s.command("group", "list"); !strings.Contains(got, "example.test\t") {
		t.Fatalf("an expired key took no effect:\n%s", got)
	}
}

// Readers see a group that a genuine message creates, and no longer one that it
// removes, without a command in between. A stand-in for GnuPG that finds every
// signature good is enough here.
func TestReadersSeeWhatGenuineMessagesChange(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "gpg1")
	writeFile(t, program, `#!/bin/sh
case "$*" in
*--verify*)
	# The rmgroup is signed after the newgroup.
	case "$(cat)" in *rmgroup*) later=60 ;; *) later=0 ;; esac
	echo '[GNUPG:] GOODSIG 0C18C8B7 x'
	echo "[GNUPG:] VALIDSIG `+big8Key+` 2026-12-01 $(($(date +%s) + later)) 0 4 0 1 8 00 `+big8Key+`" ;;
*) echo 'gpg (GnuPG) 1.4.23' ;;
esac
`)
	if err := os.Chmod(program, 0700); err != nil {
		t.Fatal(err)
	}
	s, send := startSignedSite(t, program)
	secret := filepath.Join(t.TempDir(), "secret")
	writeFile(t, secret, "fixture-reader\n")
	s.command("config", "set", "reader.enabled", "true")
	s.command("reader", "add", "reader-fixture", "--groups", "*", "--password-file", secret)
	address := transitTestAddress(t, s.command("stats"), "NNTP implicit TLS")
	conn, reader := dialReader(t, s.site, address, false)
	becomes := func(code string) {
		t.Helper()
		for deadline := time.Now().Add(daemonGuard()); ; time.Sleep(5 * time.Millisecond) {
			if _, err := fmt.Fprint(conn, "GROUP comp.lang.go\r\n"); err != nil {
				t.Fatal(err)
			}
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(line, code) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("GROUP answers %q, want %s", line, code)
			}
		}
	}
	becomes("411")
	send("big8-newgroup")
	becomes("211")
	send("big8-newgroup", "newgroup comp.lang.go", "rmgroup comp.lang.go", "Message-ID: <", "Message-ID: <rm-")
	becomes("411")
}
