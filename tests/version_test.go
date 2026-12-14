package tests

import (
	"os/exec"
	"strings"
	"testing"
)

// gonn version prints the version the build was given, the commit and the
// Go version, without a site or a running daemon (US-06 of the operator
// interface).
func TestVersionWithAndWithoutLinkerValue(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(commandOutput(t, root, "git", "rev-parse", "HEAD"))
	goVersion := strings.TrimSpace(commandOutput(t, root, "go", "env", "GOVERSION"))

	stamped, err := buildGonn(t.TempDir(), "-ldflags", "-X main.version=v9.8.7-3-gabcdef0")
	if err != nil {
		t.Fatalf("build gonn with a version: %v", err)
	}
	for _, test := range []struct {
		name, binary, version string
	}{
		{"with linker value", stamped, "v9.8.7-3-gabcdef0"},
		{"without linker value", buildControlTestBinary(t), "devel"},
	} {
		t.Run(test.name, func(t *testing.T) {
			// From an empty directory, with GONN_SITE naming none: no site,
			// no daemon.
			out := siteEnvCommand(t, test.binary, t.TempDir(), "/nonexistent/site", true, "version")
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if len(lines) != 3 {
				t.Fatalf("version printed %d lines, want 3: %q", len(lines), out)
			}
			if want := "gonn " + test.version; lines[0] != want {
				t.Errorf("version line %q, want %q", lines[0], want)
			}
			if got := strings.TrimSuffix(lines[1], " (modified)"); got != "commit "+commit {
				t.Errorf("commit line %q, want commit %s", lines[1], commit)
			}
			if lines[2] != goVersion {
				t.Errorf("Go version line %q, want %q", lines[2], goVersion)
			}
		})
	}
}

func commandOutput(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	return string(out)
}
