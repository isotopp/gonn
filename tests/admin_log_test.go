package tests

import (
	"bytes"
	"os"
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
