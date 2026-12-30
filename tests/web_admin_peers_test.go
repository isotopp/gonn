package tests

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Each change of a peer in the web admin app does what its command does, and is in the
// journal under the name of the account. No answer has a password, and none for a
// read-only account has an address or a login of a peer.
func TestWebAdminPeers(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-staff\n")
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	gonn("group", "add", "local.carried")
	setDownstream(t, binary, site, "127.0.0.1:9") // Nobody answers there.
	subscribeDownstream(t, binary, site)
	gonn("peer", "user", "add", "down", "down-staff", "--password-file", secret)
	gonn("peer", "legacy", "inbound", "set", "inn", "192.0.2.1")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("admin", "add", "zoe", "--read-only", "--password-file", secret)
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.admin", "true")
	gonn("config", "set", "web.enabled", "true")

	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	kris := &adminBrowser{t: t, client: &http.Client{Transport: transport, Timeout: daemonGuard()},
		base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS") + "/admin"}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(200, "GET", "/", ""))[1]
	zoe := *kris
	kris.call(200, "POST", "/api/session", `{"name":"kris","password":"fixture-staff"}`)
	zoe.call(200, "POST", "/api/session", `{"name":"zoe","password":"fixture-staff"}`)

	up, upReader := dialIHAVEPeer(t, binary, site)
	defer up.Close()
	send := func(id string) {
		t.Helper()
		offerArticle(t, up, upReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	}
	send("<first@example.net>")
	send("<second@example.net>")
	expectPeerFlowStatus(t, binary, site, "outbound queue: 2 waiting")

	type peer struct {
		Mark  string
		State struct {
			Name     string
			Outbound struct{ Paused bool }
		}
		Now *struct{ Waiting int }
	}
	load := func() (down peer) {
		t.Helper()
		var list struct{ Peers []peer }
		if err := json.Unmarshal([]byte(kris.call(200, "GET", "/api/peers", "")), &list); err != nil || len(list.Peers) != 3 || list.Peers[0].State.Name != "down" {
			t.Fatalf("the peers: %+v, %v", list, err)
		}
		if err := json.Unmarshal([]byte(kris.call(200, "GET", "/api/peers/down", "")), &down); err != nil || down.Now == nil || down.Mark != list.Peers[0].Mark {
			t.Fatalf("the peer: %+v, %v", down, err)
		}
		return down
	}
	first := load()
	if first.Now.Waiting != 2 || first.State.Outbound.Paused {
		t.Errorf("before the changes: %+v", first)
	}

	var answers strings.Builder
	for _, path := range []string{"peers", "peers/down", "peers/inn", "overview", "stats", "site", "attention", "journal", "journal?about=down", "session"} {
		answers.WriteString(kris.call(200, "GET", "/api/"+path, ""))
	}
	if !strings.Contains(answers.String(), "down-staff") || !strings.Contains(answers.String(), `"has_password":true`) {
		t.Errorf("the answers have no login: %s", &answers)
	}
	var open strings.Builder
	for _, path := range []string{"overview", "stats", "site", "attention", "session"} {
		open.WriteString(zoe.call(200, "GET", "/api/"+path, ""))
	}
	for _, path := range []string{"peers", "peers/down", "journal"} {
		zoe.call(403, "GET", "/api/"+path, "")
	}
	for _, hidden := range []string{"192.0.2.1", "127.0.0.1:9\"", "remote-login", "down-inbound", "down-staff", "feed-login"} {
		if strings.Contains(open.String(), hidden) {
			t.Errorf("a read-only account sees %q", hidden)
		}
	}

	change := func(method, path, body, mark string) string {
		t.Helper()
		text := kris.call(200, method, "/api/peers/down"+path, body, "Gonn-Mark: "+mark)
		answers.WriteString(text)
		return text
	}
	change("POST", "/pause", `{"direction":"outbound"}`, first.Mark)
	expectPeerFlowStatus(t, binary, site, "inbound: active", "outbound: paused")
	// The page of before does not remove what has changed since.
	answers.WriteString(kris.call(409, "DELETE", "/api/peers/down", "", "Gonn-Mark: "+first.Mark))
	paused := load()
	change("POST", "/resume", `{"direction":"outbound"}`, paused.Mark)
	expectPeerFlowStatus(t, binary, site, "inbound: active", "outbound: active")

	if got := change("DELETE", "/queue", "", first.Mark); !strings.Contains(got, "Purged 2 waiting") {
		t.Errorf("emptying the queue: %s", got)
	}
	expectPeerFlowStatus(t, binary, site, "outbound queue: 0 waiting")
	send("<third@example.net>")
	expectPeerFlowStatus(t, binary, site, "outbound queue: 1 waiting")
	if got := change("DELETE", "", "", load().Mark); !strings.Contains(got, "discarded 1 waiting articles") {
		t.Errorf("the removal: %s", got)
	}
	if list := gonn("peer", "list"); strings.Contains(list, "down") {
		t.Errorf("the peers after the removal: %s", list)
	}
	kris.call(404, "GET", "/api/peers/down", "")

	var journal struct {
		Entries []struct{ By, Action, Details, Error string }
	}
	if err := json.Unmarshal([]byte(gonn("admin", "log", "--by", "kris", "--about", "down", "--output", "json")), &journal); err != nil {
		t.Fatal(err)
	}
	var entered []string
	for _, entry := range journal.Entries {
		entered = append(entered, strings.TrimSpace(entry.Action+" "+entry.Details+entry.Error))
	}
	if got, want := strings.Join(entered, "; "), "peer.remove; peer.purge; peer.resume direction=outbound; peer.pause direction=outbound"; got != want {
		t.Errorf("the journal has %q; want %q", got, want)
	}

	for _, password := range []string{"fixture-staff", "fixture-secret", "fixture-outbound", "fixture-downstream-inbound", "argon2", "erifier"} {
		if strings.Contains(answers.String()+open.String(), password) {
			t.Errorf("an answer has %q", password)
		}
	}
}
