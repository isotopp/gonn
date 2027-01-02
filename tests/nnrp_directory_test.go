package tests

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
)

// The reader files on a running daemon with paths.nnrp outside the site
// directory (T-01 of the reader-interface epic, US-01): the commands create
// the missing directory and write there, reload and the mode check read
// there, files of the same names in the site directory are ignored, and
// another path waits for a restart.
func TestNNRPDirectoryElsewhere(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	elsewhere := t.TempDir()
	setPath := func(path string) {
		t.Helper()
		cfg, err := site.Read(siteDir)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Paths.NNRP = path
		if err := sitefile.ReplaceYAML(filepath.Join(siteDir, site.File), cfg); err != nil {
			t.Fatal(err)
		}
	}
	command := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, true, args...)
	}
	reloadFails := func(reason string) {
		t.Helper()
		if output := controlTestCommand(t, binary, siteDir, false, "reload"); !strings.Contains(output, reason) {
			t.Fatalf("reload: %s; want %q", output, reason)
		}
	}
	show := func(motd, moderators, readers string) {
		t.Helper()
		for _, want := range [][2]string{{"motd", motd}, {"moderators", moderators}} {
			if got := command(want[0], "show"); got != want[1] {
				t.Fatalf("%s show = %q; want %q", want[0], got, want[1])
			}
		}
		if got := command("reader", "list"); got != readers {
			t.Fatalf("reader list = %q; want %q", got, readers)
		}
	}

	// Any of these would stop the start if gonn read it.
	for _, name := range []string{"readers.yaml", "motd.txt", "moderators"} {
		for _, dir := range []string{siteDir, filepath.Join(siteDir, "nnrp")} {
			writeFile(t, filepath.Join(dir, name), "invalid\a\n")
		}
	}
	dir := filepath.Join(elsewhere, "nnrp")
	setPath(dir)
	stop := startControlTestDaemon(t, binary, siteDir)
	defer func() { stop() }()
	show("no message of the day is set\n", "no moderators list is set\n", "")
	command("motd", "clear")
	command("moderators", "clear")

	input := filepath.Join(elsewhere, "input")
	writeFile(t, input, "Welcome.\n")
	command("motd", "set", "--file", input)
	command("reader", "add", "alice", "--groups", "local.*", "--password-file", input)
	if info, err := os.Stat(dir); err != nil || info.Mode() != fs.ModeDir|0o700 {
		t.Fatalf("%s: %v, %v; want a directory of mode 0700", dir, info, err)
	}
	readers := filepath.Join(dir, "readers.yaml")
	for _, path := range []string{readers, filepath.Join(dir, "motd.txt")} {
		if info, err := os.Stat(path); err != nil || info.Mode() != 0o600 {
			t.Fatalf("%s: %v, %v; want a file of mode 0600", path, info, err)
		}
	}

	const list = "*:%s@moderators.example.com\n"
	writeFile(t, filepath.Join(dir, "moderators"), list)
	command("reload")
	show("Welcome.\n", list, "alice\tenabled\tlocal.*\n")
	chmod(t, readers, 0o644)
	reloadFails(readers + " must be a private regular file")
	chmod(t, readers, 0o600)

	moved := filepath.Join(elsewhere, "moved")
	setPath(moved)
	reloadFails("changes to site data paths require a daemon restart")
	command("motd", "clear")
	stop()
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	stop = startControlTestDaemon(t, binary, siteDir)
	show("no message of the day is set\n", list, "alice\tenabled\tlocal.*\n")
}
