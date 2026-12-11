package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/spool"

	"gonn/internal/site"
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
	t.Setenv(site.StorageMetricsIntervalEnv, "50ms")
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
	t.Setenv(site.StorageMetricsIntervalEnv, "50ms")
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

// TestStatsGroupCycbuffsByMetabuf files 31 articles into the ring, so it
// wraps and loses articles 0 to 17 (see
// TestMetabufWritesMembersInTurnsOfOneCapacity). Expiry clears them and
// raises the horizon to article 17. Article i is posted i minutes after a
// base time, so the posting times tell the articles apart. Large holds 18
// to 22 and 30 and is current, small holds 26 to 29, and medium, retired
// and marked for automatic removal, holds 23 to 25. The default cycbuff is
// retired and empty, so it is ready for removal.
func TestStatsGroupCycbuffsByMetabuf(t *testing.T) {
	t.Setenv(site.StorageMetricsIntervalEnv, "50ms")
	f := newRingFixture(t)
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	posted := func(i int) time.Time { return base.Add(time.Duration(i) * time.Minute) }
	file := func(first, last int) {
		for i := first; i <= last; i++ {
			f.date = posted(i)
			f.file(i, i)
		}
	}
	file(0, 29)
	horizon := f.historyID(17)
	file(30, 30)
	controlTestCommand(t, f.binary, f.site, true, "operator", "expire")
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "medium")
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "remove", "--automatic", "medium")
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "default")

	db := f.openMetadata()
	horizonArticle, err := db.Lookup(t.Context(), ringID(17))
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	stats := waitStatsLine(t, f.binary, f.site, "storage metabuf ring articles", "13")
	for name, want := range map[string]string{
		"storage metabuf ring members":            "small, large, medium",
		"storage metabuf ring oldest posted":      posted(18).Format(time.RFC3339),
		"storage metabuf ring newest posted":      posted(30).Format(time.RFC3339),
		"storage metabuf ring current member":     "large",
		"storage metabuf ring horizon":            fmt.Sprint(horizon),
		"storage metabuf ring horizon arrived":    horizonArticle.ArrivedAt.Format(time.RFC3339),
		"storage metabuf default members":         "default",
		"storage metabuf default articles":        "0",
		"storage metabuf default oldest posted":   "none",
		"storage metabuf default newest posted":   "none",
		"storage metabuf default current member":  "none",
		"storage metabuf default horizon":         "0",
		"storage metabuf default horizon arrived": "none",

		"storage small articles":            "4",
		"storage small current":             "no",
		"storage small auto-remove":         "no",
		"storage small ready for removal":   "no",
		"storage large articles":            "6",
		"storage large current":             "yes",
		"storage large ready for removal":   "no",
		"storage medium state":              "retired",
		"storage medium articles":           "3",
		"storage medium current":            "no",
		"storage medium auto-remove":        "yes",
		"storage medium ready for removal":  "no",
		"storage default state":             "retired",
		"storage default current":           "no",
		"storage default auto-remove":       "no",
		"storage default ready for removal": "yes",
	} {
		if got := statsLine(t, stats, name); got != want {
			t.Errorf("%s = %q; want %q", name, got, want)
		}
	}
	if got, want := statsLine(t, stats, "storage metabuf ring oldest arrived"), statsLine(t, stats, "storage large oldest arrived"); got != want {
		t.Errorf("ring oldest arrived = %s; want large's %s", got, want)
	}

	// Each metabuf comes before its members, in configuration order.
	var last int
	for _, name := range []string{"storage metabuf default articles", "storage default state",
		"storage metabuf ring articles", "storage small state", "storage large state", "storage medium state"} {
		at := strings.Index(stats, "\n"+name+": ")
		if at < last {
			t.Errorf("%q is out of order:\n%s", name, stats)
		}
		last = at
	}
}
