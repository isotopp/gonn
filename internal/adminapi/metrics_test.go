package adminapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gonn/internal/control"
	"gonn/internal/metrichistory"
)

const taken, waiting = `gonn_articles_total{decision="accepted"}`, `gonn_outbound_waiting{peer="news.example"}`

// The times in a bubble begin at midnight, 2000-01-01.
func TestTheHistoryHasItsLimits(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		var asked metrichistory.Query
		a.history = func(q metrichistory.Query) (metrichistory.Answer, error) {
			asked = q
			// As metrichistory does.
			unit := time.Minute
			if time.Since(q.From) > 48*time.Hour {
				unit = time.Hour
			}
			answer := metrichistory.Answer{Step: max((q.Step+unit-1)/unit, 1) * unit}
			for _, name := range q.Series {
				line := metrichistory.Line{Series: metrichistory.Series{Name: name, Kind: metrichistory.Rate}}
				for at := q.From.Truncate(answer.Step); !at.After(q.To); at = at.Add(answer.Step) {
					line.Points = append(line.Points, metrichistory.Point{Time: at, Value: 1.0 / 3})
				}
				answer.Lines = append(answer.Lines, line)
			}
			return answer, nil
		}
		time.Sleep(12*time.Hour + 34*time.Minute + 56*time.Second)
		cookie := a.session(a.identity("zoe"))
		now := time.Now().Unix()
		const day = 86400
		for _, c := range []struct {
			query string
			ago   int64
			step  int64
		}{
			{"from=-3600&step=60", 3600, 60},
			{"from=-3600", 3600, 60},
			{fmt.Sprintf("from=%d&step=60", now-3600), 3600, 60},
			{"from=-86400&step=300", day, 300},
			{"from=-86400&step=1", day, 60},
			{"from=-172800&step=60", 2 * day, 120},
			{"from=-604800&step=3600", 7 * day, 3600},
			// These would have more than 1,500 values.
			{"from=-7776000&step=3600", 90 * day, 7200},
			{"from=-7776000", 90 * day, 7200},
			// There is nothing older than 90 days.
			{"from=1", 90 * day, 7200},
			{"from=-9223372036854775808&step=9223372036854775807", 90 * day, 90 * day},
		} {
			var got struct {
				From, To, Step int64
				Series         []struct {
					Name, Kind string
					Values     []*float64
				}
			}
			body := a.expect(200, "", "GET", "metrics/history?series=x&"+c.query, "", cookie).body
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatalf("%s: %v", c.query, err)
			}
			values := got.Series[0].Values
			if got.Step != c.step || got.To != now || got.From != (now-c.ago)/c.step*c.step || asked.To.Unix() != now {
				t.Errorf("%s: from %d to %d, step %d", c.query, got.From-now, got.To-now, got.Step)
			}
			if len(values) > maxPoints || int64(len(values)) != got.To/c.step-got.From/c.step+1 || values[0] == nil || *values[len(values)-1] != 0.333333 {
				t.Errorf("%s: %d values", c.query, len(values))
			}
		}

		many := strings.Repeat("&series=x", maxSeries)
		a.expect(200, "", "GET", "metrics/history?from=-60"+many, "", cookie)
		for _, wrong := range []string{
			"", "?from=-60", "?series=x", "?series=x&from=0", "?series=x&from=yesterday", fmt.Sprintf("?series=x&from=%d", now+60),
			"?series=x&from=-60&step=0", "?series=x&from=-60&step=-5", "?from=-60&series=x" + many,
		} {
			a.expect(400, "bad_request", "GET", "metrics/history"+wrong, "", cookie)
		}

		a.history = nil
		a.expect(503, "no_history", "GET", "metrics/history?series=x&from=-60", "", cookie)
		a.history = func(metrichistory.Query) (metrichistory.Answer, error) {
			return metrichistory.Answer{}, errors.New("disk I/O error in /srv/news")
		}
		if got := a.expect(500, "internal", "GET", "metrics/history?series=x&from=-60", "", cookie); strings.Contains(got.body, "srv") {
			t.Errorf("the answer has the cause: %s", got.body)
		}
	})
}

// The example has a gap, a series without values, and one with a single value.
func TestTheExampleOfTheHistory(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		time.Sleep(12*time.Hour + 30*time.Second)
		cookie := a.session(a.identity("zoe"))
		at := func(minute int) time.Time {
			return time.Now().Truncate(time.Minute).Add(time.Duration(minute) * time.Minute)
		}
		a.history = func(q metrichistory.Query) (metrichistory.Answer, error) {
			return metrichistory.Answer{Step: time.Minute, Lines: []metrichistory.Line{
				{Series: metrichistory.Series{Name: q.Series[0], Kind: metrichistory.Rate}, Points: []metrichistory.Point{{Time: at(-5), Value: 2.5}, {Time: at(-4), Value: 0}, {Time: at(-1), Value: 1.0 / 3}}},
				{Series: metrichistory.Series{Name: q.Series[1], Kind: metrichistory.Gauge}, Points: []metrichistory.Point{{Time: at(-2), Value: 123456789}}},
				{Series: metrichistory.Series{Name: q.Series[2]}},
			}}, nil
		}
		query := url.Values{"from": {"-300"}, "step": {"60"}, "series": {taken, waiting, "gonn_storage_free_bytes"}}
		checkExample(t, "history.json", []byte(a.expect(200, "", "GET", "metrics/history?"+query.Encode(), "", cookie).body))
	})
}

// A read-only account sees which feeds there are. It must not see addresses and names of
// logins, which the action returns.
func TestTheDirectionsOfPeers(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.act = func(req control.Request) (control.Response, error) {
			return control.Response{Data: json.RawMessage(`{"peers":[
				{"name":"both.example","legacy":false,"inbound":{"username":"secret-name","paused":false},"outbound":{"address":"192.0.2.1:563","username":"secret-name","paused":true,"connections":4},"path_identities":["secret.example"]},
				{"name":"in.example","legacy":true,"inbound":{"from":["192.0.2.0/24"],"paused":true},"outbound":null,"path_identities":[]},
				{"name":"none.example","legacy":false,"inbound":null,"outbound":null,"path_identities":[]}]}`)}, nil
		}
		got := a.expect(200, "", "GET", "metrics/peers", "", a.session(a.identity("zoe"))).body
		for _, hidden := range []string{"secret", "192.0.2"} {
			if strings.Contains(got, hidden) {
				t.Errorf("the answer has %q: %s", hidden, got)
			}
		}
		checkExample(t, "peers.json", []byte(got))
	})
}

// BenchmarkOnGrid is the largest answer.
func BenchmarkOnGrid(b *testing.B) {
	to := time.Unix(1_800_000_000, 0)
	history := metrichistory.Answer{Step: time.Minute}
	for range maxSeries {
		var line metrichistory.Line
		for i := range maxPoints - 1 {
			line.Points = append(line.Points, metrichistory.Point{Time: to.Add(-time.Duration(i) * time.Minute), Value: 1 / float64(i+3)})
		}
		history.Lines = append(history.Lines, line)
	}
	for b.Loop() {
		body, err := json.Marshal(onGrid(history, to.Add(-(maxPoints-2)*time.Minute), to))
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(body)), "bytes")
	}
}

// gonn stats has more than statistics: where legacy peers connect from, which is all
// that gonn knows them by, and errors of the disk with their paths. A read-only account
// gets the numbers that its pages show, and nothing that is added to the action later.
func TestTheStatisticsOfAReadOnlyAccount(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		text, err := os.ReadFile("examples/metrics.json")
		if err != nil {
			t.Fatal(err)
		}
		var example struct{ Stats json.RawMessage }
		if err := json.Unmarshal(text, &example); err != nil {
			t.Fatal(err)
		}
		a.act = func(control.Request) (control.Response, error) { return control.Response{Data: example.Stats}, nil }
		const want = `{"uptime_seconds":273600,"admission":{"state":"failed","reason":""},"article_store":{"size_bytes":5000000},"spools":[{"name":"default"}],` +
			`"outbound":[{"name":"down.example","accepted":7,"refused":1,"deferred":2,"waiting":5,"open_connections":3},` +
			`{"name":"stuck.example","accepted":0,"refused":0,"deferred":0,"waiting":0,"open_connections":0}]}` + "\n"
		if got := a.expect(200, "", "GET", "stats", "", a.session(a.identity("zoe"))); got.body != want {
			t.Errorf("read-only: %s; want %s", got.body, want)
		}
		if got := a.expect(200, "", "GET", "stats", "", a.session(a.identity("kris"))); !strings.Contains(got.body, "192.0.2.17") || !strings.Contains(got.body, "input/output error") {
			t.Errorf("full access: %s", got.body)
		}
	})
}
