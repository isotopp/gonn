package tests

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The moderators list on a running daemon (T-04 of the moderated-groups
// epic, US-03 and US-05; RFC 6048 §2.4): the list init writes, moderators
// set, show, address and clear, what LIST MODERATORS then gives, and an
// edited file on reload. An invalid list changes nothing and stops reload
// and the start.
func TestModeratorsCommandsAndReload(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	stop := startControlTestDaemon(t, binary, siteDir)
	defer func() { stop() }()
	command := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, true, args...)
	}
	fails := func(reason string, args ...string) {
		t.Helper()
		if output := controlTestCommand(t, binary, siteDir, false, args...); !strings.Contains(output, reason) {
			t.Fatalf("gonn %q: %s; want %q", args, output, reason)
		}
	}
	// run gives gonn standard input.
	run := func(input string, args ...string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append([]string{"--site", siteDir}, args...)...)
		cmd.Env = daemonEnviron(t)
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("gonn %q: %v\n%s", args, err, output)
		}
		return string(output), err
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-reader\n")
	command("reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	command("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	command("config", "set", "reader.enabled", "true")
	address := transitTestAddress(t, command("stats"), "reader implicit TLS")
	path := filepath.Join(siteDir, "nnrp", "moderators")

	// One session sees each change.
	conn, read := connectReaderFixture(t, siteDir, address, false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	expectList := func(want ...string) {
		t.Helper()
		if got := browseLines(t, conn, read, "LIST MODERATORS", "215"); !slices.Equal(got, want) {
			t.Fatalf("LIST MODERATORS %q; want %q", got, want)
		}
	}

	// init writes INN's sample list.
	if got := command("moderators", "address", "comp.lang.c.moderated"); got != "comp-lang-c-moderated@moderators.isc.org\n" {
		t.Fatalf("moderators address with the list of init = %q", got)
	}
	command("moderators", "clear")
	browseResponse(t, conn, read, "LIST MODERATORS", "503")
	if got := command("moderators", "show"); got != "no moderators list is set\n" {
		t.Fatalf("moderators show without a list = %q", got)
	}
	fails("no moderators list is set", "moderators", "address", "local.test")

	const list = "# ours\nlocal.*:%s@localhost\n\nperl.*:news-moderator-%s@perl.org\n"
	if output, err := run(list, "moderators", "set"); err != nil || output != "" {
		t.Fatalf("moderators set: %v %q", err, output)
	}
	expectList("local.*:%s@localhost", "perl.*:news-moderator-%s@perl.org")
	for _, text := range []string{"local.*\n", "local.*:Gr\xfc\xdfe@localhost\n"} {
		if output, err := run(text, "moderators", "set"); err == nil || !strings.Contains(output, "line 1 of the moderators list") {
			t.Fatalf("invalid moderators set: %v %q; want line 1", err, output)
		}
	}
	if got := command("moderators", "show"); got != list {
		t.Fatalf("moderators show = %q, want %q", got, list)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != list {
		t.Fatalf("moderators file = %q, %v; want %q", data, err, list)
	}
	if got := command("moderators", "address", "local.test.a"); got != "local-test-a@localhost\n" {
		t.Fatalf("moderators address = %q", got)
	}
	fails("no line of the moderators list matches comp.test", "moderators", "address", "comp.test")
	fails("invalid group name", "moderators", "address", "local..a")

	// An edited file applies on reload.
	writeFile(t, path, "*:%s@moderators.example.com\n")
	command("reload")
	expectList("*:%s@moderators.example.com")

	command("moderators", "clear")
	command("moderators", "clear")
	browseResponse(t, conn, read, "LIST MODERATORS", "503")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("moderators file after clear: %v", err)
	}

	writeFile(t, path, "*:%s@moderators.example.com\n")
	command("reload")
	writeFile(t, path, "# bad\n*:%s\n")
	const reason = "moderators: line 2 of the moderators list"
	fails(reason, "reload")
	expectList("*:%s@moderators.example.com")
	stop()
	stop = func() {}
	if output, err := run("", "serve"); err == nil || !strings.Contains(output, reason) {
		t.Fatalf("serve with an invalid list: %v %s; want %q", err, output, reason)
	}
}
