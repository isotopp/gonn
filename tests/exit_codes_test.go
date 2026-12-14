package tests

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// gonn exits 2 for a usage error, 1 for an operation the daemon refuses
// and 3 for a site whose daemon is not running (US-07 of the operator
// interface).
func TestExitCodesAgainstTheDaemon(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)

	if code, out := exitCodeOf(t, binary, site, "stats", "--bogus"); code != 2 || !strings.Contains(out, "unknown flag: --bogus") {
		t.Errorf("unknown flag: exit %d, output %q", code, out)
	}
	if code, out := exitCodeOf(t, binary, site, "group", "remove", "no.such.group"); code != 1 || !strings.Contains(out, `group "no.such.group" is not carried`) {
		t.Errorf("refused operation: exit %d, output %q", code, out)
	}
	if code, out := exitCodeOf(t, binary, site, "stats"); code != 0 || !strings.Contains(out, "uptime: ") {
		t.Errorf("stats: exit %d, output %q", code, out)
	}

	stop()
	if code, out := exitCodeOf(t, binary, site, "stats"); code != 3 || !strings.Contains(out, "the running site in ") {
		t.Errorf("stopped site: exit %d, output %q", code, out)
	}
}

// exitCodeOf runs gonn on site and returns its exit code and combined
// output.
func exitCodeOf(t *testing.T, binary, site string, args ...string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, append([]string{"--site", site}, args...)...).CombinedOutput()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		t.Fatalf("gonn %v did not finish: %s", args, output)
	case err == nil:
		return 0, string(output)
	case !errors.As(err, &exit):
		t.Fatalf("gonn %v: %v", args, err)
	}
	return exit.ExitCode(), string(output)
}
