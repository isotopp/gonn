package management_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
)

// The statistics have the login and the refusals of the subscription, and each peer gets
// its own.
func TestTheStatisticsOverHTTPS(t *testing.T) {
	t.Parallel()
	registry := fixtureRegistry(t)
	var entries []peers.Peer
	for _, peer := range registry.Entries() {
		if peer.Name == "upstream" {
			peer.Outbound = &peers.Outbound{Address: "192.0.2.1:563", Username: "remote-login", Password: "remote-secret"}
		}
		entries = append(entries, peer)
	}
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	queue, err := peerqueue.Open(filepath.Join(root, "upstream"), peerqueue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"<1@example>", "<2@example>", "<3@example>"} {
		if err := queue.Append(peerqueue.Entry{QueuedAt: time.Now(), MessageID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := queue.Close(); err != nil {
		t.Fatal(err)
	}
	delivery := outbound.New(outbound.Options{QueueRoot: root, Flow: peerflow.New(registry), Settings: outbound.Settings{Registry: registry}})
	t.Cleanup(func() { _ = delivery.Close() })

	var failure error
	h := newHarness(t, func(o *management.Options) {
		o.Outbound = delivery
		o.Metrics = func(_ context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
			answer := metrichistory.Answer{Step: q.Step}
			for _, name := range q.Series {
				line := metrichistory.Line{Series: metrichistory.Series{Name: name}}
				if strings.Contains(name, `"upstream"`) {
					line.Peer = "upstream"
				}
				line.Points = []metrichistory.Point{{Time: q.To.Truncate(q.Step), Value: 1.0 / 3}}
				answer.Lines = append(answer.Lines, line)
			}
			return answer, failure
		}
	})
	h.daemon.set(func(d *fakeDaemon) { d.registry = registry })
	ask := func(path, name, secret string) reply { return h.do(request{path: path, name: name, secret: secret}) }
	read := func(peer, query, name, secret string) (out struct {
		Period string
		Step   int64
		Peer   struct {
			Inbound  *struct{ Paused bool }
			Outbound *struct {
				Waiting  struct{ Now *float64 }
				Accepted struct {
					Now    *float64
					Values []*float64
				}
			}
		}
		Site struct {
			Accepted struct {
				Now    *float64
				Values []*float64
			}
		}
	}) {
		t.Helper()
		got := ask(statisticsPath(peer)+query, name, secret)
		if got.status != http.StatusOK || got.header.Get("Content-Type") != "application/json" || got.header.Get("Cache-Control") != "no-store" ||
			got.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("the statistics of %s: %s", peer, got.text())
		}
		if err := json.Unmarshal([]byte(got.body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	for _, login := range [][2]string{{feedLogin, feedSecret}, {operatorLogin, operatorSecret}} {
		own := read("upstream", "", login[0], login[1])
		if own.Period != "day" || own.Step != 300 || own.Peer.Inbound == nil || own.Peer.Outbound == nil || own.Peer.Outbound.Waiting.Now == nil ||
			*own.Peer.Outbound.Waiting.Now != 3 || own.Peer.Outbound.Accepted.Now == nil || own.Site.Accepted.Now == nil {
			t.Errorf("the statistics for %s: %+v", login[0], own.Peer)
		} else if values := own.Peer.Outbound.Accepted.Values; len(values) != 289 || values[0] != nil || values[288] == nil || *values[288] != 0.333333 {
			t.Errorf("%d values", len(values))
		}
	}
	if own := read("down", "?period=week", downLogin, downSecret); own.Period != "week" || own.Step != 3600 || own.Peer.Inbound == nil ||
		own.Peer.Outbound != nil || own.Site.Accepted.Now == nil {
		t.Errorf("a peer that only sends: %+v", own)
	}
	for _, failure = range []error{metrichistory.ErrUnavailable, errors.New("disk I/O error in /srv/news")} {
		without := read("upstream", "?period=hour", feedLogin, feedSecret)
		if without.Step != 60 || without.Peer.Outbound == nil || *without.Peer.Outbound.Waiting.Now != 3 || without.Peer.Outbound.Accepted.Now != nil ||
			without.Peer.Outbound.Accepted.Values == nil || len(without.Peer.Outbound.Accepted.Values) != 0 {
			t.Errorf("without a history: %+v", without.Peer)
		}
	}

	for what, c := range map[string]struct {
		request
		status       int
		body         string
		header, says string
	}{
		"without a login":      {request{path: statisticsPath("upstream")}, 401, "Authentication required", "WWW-Authenticate", `Basic realm="gonn peer subscriptions", charset="UTF-8"`},
		"with a wrong secret":  {request{path: statisticsPath("upstream"), name: feedLogin, secret: "wrong"}, 401, "Authentication required", "", ""},
		"of another peer":      {request{path: statisticsPath("upstream"), name: downLogin, secret: downSecret}, 403, "Forbidden", "", ""},
		"of an unknown peer":   {request{path: statisticsPath("nobody"), name: downLogin, secret: downSecret}, 403, "Forbidden", "", ""},
		"of an invalid name":   {request{path: statisticsPath("Up%20stream"), name: feedLogin, secret: feedSecret}, 404, "404 page not found", "", ""},
		"with another method":  {request{method: "PUT", path: statisticsPath("upstream"), name: feedLogin, secret: feedSecret}, 405, "method not allowed", "Allow", "GET"},
		"for an unknown time":  {request{path: statisticsPath("upstream") + "?period=year", name: feedLogin, secret: feedSecret}, 400, "period must be hour, day, week or quarter", "", ""},
		"the other call's PUT": {request{method: "DELETE", path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret}, 405, "method not allowed", "Allow", "GET, PUT"},
	} {
		if got := h.do(c.request); got.status != c.status || got.body != c.body+"\n" || c.header != "" && got.header.Get(c.header) != c.says {
			t.Errorf("%s: %s", what, got.text())
		}
	}
	h.reload(false, false)
	if got := ask(statisticsPath("upstream"), feedLogin, feedSecret); got.status != http.StatusNotFound {
		t.Errorf("with web.peers off: %s", got.text())
	}
}

// A login that is removed while its password is checked gets nothing.
func TestTheStatisticsCheckTheLoginAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.set(func(d *fakeDaemon) {
		first := d.sections + 1
		d.onSection = func(section int, d *fakeDaemon) {
			if section > first {
				d.registry = peers.Registry{}
			}
		}
	})
	if got := h.do(request{path: statisticsPath("down"), name: downLogin, secret: downSecret}); got.status != http.StatusUnauthorized {
		t.Errorf("the statistics for a removed login: %s", got.text())
	}
}
