package tests

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pipedCommand runs gonn with input piped to stdin and without a
// controlling terminal, as under cron or systemd.
func pipedCommand(t *testing.T, binary, site, input string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonWait(10*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, append([]string{"--site", site}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	output, err := cmd.CombinedOutput()
	if err != nil || ctx.Err() != nil {
		t.Fatalf("gonn %v: %v\n%s", args, err, output)
	}
	return string(output)
}

// With standard input piped and no terminal, destructive commands go
// ahead without asking (US-08): a "n" on stdin is not an answer, and
// group apply, whose stdin is its batch, removes without asking.
func TestDestructiveCommandsGoAheadWithPipedInput(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	for _, name := range []string{"local.one", "local.two", "local.three"} {
		controlTestCommand(t, binary, site, true, "group", "add", name)
	}

	if out := pipedCommand(t, binary, site, "n\n", "group", "remove", "local.one"); out != "local.one\n" {
		t.Errorf("group remove printed %q", out)
	}
	if out := pipedCommand(t, binary, site, "remove local.two\n", "group", "apply"); !strings.Contains(out, "1 removed") {
		t.Errorf("group apply printed %q", out)
	}
	list := controlTestCommand(t, binary, site, true, "group", "list")
	if strings.Contains(list, "local.one") || strings.Contains(list, "local.two") || !strings.Contains(list, "local.three") {
		t.Errorf("group list after the removals:\n%s", list)
	}
}
