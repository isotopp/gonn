package management_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
)

// TestPathIdentitiesAreSetKeptAndCleared checks the --path-identity
// settings that peer inbound set and peer outbound set pass on: given, they
// replace the list, lowercased; left out, they keep it; an empty value
// clears it.
func TestPathIdentitiesAreSetKeptAndCleared(t *testing.T) {
	registry := peers.Registry{}
	set := func(t *testing.T, inbound bool, extra ...string) peers.Peer {
		t.Helper()
		var peer peers.Peer
		var err error
		if inbound {
			peer, err = management.InboundPeer(registry, append([]string{"feed", "feed-in", "fixture-secret"}, extra...))
		} else {
			peer, err = management.OutboundPeer(registry, append([]string{"feed", "news.example.net:119", "feed-out", "fixture-secret"}, extra...))
		}
		if err != nil {
			t.Fatal(err)
		}
		if registry, err = registry.WithPeer(peer); err != nil {
			t.Fatal(err)
		}
		return peer
	}
	check := func(t *testing.T, peer peers.Peer, want ...string) {
		t.Helper()
		if !slices.Equal(peer.PathIdentities, want) {
			t.Fatalf("path identities = %q; want %q", peer.PathIdentities, want)
		}
	}

	check(t, set(t, false, "path-identity", "News.Example.NET", "path-identity", "old.example.net", "path-identity", "news.example.net"),
		"news.example.net", "old.example.net")
	check(t, set(t, true), "news.example.net", "old.example.net")
	check(t, set(t, false, "tls-mode", "starttls"), "news.example.net", "old.example.net")
	check(t, set(t, true, "path-identity", "inbound.example.net"), "inbound.example.net")
	check(t, set(t, false, "path-identity", ""))
	if got := set(t, true).Identities(); !slices.Equal(got, []string{"feed"}) {
		t.Fatalf("identities after clearing = %q; want the peer name", got)
	}

	for _, inbound := range []bool{true, false} {
		var err error
		if inbound {
			_, err = management.InboundPeer(registry, []string{"feed", "feed-in", "fixture-secret", "path-identity", "news!example"})
		} else {
			_, err = management.OutboundPeer(registry, []string{"feed", "news.example.net:119", "feed-out", "fixture-secret", "path-identity", "news example"})
		}
		if err == nil || !strings.Contains(err.Error(), "path identity") {
			t.Fatalf("inbound %v: an invalid path identity gave %v", inbound, err)
		}
	}
}

// TestPathIdentitiesRoundTripThroughThePeerFile checks that the list is
// saved in identity.yaml and read back.
func TestPathIdentitiesRoundTripThroughThePeerFile(t *testing.T) {
	root := t.TempDir()
	peer := peers.Peer{
		Name:           "feed",
		Outbound:       &peers.Outbound{Address: "news.example.net:119", Username: "feed-out", Password: "fixture-secret"},
		PathIdentities: []string{"news.example.net", "old.example.net"},
	}
	if _, err := management.SavePeer(root, peers.Registry{}, peer); err != nil {
		t.Fatal(err)
	}
	read, err := management.ReadPeer(filepath.Join(root, "feed", "identity.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(read.PathIdentities, peer.PathIdentities) {
		t.Fatalf("read back path identities %q; want %q", read.PathIdentities, peer.PathIdentities)
	}
	registry, err := management.LoadPeerRegistry(root, false)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _ := registry.Lookup("feed")
	if !slices.Equal(loaded.Identities(), peer.PathIdentities) {
		t.Fatalf("loaded identities %q; want %q", loaded.Identities(), peer.PathIdentities)
	}
}

// TestAPauseWithoutAnAgreementIsNotKept checks a peer file with pauses that
// outlived their agreements, as gonn wrote it before 2026-12-29: they do not
// count when it is loaded, and the next change of the peer drops them from it.
func TestAPauseWithoutAnAgreementIsNotKept(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "feed")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "identity.yaml")
	if err := os.WriteFile(file, []byte("inbound-paused: true\noutbound-paused: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := management.LoadPeerRegistry(root, false)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := management.OutboundPeer(registry, []string{"feed", "news.example.net:119", "feed-out", "fixture-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if peer.OutboundPaused {
		t.Error("a new agreement starts paused")
	}
	// A caller can pause a direction that has no agreement.
	peer.InboundPaused, peer.OutboundPaused = true, true
	if _, err := management.SavePeer(root, registry, peer); err != nil {
		t.Fatal(err)
	}
	saved, err := management.ReadPeer(file)
	if err != nil {
		t.Fatal(err)
	}
	if saved.InboundPaused || !saved.OutboundPaused {
		t.Errorf("saved inbound paused %v, outbound paused %v; want only outbound", saved.InboundPaused, saved.OutboundPaused)
	}
}

// TestPeerListAndStatusShowTheIdentities checks that peer list's JSON and
// peer status show the identities the loop check uses, the peer's name
// when it has no list.
func TestPeerListAndStatusShowTheIdentities(t *testing.T) {
	registry, err := peers.NewRegistry([]peers.Peer{
		{Name: "aliased", PathIdentities: []string{"news.example.net", "old.example.net"}},
		{Name: "plain"},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(management.ListPeers(registry))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"path_identities":["news.example.net","old.example.net"]`, `"path_identities":["plain"]`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("peer list JSON %s lacks %s", data, want)
		}
	}
	aliased, _ := registry.Lookup("aliased")
	status := management.PeerStatus{PeerDirections: management.DirectionsOf(aliased)}
	if text := status.Text(); !strings.Contains(text, "\npath identities: news.example.net, old.example.net\n") {
		t.Fatalf("peer status text %q lacks the identities", text)
	}
}

// TestOutboundConnectionsAreSetKeptAndRefused checks the --connections
// setting that peer outbound set passes on: given, it replaces the number;
// left out, it keeps it; out of range, it is refused.
func TestOutboundConnectionsAreSetKeptAndRefused(t *testing.T) {
	registry := peers.Registry{}
	full := []string{"feed", "news.example.net:119", "feed-out", "fixture-secret"}
	set := func(t *testing.T, args ...string) peers.Outbound {
		t.Helper()
		peer, err := management.OutboundPeer(registry, args)
		if err != nil {
			t.Fatal(err)
		}
		if registry, err = registry.WithPeer(peer); err != nil {
			t.Fatal(err)
		}
		return *peer.Outbound
	}

	if got := set(t, append(full, "tls-mode", "starttls", "tls-ca", "ca.pem", "tls-name", "tls.example.net")...).ConnectionLimit(); got != 4 {
		t.Fatalf("a new agreement has %d connections; want 4", got)
	}
	want := peers.Outbound{Address: "news.example.net:119", Username: "feed-out", Password: "fixture-secret",
		TLSMode: "starttls", TLSCA: "ca.pem", TLSName: "tls.example.net", Connections: 16}
	// An empty address, username and password keep the agreement's own.
	if got := set(t, "feed", "", "", "", "connections", "16"); got != want {
		t.Fatalf("changing only the connections gave %+v; want %+v", got, want)
	}
	if got := set(t, full...); got != want {
		t.Fatalf("leaving the connections out gave %+v; want %+v", got, want)
	}

	for _, value := range []string{"0", "17", "-1", "", "many", "2.5"} {
		_, err := management.OutboundPeer(registry, append(full, "connections", value))
		if err == nil || !strings.Contains(err.Error(), "range 1–16") {
			t.Errorf("connections %q gave the error %v; want one that names the range", value, err)
		}
	}
	for _, name := range []string{"unknown", "plain"} {
		withPlain, err := registry.WithPeer(peers.Peer{Name: "plain"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := management.OutboundPeer(withPlain, []string{name, "", "", "", "connections", "2"}); err == nil || !strings.Contains(err.Error(), "no outbound agreement") {
			t.Errorf("changing the connections of %s gave %v; want no outbound agreement", name, err)
		}
	}
}

// TestOutboundConnectionsInThePeerFile checks that the number is saved in
// identity.yaml and read back, that a file without it means 4, and that a
// hand-edited number out of range is refused, 0 too.
func TestOutboundConnectionsInThePeerFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "feed", "identity.yaml")
	outbound := peers.Outbound{Address: "news.example.net:119", Username: "feed-out", Password: "fixture-secret"}
	save := func(t *testing.T) string {
		t.Helper()
		registry, err := management.LoadPeerRegistry(root, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := management.SavePeer(root, registry, peers.Peer{Name: "feed", Outbound: &outbound}); err != nil {
			t.Fatal(err)
		}
		document, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(document)
	}
	load := func(t *testing.T) int {
		t.Helper()
		registry, err := management.LoadPeerRegistry(root, false)
		if err != nil {
			t.Fatal(err)
		}
		peer, _ := registry.Lookup("feed")
		return peer.Outbound.ConnectionLimit()
	}

	if document := save(t); strings.Contains(document, "connections") {
		t.Fatalf("the default was written to the file:\n%s", document)
	}
	if got := load(t); got != 4 {
		t.Fatalf("a file without connections loads as %d; want 4", got)
	}
	outbound.Connections = 8
	document := save(t)
	if got := load(t); got != 8 {
		t.Fatalf("loaded %d connections; want 8", got)
	}
	for _, value := range []string{"0", "17", "-1", "many"} {
		edited := strings.Replace(document, "connections: 8", "connections: "+value, 1)
		if edited == document {
			t.Fatalf("the file has no connections: 8:\n%s", document)
		}
		if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := management.LoadPeerRegistry(root, false)
		if err == nil || !strings.Contains(err.Error(), "range 1–16") || !strings.Contains(err.Error(), path) {
			t.Errorf("connections: %s gave the error %v; want one that names the file and the range", value, err)
		}
	}
}

// The latest failure is in both forms, and missing without one.
func TestPeerStatusShowsTheLastFailure(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 45, 0, 99, time.FixedZone("", 3600))
	for _, c := range []struct {
		failure    *counters.DeliveryFailure
		text, json string
	}{
		{nil, "\noutbound in flight: 0\n", ""},
		{&counters.DeliveryFailure{At: at, Step: counters.StepLogin, Text: "status 481"},
			"\noutbound last failure: 2026-12-30T11:45:00Z, login: status 481\noutbound last failure state: the peer has answered no offer since\n",
			`"outbound_last_failure":{"at":"2026-12-30T11:45:00Z","step":"login","error":"status 481","over":false}`},
		{&counters.DeliveryFailure{At: at, Step: counters.StepTimeout, Text: "no\nanswer", Over: true},
			"11:45:00Z, timeout: no answer\noutbound last failure state: over, the peer has answered offers since\n", `"over":true`},
	} {
		status := management.PeerStatus{PeerDirections: management.DirectionsOf(peers.Peer{Name: "feed"}), OutboundLastFailure: management.DeliveryFailureOf(c.failure)}
		data, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		if text := status.Text(); !strings.HasSuffix(text, c.text) || !strings.Contains(string(data), c.json) || c.failure == nil && strings.Contains(string(data), "failure") {
			t.Errorf("%+v is\n%s%s", c.failure, text, data)
		}
	}
}

// TestPeerStatusShowsTheConnections checks the open and the agreed number in
// both forms of peer status.
func TestPeerStatusShowsTheConnections(t *testing.T) {
	outbound := &peers.Outbound{Address: "news.example.net:119", Username: "feed-out", Password: "fixture-secret"}
	for _, c := range []struct {
		connections peers.Connections
		open        int
		text        string
		json        []string
	}{
		{0, 0, "\noutbound connections: 0 open, at most 4\n", []string{`"connections":4`, `"outbound_open_connections":0`}},
		{0, 1, "\noutbound connections: 1 open, at most 4\n", []string{`"connections":4`, `"outbound_open_connections":1`}},
		{7, 3, "\noutbound connections: 3 open, at most 7\n", []string{`"connections":7`, `"outbound_open_connections":3`}},
	} {
		outbound.Connections = c.connections
		status := management.PeerStatus{PeerDirections: management.DirectionsOf(peers.Peer{Name: "feed", Outbound: outbound}),
			OutboundOpenConnections: c.open}
		if text := status.Text(); !strings.Contains(text, c.text) {
			t.Errorf("peer status text %q lacks %q", text, c.text)
		}
		data, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range c.json {
			if !strings.Contains(string(data), want) {
				t.Errorf("peer status JSON %s lacks %s", data, want)
			}
		}
	}
	status := management.PeerStatus{PeerDirections: management.DirectionsOf(peers.Peer{Name: "idle"})}
	if text := status.Text(); strings.Contains(text, "connections") {
		t.Errorf("status of a peer without an outbound agreement shows connections: %q", text)
	}
}

// Only true begins a pause. Whoever wants to end one learns how.
func TestASetDoesNotEndAPause(t *testing.T) {
	feed := registryOf(t, peers.Peer{Name: "feed", OutboundPaused: true,
		Outbound: &peers.Outbound{Address: "news.example.net:119", Username: "feed-out", Password: "fixture-secret"}})
	_, err := management.OutboundPeer(feed, []string{"feed", "", "", "", "paused", "false"})
	old := registryOf(t, peers.Peer{Name: "old", OutboundPaused: true, Legacy: &peers.Legacy{Outbound: &peers.LegacyOutbound{Host: "old.example.net", Port: 119}}})
	_, legacyErr := management.LegacyOutboundPeer(old, []string{"old", "paused", "false"})
	for _, err := range []error{err, legacyErr} {
		if err == nil || !strings.Contains(err.Error(), "gonn peer resume ends a pause") {
			t.Errorf("paused=false gave the error %v", err)
		}
	}
}

// The setting for the spam filter is saved, shown and taken back.
func TestPeerWithSpam(t *testing.T) {
	root := t.TempDir()
	registry, err := peers.NewRegistry([]peers.Peer{{Name: "feed"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		value  string
		report bool
	}{{"report", true}, {"check", false}} {
		peer, err := management.PeerWithSpam(registry, []string{"feed", c.value})
		if err != nil {
			t.Fatal(err)
		}
		if registry, err = management.SavePeer(root, registry, peer); err != nil {
			t.Fatal(err)
		}
		saved, err := management.ReadPeer(filepath.Join(root, "feed", "identity.yaml"))
		if err != nil || saved.SpamReportOnly != c.report {
			t.Errorf("%s: saved %t, %v", c.value, saved.SpamReportOnly, err)
		}
		status := management.PeerStatus{PeerDirections: management.DirectionsOf(peer)}
		if status.SpamReportOnly != c.report || !strings.Contains(status.Text(), "\nspam filter: "+c.value+"\n") {
			t.Errorf("%s: %+v\n%s", c.value, status, status.Text())
		}
	}
	for _, args := range [][]string{{"feed"}, {"feed", "off"}, {"other", "report"}} {
		if _, err := management.PeerWithSpam(registry, args); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
}
