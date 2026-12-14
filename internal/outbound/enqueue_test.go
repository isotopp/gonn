package outbound

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
)

// TestEnqueueSkipsPeersNamedInPath checks the loop check: an article is not
// queued for a peer when any of the peer's Path identities is one of the
// article's, compared without case; a peer without a list is known by its
// name (RFC 5537 section 3.6).
func TestEnqueueSkipsPeersNamedInPath(t *testing.T) {
	subscription, err := peers.CompileEffectiveSubscription("*", "*")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	var entries []peers.Peer
	for name, identities := range map[string][]string{
		"several":   {"news.several.example", "old.several.example"},
		"one":       {"news.one.example"},
		"none":      nil,
		"bystander": {"news.bystander.example"},
		"source":    nil,
		"tail":      nil,
	} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, peers.Peer{
			Name:           name,
			Outbound:       &peers.Outbound{Address: "127.0.0.1:1", Username: "u", Password: "fixture"},
			PathIdentities: identities,
			Subscription:   peers.Subscription{Effective: subscription},
		})
	}
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{QueueRoot: root, Flow: peerflow.New(registry), Settings: Settings{Registry: registry}})
	t.Cleanup(func() { _ = s.Close() })

	// "one" (the name of a peer with a list) and the tail do not count.
	raw := "Path: OLD.Several.Example!news.one.example!NONE!one!tail\r\n" +
		"From: Poster <poster@example.net>\r\n" +
		"Newsgroups: local.test\r\n" +
		"Subject: Loop check\r\n" +
		"Message-ID: <loop-check@example.net>\r\n" +
		"Date: Mon, 14 Dec 2026 10:00:00 +0000\r\n" +
		"\r\nBody\r\n"
	parsed, err := article.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s.Enqueue(t.Context(), "source", parsed, time.Now())

	var queued []string
	for _, open := range s.OpenQueues() {
		waiting, err := open.Store.Newest(t.Context(), time.Time{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(waiting) == 1 {
			queued = append(queued, open.Peer)
		}
	}
	if want := []string{"bystander", "tail"}; !slices.Equal(queued, want) {
		t.Fatalf("queued for %q; want %q", queued, want)
	}
}
