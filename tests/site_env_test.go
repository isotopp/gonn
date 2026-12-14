package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The site directory comes from --site, else GONN_SITE, else the current
// directory (US-05 of the operator interface).

// siteEnvCommand runs gonn in dir with GONN_SITE set to siteEnv, or unset
// when siteEnv is empty, and returns its combined output.
func siteEnvCommand(t *testing.T, binary, dir, siteEnv string, wantSuccess bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GONN_SITE=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	if siteEnv != "" {
		cmd.Env = append(cmd.Env, "GONN_SITE="+siteEnv)
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || (err == nil) != wantSuccess {
		t.Fatalf("GONN_SITE=%q gonn %v in %s: %v\n%s", siteEnv, args, dir, err, output)
	}
	return string(output)
}

// GONN_SITE alone selects the site for init and for a control command run
// from another directory, and --site beats it.
func TestGONNSiteSelectsTheSite(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	elsewhere := t.TempDir()

	siteEnvCommand(t, binary, elsewhere, site, true, "init")
	if _, err := os.Stat(filepath.Join(site, "site.yaml")); err != nil {
		t.Fatalf("init with GONN_SITE did not create the site there: %v", err)
	}
	configureEphemeralTransit(t, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	if out := siteEnvCommand(t, binary, elsewhere, site, true, "stats"); !strings.Contains(out, "uptime: ") {
		t.Fatalf("stats with GONN_SITE = %q", out)
	}
	wrong := t.TempDir()
	if out := siteEnvCommand(t, binary, elsewhere, wrong, true, "--site", site, "stats"); !strings.Contains(out, "uptime: ") {
		t.Fatalf("stats with --site over GONN_SITE = %q", out)
	}
}

// A command that cannot find the running site names the directory it
// tried and where that came from.
func TestMissingSiteNamesDirectoryAndSource(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wrong := t.TempDir()
	flagged := t.TempDir()
	for _, tc := range []struct {
		name, siteEnv string
		args          []string
		want          string
	}{
		{"default", "", []string{"stats"}, "find the running site in " + cwd + " (the default)"},
		{"GONN_SITE", wrong, []string{"stats"}, "find the running site in " + wrong + " (from GONN_SITE)"},
		{"--site", wrong, []string{"--site", flagged, "stats"}, "find the running site in " + flagged + " (from --site)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := siteEnvCommand(t, binary, cwd, tc.siteEnv, false, tc.args...)
			if !strings.Contains(out, tc.want) {
				t.Fatalf("error = %q, want it to contain %q", out, tc.want)
			}
		})
	}
}
