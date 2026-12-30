package tests

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A checkgroups from a feed becomes one pending entry per scope (T-07 of
// the security review). `group control checkgroups` prints a script that,
// run with sh, brings the catalogue in line with the message inside the
// scope and dismisses the entry.

// feedCheckgroups offers a checkgroups in local.admin with the Control
// header value and body given, expecting 235.
func (s *controlSite) feedCheckgroups(id, control, from, body string) {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	defer conn.Close()
	raw := ihaveArticle(id, "local.admin", time.Now(),
		"Approved: admin@example.net\r\nSender: "+from+"\r\nControl: "+control+"\r\n", body)
	offerArticle(s.t, conn, reader, id, raw, 235)
	sendNNTPCommand(s.t, conn, reader, "QUIT", 205)
}

// carry sets the catalogue to the groups given, local.admin included,
// through one group apply.
func (s *controlSite) carry(lines ...string) {
	s.t.Helper()
	groupApplyCommand(s.t, s.binary, s.site, strings.Join(lines, "\n")+"\n", true)
}

func (s *controlSite) groups() string {
	s.t.Helper()
	return s.command("group", "list")
}

// runScript runs a checkgroups script with sh in a fresh directory, with
// GONN and GONN_SITE unset unless env sets them, and returns that
// directory.
func (s *controlSite) runScript(script string, env ...string) string {
	s.t.Helper()
	dir := s.t.TempDir()
	path := filepath.Join(dir, "checkgroups.sh")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		s.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", path)
	cmd.Dir = dir
	// No controlling terminal, so the group apply of the script does not
	// ask on the terminal go test runs from (US-08).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GONN=") && !strings.HasPrefix(entry, "GONN_SITE=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	if output, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("sh checkgroups.sh: %v\n%s\nscript:\n%s", err, output, script)
	}
	return dir
}

const localCheckgroups = "local.admin\tAdministration\r\n" +
	"local.mod\tNo longer moderated\r\n" +
	"local.new\tA new group (Moderated)\r\n" +
	"local.bad..name\tSkipped\r\n" +
	"other.listed\tOutside the scope\r\n"

// localAfterCheckgroups is what group list has after it was applied to local.admin,
// local.old, a moderated local.mod, and two groups outside the scope, by the script or in
// the web.
const localAfterCheckgroups = "local.admin\tunmoderated\tAdministration\nlocal.mod\tunmoderated\tNo longer moderated\n" +
	"local.new\tmoderated (wrapped)\tA new group\nlocalx.kept\tunmoderated\nother.kept\tunmoderated\n"

// A checkgroups from a feed is listed with its scope and serial; a newer
// serial replaces it, an older one is ignored; a hierarchy without a
// carried group is marked new, and comes last.
func TestCheckgroupsFromFeedIsListed(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.feedCheckgroups("<cg2@example.net>", "checkgroups local #2", "admin@example.net", localCheckgroups)
	s.feedCheckgroups("<cg1@example.net>", "checkgroups local #1", "admin@example.net", "local.admin\tx\r\n")
	s.feedCheckgroups("<fresh@example.net>", "checkgroups", "admin@example.net", "fresh.group\tx\r\n")
	want := "pending: 2 of at most 10000\n" +
		"<cg2@example.net>\tcheckgroups local #2\tunsigned\n" +
		"<fresh@example.net>\tcheckgroups fresh (new to this site: fresh)\tunsigned\n"
	if got := s.pending(); got != want {
		t.Fatalf("pending = %q, want %q", got, want)
	}
	s.feedCheckgroups("<cg3@example.net>", "checkgroups local #3", "admin@example.net", "local.admin\tx\r\n")
	want = "pending: 2 of at most 10000\n" +
		"<cg3@example.net>\tcheckgroups local #3\tunsigned\n" +
		"<fresh@example.net>\tcheckgroups fresh (new to this site: fresh)\tunsigned\n"
	if got := s.pending(); got != want {
		t.Fatalf("pending after a newer serial = %q, want %q", got, want)
	}
	script := s.command("group", "control", "checkgroups", "<fresh@example.net>")
	if !strings.Contains(script, "# WARNING: this site carries no group in fresh;") {
		t.Errorf("script lacks the new-hierarchy warning:\n%s", script)
	}

	// The entry survives a restart.
	s.stopDaemon()
	s.start()
	if got := s.pending(); got != want {
		t.Fatalf("pending after restart = %q, want %q", got, want)
	}
}

// The script makes the catalogue match the message inside the scope,
// removing carried groups it no longer lists and setting the
// descriptions it lists, leaves groups outside the scope alone, and
// removes the entry. Printing it changes nothing.
func TestCheckgroupsScriptAppliesTheMessage(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.carry("add local.old", "add local.mod moderated", "add other.kept", "add localx.kept")
	s.feedCheckgroups("<cg@example.net>", "checkgroups local #7", "Hierarchy Admin <admin@example.net>", localCheckgroups)

	beforeGroups := s.groups()
	beforeFile, _ := s.groupFile()
	script := s.command("group", "control", "checkgroups", "<cg@example.net>")
	for _, want := range []string{
		"set -eu\nSITE=${GONN_SITE:-'",
		"# Scope: local\n", "# Serial: 7\n", "# Signature: unsigned\n", "# Sender: Hierarchy Admin <admin@example.net>\n",
		"# Message-ID: <cg@example.net>\n", "# Skipped lines: 2 ",
		"# Changes: 1 to add, 1 to remove, 1 to re-moderate, 2 to describe\n",
		"\"$GONN\" group apply --site \"$SITE\" <<'EOF'\nadd local.new moderated A new group\nremove local.old\nmoderate local.mod false\n" +
			"describe local.admin Administration\ndescribe local.mod No longer moderated\nEOF\n",
		"\"$GONN\" group control approve --applied --site \"$SITE\" '<cg@example.net>'\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "WARNING") {
		t.Errorf("script warns of a new hierarchy:\n%s", script)
	}
	if afterFile, _ := s.groupFile(); s.groups() != beforeGroups || afterFile != beforeFile ||
		!strings.Contains(s.pending(), "<cg@example.net>") {
		t.Fatal("printing the script changed the site")
	}

	s.runScript(script)
	if got := s.groups(); got != localAfterCheckgroups {
		t.Fatalf("catalogue after the script = %q, want %q", got, localAfterCheckgroups)
	}
	if got := s.pending(); got != "pending: 0 of at most 10000\napplied checkgroups local #7\n" {
		t.Fatalf("after the script, pending = %q", got)
	}
}

// Running the script records the serial. After a restart, a replay with
// a smaller serial, or one without a serial, is not listed and is logged;
// an equal serial is listed (RFC 5537 §5.2.3, US-13). Once the operator
// forgets the serial, a smaller one is listed too.
func TestAppliedCheckgroupsSerialSurvivesRestart(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.feedCheckgroups("<cg7@example.net>", "checkgroups local #7", "admin@example.net", "local.admin\tAdministration\r\n")
	s.runScript(s.command("group", "control", "checkgroups", "<cg7@example.net>"))
	s.stopDaemon()
	s.start()

	s.feedCheckgroups("<cg6@example.net>", "checkgroups local #6", "admin@example.net", "local.old\tOld\r\n")
	s.feedCheckgroups("<none@example.net>", "checkgroups local", "admin@example.net", "local.old\tOld\r\n")
	const applied = "applied checkgroups local #7\n"
	if got, want := s.pending(), "pending: 0 of at most 10000\n"+applied; got != want {
		t.Fatalf("pending after the replays = %q, want %q", got, want)
	}
	lines := strings.Join(waitLogged(t, s.log, "checkgroups older than the applied one", 2), "\n")
	for _, want := range []string{"scope=local serial=6 applied-serial=7", "scope=local serial=none applied-serial=7"} {
		if !strings.Contains(lines, want) {
			t.Errorf("log lacks %q:\n%s", want, lines)
		}
	}
	s.feedCheckgroups("<again@example.net>", "checkgroups local #7", "admin@example.net", "local.admin\tAdministration\r\n")
	want := "pending: 1 of at most 10000\n<again@example.net>\tcheckgroups local #7\tunsigned\n" + applied
	if got := s.pending(); got != want {
		t.Fatalf("pending after the same serial = %q, want %q", got, want)
	}
	var list struct {
		Applied []struct{ Scope, Serial string } `json:"applied_checkgroups"`
	}
	if err := json.Unmarshal([]byte(s.command("group", "control", "list", "--output", "json")), &list); err != nil ||
		len(list.Applied) != 1 || list.Applied[0].Scope != "local" || list.Applied[0].Serial != "7" {
		t.Fatalf("JSON applied = %+v, %v", list.Applied, err)
	}

	// Forgotten, the serial no longer holds back a smaller one.
	if got, want := s.command("group", "control", "forget", "local"), "forgot checkgroups local #7\n"; got != want {
		t.Fatalf("forget = %q, want %q", got, want)
	}
	s.command("group", "control", "ignore", "<again@example.net>")
	s.feedCheckgroups("<cg5@example.net>", "checkgroups local #5", "admin@example.net", "local.admin\tAdministration\r\n")
	if got, want := s.pending(), "pending: 1 of at most 10000\n<cg5@example.net>\tcheckgroups local #5\tunsigned\n"; got != want {
		t.Fatalf("pending after forgetting = %q, want %q", got, want)
	}
}

// An edited script applies only the change lines left in it.
func TestEditedCheckgroupsScriptAppliesItsLines(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.carry("add local.old", "add local.mod moderated")
	s.feedCheckgroups("<cg@example.net>", "checkgroups local", "admin@example.net", localCheckgroups)
	script := s.command("group", "control", "checkgroups", "<cg@example.net>")
	edited := strings.Replace(script, "remove local.old\n", "# kept: remove local.old\n", 1)
	edited = strings.Replace(edited, "moderate local.mod false\n", "", 1)
	if edited == script || strings.Contains(edited, "moderate local.mod") {
		t.Fatalf("script lacks the lines to edit:\n%s", script)
	}
	s.runScript(edited)
	want := "local.admin\tunmoderated\tAdministration\nlocal.mod\tmoderated (wrapped)\tNo longer moderated\n" +
		"local.new\tmoderated (wrapped)\tA new group\nlocal.old\tunmoderated\n"
	if got := s.groups(); got != want {
		t.Fatalf("catalogue after the edited script = %q, want %q", got, want)
	}
	if got := s.pending(); got != "pending: 0 of at most 10000\n" {
		t.Fatalf("entry still pending: %q", got)
	}
}

// Crafted group names, a crafted sender and a crafted Message-ID cannot
// run shell commands: names that break the rules are skipped, the sender
// only appears in a comment, the Message-ID is quoted, and a description
// stays text inside the quoted heredoc.
func TestCheckgroupsScriptCannotInjectCommands(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	const id = "<x'`touch${IFS}owned`'|touch${IFS}owned|'$IFS@example.net>"
	body := "local.admin\tx\r\n" +
		"local.a$(touch owned)\tx\r\n" +
		"local.b;touch owned\tx\r\n" +
		"local.c`touch owned`\tx\r\n" +
		"EOF\tx\r\n" +
		"local.d\t$(touch owned) `touch owned` (Moderated)\r\n"
	s.feedCheckgroups(id, "checkgroups local", "$(touch owned) `touch owned`", body)
	if got := s.pending(); !strings.Contains(got, id+"\tcheckgroups local\tunsigned\n") {
		t.Fatalf("crafted checkgroups not listed: %q", got)
	}
	script := s.command("group", "control", "checkgroups", id)
	if !strings.Contains(script, "# Skipped lines: 4 ") || !strings.Contains(script, "<<'EOF'\nadd local.d moderated $(touch owned) `touch owned`\ndescribe local.admin x\nEOF\n") {
		t.Fatalf("crafted lines reached the change lines:\n%s", script)
	}
	dir := s.runScript(script)
	if _, err := os.Stat(filepath.Join(dir, "owned")); err == nil {
		t.Fatalf("the script ran an injected command:\n%s", script)
	}
	if got := s.groups(); got != "local.admin\tunmoderated\tx\nlocal.d\tmoderated (wrapped)\t$(touch owned) `touch owned`\n" {
		t.Fatalf("catalogue = %q", got)
	}
	if got := s.pending(); got != "pending: 0 of at most 10000\n" {
		t.Fatalf("crafted Message-ID not ignored: %q", got)
	}
}

// GONN_CHECKGROUPS_MAX_BYTES and GONN_CHECKGROUPS_MAX_LINES bound one
// checkgroups body (T-07B): one at a limit is listed, one past it is not.
// The runtime-settings line shows the three checkgroups settings.
func TestCheckgroupsLimitsAreSettable(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_CHECKGROUPS_MAX_BYTES", "1KiB")
	setDaemonEnv(t, "GONN_CHECKGROUPS_MAX_LINES", "5")
	setDaemonEnv(t, "GONN_MAX_PENDING_CHECKGROUPS_BYTES", "2MiB")
	s := startControlSite(t, nil)
	if lines := waitLogLines(t, s.log, "INFO runtime settings"); len(lines) != 1 ||
		!strings.Contains(lines[0], "checkgroups-max-bytes=1024 checkgroups-max-lines=5 max-pending-checkgroups-bytes=2097152") {
		t.Fatalf("want the checkgroups limits in the runtime settings, got:\n%s", strings.Join(lines, "\n"))
	}
	linesBody := func(scope string, n int) string {
		var body strings.Builder
		for i := range n {
			body.WriteString(scope + ".g" + string(rune('a'+i)) + "\tx\r\n")
		}
		return body.String()
	}
	// sizedBody is one line of exactly size bytes, line end included.
	sizedBody := func(scope string, size int) string {
		name := scope + ".g\t"
		return name + strings.Repeat("x", size-len(name)-2) + "\r\n"
	}
	s.feedCheckgroups("<lines5@example.net>", "checkgroups local.five", "admin@example.net", linesBody("local.five", 5))
	s.feedCheckgroups("<lines6@example.net>", "checkgroups local.six", "admin@example.net", linesBody("local.six", 6))
	s.feedCheckgroups("<bytes1024@example.net>", "checkgroups local.fits", "admin@example.net", sizedBody("local.fits", 1024))
	s.feedCheckgroups("<bytes1025@example.net>", "checkgroups local.over", "admin@example.net", sizedBody("local.over", 1025))
	listed := s.pending()
	if !strings.HasPrefix(listed, "pending: 2 of at most 10000\n") ||
		!strings.Contains(listed, "<lines5@example.net>\tcheckgroups local.five") ||
		!strings.Contains(listed, "<bytes1024@example.net>\tcheckgroups local.fits") {
		t.Fatalf("want the two checkgroups within the limits listed, got:\n%s", listed)
	}
}

// With GONN_SITE set, the printed script works from another directory and
// applies to that site rather than the one it names (US-05 of the operator
// interface).
func TestCheckgroupsScriptFollowsGONNSite(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	s.carry("add local.old")
	s.feedCheckgroups("<cg@example.net>", "checkgroups local", "admin@example.net", localCheckgroups)
	script := s.command("group", "control", "checkgroups", "<cg@example.net>")
	named := "SITE=${GONN_SITE:-" + shellQuote(s.site) + "}\n"
	if !strings.Contains(script, named) {
		t.Fatalf("script lacks %q:\n%s", named, script)
	}
	elsewhere := strings.Replace(script, named, "SITE=${GONN_SITE:-'/nonexistent'}\n", 1)
	s.runScript(elsewhere, "GONN_SITE="+s.site)
	want := "local.admin\tunmoderated\tAdministration\nlocal.mod\tunmoderated\tNo longer moderated\nlocal.new\tmoderated (wrapped)\tA new group\n"
	if got := s.groups(); got != want {
		t.Fatalf("catalogue after the script = %q, want %q", got, want)
	}
	if got := s.pending(); got != "pending: 0 of at most 10000\n" {
		t.Fatalf("entry still pending: %q", got)
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
