package management

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/peers"
)

// The history has rates for each minute. One without a value is not counted as a
// minute in which nothing came.
func TestTheArticlesOfADay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 12, 0, 40, 0, time.UTC)
	query := dayQuery(now)
	if !query.From.Equal(time.Date(2026, 12, 29, 12, 1, 0, 0, time.UTC)) || !query.To.Equal(now) || query.Step != time.Minute {
		t.Errorf("asked for %s to %s in steps of %s", query.From, query.To, query.Step)
	}
	answer := metrichistory.Answer{Step: time.Minute}
	for _, rates := range [][]float64{{2, 0.5, 1.0 / 60}, {1000, 0, 10}, {1.0 / 60, 0, 0}, {0, 0, 0}, {}} {
		var line metrichistory.Line
		for i, rate := range rates {
			line.Points = append(line.Points, metrichistory.Point{Time: query.From.Add(time.Duration(i) * time.Hour), Value: rate})
		}
		answer.Lines = append(answer.Lines, line)
	}
	if got, want := articlesOf(answer), (ArticlesOfDay{Minutes: 3, Accepted: 151, AcceptedBytes: 60600, Refused: 1}); got != want {
		t.Errorf("%+v; want %+v", got, want)
	}
	if got := articlesOf(metrichistory.Answer{Lines: make([]metrichistory.Line, len(query.Series))}); got != (ArticlesOfDay{}) {
		t.Errorf("without a value: %+v", got)
	}
}

// A wrong name would only be a series without values, and the page would show zeros.
func TestTheHistoryHasTheArticlesOfTheDay(t *testing.T) {
	t.Parallel()
	kept := map[string]metrichistory.Kind{}
	for _, reading := range historyReadings(goldenCountersFixture(), nil, false) {
		kept[reading.Name] = reading.Kind
	}
	for _, name := range dayQuery(time.Now()).Series {
		if kept[name] != metrichistory.Rate {
			t.Errorf("%s is a %q in the history", name, kept[name])
		}
	}
}

// The tests of the web admin app use this answer. See internal/adminapi/examples_test.go.
func TestTheExampleOfTheOverview(t *testing.T) {
	t.Parallel()
	in, out := &peers.Inbound{Username: "a-login"}, &peers.Outbound{Address: "address.example:563", Username: "a-login"}
	of := map[string]counters.Peer{
		"both.example":   {Waiting: 12, Connections: 2},
		"broken.example": {Waiting: 3, WaitingErr: errors.New("/var/queue")},
		"down.example":   {Waiting: 20000},
	}
	overview := Overview{
		Articles: &ArticlesOfDay{Minutes: 1438, Accepted: 1204332, AcceptedBytes: 4831838208, Refused: 80211, Rejected: 512},
		Peers: peersOverview([]peers.Peer{
			{Name: "both.example", Inbound: in, Outbound: out},
			{Name: "broken.example", Outbound: out, OutboundPaused: true},
			{Name: "down.example", Outbound: out},
			{Name: "neither.example"},
			{Name: "sender.example", Inbound: in, InboundPaused: true},
		}, func(name string) counters.Peer { return of[name] }),
	}
	answer, err := json.Marshal(overview)
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile(filepath.Join("..", "adminapi", "examples", "overview.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := errors.Join(json.Unmarshal(answer, &got), json.Unmarshal(example, &want)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the answer is not the example:\n%s", answer)
	}
	if empty, _ := json.Marshal(Overview{Peers: peersOverview(nil, nil)}); string(empty) != `{"articles":null,"peers":[]}` {
		t.Errorf("without a peer and a history: %s", empty)
	}
}
