package management_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gonn/internal/management"
	"gonn/internal/peers"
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
