package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/spool"
)

// statsLine returns the value of one "name: value" line of gonn stats.
func statsLine(t *testing.T, stats, name string) string {
	t.Helper()
	for line := range strings.SplitSeq(stats, "\n") {
		if value, ok := strings.CutPrefix(line, name+": "); ok {
			return value
		}
	}
	t.Fatalf("stats lack %q:\n%s", name, stats)
	return ""
}

// waitStatsLine polls gonn stats until the named line has the wanted value,
// and returns the stats that showed it.
func waitStatsLine(t *testing.T, binary, site, name, want string) string {
	t.Helper()
	deadline := time.Now().Add(daemonWait(5 * time.Second))
	for {
		stats := controlTestCommand(t, binary, site, true, "stats")
		if statsLine(t, stats, name) == want {
			return stats
		}
		if time.Now().After(deadline) {
			t.Fatalf("stats %q never became %q:\n%s", name, want, stats)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestStatsDescribeEmptyAndRetiredCycbuffs(t *testing.T) {
	t.Setenv(storageMetricsIntervalEnv, "50ms")
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "spare", "--size", "64KiB")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "retire", "spare")

	stats := waitStatsLine(t, binary, site, "storage spare articles", "0")
	for name, want := range map[string]string{
		"storage spare state":          "retired",
		"storage spare capacity bytes": "65536",
		"storage spare fill":           "0.0%",
		"storage spare oldest arrived": "none",
		"storage spare oldest posted":  "none",
		"storage spare newest arrived": "none",
		"storage spare newest posted":  "none",
		"storage default state":        "active",
		"storage default articles":     "0",
	} {
		if got := statsLine(t, stats, name); got != want {
			t.Errorf("%s = %q; want %q", name, got, want)
		}
	}
}

// TestStatsCountReferencesAndSkipOverwrittenOldest files five articles of
// about 3.6 KB and a cancel into a cycbuff with a 16 KiB data area. The
// first article is overwritten but stays referenced until the wrap sweep,
// which runs only after ten seconds. The cancelled article stays referenced
// until expiry.
func TestStatsCountReferencesAndSkipOverwrittenOldest(t *testing.T) {
	t.Setenv(storageMetricsIntervalEnv, "50ms")
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defaultPath := filepath.Join(site, "storage", "default.cycbuff")
	if err := os.Remove(defaultPath); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(defaultPath, 28<<10); err != nil {
		t.Fatal(err)
	}
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()

	start := time.Now().UTC().Truncate(time.Second)
	posted := func(i int) time.Time { return start.Add(time.Duration(i-10) * time.Minute) }
	id := func(i int) string { return fmt.Sprintf("<metrics-%d@example.net>", i) }
	file := func(i int) {
		t.Helper()
		offerArticle(t, conn, reader, id(i), ihaveArticle(id(i), "local.carried", posted(i), "", strings.Repeat("x", 3300)+"\r\n"), 235)
	}
	for i := range 3 {
		file(i)
	}
	const cancel = "<metrics-cancel@example.net>"
	offerArticle(t, conn, reader, cancel, ihaveArticle(cancel, "local.carried", posted(3), "Control: cancel "+id(2)+"\r\n", "withdraw\r\n"), 235)
	for i := 4; i < 6; i++ {
		file(i)
	}

	// Five articles and the cancel are referenced, including the overwritten
	// first article and the withdrawn third.
	stats := waitStatsLine(t, binary, site, "storage default articles", "6")
	if got := statsLine(t, stats, "storage default fill"); got != "100.0%" {
		t.Errorf("fill of a wrapped buffer = %q", got)
	}
	if got, want := statsLine(t, stats, "storage default oldest posted"), posted(1).Format(time.RFC3339); got != want {
		t.Errorf("oldest posted = %s; want %s, the first article still in the spool", got, want)
	}
	if got, want := statsLine(t, stats, "storage default newest posted"), posted(5).Format(time.RFC3339); got != want {
		t.Errorf("newest posted = %s; want %s", got, want)
	}
	for _, name := range []string{"storage default oldest arrived", "storage default newest arrived"} {
		arrived, err := time.Parse(time.RFC3339, statsLine(t, stats, name))
		if err != nil || arrived.Before(start) || arrived.After(time.Now().Add(time.Second)) || arrived.Location() != time.UTC {
			t.Errorf("%s = %v (%v); want a UTC time since %s", name, arrived, err, start)
		}
	}
}
