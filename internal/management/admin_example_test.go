package management

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/peers"
)

// The tests of the web admin app use this file, as those of internal/adminapi/examples.
// It has the reply of gonn stats, of which GET /stats leaves out the legacy peers, and the names of all series that the history keeps for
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
	checkGeneratedExample(t, "../adminapi/examples/metrics.json", example)
}

// The reply of gonn peer list, with each kind of peer. The tests of internal/adminapi
// make the answers for the app from it. No password or verifier of a peer is in it.
func TestTheExampleOfThePeers(t *testing.T) {
	const secret, verifier = "fixture-secret", "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	subscription := func(allowed, requested string) peers.Subscription {
		effective, err := peers.CompileEffectiveSubscription(allowed, requested)
		if err != nil {
			t.Fatal(err)
		}
		return peers.Subscription{Allowed: allowed, Requested: requested, Effective: effective}
	}
	source := func(text string) peers.LegacySource {
		source, err := peers.ParseLegacySource(text)
		if err != nil {
			t.Fatal(err)
		}
		return source
	}
	registry, err := peers.NewRegistry([]peers.Peer{
		{
			Name: "both.example", OutboundPaused: true, PathIdentities: []string{"news.both.example", "old.both.example"},
			Inbound: &peers.Inbound{Username: "both-in", Verifier: verifier},
			Outbound: &peers.Outbound{Address: "news.both.example:119", Username: "our-login", Password: secret, QueueWindow: 48 * time.Hour,
				TLSMode: peers.OutboundStartTLS, TLSCA: "peers/both-ca.pem", TLSName: "feed.both.example", Connections: 8},
			ManagementUsers: []peers.ManagementUser{{Username: "zoe", Verifier: verifier}, {Username: "<b>anna</b>", Verifier: verifier}},
			Subscription:    subscription("*,!alt.binaries.*", "comp.*,sci.*"),
		},
		{Name: "down.example", Outbound: &peers.Outbound{Address: "192.0.2.9:563", Username: "gonn", Password: secret}, Subscription: subscription("*", "*")},
		{Name: "idle.example"},
		{Name: "in.example", InboundPaused: true, Inbound: &peers.Inbound{Username: "in-login", Verifier: verifier}},
		{Name: "inn.example", Legacy: &peers.Legacy{From: []peers.LegacySource{source("news.inn.example"), source("192.0.2.0/28")},
			Outbound: &peers.LegacyOutbound{Host: "news.inn.example"}}, Subscription: subscription("*", "comp.*")},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := checkGeneratedExample(t, "../adminapi/examples/peer-list.json", ListPeers(registry))
	for _, hidden := range []string{secret, "argon2", "erifier"} {
		if strings.Contains(text, hidden) {
			t.Errorf("the list has %q", hidden)
		}
	}
}

// checkGeneratedExample compares an example with a value, or writes it with -update. It
// returns the JSON of the value.
func checkGeneratedExample(t *testing.T, path string, value any) string {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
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
	return string(got)
}
