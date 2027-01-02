package management

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/peers"
)

// numbered is a history in which each series has a value of its own at each time that is
// asked for: its place in readings, and a thousand. It keeps what was asked for.
type numbered struct {
	readings []metrichistory.Reading
	asked    []metrichistory.Query
}

// numberOf is the value of the series at a place.
func numberOf(place int) float64 { return float64(1000 + place) }

func (n *numbered) read(_ context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
	n.asked = append(n.asked, q)
	answer := metrichistory.Answer{Step: q.Step}
	for _, name := range q.Series {
		line := metrichistory.Line{Series: metrichistory.Series{Name: name}}
		if at := slices.IndexFunc(n.readings, func(r metrichistory.Reading) bool { return r.Name == name }); at >= 0 {
			line.Kind, line.Peer = n.readings[at].Kind, n.readings[at].Peer
			for time := q.From.Truncate(q.Step); !time.After(q.To); time = time.Add(q.Step) {
				line.Points = append(line.Points, metrichistory.Point{Time: time, Value: numberOf(at)})
			}
		}
		answer.Lines = append(answer.Lines, line)
	}
	return answer, nil
}

// twoPeers are peers with distinct numbers.
func twoPeers() ([]peers.Peer, map[string]counters.Peer) {
	in, out := &peers.Inbound{Username: "a-login"}, &peers.Outbound{Address: "address.example:563", Username: "a-login"}
	return []peers.Peer{
		{Name: "alpha.example", Inbound: in, Outbound: out},
		{Name: "beta.example", Inbound: in, Outbound: out, InboundPaused: true},
	}, map[string]counters.Peer{
		"alpha.example": {Name: "alpha.example", Waiting: 7001, Connections: 7002},
		"beta.example":  {Name: "beta.example", Waiting: 7003, Connections: 7004},
	}
}

var number = regexp.MustCompile(`[0-9.e+-]+`)

// Neither the name of another peer nor one of its numbers is in the answer, and no number
// of the site but those that are meant.
func TestAPeerSeesNothingOfAnother(t *testing.T) {
	t.Parallel()
	entries, live := twoPeers()
	snapshot, search := goldenCountersFixture(), rebuildFixture()
	snapshot.Peers = []counters.Peer{live["alpha.example"], live["beta.example"]}
	readings := historyReadings(snapshot, &search, true)
	siteSeries := []string{
		`gonn_articles_total{decision="accepted"}`, `gonn_articles_total{decision="refused"}`, `gonn_articles_total{decision="rejected"}`,
		`gonn_articles_total{decision="deferred"}`, "gonn_accepted_bytes_total", `gonn_transit_reply_duration_seconds{command="check"}`,
		`gonn_transit_reply_duration_seconds{command="takethis"}`, `gonn_transit_reply_duration_seconds{command="ihave"}`,
	}
	now := time.Date(2026, 12, 30, 12, 0, 40, 0, time.UTC)
	for i, peer := range entries {
		other := entries[1-i].Name
		history := &numbered{readings: readings}
		view := peerStatistics(t.Context(), peer, "hour", now, func(name string) counters.Peer { return live[name] }, history.read)
		body, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), other) || strings.Contains(string(body), peer.Name) {
			t.Errorf("the answer to %s has a name: %s", peer.Name, body)
		}
		found := map[float64]bool{}
		for _, text := range number.FindAllString(string(body), -1) {
			value, _ := strconv.ParseFloat(text, 64)
			found[value] = true
		}
		own := 0
		for at, reading := range readings {
			want := reading.Peer == peer.Name || slices.Contains(siteSeries, reading.Name)
			if reading.Peer == peer.Name && (strings.HasPrefix(reading.Name, "gonn_outbound_not_queued") || strings.HasPrefix(reading.Name, "gonn_outbound_dropped")) {
				want = false // These are for the operator of this site.
			}
			if want {
				own++
			}
			if found[numberOf(at)] != want {
				t.Errorf("%s sees %s: %v, want %v", peer.Name, reading.Name, !want, want)
			}
		}
		if own != 8+len(siteSeries) {
			t.Errorf("%s sees %d series", peer.Name, own)
		}
		for _, value := range []int64{live[peer.Name].Waiting, int64(live[peer.Name].Connections)} {
			if !found[float64(value)] {
				t.Errorf("%s does not see its own %d", peer.Name, value)
			}
		}
		for _, value := range []int64{live[other].Waiting, int64(live[other].Connections)} {
			if found[float64(value)] {
				t.Errorf("%s sees %d of the other", peer.Name, value)
			}
		}
		for _, asked := range history.asked {
			for _, name := range asked.Series {
				if strings.Contains(name, other) {
					t.Errorf("for %s, gonn asks for %s", peer.Name, name)
				}
			}
		}
	}
}

// If the history had a series under a wrong peer, its values would stay out.
func TestValuesOfAnotherPeerAreLeftOut(t *testing.T) {
	t.Parallel()
	entries, live := twoPeers()
	read := func(_ context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
		answer := metrichistory.Answer{Step: q.Step}
		for _, name := range q.Series {
			answer.Lines = append(answer.Lines, metrichistory.Line{
				Series: metrichistory.Series{Name: name, Peer: "beta.example"}, Points: []metrichistory.Point{{Time: q.To, Value: 1234}}})
		}
		return answer, nil
	}
	body, err := json.Marshal(peerStatistics(t.Context(), entries[0], "day", time.Now(), func(name string) counters.Peer { return live[name] }, read))
	if err != nil || strings.Contains(string(body), "1234") {
		t.Errorf("%s, %v", body, err)
	}
}

// The first value stands for the beginning of the period, and the last one for now.
func TestThePeriodsOfTheStatistics(t *testing.T) {
	t.Parallel()
	entries, live := twoPeers()
	snapshot := goldenCountersFixture()
	now := time.Date(2026, 12, 30, 12, 0, 40, 0, time.UTC)
	for period, want := range map[string]struct {
		length time.Duration
		values int
	}{
		"hour": {time.Hour, 61}, "day": {24 * time.Hour, 289}, "week": {7 * 24 * time.Hour, 169}, "quarter": {90 * 24 * time.Hour, 91},
	} {
		history := &numbered{readings: historyReadings(snapshot, nil, false)}
		view := peerStatistics(t.Context(), entries[0], period, now, func(name string) counters.Peer { return live[name] }, history.read)
		values := view.Site.Accepted.Values
		if view.Period != period || len(values) != want.values || values[0] != values[len(values)-1] ||
			view.From != now.Add(-want.length).Unix()/view.Step*view.Step || view.To != now.Unix() || view.Site.Accepted.Now == nil {
			t.Errorf("%s: %d values from %d to %d, step %d", period, len(values), view.From, view.To, view.Step)
		}
	}
}

// The tests of the peers' app use this answer. It has a gap, a time without a present
// value, and series without values.
func TestTheExampleOfTheStatistics(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 12, 0, 40, 0, time.UTC)
	entries, live := twoPeers()
	read := func(_ context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
		answer := metrichistory.Answer{Step: q.Step, Lines: make([]metrichistory.Line, len(q.Series))}
		for i, name := range q.Series {
			line := &answer.Lines[i]
			line.Name = name
			if strings.HasPrefix(name, "gonn_outbound") {
				line.Peer = entries[0].Name
			}
			if strings.Contains(name, `command="ihave"`) {
				continue
			}
			for minute := range 61 {
				if at := now.Truncate(time.Minute).Add(-time.Duration(minute) * time.Minute); !at.Before(q.From.Truncate(q.Step)) && (minute < 20 || minute >= 25) {
					line.Points = append(line.Points, metrichistory.Point{Time: at, Value: float64((i+1)*(minute%4+1)) / 8})
				}
			}
			slices.Reverse(line.Points)
		}
		return answer, nil
	}
	unread := live["alpha.example"]
	unread.WaitingErr = errors.New("open /srv/news/storage/queues/alpha.example: permission denied")
	for name, view := range map[string]PeerStatisticsView{
		"peer-statistics.json": peerStatistics(t.Context(), entries[0], "hour", now, func(name string) counters.Peer { return live[name] }, read),
		"peer-statistics-young.json": peerStatistics(t.Context(), peers.Peer{Name: "alpha.example", Outbound: entries[0].Outbound, OutboundPaused: true}, "hour", now,
			func(string) counters.Peer { return unread }, func(context.Context, metrichistory.Query) (metrichistory.Answer, error) {
				return metrichistory.Answer{}, metrichistory.ErrUnavailable
			}),
		"peer-statistics-sender.json": peerStatistics(t.Context(), peers.Peer{Name: "alpha.example", Inbound: entries[0].Inbound}, "hour", now, nil, read),
	} {
		got, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("testdata", name)
		if *update {
			if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		example, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var is, want any
		if err := errors.Join(json.Unmarshal(got, &is), json.Unmarshal(example, &want)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(is, want) {
			t.Errorf("the answer is not %s:\n%s", path, got)
		}
	}
}
