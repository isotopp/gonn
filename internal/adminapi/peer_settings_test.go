package adminapi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// Each form of the page of a peer becomes the action of its command.
func TestTheSettingsOfPeers(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.peerDaemon(nil)
		cookie := a.session(a.identity("kris"))
		marks := map[string]string{"new.example": noMark}
		var list struct {
			Peers []struct {
				Mark  string
				State struct{ Name string }
			}
		}
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "peers", "", cookie).body), &list); err != nil {
			t.Fatal(err)
		}
		for _, peer := range list.Peers {
			marks[peer.State.Name] = peer.Mark
		}
		for _, c := range []struct {
			method, peer, path, body string
			action                   string
			args                     []string
		}{
			{"POST", "new.example", "/outbound", `{"address":"news.new.example:563","username":"us","password":"pw","tls_mode":"starttls","tls_name":"feed.new.example","connections":8,"paused":true,"path_identities":["a.example","b.example"]}`,
				"peer.outbound.set", []string{"news.new.example:563", "us", "pw", "tls-mode", "starttls", "tls-name", "feed.new.example", "connections", "8", "paused", "true", "path-identity", "a.example", "path-identity", "b.example"}},
			{"POST", "both.example", "/outbound", `{"address":"news.both.example:119","username":"our-login","tls_name":""}`,
				"peer.outbound.set", []string{"news.both.example:119", "our-login", "", "tls-name", ""}},
			{"DELETE", "both.example", "/outbound", "", "peer.outbound.remove", nil},
			{"POST", "new.example", "/inbound", `{"username":"them","password":"pw"}`, "peer.inbound.set", []string{"them", "pw"}},
			{"DELETE", "both.example", "/inbound", "", "peer.inbound.remove", nil},
			{"POST", "inn.example", "/legacy/outbound", `{"address":"news.inn.example","connections":2}`, "peer.legacy.outbound.set", []string{"address", "news.inn.example", "connections", "2"}},
			{"DELETE", "inn.example", "/legacy/outbound", "", "peer.legacy.outbound.remove", nil},
			{"POST", "inn.example", "/legacy/inbound", `{"from":["192.0.2.1","news.inn.example"]}`, "peer.legacy.inbound.set", []string{"from", "192.0.2.1", "from", "news.inn.example"}},
			// The daemon refuses it, and does not take it for "as before".
			{"POST", "inn.example", "/legacy/inbound", `{"from":[]}`, "peer.legacy.inbound.set", []string{"from", ""}},
			{"DELETE", "inn.example", "/legacy/inbound", "", "peer.legacy.inbound.remove", nil},
			{"POST", "both.example", "/path-identities", `{"path_identities":["a.example"]}`, "peer.outbound.set", []string{"", "", "", "path-identity", "a.example"}},
			{"POST", "in.example", "/path-identities", `{"path_identities":[]}`, "peer.inbound.set", []string{"", "", "path-identity", ""}},
			{"POST", "inn.example", "/path-identities", `{"path_identities":["a.example"]}`, "peer.legacy.outbound.set", []string{"path-identity", "a.example"}},
			{"POST", "both.example", "/limit", `{"groups":"comp.*"}`, "peer.subscription.limit", []string{"comp.*"}},
			{"POST", "both.example", "/request", `{"groups":""}`, "peer.subscription.request", []string{""}},
			{"POST", "both.example", "/logins/a%2Fb", `{"password":"pw"}`, "peer.user.add", []string{"a/b", "pw"}},
			{"POST", "both.example", "/logins/zoe/password", `{"password":"pw"}`, "peer.user.rotate", []string{"zoe", "pw"}},
			{"DELETE", "both.example", "/logins/zoe", "", "peer.user.remove", []string{"zoe"}},
		} {
			path := "peers/" + c.peer + c.path
			a.expect(409, "changed", c.method, path, c.body, jsonType, cookie, markHeader("old"))
			a.expect(200, "", c.method, path, c.body, jsonType, cookie, markHeader(marks[c.peer]))
			got := a.ran()[len(a.ran())-1]
			want := control.Request{Action: c.action, Args: append([]string{c.peer}, c.args...)}
			if !reflect.DeepEqual(got, ran{"kris", want}) {
				t.Errorf("%s %s ran %v; want %v", c.method, path, got, want)
			}
			// What the journal and an error may say of it.
			if action, _ := control.ActionOf(c.action); !action.Fits(want.Args) {
				t.Errorf("%s does not take %q", c.action, want.Args)
			}
		}
		a.expect(400, "bad_request", "POST", "peers/both.example/path-identities", `{}`, jsonType, cookie, markHeader(marks["both.example"]))
		if got := a.expect(422, "refused", "POST", "peers/idle.example/path-identities", `{"path_identities":[]}`, jsonType, cookie, markHeader(marks["idle.example"])).body; !strings.Contains(got, "this peer has none") {
			t.Errorf("Path identities without a feed: %s", got)
		}
		// Only a command names a file that gonn reads.
		a.expect(400, "bad_request", "POST", "peers/both.example/outbound", `{"address":"news.both.example:119","username":"our-login","tls_ca":"/etc/passwd"}`, jsonType, cookie, markHeader(marks["both.example"]))
	})
}

func TestPatternsThatMustMatchBoth(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session(a.identity("kris"))
		a.expect(200, "", "POST", "patterns/try", `{"patterns":"comp.*","also":""}`, jsonType, cookie)
		a.expect(200, "", "POST", "patterns/try", `{"patterns":"comp.*"}`, jsonType, cookie)
		if got, want := a.ran(), []ran{
			{"kris", control.Request{Action: "group.try", Args: []string{"comp.*", ""}}}, {"kris", control.Request{Action: "group.try", Args: []string{"comp.*"}}},
		}; !reflect.DeepEqual(got, want) {
			t.Errorf("ran %v; want %v", got, want)
		}
	})
}
