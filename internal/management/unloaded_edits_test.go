package management_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
)

const notLoaded = " has changes that are not loaded yet; run gonn reload, or undo them"

// A peer that somebody wrote by hand and did not load yet is not overwritten by
// a command that makes a peer of that name. A deleted file is made again.
func TestSavePeerKeepsAFileThatIsNotLoaded(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "feed", "identity.yaml")
	peer := peers.Peer{Name: "feed", Outbound: &peers.Outbound{Address: "news.example.net:563", Username: "out", Password: "fixture-secret"}}
	registry, err := management.SavePeer(root, peers.Registry{}, peer)
	if err != nil {
		t.Fatal(err)
	}
	for what, known := range map[string]peers.Registry{"unknown": {}, "changed": registry} {
		const edited = "outbound-paused: true\noutbound:\n  address: other.example.net:563\n  username: out\n  password: fixture-secret\n"
		if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := management.SavePeer(root, known, peer); err == nil || err.Error() != path+notLoaded {
			t.Errorf("%s peer: %v", what, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != edited {
			t.Errorf("%s peer: %v\n%s", what, err, data)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := management.SavePeer(root, registry, peer); err != nil {
		t.Errorf("without the file: %v", err)
	}
	if saved, err := management.ReadPeer(path); err != nil || saved.Outbound.Address != "news.example.net:563" {
		t.Errorf("saved %+v, %v", saved.Outbound, err)
	}
}

// A subscription file is one value, which a command replaces. It is refused if
// that loses valid patterns that are not loaded.
func TestSubscriptionFileThatIsNotLoaded(t *testing.T) {
	root := t.TempDir()
	loaded, err := management.SavePeer(root, peers.Registry{}, peers.Peer{
		Name: "feed", Outbound: &peers.Outbound{Address: "news.example.net:563", Username: "out", Password: "fixture-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "feed", management.PeerAllowedFile)
	for _, test := range []struct {
		file    string
		refused bool
	}{
		{"groups: local.edited\n", true},
		{"groups: local.set\n", false}, // What the command sets.
		{"groups: comp..bad\n", false}, // Never in use, also not after a start.
	} {
		if err := os.WriteFile(path, []byte(test.file), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := management.UpdateSubscription(root, loaded, []string{"feed", "local.set"}, true)
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if test.refused && (err == nil || !strings.Contains(err.Error(), notLoaded) || string(data) != test.file) {
			t.Errorf("%q: %v, now %q", test.file, err, data)
		}
		if !test.refused && (err != nil || string(data) != "groups: local.set\n") {
			t.Errorf("%q: %v, now %q", test.file, err, data)
		}
	}
}
