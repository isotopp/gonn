package tests

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
)

// controlTestBase is where test sites go: $TMPDIR when the control socket
// path under it stays short enough for a Unix socket (about 104 bytes),
// otherwise /tmp. On Linux, /tmp is often tmpfs, where each site's
// preallocated 1.25 GiB of buffers take memory; set TMPDIR to a directory on
// disk there.
func controlTestBase() string {
	const socketPath = "/gonn-control-0123456789/run/control.sock"
	if base := os.Getenv("TMPDIR"); base != "" && len(strings.TrimRight(base, "/"))+len(socketPath) <= 100 {
		return base
	}
	return "/tmp"
}

func shortControlTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(controlTestBase(), "gonn-control-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// testBinary is the gonn binary the daemon tests run. It is built once per
// test process, in a directory TestMain removes.
var testBinary struct {
	once sync.Once
	dir  string
	path string
	err  error
}

func TestMain(m *testing.M) {
	code := m.Run()
	for _, dir := range []string{testBinary.dir, faultsBinary.dir, templateSite.dir} {
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
	}
	os.Exit(code)
}

// moduleRoot returns the directory of the module's go.mod, where the build
// of ./cmd/gonn runs.
func moduleRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == os.DevNull {
		return "", errors.New("go env GOMOD: not inside a module")
	}
	return filepath.Dir(gomod), nil
}

// dependOnSources stats the files the daemon is built from. Go reuses a
// test's earlier pass unless its code or a file it looked at has changed, and
// it does not see what the build below reads: without this, a pass would
// outlive a change to the daemon.
func dependOnSources(root string) error {
	for _, name := range []string{"go.mod", "vendor/modules.txt", "web/embed.go"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			return err
		}
	}
	for _, dir := range []string{"cmd", "docs", "internal", "web/dist", "web/start"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, _ os.DirEntry, err error) error {
			if err == nil {
				_, err = os.Stat(path)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// buildGonn builds ./cmd/gonn into dir with the build tags. The daemon is
// race-built if GONN_TEST_DAEMON_RACE is set: such daemons are several times
// slower (daemonWait stretches every wait on them), so this is opt-in for
// checking the streaming paths. It syncs to disk only if the tests do.
func buildGonn(dir string, tags ...string) (string, error) {
	root, err := moduleRoot()
	if err != nil {
		return "", err
	}
	if err := dependOnSources(root); err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "gonn")
	if !disksync.Enabled {
		tags = append(tags, disksync.Tag)
	}
	args := []string{"build", "-o", binary, "-tags", strings.Join(tags, ",")}
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		args = append(args, "-race")
	}
	build := exec.Command("go", append(args, "./cmd/gonn")...)
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("%v\n%s", err, output)
	}
	return binary, nil
}

func buildControlTestBinary(t *testing.T) string {
	t.Helper()
	testBinary.once.Do(func() {
		testBinary.dir, testBinary.err = os.MkdirTemp("", "gonn-test-binary-")
		if testBinary.err != nil {
			return
		}
		testBinary.path, testBinary.err = buildGonn(testBinary.dir)
	})
	if testBinary.err != nil {
		t.Fatalf("build gonn: %v", testBinary.err)
	}
	return testBinary.path
}

func controlTestCommand(t *testing.T, binary, site string, wantSuccess bool, args ...string) string {
	t.Helper()
	// A command waits for the daemon and syncs to disk; the deadline only
	// guards against a hang.
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, append([]string{"--site", site}, args...)...)
	cmd.Env = daemonEnviron(t)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || (err == nil) != wantSuccess {
		t.Fatalf("gonn %v: %v\n%s", args, err, output)
	}
	return string(output)
}

func TestLocalControlStats(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	if err := os.Chmod(site, 0755); err != nil {
		t.Fatal(err)
	}
	initControlTestSite(t, binary, site)
	if err := os.WriteFile(filepath.Join(site, ".site.yaml.tmp-orphan"), []byte("invalid orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	info, err := os.Lstat(filepath.Join(site, "run", "control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("control socket mode = %v", info.Mode())
	}
	info, err = os.Stat(filepath.Join(site, "run"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("control socket directory is accessible to other users, mode = %v", info.Mode())
	}
	if status := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(status, "running") {
		t.Fatalf("expected running status, got %q", status)
	}
}

func TestLocalControlReload(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	config := filepath.Join(site, "site.yaml")
	original, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	updatedAddress := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(original), "127.0.0.1:0", updatedAddress, 1)
	if err := os.WriteFile(config, []byte(updated), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")
	if status := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(status, updatedAddress) {
		t.Fatalf("active config didn't reflect the valid reload: %q", status)
	}

	invalid := strings.Replace(updated, updatedAddress, "invalid-listen-address", 1)
	if err := os.WriteFile(config, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, false, "reload")
	if status := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(status, updatedAddress) {
		t.Fatalf("failed reload replaced the active config: %q", status)
	}
}

func TestLocalControlOperatorConfig(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	const updatedAddress = "127.0.0.1:0"
	controlTestCommand(t, binary, site, true, "config", "set", "nntp.implicit-tls", "")
	controlTestCommand(t, binary, site, true, "config", "set", "nntp.implicit-tls", updatedAddress)
	active := controlTestCommand(t, binary, site, true, "config", "show")
	if !strings.Contains(active, updatedAddress) {
		t.Fatalf("active config didn't reflect the operator update: %q", active)
	}
	config := filepath.Join(site, "site.yaml")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != active {
		t.Fatalf("operator update did not persist the active settings: %s", data)
	}

	controlTestCommand(t, binary, site, false, "config", "set", "nntp.implicit-tls", "invalid")
	after, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != active {
		t.Fatalf("invalid operator update changed persisted settings: %s", after)
	}
}

// config set changes one value in site.yaml and keeps the operator's
// comments before, beside and after it, and everywhere else (US-04).
func TestLocalControlConfigSetKeepsComments(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	config := filepath.Join(site, "site.yaml")
	original, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	commented := "# Operator notes for this site.\n\n" + string(original)
	for _, edit := range [][2]string{
		{"path-identity: gonn\n", "path-identity: gonn # the Path name\n"},
		{"metrics:\n  enabled: false\n", "# Metrics for the dashboard.\nmetrics:\n  # Before the setting.\n  enabled: false # beside the setting\n  # After the setting.\n"},
	} {
		if !strings.Contains(commented, edit[0]) {
			t.Fatalf("site.yaml lacks %q:\n%s", edit[0], commented)
		}
		commented = strings.Replace(commented, edit[0], edit[1], 1)
	}
	commented += "# The end of the file.\n"
	if err := os.WriteFile(config, []byte(commented), 0600); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	defer stop()

	controlTestCommand(t, binary, site, true, "config", "set", "metrics.enabled", "true")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(commented, "  enabled: false # beside the setting\n", "  enabled: true # beside the setting\n", 1)
	if string(data) != want {
		t.Fatalf("config set rewrote site.yaml as\n%s\nwant\n%s", data, want)
	}
}

// The site.yaml that init writes shows the settings it leaves out as
// commented-out defaults; config set of one of them keeps the others
// (T-06 of the operator-interface epic).
func TestConfigSetKeepsTheCommentedDefaultsOfInit(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	dir := shortControlTestDir(t)
	controlTestCommand(t, binary, dir, true, "init")
	config := filepath.Join(dir, site.File)
	cfg, err := site.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.NNTP.Implicit, cfg.NNTP.StartTLS = "127.0.0.1:0", "127.0.0.1:0"
	if err := sitefile.UpdateYAML(config, cfg); err != nil {
		t.Fatal(err)
	}
	commentLines := func() []string {
		t.Helper()
		data, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		var comments []string
		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				comments = append(comments, line)
			}
		}
		return comments
	}
	before := commentLines()
	for _, want := range []string{`# mail-complaints-to: ""`, `  # token-file: ""`, "# login:", "#   window: 10m"} {
		if !slices.Contains(before, want) {
			t.Fatalf("init wrote no %q in site.yaml; comments:\n%s", want, strings.Join(before, "\n"))
		}
	}
	stop := startControlTestDaemon(t, binary, dir)
	defer stop()

	controlTestCommand(t, binary, dir, true, "config", "set", "mail-complaints-to", "abuse@example.net")
	if after := commentLines(); !slices.Equal(after, before) {
		t.Errorf("config set changed the comments of site.yaml to\n%s\nwant\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
	saved, err := site.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.MailComplaintsTo != "abuse@example.net" {
		t.Errorf("config set saved mail-complaints-to %q; want abuse@example.net", saved.MailComplaintsTo)
	}
}

func startControlTestDaemon(t *testing.T, binary, site string) func() {
	t.Helper()
	process, stopped := startControlTestProcess(t, binary, site)
	return func() { stopControlTestProcess(t, process, stopped) }
}

func stopControlTestProcess(t *testing.T, process *os.Process, stopped <-chan error) {
	_ = process.Signal(syscall.SIGTERM)
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("stop gonn: %v", err)
		}
	case <-time.After(daemonGuard()):
		_ = process.Kill()
		<-stopped
		t.Error("daemon did not stop")
	}
}

func startControlTestProcess(t *testing.T, binary, site string) (*os.Process, <-chan error) {
	t.Helper()
	return startLoggedControlTestProcess(t, binary, site, os.Stderr)
}

// startLoggedControlTestProcess starts the daemon, with serve flags, and
// its log written to stderr.
func startLoggedControlTestProcess(t *testing.T, binary, site string, stderr io.Writer, flags ...string) (*os.Process, <-chan error) {
	t.Helper()
	cmd := exec.Command(binary, append([]string{"--site", site, "serve"}, flags...)...)
	cmd.Env = daemonEnviron(t)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	exited := make(chan struct{})
	go func() {
		err := cmd.Wait()
		close(exited)
		stopped <- err
	}()
	// A test that fails before it stops its daemon would leave the daemon
	// running after the test binary exits, so the end of the test stops
	// any daemon still running. It stops it as a caller would, so that a
	// caller's own stop that runs after this cleanup (one registered
	// before a restart) still reads a clean exit from stopped.
	t.Cleanup(func() {
		select {
		case <-exited:
			return
		default:
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(daemonGuard()):
			_ = cmd.Process.Kill()
			<-exited
		}
	})
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line
	}()
	select {
	case line := <-ready:
		if line != "gonn ready\n" {
			_ = cmd.Process.Kill()
			err := <-stopped
			t.Fatalf("expected readiness, got %q (daemon exit %v)", line, err)
		}
	case <-time.After(daemonGuard()):
		_ = cmd.Process.Kill()
		<-stopped
		t.Fatal("daemon did not become ready")
	}
	return cmd.Process, stopped
}

// daemonEnv holds the environment each test gives the gonn processes it
// starts, on top of the test process's own. It replaces t.Setenv, which
// changes the environment of every test running at the time and so cannot
// be used in a parallel test.
var daemonEnv struct {
	sync.Mutex
	byTest map[testing.TB][]string
}

// setDaemonEnv sets an environment variable for the daemons and commands
// that t starts through controlTestCommand and startLoggedControlTestProcess
// from now on, restarts included. Like t.Setenv, it lasts until t ends; a
// later value of the same name wins. It does not reach t's subtests.
func setDaemonEnv(t testing.TB, name, value string) {
	t.Helper()
	daemonEnv.Lock()
	defer daemonEnv.Unlock()
	if daemonEnv.byTest == nil {
		daemonEnv.byTest = make(map[testing.TB][]string)
	}
	if _, ok := daemonEnv.byTest[t]; !ok {
		t.Cleanup(func() {
			daemonEnv.Lock()
			defer daemonEnv.Unlock()
			delete(daemonEnv.byTest, t)
		})
	}
	daemonEnv.byTest[t] = append(daemonEnv.byTest[t], name+"="+value)
}

// daemonEnviron returns the environment for a gonn process that t starts:
// nil, which exec.Cmd reads as the test process's own, when t set nothing
// with setDaemonEnv. exec.Cmd keeps the last of repeated names.
func daemonEnviron(t testing.TB) []string {
	daemonEnv.Lock()
	defer daemonEnv.Unlock()
	env := daemonEnv.byTest[t]
	if len(env) == 0 {
		return nil
	}
	return append(os.Environ(), env...)
}

// initControlTestSite makes site a new site, as gonn init does, with both
// NNTP listeners on port 0. It has no groups junk and spam: most tests need none, and
// their buffers would take 320 MiB for each site where files cannot be cloned.
func initControlTestSite(t *testing.T, binary, site string) {
	t.Helper()
	if !cloneTemplateSite(t, binary, site) {
		controlTestCommand(t, binary, site, true, "init")
	}
	removeOwnGroups(t, site)
	configureEphemeralTransit(t, site)
}

// removeOwnGroups makes a new site one from before gonn had the groups junk and spam.
func removeOwnGroups(t *testing.T, siteDir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(siteDir, "storage", "junk.cycbuff")); os.IsNotExist(err) {
		return // The load tests also measure a gonn that has no junk.
	}
	for _, name := range []string{"storage/junk.cycbuff", "storage/spam.cycbuff", "storage.yaml"} {
		if err := os.Remove(filepath.Join(siteDir, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Articles.Junk = false
	if err := sitefile.ReplaceYAML(sitefile.Path(siteDir, site.File), cfg); err != nil {
		t.Fatal(err)
	}
}

func configureEphemeralTransit(t *testing.T, siteDir string) {
	t.Helper()
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.NNTP.Implicit = "127.0.0.1:0"
	cfg.NNTP.StartTLS = "127.0.0.1:0"
	saveSite(t, siteDir, cfg)
}

// saveSite writes site.yaml. If the file has no articles.junk, it gets none: a
// gonn from before that key, which the load tests can measure, would refuse it.
func saveSite(t *testing.T, siteDir string, cfg site.Config) {
	t.Helper()
	path := sitefile.Path(siteDir, site.File)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := sitefile.ReplaceYAML(path, cfg); err != nil {
		t.Fatal(err)
	}
	key := regexp.MustCompile(`(?m)^  junk: (true|false)\n`)
	if key.Match(before) {
		return
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, key.ReplaceAll(after, nil), 0600); err != nil {
		t.Fatal(err)
	}
}

// statsListeners returns the listener addresses from stats output, without
// the counters that follow them and change as the daemon runs.
func statsListeners(stats string) string {
	listeners, _, _ := strings.Cut(stats, "uptime: ")
	return listeners
}
