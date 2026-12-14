package tests

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
	t.Parallel()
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

// A site.yaml key that a variable sets keeps the variable's value across a
// reload that changes site.yaml, and config set saves site.yaml without the
// variable's value (T-05 of the operator-interface epic). The precedence
// of every key is tested in internal/site.
func TestAVariableBeatsSiteYAMLAcrossReloadAndConfigSet(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	setDaemonEnv(t, "GONN_ARTICLES_MAX_BYTES", "200000")
	stop := startControlTestDaemon(t, binary, dir)
	defer stop()

	maxBytes := func(text string) string {
		for line := range strings.SplitSeq(text, "\n") {
			if value, ok := strings.CutPrefix(strings.TrimSpace(line), "max-bytes: "); ok {
				return value
			}
		}
		return ""
	}
	siteYAML := func() string {
		data, err := os.ReadFile(filepath.Join(dir, site.File))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := maxBytes(controlTestCommand(t, binary, dir, true, "config", "show")); got != "200000" {
		t.Fatalf("at start config show has max-bytes %q; want the variable's 200000", got)
	}

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Articles.MaxBytes = 300000 })
	controlTestCommand(t, binary, dir, true, "reload")
	if got := maxBytes(controlTestCommand(t, binary, dir, true, "config", "show")); got != "200000" {
		t.Errorf("after a reload with max-bytes 300000 in site.yaml, config show has %q; want the variable's 200000", got)
	}

	controlTestCommand(t, binary, dir, true, "config", "set", "articles.crosspost-limit", "7")
	if file := siteYAML(); maxBytes(file) != "300000" || !strings.Contains(file, "crosspost-limit: 7") {
		t.Errorf("config set of another key saved\n%s\nwant max-bytes 300000, as site.yaml had it, and crosspost-limit 7", file)
	}

	out := controlTestCommand(t, binary, dir, true, "config", "set", "articles.max-bytes", "400000")
	if !strings.Contains(out, "GONN_ARTICLES_MAX_BYTES") {
		t.Errorf("config set of a key the variable sets printed %q; want it to name the variable", out)
	}
	if got := maxBytes(siteYAML()); got != "400000" {
		t.Errorf("config set articles.max-bytes 400000 saved %q", got)
	}
	if got := maxBytes(controlTestCommand(t, binary, dir, true, "config", "show")); got != "200000" {
		t.Errorf("after config set, config show has max-bytes %q; want the variable's 200000", got)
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

// The daemon logs the source of every effective setting at start and
// after a reload, and config show --sources gives each value with its
// source (T-07 of the operator-interface epic). One setting comes from
// each source: a flag, a variable, site.yaml at its default value, and
// the default. The source of every key is tested in internal/site.
func TestTheSourceOfEachSettingIsLoggedAndShown(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Articles.CrosspostLimit = 5; cfg.MailComplaintsTo = "" })
	setDaemonEnv(t, "GONN_ARTICLES_MAX_BYTES", "200000")
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "")
	log := &daemonLog{}
	process, stopped := startLoggedControlTestProcess(t, binary, dir, io.MultiWriter(os.Stderr, log), "--sync.interval", "5s")
	defer func() {
		_ = process.Signal(syscall.SIGTERM)
		<-stopped
	}()

	type shown struct{ value, source string }
	sources := func() map[string]shown {
		got := map[string]shown{}
		for line := range strings.Lines(controlTestCommand(t, binary, dir, true, "config", "show", "--sources")) {
			if fields := strings.Fields(line); len(fields) == 3 {
				got[fields[0]] = shown{fields[1], fields[2]}
			}
		}
		return got
	}
	check := func(when string, line string, show map[string]shown, want map[string]shown) {
		t.Helper()
		for key, want := range want {
			if !strings.Contains(line+" ", " "+key+"="+want.source+" ") {
				t.Errorf("%s: settings sources line %q lacks %s=%s", when, line, key, want.source)
			}
			if got := show[key]; got != want {
				t.Errorf("%s: config show --sources has %s %+v; want %+v", when, key, got, want)
			}
		}
	}

	lines := waitLogLines(t, log, "INFO settings sources")
	if len(lines) != 1 {
		t.Fatalf("at start: settings sources lines %q; want one", lines)
	}
	if runtime := matchingLines(log, "INFO runtime settings"); len(runtime) != 1 || !strings.Contains(runtime[0], " sync-interval=5s ") {
		t.Errorf("runtime settings lines %q; want one with sync-interval=5s, as before", runtime)
	}
	check("at start", lines[0], sources(), map[string]shown{
		"sync.interval":            {"5s", "flag"},
		"articles.max-bytes":       {"200000", "env"},
		"articles.crosspost-limit": {"5", "site.yaml"},
		"sync.bytes":               {"67108864", "default"},
		"mail-complaints-to":       {`""`, "default"},
	})
	if show := controlTestCommand(t, binary, dir, true, "config", "show"); strings.Contains(show, "site.yaml") || !strings.Contains(show, "max-bytes: 200000") {
		t.Errorf("plain config show changed:\n%s", show)
	}

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.MailComplaintsTo = "abuse@example.net"; cfg.Articles.MaxBytes = 300000 })
	controlTestCommand(t, binary, dir, true, "reload")
	deadline := time.Now().Add(daemonWait(5 * time.Second))
	for lines = matchingLines(log, "INFO settings sources"); len(lines) < 2 && time.Now().Before(deadline); lines = matchingLines(log, "INFO settings sources") {
		time.Sleep(10 * time.Millisecond)
	}
	if len(lines) != 2 {
		t.Fatalf("after reload: settings sources lines %q; want a second one", lines)
	}
	check("after reload", lines[1], sources(), map[string]shown{
		"sync.interval":            {"5s", "flag"},
		"articles.max-bytes":       {"200000", "env"},
		"articles.crosspost-limit": {"5", "site.yaml"},
		"sync.bytes":               {"67108864", "default"},
		"mail-complaints-to":       {"abuse@example.net", "site.yaml"},
	})
}

// reload applies a reloadable change silently, keeps the running value of
// a restart-only setting that site.yaml changes and names it in its output
// and in one log line, and does not name one a variable gives (T-08 of the
// operator-interface epic). config show and --sources still give the value
// in use.
func TestReloadNamesTheRestartOnlySettingsItKeeps(t *testing.T) {
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	t.Setenv("GONN_SYNC_INTERVAL", "")
	os.Unsetenv("GONN_SYNC_INTERVAL")
	t.Setenv("GONN_SYNC_BYTES", "32MiB")
	log := &daemonLog{}
	process, stopped := startLoggedControlTestProcess(t, binary, dir, io.MultiWriter(os.Stderr, log))
	defer func() {
		_ = process.Signal(syscall.SIGTERM)
		<-stopped
	}()
	const reloaded = "reloaded site configuration\n"

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.MailComplaintsTo = "abuse@example.net" })
	if out := controlTestCommand(t, binary, dir, true, "reload"); out != reloaded {
		t.Errorf("reload of a reloadable change printed %q; want %q", out, reloaded)
	}
	if show := controlTestCommand(t, binary, dir, true, "config", "show"); !strings.Contains(show, "abuse@example.net") {
		t.Errorf("after reload, config show lacks the new mail-complaints-to:\n%s", show)
	}

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Sync.Bytes = "16MiB" })
	if out := controlTestCommand(t, binary, dir, true, "reload"); out != reloaded {
		t.Errorf("reload of sync.bytes, which GONN_SYNC_BYTES gives, printed %q; want %q", out, reloaded)
	}

	editSiteConfig(t, dir, func(cfg *site.Config) { cfg.Sync.Interval = "3s" })
	out := controlTestCommand(t, binary, dir, true, "reload")
	if !strings.HasPrefix(out, reloaded) || !strings.Contains(out, "sync.interval") || strings.Contains(out, "sync.bytes") {
		t.Errorf("reload of sync.interval printed %q; want it to name sync.interval only", out)
	}
	lines := waitLogLines(t, log, "reload kept restart-only settings")
	if len(lines) != 1 || !strings.Contains(lines[0], "WARN ") || !strings.Contains(lines[0], "sync.interval") || strings.Contains(lines[0], "sync.bytes") {
		t.Errorf("kept-settings log lines %q; want one warning naming sync.interval only", lines)
	}
	if show := controlTestCommand(t, binary, dir, true, "config", "show"); strings.Contains(show, "interval: 3s") || !strings.Contains(show, "bytes: 32MiB") {
		t.Errorf("after reload, config show claims a value not in use:\n%s", show)
	}
	if sources := controlTestCommand(t, binary, dir, true, "config", "show", "--sources"); !strings.Contains(sources, "sync.interval") ||
		strings.Contains(sources, "3s") {
		t.Errorf("after reload, config show --sources claims the kept value is in use:\n%s", sources)
	}
	if file, err := os.ReadFile(filepath.Join(dir, site.File)); err != nil || !strings.Contains(string(file), "interval: 3s") {
		t.Errorf("site.yaml lost the operator's sync.interval: %v\n%s", err, file)
	}
}
