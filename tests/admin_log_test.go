package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Commands that change the site are in the journal, which outlasts a restart, and
// in the log. The passwords are in neither.
func TestAdminLog(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	var log bytes.Buffer // Read only after the daemon has stopped.
	process, stopped := startLoggedControlTestProcess(t, binary, site, &log)
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("journal-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, false, "config", "set", "mail.pasword", "journal-secret")
	controlTestCommand(t, binary, site, true, "group", "add", "local.test")
	controlTestCommand(t, binary, site, true, "peer", "outbound", "set", "down", "news.example.org:563", "login", "--password-file", secret, "--connections", "2")
	controlTestCommand(t, binary, site, false, "reader", "rotate", "nobody", "--password-file", secret)
	controlTestCommand(t, binary, site, true, "group", "list")
	stopControlTestProcess(t, process, stopped)
	for _, line := range []string{
		"INFO site changed by=command action=peer.outbound.set about=down result=done\n",
		`INFO site changed by=command action=user.rotate about=nobody result="unknown reader \"nobody\""` + "\n",
	} {
		if !strings.Contains(log.String(), line) {
			t.Errorf("the log lacks %q:\n%s", line, log.String())
		}
	}

	t.Cleanup(startControlTestDaemon(t, binary, site))
	var got struct {
		Entries []struct {
			ID         int64     `json:"id"`
			Kind       string    `json:"kind"`
			Time       time.Time `json:"time"`
			By         string    `json:"by"`
			Action     string    `json:"action"`
			About      []string  `json:"about"`
			AboutCount int       `json:"about_count"`
			Details    string    `json:"details"`
			Error      string    `json:"error"`
		} `json:"entries"`
	}
	output := controlTestCommand(t, binary, site, true, "admin", "log", "--output", "json")
	decodeOne(t, output, &got)
	if len(got.Entries) != 4 {
		t.Fatalf("%d entries, want 4:\n%s", len(got.Entries), output)
	}
	if entry := got.Entries[0]; entry.ID != 4 || entry.Kind != "change" || entry.By != "command" || entry.Action != "user.rotate" || entry.Error != `unknown reader "nobody"` ||
		time.Since(entry.Time) > time.Hour {
		t.Errorf("the latest entry is %+v", entry)
	}
	if entry := got.Entries[1]; entry.Details != "address=news.example.org:563 username=login connections=2" || entry.AboutCount != 1 || entry.About[0] != "down" || entry.Error != "" {
		t.Errorf("the entry of the peer is %+v", entry)
	}
	text := controlTestCommand(t, binary, site, true, "admin", "log", "--by", "command", "--about", "local.test", "--limit", "1")
	if !strings.HasSuffix(text, "\tcommand\tgroup.add\tlocal.test\tmoderated=false\tdone\n") || strings.Count(text, "\n") != 1 {
		t.Errorf("the entry of the group is %q", text)
	}
	for args, want := range map[string]string{
		"--before 4 --limit 1":                      "\tpeer.outbound.set\t",
		"--action group.add --since 1h":             "\tgroup.add\t",
		"--until 2020-01-01":                        "no entries\n",
		"--kind login":                              "no entries\n",
		"--since 2020-01-01 --before 2 --limit 100": "\tconfig.set\tmail.pasword\t-\tfailed: ",
	} {
		text := controlTestCommand(t, binary, site, true, append([]string{"admin", "log"}, strings.Fields(args)...)...)
		if !strings.Contains(text, want) || strings.Count(text, "\n") != 1 {
			t.Errorf("admin log %s is %q; want one line with %q", args, text, want)
		}
	}
	for _, name := range []string{"metadata.sqlite", "metadata.sqlite-wal"} {
		data, err := os.ReadFile(filepath.Join(site, "storage", name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("journal-secret")) {
			t.Errorf("the password is in %s", name)
		}
	}
	if strings.Contains(log.String()+output, "journal-secret") {
		t.Errorf("the password is in the log or the output")
	}
}

// Each change has what was there before, so that somebody can undo it.
func TestAdminLogHasOldAndNewValues(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("journal-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ command, want string }{
		{"config set articles.crosspost-limit 7", "value=7 old=5 new=7\tdone"},
		{"config set articles.crosspost-limit x", "value=x\tfailed: "},
		{"config set articles.crosspost-limit 7", "value=7\tdone"},
		{"reader add alice --groups local.* --password-file " + secret, "groups=local.*\tdone"},
		{"reader groups alice local.*,!local.x", "old=groups=local.* new=groups=local.*,!local.x\tdone"},
		{"reader limit alice --posts 3", "posts=3 old=posts=site new=posts=3\tdone"},
		{"reader rotate alice --password-file " + secret, "\tnew=password=changed\tdone"},
		{"reader disable alice", "\told=enabled=yes new=enabled=no\tdone"},
		{"peer outbound set down news.example.org:563 login --password-file " + secret, "\taddress=news.example.org:563 username=login\tdone"},
		{"peer outbound set down other.example.org:563 login --password-file " + secret, " old=outbound-address=news.example.org:563 new=outbound-address=other.example.org:563\tdone"},
		{"peer subscription limit down comp.*", " new=allowed=comp.*\tdone"},
		{"peer remove down --yes", "outbound-address=other.example.org:563 outbound-username=login "},
		{"group add local.test --description Old", "description=Old\tdone"},
		{"group describe local.test New", " old=description=Old new=description=New\tdone"},
		{"group remove local.test --yes", "\told=moderated=false description=New\tdone"},
		{"storage rule set local --groups local.* --to default", "groups=local.* to=default\tdone"},
		{"storage rule set local --groups local.*,rec.* --to default", " old=groups=local.* new=groups=local.*,rec.*\tdone"},
		{"spam rule add ads --field body --pattern casino", "pattern=casino"},
		{"spam rule set ads --pattern lottery", " old=pattern=casino new=pattern=lottery\tdone"},
		{"spam rule remove ads", "pattern=lottery"},
	} {
		controlTestCommand(t, binary, site, !strings.Contains(c.want, "failed"), strings.Fields(c.command)...)
		line := controlTestCommand(t, binary, site, true, "admin", "log", "--limit", "1")
		if plain := strings.ReplaceAll(line, `"`, ""); !strings.Contains(plain, c.want) || strings.Contains(line, "journal-secret") || strings.Contains(line, "argon2") {
			t.Errorf("%s is entered as %q; want %q", c.command, line, c.want)
		}
	}
}

// With sudo, the entry names who used it, and nobody can take that for an admin.
func TestAdminLogNamesWhoUsedSudo(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	for _, c := range []struct{ sudoUser, group string }{{"alice", "local.sudo"}, {"", "local.plain"}} {
		command := exec.CommandContext(t.Context(), binary, "group", "add", c.group, "--site", site)
		command.Env = append(os.Environ(), "SUDO_USER="+c.sudoUser)
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("group add %s: %v\n%s", c.group, err, out)
		}
	}
	for _, c := range []struct {
		by   string
		want int
	}{{"command", 2}, {"command (alice)", 1}, {"alice", 0}} {
		out := controlTestCommand(t, binary, site, true, "admin", "log", "--by", c.by)
		if strings.Count(out, "\tgroup.add\t") != c.want || (c.want > 0) != strings.Contains(out, "\tcommand (alice)\tgroup.add\tlocal.sudo\t") {
			t.Errorf("--by %q:\n%s", c.by, out)
		}
	}
}
