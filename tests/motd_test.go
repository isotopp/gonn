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

// The message of the day on a running daemon (T-17 of the
// protocol-conformance epic, US-10; LIST MOTD of RFC 6048 §2.5): motd set
// from a file and from standard input changes what a new reader session
// gets, clear makes it 503, an edited motd.txt applies on reload, and an
// invalid one fails the reload and keeps the running message.
func TestMotdCommandsAndReload(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	stop := startControlTestDaemon(t, binary, siteDir)
	defer stop()
	command := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, true, args...)
	}
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command("reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	command("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	command("config", "set", "reader.enabled", "true")
	address := transitTestAddress(t, command("stats"), "reader implicit TLS")
	path := filepath.Join(siteDir, "nnrp", "motd.txt")

	// expect checks LIST MOTD in a new reader session: the status and,
	// for 215, the lines as sent, dot-stuffed.
	expect := func(status string, want ...string) {
		t.Helper()
		conn, read := connectReaderFixture(t, siteDir, address, false)
		defer conn.Close()
		readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
		if status != "215" {
			browseResponse(t, conn, read, "LIST MOTD", status)
			return
		}
		if got := browseLines(t, conn, read, "LIST MOTD", status); !slices.Equal(got, want) {
			t.Fatalf("LIST MOTD lines %q; want %q", got, want)
		}
	}
	expectFile := func(want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("motd.txt = %q, %v; want %q", data, err, want)
		}
	}

	expect("503")
	if got := command("motd", "show"); got != "no message of the day is set\n" {
		t.Fatalf("motd show without a message = %q", got)
	}

	file := filepath.Join(t.TempDir(), "motd")
	if err := os.WriteFile(file, []byte("Welcome to gonn.\r\n.\r\n.hidden"), 0o600); err != nil {
		t.Fatal(err)
	}
	command("motd", "set", "--file", file)
	expect("215", "Welcome to gonn.", "..", "..hidden")
	expectFile("Welcome to gonn.\n.\n.hidden\n")
	if got := command("motd", "show"); got != "Welcome to gonn.\n.\n.hidden\n" {
		t.Fatalf("motd show = %q", got)
	}

	motdStdin(t, binary, siteDir, "From standard input.\n", true)
	expect("215", "From standard input.")
	expectFile("From standard input.\n")
	if output := motdStdin(t, binary, siteDir, "bell\a\n", false); !strings.Contains(output, "U+0007") {
		t.Fatalf("invalid motd set: %s; want the reason", output)
	}
	if output := motdStdin(t, binary, siteDir, "Gr\xfc\xdfe\n", false); !strings.Contains(output, "UTF-8") {
		t.Fatalf("motd set of Latin-1: %s; want the reason", output)
	}
	expect("215", "From standard input.")
	expectFile("From standard input.\n")
	motdStdin(t, binary, siteDir, "", true)
	expect("215")

	command("motd", "clear")
	expect("503")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("motd.txt after clear: %v", err)
	}
	command("motd", "clear")

	// An edited motd.txt applies on reload; an invalid one fails it,
	// naming the file, and the running message stays.
	writeFile(t, path, "Edited by hand.\n")
	expect("503")
	command("reload")
	expect("215", "Edited by hand.")
	writeFile(t, path, "bell\a\n")
	if output := controlTestCommand(t, binary, siteDir, false, "reload"); !strings.Contains(output, "motd.txt") ||
		!strings.Contains(output, "U+0007") {
		t.Fatalf("reload of an invalid motd.txt: %s; want the file and the reason", output)
	}
	expect("215", "Edited by hand.")
	if got := command("motd", "show"); got != "Edited by hand.\n" {
		t.Fatalf("motd show after a failed reload = %q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	command("reload")
	expect("503")
}

// motdStdin runs gonn motd set with input on standard input.
func motdStdin(t *testing.T, binary, site, input string, wantSuccess bool) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--site", site, "motd", "set")
	cmd.Env = daemonEnviron(t)
	cmd.Stdin = strings.NewReader(input)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || (err == nil) != wantSuccess {
		t.Fatalf("gonn motd set: %v\n%s", err, output)
	}
	return string(output)
}
