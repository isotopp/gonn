package outbound

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/peerflow"
	"gonn/internal/peerqueue"
	"gonn/internal/peers"
)

// TestPublishGatesWorkerAttach checks that a delivery worker attaches only
// while the published settings enable transit, as the daemon's mutex
// ensured before the Service had its own lock.
func TestPublishGatesWorkerAttach(t *testing.T) {
	registry, err := peers.NewRegistry([]peers.Peer{{Name: "down", Outbound: &peers.Outbound{Address: "127.0.0.1:1", Username: "u", Password: "fixture"}}})
	if err != nil {
		t.Fatal(err)
	}
	flow := peerflow.New(registry)
	s := New(Options{QueueRoot: t.TempDir(), Flow: flow, Settings: Settings{Registry: registry}})
	t.Cleanup(func() { _ = s.Close() })

	if link := s.attach(t.Context(), "down"); link != nil {
		t.Fatal("a worker attached while transit is disabled")
	}
	s.Publish(Settings{Registry: registry, TransitEnabled: true})
	link := s.attach(t.Context(), "down")
	if link == nil {
		t.Fatal("no worker attached after transit was enabled")
	}
	if !s.isCurrent(registry.Entries()[0]) {
		t.Fatal("the published settings are not current")
	}
	flow.DetachOutbound("down", link)

	s.Publish(Settings{Registry: registry})
	if s.isCurrent(registry.Entries()[0]) {
		t.Fatal("a worker stays current after transit was disabled")
	}
	if link := s.attach(t.Context(), "down"); link != nil {
		t.Fatal("a worker attached after transit was disabled")
	}
}

// TestOpenQueuesListsOpenedQueuesByPeer checks that only queues opened so
// far are listed, sorted by peer, so the sync round reads them each round. Looking
// for a queue that does not exist makes none.
func TestOpenQueuesListsOpenedQueuesByPeer(t *testing.T) {
	root := filepath.Join(t.TempDir(), "queues")
	registry, err := peers.NewRegistry([]peers.Peer{{Name: "alpha"}, {Name: "zulu"}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{QueueRoot: root, Flow: peerflow.New(registry), Settings: Settings{Registry: registry}})
	t.Cleanup(func() { _ = s.Close() })
	if waiting, err := s.Waiting("alpha"); err != nil || waiting != 0 {
		t.Fatalf("waiting without a queue: %d, %v", waiting, err)
	}
	if open := s.OpenQueues(); len(open) != 0 {
		t.Fatalf("OpenQueues before any open = %v", open)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the directory of the queues before the first one: %v", err)
	}
	opened := map[string]*peerqueue.Queue{}
	for _, peer := range []string{"zulu", "alpha"} {
		if opened[peer], err = s.queues.open(peer, true); err != nil {
			t.Fatal(err)
		}
	}
	open := s.OpenQueues()
	if len(open) != 2 || open[0].Peer != "alpha" || open[1].Peer != "zulu" {
		t.Fatalf("OpenQueues = %+v; want alpha and zulu in order", open)
	}
	for _, q := range open {
		if q.Queue != opened[q.Peer] {
			t.Fatalf("OpenQueues gives another queue for %s", q.Peer)
		}
	}
}

// queueOf opens the queue of a registered peer with one article in it.
func queueOf(t *testing.T, s *Service, peer string) *peerqueue.Queue {
	t.Helper()
	queue, err := s.queues.open(peer, true)
	if err == nil {
		err = queue.Append(peerqueue.Entry{QueuedAt: time.Now(), MessageID: "<a@example.net>"})
	}
	if err != nil {
		t.Fatal(err)
	}
	return queue
}

// TestRemovedPeerGetsNoNewQueue checks that an append that still reads the old
// registry, after peer remove deleted the queue, does not make it again.
func TestRemovedPeerGetsNoNewQueue(t *testing.T) {
	root := filepath.Join(t.TempDir(), "queues")
	registry, err := peers.NewRegistry([]peers.Peer{{Name: "down"}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{QueueRoot: root, Flow: peerflow.New(registry), Settings: Settings{Registry: registry}})
	t.Cleanup(func() { _ = s.Close() })
	old := queueOf(t, s, "down")
	s.Publish(Settings{})
	if err := s.DiscardQueue("down"); err != nil {
		t.Fatal(err)
	}
	s.ForgetQueue("down")
	if err := old.Append(peerqueue.Entry{QueuedAt: time.Now(), MessageID: "<b@example.net>"}); err == nil {
		t.Error("an append to the discarded queue succeeded")
	}
	if err := old.Sync(); err != nil {
		t.Errorf("a round that still has the discarded queue: %v", err)
	}
	if _, err := s.queues.open("down", true); err == nil {
		t.Error("a queue opened for a peer that is not registered")
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Errorf("the removed peer has files in the queue directory: %v, %v", files, err)
	}
}

// TestFindQueuesOpensThoseOfPeers checks that a start opens the queues of peers,
// so a long backlog is counted before the first article, and no other.
func TestFindQueuesOpensThoseOfPeers(t *testing.T) {
	root := t.TempDir()
	settings := func(names ...string) Settings {
		var entries []peers.Peer
		for _, name := range names {
			entries = append(entries, peers.Peer{Name: name})
		}
		registry, err := peers.NewRegistry(entries)
		if err != nil {
			t.Fatal(err)
		}
		return Settings{Registry: registry}
	}
	before := New(Options{QueueRoot: root, Settings: settings("down", "gone")})
	queueOf(t, before, "down")
	queueOf(t, before, "gone")
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	s := New(Options{QueueRoot: root, Settings: settings("down", "new")})
	t.Cleanup(func() { _ = s.Close() })
	s.FindQueues()
	if open := s.OpenQueues(); len(open) != 1 || open[0].Peer != "down" || open[0].Queue.Waiting(0) != 1 {
		t.Errorf("open after the start: %+v; want the queue of down with its article", open)
	}
}
