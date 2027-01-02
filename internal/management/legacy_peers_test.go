package management_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
)

type peerChange func(peers.Registry, []string) (peers.Peer, error)

func withoutLegacy(inbound bool) peerChange {
	return func(r peers.Registry, args []string) (peers.Peer, error) {
		return management.PeerWithoutLegacyDirection(r, args, inbound)
	}
}

func withoutLogin(inbound bool) peerChange {
	return func(r peers.Registry, args []string) (peers.Peer, error) {
		return management.PeerWithoutDirection(r, args, inbound)
	}
}

// legacySite is a peer directory with the changes made to it.
type legacySite struct {
	t        *testing.T
	root     string
	registry peers.Registry
}

func (s *legacySite) change(change peerChange, args ...string) peers.Peer {
	s.t.Helper()
	peer, err := change(s.registry, args)
	if err == nil {
		s.registry, err = management.SavePeer(s.root, s.registry, peer)
	}
	if err != nil {
		s.t.Fatal(err)
	}
	// What is saved is what a reload reads.
	loaded, err := management.LoadPeerRegistry(s.root, true)
	if err != nil {
		s.t.Fatal(err)
	}
	saved, _ := loaded.Lookup(args[0])
	return saved
}

func (s *legacySite) refused(want []string, change peerChange, args ...string) {
	s.t.Helper()
	_, err := change(s.registry, args)
	if err == nil {
		s.t.Errorf("%q was accepted", args)
		return
	}
	for _, text := range want {
		if !strings.Contains(err.Error(), text) {
			s.t.Errorf("%q gave %q; want it to say %q", args, err, text)
		}
	}
}

func TestLegacyFeedsAreSetChangedAndRemoved(t *testing.T) {
	site := &legacySite{t: t, root: t.TempDir()}
	status := func(peer peers.Peer) string {
		return management.PeerStatus{PeerDirections: management.DirectionsOf(peer)}.Text()
	}

	peer := site.change(management.LegacyInboundPeer, "inn", "from", "News.example.com", "from", "192.0.2.0/28", "from", "news.example.com", "path-identity", "Path.example.com")
	if text := status(peer); !strings.Contains(text, "\ninbound: active (legacy, from news.example.com, 192.0.2.0/28)\noutbound: disabled\n") ||
		!strings.Contains(text, "path identities: path.example.com\n") {
		t.Errorf("status %q", text)
	}
	peer = site.change(management.LegacyInboundPeer, "inn", "from", "192.0.2.1")
	if len(peer.Legacy.From) != 1 || peer.Legacy.From[0].String() != "192.0.2.1" || len(peer.PathIdentities) != 1 {
		t.Errorf("after a change: from %v, path identities %v", peer.Legacy.From, peer.PathIdentities)
	}

	site.refused([]string{"give the host"}, management.LegacyOutboundPeer, "inn", "connections", "2")
	site.change(management.LegacyOutboundPeer, "inn", "address", "news.example.com:433", "connections", "2")
	// The queue window is set in the file.
	file := filepath.Join(site.root, "inn", "identity.yaml")
	document, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(document), "port: 433\n", "port: 433\n    queue-window: 48h\n", 1)
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if site.registry, err = management.LoadPeerRegistry(site.root, true); err != nil {
		t.Fatalf("%v\n%s", err, edited)
	}
	peer = site.change(management.LegacyOutboundPeer, "inn", "address", "2001:db8::1")
	if want := (peers.LegacyOutbound{Host: "2001:db8::1", Connections: 2, QueueWindow: 48 * time.Hour}); *peer.Legacy.Outbound != want {
		t.Errorf("a new address gave %+v; want %+v", *peer.Legacy.Outbound, want)
	}
	peer = site.change(management.LegacyOutboundPeer, "inn", "connections", "3")
	if text := status(peer); !strings.Contains(text, "\noutbound: active ([2001:db8::1]:119 legacy)\noutbound connections: 0 open, at most 3\n") {
		t.Errorf("status %q", text)
	}

	peer = site.change(withoutLegacy(true), "inn")
	if peer.HasInbound() || !peer.HasOutbound() {
		t.Errorf("after removing the inbound feed: %+v", peer.Legacy)
	}
	if peer = site.change(withoutLegacy(false), "inn"); peer.Legacy != nil {
		t.Errorf("without feeds, the peer is still legacy: %+v", peer.Legacy)
	}
	// Then it can have a login.
	if peer = site.change(management.InboundPeer, "inn", "inn-login", "fixture-secret"); peer.Inbound == nil {
		t.Error("no login after the legacy feeds were removed")
	}
}

func TestLegacyFeedsAndLoginsExcludeEachOther(t *testing.T) {
	site := &legacySite{t: t, root: t.TempDir()}
	site.change(management.InboundPeer, "in", "in-login", "fixture-secret")
	site.change(management.OutboundPeer, "out", "news.example.net:563", "out-login", "fixture-secret")
	site.change(management.LegacyInboundPeer, "legacy", "from", "192.0.2.1")
	site.change(management.LegacyOutboundPeer, "legacy-out", "address", "news.example.com")

	for name, remove := range map[string]string{"in": "gonn peer inbound remove in", "out": "gonn peer outbound remove out"} {
		site.refused([]string{"has an NNTP login", remove}, management.LegacyInboundPeer, name, "from", "198.51.100.1")
		site.refused([]string{"has an NNTP login", remove}, management.LegacyOutboundPeer, name, "address", "news.example.com")
		site.refused([]string{remove}, withoutLegacy(name == "in"), name)
	}
	for name, remove := range map[string]string{"legacy": "gonn peer legacy inbound remove legacy", "legacy-out": "gonn peer legacy outbound remove legacy-out"} {
		site.refused([]string{"is legacy", remove}, management.InboundPeer, name, "login", "fixture-secret")
		site.refused([]string{"is legacy", remove}, management.OutboundPeer, name, "news.example.net:563", "login", "fixture-secret")
		// The command for the other kind must not seem to have worked.
		site.refused([]string{remove}, withoutLogin(name == "legacy"), name)
	}

	// The web accounts of a legacy peer are not a login for feeds.
	peer := site.change(func(r peers.Registry, args []string) (peers.Peer, error) {
		return management.PeerWithUser(r, args, true)
	}, "legacy", "inn-admin", "fixture-secret")
	if credential, found := site.registry.ManagementCredential("inn-admin"); !found || credential.Peer != "legacy" || !credential.Verify("fixture-secret") || peer.Legacy == nil {
		t.Errorf("the web account of a legacy peer: %+v, %v", credential, found)
	}
	if _, ok := site.registry.AuthenticateInbound("inn-admin", "fixture-secret"); ok {
		t.Error("the web account of a legacy peer can feed")
	}
}

func TestLegacyCommandsRefuseBadSettings(t *testing.T) {
	site := &legacySite{t: t, root: t.TempDir()}
	site.change(management.LegacyInboundPeer, "other", "from", "192.0.2.0/28")
	site.refused([]string{"too wide", "/24", "/64"}, management.LegacyInboundPeer, "inn", "from", "198.51.0.0/16")
	site.refused([]string{"loopback"}, management.LegacyInboundPeer, "inn", "from", "127.0.0.1")
	site.refused([]string{"expected a host name"}, management.LegacyInboundPeer, "inn")
	site.refused([]string{"path identity"}, management.LegacyInboundPeer, "inn", "from", "198.51.100.1", "path-identity", "a!b")
	site.refused([]string{"unknown"}, management.LegacyInboundPeer, "inn", "username", "login")
	site.refused([]string{"unknown"}, management.LegacyOutboundPeer, "inn", "password", "x")
	site.refused([]string{"port"}, management.LegacyOutboundPeer, "inn", "address", "news.example.com:0")
	site.refused([]string{"range 1–16"}, management.LegacyOutboundPeer, "inn", "address", "news.example.com", "connections", "17")
	site.refused([]string{`unknown peer "inn"`}, withoutLegacy(true), "inn")

	peer, err := management.LegacyInboundPeer(site.registry, []string{"inn", "from", "192.0.2.7"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := management.SavePeer(site.root, site.registry, peer); err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Errorf("an address of another peer gave %v", err)
	}
	if _, err := os.Stat(filepath.Join(site.root, "inn")); !os.IsNotExist(err) {
		t.Errorf("the refused peer has a directory: %v", err)
	}
}

// A file edited by hand is checked by the same rules.
func TestLegacyPeerFilesAreChecked(t *testing.T) {
	for _, c := range []struct{ document, want string }{
		{"legacy:\n  from: [10.0.0.0/8]\n", "too wide"},
		{"legacy:\n  from: ['::1']\n", "loopback"},
		{"legacy:\n  from: [0.0.0.0]\n", "unspecified"},
		{"legacy:\n  from: [192.0.2.7]\n", "overlaps"},
		{"legacy:\n  from: [~]\n", "connects from"},
		{"legacy:\n  from: ['']\n", "not a host name"},
		{"legacy: {}\n", "connects from"},
		{"legacy:\n  outbound:\n    host: news.example.com\n    port: 70000\n", "port"},
		{"legacy:\n  outbound:\n    host: news.example.com\n    connections: 0\n", "range 1–16"},
		{"legacy:\n  outbound:\n    host: news.example.com\n    password: secret\n", "invalid peer identity YAML"},
		{"legacy:\n  from: [198.51.100.1]\noutbound:\n  address: news.example.com:563\n  username: login\n  password: secret\n", "NNTP login"},
	} {
		site := &legacySite{t: t, root: t.TempDir()}
		site.change(management.LegacyInboundPeer, "other", "from", "192.0.2.0/28")
		dir := filepath.Join(site.root, "inn")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "identity.yaml"), []byte(c.document), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := management.LoadPeerRegistry(site.root, false)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "inn") || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q gave %v; want an error with %q that names the peer", c.document, err, c.want)
		}
	}
}

func TestPeerListShowsLegacyPeers(t *testing.T) {
	site := &legacySite{t: t, root: t.TempDir()}
	site.change(management.LegacyInboundPeer, "both", "from", "news.example.com", "from", "192.0.2.0/28")
	site.change(management.LegacyOutboundPeer, "both", "address", "news.example.com")
	site.change(management.LegacyOutboundPeer, "out", "address", "192.0.2.77")
	site.change(management.InboundPeer, "tls", "login", "fixture-secret")
	list := management.ListPeers(site.registry)
	if got, want := list.Text(), "both\tlegacy,inbound,outbound\tnews.example.com,192.0.2.0/28\nout\tlegacy,outbound\ntls\tinbound\n"; got != want {
		t.Errorf("peer list = %q; want %q", got, want)
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	const none = `,"spam_report_only":false,"subscription":{"allowed":"","requested":"","effective":{"allowed":"","requested":""}},"management_users":[]}`
	want := `{"peers":[` +
		`{"name":"both","legacy":true,"inbound":{"from":["news.example.com","192.0.2.0/28"],"paused":false,"has_password":false},"outbound":{"address":"news.example.com:119","paused":false,"connections":4,"has_password":false,"queue_window_seconds":604800},"path_identities":["both"]` + none + `,` +
		`{"name":"out","legacy":true,"inbound":null,"outbound":{"address":"192.0.2.77:119","paused":false,"connections":4,"has_password":false,"queue_window_seconds":604800},"path_identities":["out"]` + none + `,` +
		`{"name":"tls","legacy":false,"inbound":{"username":"login","paused":false,"has_password":true},"outbound":null,"path_identities":["tls"]` + none + `]}`
	if string(data) != want {
		t.Errorf("peer list JSON = %s\nwant %s", data, want)
	}
}
