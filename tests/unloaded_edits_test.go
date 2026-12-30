package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A command that saves a file does not overwrite what somebody changed in it by
// hand and did not load yet. After a reload it works, and the edit stays. The commands for
// storage.yaml have their test in internal/storage.
func TestCommandsKeepEditsThatAreNotLoaded(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-secret\n")
	gonn := func(args ...string) { controlTestCommand(t, binary, site, true, args...) }
	gonn("group", "add", "local.a")
	gonn("reader", "add", "alice", "--groups", "local.*", "--password-file", secret)
	gonn("admin", "add", "root", "--password-file", secret)
	gonn("peer", "outbound", "set", "down", "127.0.0.1:1", "down-login", "--password-file", secret)
	gonn("peer", "subscription", "limit", "down", "local.*")
	gonn("peer", "subscription", "request", "down", "local.*")
	gonn("group", "junk", "add", "alt.a")
	// Each finds the file as the one before saved it, however a value is written.
	for _, set := range [][2]string{
		{"articles.history-window", "2400h"}, {"articles.expire-at", "04:05"}, {"mail.timeout", "90s"}, {"login.deadline", "1m"},
		{"web.trusted-proxies", "10.0.0.0/8, 192.0.2.1"}, {"web.login-wait", "5s"}, {"web.trusted-proxies", ""},
	} {
		controlTestCommand(t, binary, site, true, "config", "set", set[0], set[1])
	}

	for _, test := range []struct {
		file string
		// The edit replaces old by new. Without old it is the whole file.
		old, new string
		input    string
		command  []string
		// saved is what the command writes, beside new. Empty is no file.
		saved string
		// replaces says that the command writes the edited part anew.
		replaces bool
	}{
		{file: "site.yaml", old: "crosspost-limit: 5", new: "crosspost-limit: 4",
			command: []string{"config", "set", "mail-complaints-to", "abuse@example.net"}, saved: "abuse@example.net"},
		{file: "site.yaml", old: "crosspost-limit: 4", new: "crosspost-limit: 3",
			command: []string{"group", "junk", "enable", "--size", "128KiB", "--yes"}, saved: "junk: true"},
		// The reload loads this key too, though it holds from the next start.
		{file: "site.yaml", old: "search:\n", new: "sync:\n  interval: 7s\nsearch:\n",
			command: []string{"config", "set", "articles.junk", "false"}, saved: "junk: false"},
		{file: "groups.yaml", old: "- name: local.a\n", new: "- name: local.a\n    description: Edited\n",
			command: []string{"group", "add", "local.b"}, saved: "local.b"},
		{file: "nnrp/readers.yaml", old: "groups: local.*", new: "groups: local.edited",
			command: []string{"reader", "limit", "alice", "--posts", "7"}, saved: "posts-per-hour: 7"},
		{file: "admins.yaml", old: "access: full", new: "access: read-only",
			command: []string{"admin", "disable", "root"}, saved: "disabled: true"},
		{file: "nnrp/motd.txt", new: "Edited.\n", input: "Set.\n",
			command: []string{"motd", "set"}, saved: "Set.\n", replaces: true},
		{file: "nnrp/motd.txt", new: "Edited again.\n",
			command: []string{"motd", "clear"}, replaces: true},
		{file: "nnrp/moderators", new: "local.*:edited@example.net\n", input: "local.*:set@example.net\n",
			command: []string{"moderators", "set"}, saved: "set@example.net", replaces: true},
		{file: "nnrp/moderators", new: "local.*:again@example.net\n",
			command: []string{"moderators", "clear"}, replaces: true},
		{file: "junk-groups.txt", old: "alt.a\n", new: "alt.a\n# edited\n",
			command: []string{"group", "junk", "add", "alt.b"}, saved: "alt.b"},
		{file: "control-keys.yaml", old: "pattern: de.*", new: "pattern: de.edited.*",
			command: []string{"group", "control", "key", "disable", "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"}, saved: "enabled: false"},
		{file: "peers/down/identity.yaml", old: "address: 127.0.0.1:1", new: "address: 127.0.0.1:2",
			command: []string{"peer", "pause", "down"}, saved: "outbound-paused: true"},
		{file: "peers/down/allowed.yaml", old: "local.*", new: "local.edited",
			command: []string{"peer", "subscription", "limit", "down", "local.b"}, saved: "local.b", replaces: true},
		{file: "peers/down/requested.yaml", old: "local.*", new: "local.edited",
			command: []string{"peer", "subscription", "request", "down", "local.b"}, saved: "local.b", replaces: true},
	} {
		t.Run(test.file+" "+strings.Join(test.command[:2], " "), func(t *testing.T) {
			path := filepath.Join(site, test.file)
			run := func() (string, error) {
				ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
				defer cancel()
				cmd := exec.CommandContext(ctx, binary, append([]string{"--site", site}, test.command...)...)
				cmd.Env = daemonEnviron(t)
				cmd.Stdin = strings.NewReader(test.input)
				output, err := cmd.CombinedOutput()
				return string(output), err
			}
			edited := test.new
			if test.old != "" {
				data, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(data), test.old) {
					t.Fatalf("%s has no %q: %v\n%s", test.file, test.old, err, data)
				}
				edited = strings.Replace(string(data), test.old, test.new, 1)
			}
			writeFile(t, path, edited)

			output, err := run()
			if err == nil || !strings.Contains(output, path+" has changes that are not loaded yet; run gonn reload, or undo them") {
				t.Errorf("gonn %q with an edit that is not loaded: %v %q", test.command, err, output)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != edited {
				t.Errorf("the refused command left %v\n%s\nwant\n%s", err, data, edited)
			}

			controlTestCommand(t, binary, site, true, "reload")
			if output, err := run(); err != nil {
				t.Fatalf("gonn %q after a reload: %v\n%s", test.command, err, output)
			}
			data, err := os.ReadFile(path)
			if test.saved == "" {
				if !os.IsNotExist(err) {
					t.Errorf("%s is still there: %v", test.file, err)
				}
				return
			}
			if err != nil || !strings.Contains(string(data), test.saved) || !test.replaces && !strings.Contains(string(data), test.new) {
				t.Errorf("after the reload and the command: %v\n%s", err, data)
			}
		})
	}
}
