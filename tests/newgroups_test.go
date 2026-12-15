package tests

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// NEWGROUPS and LIST ACTIVE.TIMES (RFC 3977 sections 7.3 and 7.6.4; T-06
// of the protocol-conformance epic, US-02) on a running daemon: a group
// added after a cut-off shows in NEWGROUPS, one added before does not,
// and LIST ACTIVE.TIMES gives both their times. The times stay across a
// restart.
func TestNewgroupsAndActiveTimes(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.command("reader", "add", "reader-fixture", "--groups", "local.*,!local.hidden", "--password-file", secret)
	s.command("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	s.command("config", "set", "reader.enabled", "true")

	before := timed(func() { s.command("group", "add", "local.before") })
	// NEWGROUPS counts in whole seconds: the cut-off is the first one
	// after local.before was added.
	cutoff := before.to.Truncate(time.Second).Add(time.Second)
	time.Sleep(time.Until(cutoff))
	after := timed(func() {
		s.command("group", "add", "local.after")
		s.command("group", "add", "local.hidden")
	})

	gmt := "NEWGROUPS " + cutoff.UTC().Format("20060102 150405") + " GMT"
	local := "NEWGROUPS " + cutoff.Local().Format("060102 150405")
	check := func() {
		t.Helper()
		conn, read := connectReaderFixture(t, s.site, transitTestAddress(t, s.command("stats"), "reader implicit TLS"), false)
		defer conn.Close()
		readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
		checkBrowseLines(t, conn, read, gmt, "231", "local.after 0 1 y")
		checkBrowseLines(t, conn, read, local, "231", "local.after 0 1 y")
		times := activeTimes(t, conn, read)
		for group, when := range map[string]window{"local.before": before, "local.after": after} {
			got, found := times[group]
			if !found || got.creator != "operator" || got.seconds < when.from.Unix() || got.seconds > when.to.Unix() {
				t.Errorf("LIST ACTIVE.TIMES %s = %+v, %v; want operator at a second in [%v, %v]",
					group, got, found, when.from, when.to)
			}
		}
		if _, found := times["local.hidden"]; found {
			t.Errorf("LIST ACTIVE.TIMES shows a group the reader may not see: %v", times)
		}
	}
	check()
	s.stopDaemon()
	s.start()
	check()
}

// activeTime is one line of LIST ACTIVE.TIMES.
type activeTime struct {
	seconds int64
	creator string
}

// activeTimes reads LIST ACTIVE.TIMES by group, checking that each line
// has three fields separated by single spaces.
func activeTimes(t *testing.T, conn net.Conn, read *bufio.Reader) map[string]activeTime {
	t.Helper()
	times := map[string]activeTime{}
	for _, line := range browseLines(t, conn, read, "LIST ACTIVE.TIMES", "215") {
		fields := strings.Split(line, " ")
		if len(fields) != 3 {
			t.Fatalf("LIST ACTIVE.TIMES line %q does not have three fields", line)
		}
		seconds, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			t.Fatalf("LIST ACTIVE.TIMES line %q: %v", line, err)
		}
		times[fields[0]] = activeTime{seconds, fields[2]}
	}
	return times
}
