package adminapi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// peerDaemon stands in for a daemon with the peers of peer-list.json. status, if set,
// answers peer.status.
func (a *api) peerDaemon(status func() (control.Response, error)) {
	a.t.Helper()
	list, err := os.ReadFile(filepath.Join("examples", "peer-list.json"))
	if err != nil {
		a.t.Fatal(err)
	}
	a.act = func(req control.Request) (control.Response, error) {
		switch req.Action {
		case "peer.list":
			return control.Response{Data: list}, nil
		case "stats":
			return control.Response{Data: json.RawMessage(`{"uptime_seconds":7,
				"legacy_peers":[{"name":"inn.example","from":["192.0.2.0/28"],"outbound":"news.inn.example:119"}],
				"outbound":[{"name":"both.example","waiting":12,"open_connections":0},
					{"name":"down.example","waiting":null,"waiting_error":"no disk","open_connections":0},
					{"name":"inn.example","waiting":0,"open_connections":2}]}`)}, nil
		case "peer.status":
			if status != nil {
				return status()
			}
			return control.Response{Data: json.RawMessage(`{"name":"both.example","outbound_queue_waiting":12,"outbound_in_flight":2,"outbound_open_connections":1,
				"outbound_last_failure":{"at":"2026-12-30T11:45:00Z","step":"timeout","error":"downstream streaming replies timed out","over":false}}`)}, nil
		}
		return control.Response{Output: "done\n"}, nil
	}
}

func TestTheExamplesOfPeers(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.peerDaemon(nil)
		cookie := a.session(a.identity("kris"))
		list := a.expect(200, "", "GET", "peers", "", cookie).body
		one := a.expect(200, "", "GET", "peers/both.example", "", cookie).body
		checkExample(t, "peers.json", []byte(list))
		checkExample(t, "peer.json", []byte(one))
		// A thing has one mark, in the list and alone, and it does not depend on the queue.
		var peers struct{ Peers []marked }
		var peer marked
		if err := errors.Join(json.Unmarshal([]byte(list), &peers), json.Unmarshal([]byte(one), &peer)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(peers.Peers[0], peer) {
			t.Errorf("in the list %s, alone %s", peers.Peers[0].Mark, peer.Mark)
		}
		a.peerDaemon(func() (control.Response, error) { return control.Response{}, errors.New("no disk in /srv/news") })
		var unread struct {
			marked
			Now *peerNow
		}
		body := a.expect(200, "", "GET", "peers/both.example", "", cookie).body
		if err := json.Unmarshal([]byte(body), &unread); err != nil || unread.Now != nil || unread.Mark != peer.Mark || strings.Contains(body, "srv") {
			t.Errorf("with a queue that cannot be read: %s", body)
		}
		a.expect(404, "not_found", "GET", "peers/gone.example", "", cookie)
		a.peerDaemon(func() (control.Response, error) {
			return control.Response{}, &control.Refusal{Words: `unknown peer "both.example"`}
		})
		a.expect(404, "not_found", "GET", "peers/both.example", "", cookie)
	})
}

func TestTheChangesOfPeers(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.peerDaemon(nil)
		cookie := a.session(a.identity("kris"))
		var peer marked
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "peers/both.example", "", cookie).body), &peer); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			method, path, body string
			want               control.Request
		}{
			{"POST", "peers/both.example/pause", `{"direction":"outbound"}`, control.Request{Action: "peer.pause", Args: []string{"both.example", "outbound"}}},
			{"POST", "peers/both.example/resume", `{"direction":"inbound"}`, control.Request{Action: "peer.resume", Args: []string{"both.example", "inbound"}}},
			{"DELETE", "peers/both.example/queue", "", control.Request{Action: "peer.purge", Args: []string{"both.example"}}},
			{"DELETE", "peers/both.example", "", control.Request{Action: "peer.remove", Args: []string{"both.example"}}},
		} {
			before := len(a.ran())
			a.expect(409, "changed", c.method, c.path, c.body, jsonType, cookie, markHeader("old"))
			if got := a.ran()[before:]; len(got) != 1 || got[0].Action != "peer.list" {
				t.Errorf("%s %s with an old mark ran %v", c.method, c.path, got)
			}
			if got := a.expect(200, "", c.method, c.path, c.body, jsonType, cookie, markHeader(peer.Mark)).body; got != `{"text":"done\n"}`+"\n" {
				t.Errorf("%s %s = %s", c.method, c.path, got)
			}
			if got := a.ran(); !reflect.DeepEqual(got[len(got)-1], ran{"kris", c.want}) {
				t.Errorf("%s %s ran %v", c.method, c.path, got[len(got)-1])
			}
		}
	})
}

// The addresses of legacy peers are in the reply of the action, and read-only accounts
// may ask for the statistics.
func TestTheStatisticsHaveNoAddressOfAPeer(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.peerDaemon(nil)
		got := a.expect(200, "", "GET", "stats", "", a.session(a.identity("zoe"))).body
		if strings.Contains(got, "192.0.2") || strings.Contains(got, "news.inn") || !strings.Contains(got, `"uptime_seconds":7`) {
			t.Errorf("the statistics: %s", got)
		}
	})
}
