package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
)

// Copies of the daemon test helpers in tests/, for the test that stays in
// cmd/gonn because it drives the daemon in process
// (certificate_test.go). Keep them in step with tests/control_test.go and
// tests/transit_test.go.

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

func buildControlTestBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "gonn")
	args := []string{"build", "-o", binary}
	// Race-built daemons are too slow for the fixed client deadlines in
	// several tests, so this is opt-in for checking the streaming paths.
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		args = append(args, "-race")
	}
	// The daemon syncs to disk only if the tests do.
	if !disksync.Enabled {
		args = append(args, "-tags", disksync.Tag)
	}
	if output, err := exec.Command("go", append(args, ".")...).CombinedOutput(); err != nil {
		t.Fatalf("build gonn: %v\n%s", err, output)
	}
	return binary
}

func controlTestCommand(t *testing.T, binary, site string, wantSuccess bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, append([]string{"--site", site}, args...)...).CombinedOutput()
	if ctx.Err() != nil || (err == nil) != wantSuccess {
		t.Fatalf("gonn %v: %v\n%s", args, err, output)
	}
	return string(output)
}

func initControlTestSite(t *testing.T, binary, site string) {
	t.Helper()
	controlTestCommand(t, binary, site, true, "init")
	configureEphemeralTransit(t, site)
}

func configureEphemeralTransit(t *testing.T, siteDir string) {
	t.Helper()
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.NNTP.Implicit = "127.0.0.1:0"
	cfg.NNTP.StartTLS = "127.0.0.1:0"
	if err := sitefile.ReplaceYAML(sitefile.Path(siteDir, site.File), cfg); err != nil {
		t.Fatal(err)
	}
}

// daemonWait stretches a wait on a test daemon when it is race-built, since
// the race detector slows it several times over.
func daemonWait(d time.Duration) time.Duration {
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		return 6 * d
	}
	return d
}

func transitTestAddress(t *testing.T, status, label string) string {
	t.Helper()
	for line := range strings.SplitSeq(status, "\n") {
		if address, found := strings.CutPrefix(line, label+": "); found {
			if _, port, err := net.SplitHostPort(address); err == nil && port != "0" {
				return address
			}
		}
	}
	t.Fatalf("no bound %q address in %q", label, status)
	return ""
}

func dialTransitTest(t *testing.T, address string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(daemonWait(5 * time.Second))); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	return conn
}
