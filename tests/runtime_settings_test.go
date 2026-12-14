package tests

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"gonn/internal/site"
)

// A runtime setting comes from its serve flag, else its variable, else
// site.yaml (T-04 of the operator-interface epic). The daemon logs the
// effective value in its runtime-settings line; an invalid flag stops it,
// naming the flag. The precedence of every setting is tested in
// internal/site.
func TestRuntimeSettingFlagBeatsVariableBeatsSiteYAML(t *testing.T) {
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Sync.Interval = "3s" })

	for _, start := range []struct {
		name  string
		env   []string
		flags []string
		want  string
	}{
		{"site.yaml", nil, nil, "sync-interval=3s"},
		{"variable", []string{"GONN_SYNC_INTERVAL=4s"}, nil, "sync-interval=4s"},
		{"flag", []string{"GONN_SYNC_INTERVAL=4s"}, []string{"--sync.interval", "5s"}, "sync-interval=5s"},
	} {
		if line := runtimeSettingsLine(t, binary, dir, start.env, start.flags...); !strings.Contains(line, " "+start.want+" ") {
			t.Errorf("from %s: runtime settings %q; want %s", start.name, line, start.want)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), daemonWait(5*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--site", dir, "serve", "--sync.interval", "soon")
	cmd.Env = runtimeSettingsEnv(nil)
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), `--sync.interval must be a positive duration such as 1s, not "soon"`) {
		t.Fatalf("serve --sync.interval soon: %v\n%s; want it refused, naming the flag", err, output)
	}
}

// runtimeSettingsEnv is the test's environment without GONN_SYNC_INTERVAL,
// plus env.
func runtimeSettingsEnv(env []string) []string {
	var kept []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GONN_SYNC_INTERVAL=") {
			kept = append(kept, entry)
		}
	}
	return append(kept, env...)
}

// runtimeSettingsLine starts gonn serve with env and flags, returns its
// runtime-settings log line, and stops it.
func runtimeSettingsLine(t *testing.T, binary, dir string, env []string, flags ...string) string {
	t.Helper()
	cmd := exec.Command(binary, append([]string{"--site", dir, "serve"}, flags...)...)
	cmd.Env = runtimeSettingsEnv(env)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	found := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stderr)
		line := ""
		for scanner.Scan() {
			if line == "" && strings.Contains(scanner.Text(), "INFO runtime settings") {
				line = scanner.Text()
				found <- line
			}
		}
		if line == "" {
			found <- ""
		}
	}()
	var line string
	select {
	case line = <-found:
	case <-time.After(daemonWait(5 * time.Second)):
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()
	return line
}
