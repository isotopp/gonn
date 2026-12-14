package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManageCarriedGroups(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)

	func() {
		stop := startControlTestDaemon(t, binary, site)
		defer stop()
		if list := controlTestCommand(t, binary, site, true, "operator", "group", "list"); list != "" {
			t.Fatalf("new site had carried groups: %q", list)
		}
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.test")
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.admin", "--moderated")
		controlTestCommand(t, binary, site, true, "operator", "group", "moderate", "local.admin", "false")
		controlTestCommand(t, binary, site, true, "operator", "group", "add", "comp.lang.ruby", "--moderated")
		controlTestCommand(t, binary, site, false, "operator", "group", "add", "comp..invalid")
		controlTestCommand(t, binary, site, false, "operator", "group", "add", "comp.test", "--moderated")
		controlTestCommand(t, binary, site, true, "operator", "group", "remove", "comp.test")
	}()

	if err := os.WriteFile(filepath.Join(site, ".groups.yaml.tmp-orphan"), []byte("groups: invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	want := "comp.lang.ruby\tmoderated\nlocal.admin\tunmoderated\n"
	if list := controlTestCommand(t, binary, site, true, "operator", "group", "list"); list != want {
		t.Fatalf("group list after restart = %q, want %q", list, want)
	}
	if output := controlTestCommand(t, binary, site, false, "operator", "group", "remove", "comp.test"); !strings.Contains(output, "not carried") {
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
	want := "local.admin\tmoderated\n"
	if list := controlTestCommand(t, binary, site, true, "operator", "group", "list"); list != want {
		t.Fatalf("group list after reload = %q, want %q", list, want)
	}

	invalid := valid + "  - name: local.admin\n    moderated: false\n"
	if err := os.WriteFile(config, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, false, "reload")
	if list := controlTestCommand(t, binary, site, true, "operator", "group", "list"); list != want {
		t.Fatalf("group list after rejected reload = %q, want %q", list, want)
	}
}
