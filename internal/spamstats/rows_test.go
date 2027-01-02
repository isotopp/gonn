package spamstats

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamhits"
)

func TestRows(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var hits []spamhits.Hit
	add := func(before time.Duration, n int, hit metadata.SpamHit) {
		for range n {
			at = at.Add(-before)
			hit.ID, hit.At = int64(-len(hits)), at
			hits = append(hits, spamhits.Hit{SpamHit: hit})
		}
	}
	rows := func() string {
		var out []string
		for _, row := range Rows(hits) {
			out = append(out, fmt.Sprintf("%s%s%s %d", row[0].Check, row[0].Rule, row[0].Key, len(row)))
		}
		hits = nil
		return strings.Join(out, ", ")
	}
	body := metadata.SpamHit{Check: "body", Key: "k", Peer: "a"}
	other := metadata.SpamHit{Check: "body", Key: "l", Peer: "a"}
	many := metadata.SpamHit{Check: "crosspost", Peer: "a"}
	manyOfB := metadata.SpamHit{Check: "crosspost", Peer: "b"}
	casino := metadata.SpamHit{Check: "rule", Rule: "casino", Peer: "a"}
	poker := metadata.SpamHit{Check: "rule", Rule: "poker", Peer: "a"}

	add(time.Minute, 2, body)
	add(time.Minute, 1, other)
	body.Peer = "b" // A flood can come from several peers.
	add(2*time.Hour-time.Minute, 1, body)
	add(2*time.Hour+time.Minute, 2, body) // An earlier flood, and one before that.
	if got, want := rows(), "bodyk 3, bodyl 1, bodyk 1, bodyk 1"; got != want {
		t.Errorf("by a key: %s; want %s", got, want)
	}
	add(time.Minute, 20, many)
	if got := rows(); strings.Count(got, "crosspost 1") != 20 {
		t.Errorf("20 hits without a key are no flood: %s", got)
	}
	add(3*time.Minute, 21, many)
	if got := rows(); got != "crosspost 21" {
		t.Errorf("21 hits within an hour: %s", got)
	}
	add(4*time.Minute, 30, many)
	if got := rows(); strings.Count(got, "crosspost 1") != 30 {
		t.Errorf("30 hits, but never 21 within an hour: %s", got)
	}
	for range 15 {
		add(time.Second, 1, many)
		add(time.Second, 1, manyOfB)
	}
	if got := rows(); strings.Count(got, "crosspost 1") != 30 {
		t.Errorf("15 hits from each of two peers: %s", got)
	}
	for range 21 {
		add(time.Second, 1, casino)
		add(time.Second, 1, poker)
	}
	if got := rows(); got != "rulecasino 21, rulepoker 21" {
		t.Errorf("two rules: %s", got)
	}
}
