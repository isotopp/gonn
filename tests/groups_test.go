package tests

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// An old command path still changes the running site, and says on
// standard error, apart from its output, where the command moved (US-06).
func TestOldCommandPathStillWorks(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, binary, "--site", site, "operator", "group", "add", "local.old", "--moderated")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("gonn operator group add: %v\n%s%s", err, stdout.String(), stderr.String())
	}
	want := "gonn: gonn operator group add is deprecated and goes in the next release; use gonn group add\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
	if list := controlTestCommand(t, binary, site, true, "group", "list"); list != "local.old\tmoderated (wrapped)\n" {
		t.Errorf("group list = %q after the old path added local.old", list)
	}
}

func TestManageCarriedGroups(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)

	func() {
		stop := startControlTestDaemon(t, binary, site)
		defer stop()
		if list := controlTestCommand(t, binary, site, true, "group", "list"); list != "" {
			t.Fatalf("new site had carried groups: %q", list)
		}
		controlTestCommand(t, binary, site, true, "group", "add", "comp.test")
		controlTestCommand(t, binary, site, true, "group", "add", "local.admin", "--moderated")
		controlTestCommand(t, binary, site, true, "group", "moderate", "local.admin", "false")
		controlTestCommand(t, binary, site, true, "group", "add", "comp.lang.ruby", "--moderated")
		controlTestCommand(t, binary, site, false, "group", "add", "comp..invalid")
		controlTestCommand(t, binary, site, false, "group", "add", "comp.test", "--moderated")
		controlTestCommand(t, binary, site, true, "group", "remove", "comp.test")
	}()

	if err := os.WriteFile(filepath.Join(site, ".groups.yaml.tmp-orphan"), []byte("groups: invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	want := "comp.lang.ruby\tmoderated (wrapped)\nlocal.admin\tunmoderated\n"
	if list := controlTestCommand(t, binary, site, true, "group", "list"); list != want {
		t.Fatalf("group list after restart = %q, want %q", list, want)
	}
	if output := controlTestCommand(t, binary, site, false, "group", "remove", "comp.test"); !strings.Contains(output, "not carried") {
		t.Fatalf("expected an error for a missing group, got %q", output)
	}
}

func TestReloadCarriedGroups(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	config := filepath.Join(site, "groups.yaml")
	valid := "groups:\n  - name: local.admin\n    moderated: true\n"
	if err := os.WriteFile(config, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")
	want := "local.admin\tmoderated (wrapped)\n"
	if list := controlTestCommand(t, binary, site, true, "group", "list"); list != want {
		t.Fatalf("group list after reload = %q, want %q", list, want)
	}

	invalid := valid + "  - name: local.admin\n    moderated: false\n"
	if err := os.WriteFile(config, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, false, "reload")
	if list := controlTestCommand(t, binary, site, true, "group", "list"); list != want {
		t.Fatalf("group list after rejected reload = %q, want %q", list, want)
	}
}
