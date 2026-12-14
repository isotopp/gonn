package management

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/counters"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with the file testdata/name, or rewrites the file
// with -update. The files were written by the code before the stats
// command carried structured data, so they pin its text output.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("text differs from %s:\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

// goldenCountersFixture has every kind of counters line: percentiles with
// and without observations, a failed admission, a peer whose waiting
// count could not be read and durations that round.
func goldenCountersFixture() counters.Snapshot {
	c := admissionFixture()
	c.Started = time.Now().Add(-(time.Hour + 2*time.Minute + 3*time.Second + 400*time.Millisecond))
	c.Accepted, c.AcceptedBytes, c.Refused, c.Rejected, c.Deferred = 12, 34567, 3, 2, 1
	c.Filings.Busy = 3*time.Millisecond + 456*time.Microsecond
	c.Peers[0].Accepted, c.Peers[0].Refused, c.Peers[0].Deferred, c.Peers[0].Waiting = 7, 1, 2, 5
	stuck := counters.Peer{Name: "stuck.example", WaitingErr: errors.New("open queue:\nlocked")}
	stuck.RoundTrips[counters.CommandIHAVE] = observed(2 * time.Second)
	c.Peers = append(c.Peers, stuck)
	return c
}

func TestCountersTextMatchesTheGoldenCopy(t *testing.T) {
	golden(t, "counters.txt", countersText(goldenCountersFixture()))
}
