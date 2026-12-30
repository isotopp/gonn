package management

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// The tests of the web admin app use this file, as those of internal/adminapi/examples.
// It has the answer of GET /stats, and the names of all series that the history keeps for
// the same site: a chart of a series that is not there would only be empty. Run this test
// with -update after a change.
func TestTheExampleForTheMetricsPages(t *testing.T) {
	c, search := goldenCountersFixture(), rebuildFixture()
	c.Started = time.Date(2026, time.December, 27, 10, 0, 0, 0, time.UTC)
	c.Peers[1].WaitingErr = nil
	var example struct {
		Stats  Counters `json:"stats"`
		Series []string `json:"series"`
	}
	example.Stats = countersOf(c, c.Started.Add(76*time.Hour))
	for _, reading := range historyReadings(c, &search, true) {
		example.Series = append(example.Series, reading.Name)
	}
	got, err := json.MarshalIndent(example, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	const path = "../adminapi/examples/metrics.json"
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs; run the test with -update. The code makes:\n%s", path, got)
	}
}
