package tests

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// goldenOutput compares got with testdata/name, or rewrites the file with
// -update. The files were written by the binary before the stats and peer
// commands carried structured data, so they pin the text form.
func goldenOutput(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("gonn output differs from %s:\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

// volatileStats names the stats lines whose values change from run to run:
// listener ports, the uptime, latencies, sync counts and times, and the
// reference count, which the counting pass fills in later.
var volatileStats = regexp.MustCompile(`(?m)^((?:transit|reader) (?:implicit TLS|STARTTLS)|management HTTPS|metrics HTTP|uptime|.* p50|.* p99|.* syncs|.* sync time|sync rounds|filing busy|filing batches|filing batch items|storage .*articles): .*$`)

// maskStats replaces the values of the volatile stats lines with "*".
func maskStats(stats string) string {
	return volatileStats.ReplaceAllString(stats, "$1: *")
}

// outputSite is a running site with an inbound peer, an outbound peer
// whose feed is paused, and a peer with both directions.
func outputSite(t *testing.T) (binary, site string) {
	t.Helper()
	binary = buildControlTestBinary(t)
	site = shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"peer", "inbound", "set", "up", "up-login"},
		{"peer", "outbound", "set", "down", "news.example.org:563", "down-login"},
		{"peer", "inbound", "set", "both", "both-in"},
		{"peer", "outbound", "set", "both", "news.example.net:563", "both-out"},
	} {
		controlTestCommand(t, binary, site, true, append(args, "--password-file", secret)...)
	}
	controlTestCommand(t, binary, site, true, "peer", "pause", "both", "inbound")
	return binary, site
}

// The text form of the commands with JSON output is the same as before
// they had it (US-09).
func TestTextOutputIsUnchanged(t *testing.T) {
	binary, site := outputSite(t)
	goldenOutput(t, "peer-list.txt", controlTestCommand(t, binary, site, true, "peer", "list"))
	goldenOutput(t, "peer-status-both.txt", controlTestCommand(t, binary, site, true, "peer", "status", "both"))
	goldenOutput(t, "peer-status-up.txt", controlTestCommand(t, binary, site, true, "peer", "status", "up"))
	stats := controlTestCommand(t, binary, site, true, "stats")
	if !strings.HasPrefix(stats, "gonn is running\n") {
		t.Fatalf("stats = %q", stats)
	}
	goldenOutput(t, "stats.txt", maskStats(stats))
}
