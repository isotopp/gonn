package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/spamstats"
)

// The answer of GET /spam for full access, with a flood of a peer and one of a reader.
func exampleSpamStatus(t *testing.T) spamStatus {
	t.Helper()
	settings := spamfilter.DefaultSettings()
	settings.Sender = spamfilter.Drop
	settings.Host = spamfilter.Off
	settings.BinaryGroups = "local.files.*"
	recent := map[spamfilter.Check]spamstats.Recent{
		spamfilter.Crosspost: {Day: 3, Week: 41},
		spamfilter.Body:      {Day: 120, Week: 310},
		spamfilter.Sender:    {Day: 95, Week: 95, DroppedDay: 90, DroppedWeek: 90},
	}
	status := spamStatus{
		RuleHits: spamstats.Recent{Day: 1, Week: 7, DroppedWeek: 6}, ExemptModerated: true, BinaryGroups: settings.BinaryGroups,
		Rules: spamRuleTotals{Total: 3, Over: 1, MostHits: []string{"casino", "alice-bot", "old"}},
		Peers: []peerSpam{{"upstream.example", 101, 90}, {"both.example", 12, 0}, {"quiet.example", 0, 0}},
	}
	for _, check := range settings.Checks() {
		status.Checks = append(status.Checks, checkStatus{check, recent[check.Check]})
	}
	status.WithoutCopies = &uncopiedDrop{Check: spamfilter.Sender, Reason: "article storage has no metabuf spam with an active buffer"}
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 30, hour, minute, 0, 0, time.UTC) }
	status.Floods = floodsOf([]spamstats.Flood{
		{Check: spamfilter.Sender, Source: spamhits.Source{Peer: "upstream.example"}, First: at(13, 41), Last: at(14, 5), Articles: 95, Dropped: 90, DropsNow: true, Limit: 20},
		{Check: spamfilter.Body, Source: spamhits.Source{Account: "alice"}, First: at(14, 1), Last: at(14, 4), Articles: 6, Limit: 5},
	})
	return status
}

func TestTheExampleOfTheSpamFilter(t *testing.T) {
	t.Parallel()
	checkWebExample(t, "spam.json", exampleSpamStatus(t))
}

func TestTextOfSpamStatus(t *testing.T) {
	t.Parallel()
	status := exampleSpamStatus(t)
	status.Floods.Running = 23
	const want = `CHECK      MODE    LAST DAY         LAST WEEK        LIMITS
crosspost  report  3                41               spam.crosspost-limit 14
binary     report  0                0                none
body       report  120              310              spam.body-limit 5, spam.body-followup-limit 10
sender     drop    95 (90 dropped)  95 (90 dropped)  spam.sender-limit 20
host       off     0                0                spam.host-limit 20
hits of your rules: 1 in the last day, 7 (6 dropped) in the last week
rules past their last day: 1
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name, and local.files.*
flood since DATE: check sender, from peer upstream.example, 95 articles, 90 dropped
flood since DATE: check body, from account alice, 6 articles, 0 dropped
21 more floods
warning: gonn keeps no copies of dropped articles: article storage has no metabuf spam with an active buffer; use gonn spam mode sender drop, which makes the buffer
`
	got := status.Text()
	for _, flood := range status.Floods.Largest {
		got = strings.Replace(got, flood.First.Local().Format(time.DateTime), "DATE", 1)
	}
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A flood is in the status from its beginning until it was quiet for its time.
func TestAFloodComesAndGoes(t *testing.T) {
	t.Parallel()
	stats, at := spamstats.New(), time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	running := func(at time.Time) string {
		text, err := json.Marshal(floodsOf(stats.Floods(at)))
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	const none = `{"running":0,"largest":[]}`
	if got := running(at); got != none {
		t.Errorf("before: %s", got)
	}
	stats.Add(spamhits.Article{At: at, Source: spamhits.Source{Peer: "a"}}, spamfilter.Verdict{Hits: []spamfilter.Hit{
		{Check: spamfilter.Body, Key: "k", Count: 6, Limit: 5, Action: spamfilter.Report}}})
	if got := running(at.Add(2 * time.Hour)); !strings.HasPrefix(got, `{"running":1,"largest":[{"check":"body","peer":"a"`) {
		t.Errorf("while it runs: %s", got)
	}
	if got := running(at.Add(2*time.Hour + time.Minute)); got != none {
		t.Errorf("after it: %s", got)
	}
}

func TestRulesOver(t *testing.T) {
	t.Parallel()
	rules, err := spamrules.Parse([]byte(`rules:
- {name: always, field: subject, pattern: one, action: drop}
- {name: today, field: subject, pattern: one, action: drop, until: 2026-12-30}
- {name: gone, field: subject, pattern: one, action: drop, until: 2026-12-29}
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := rulesOver(rules, time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)); got != 1 {
		t.Errorf("%d rules are over, want 1", got)
	}
}
