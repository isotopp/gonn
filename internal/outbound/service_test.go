package outbound

import (
	"os"
	"path/filepath"
	"testing"

	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/queue"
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
// far are listed, sorted by peer, so the sync round reads them each round,
// each with its database file, whose filesystem the free-space check reads.
func TestOpenQueuesListsOpenedQueuesByPeer(t *testing.T) {
	root := t.TempDir()
	registry, err := peers.NewRegistry([]peers.Peer{{Name: "alpha"}, {Name: "zulu"}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{QueueRoot: root, Flow: peerflow.New(registry), Settings: Settings{Registry: registry}})
	t.Cleanup(func() { _ = s.Close() })
	if open := s.OpenQueues(); len(open) != 0 {
		t.Fatalf("OpenQueues before any open = %v", open)
	}
	if missing, err := s.ExistingQueue(t.Context(), "absent"); err != nil || missing != nil {
		t.Fatalf("ExistingQueue(absent) = %v, %v", missing, err)
	}
	opened := map[string]*queue.Store{}
	for _, peer := range []string{"zulu", "alpha"} {
		store, err := s.Queue(t.Context(), peer)
		if err != nil {
			t.Fatal(err)
		}
		opened[peer] = store
	}
	open := s.OpenQueues()
	if len(open) != 2 || open[0].Peer != "alpha" || open[1].Peer != "zulu" {
		t.Fatalf("OpenQueues = %+v; want alpha and zulu in order", open)
	}
	for _, q := range open {
		if q.Store != opened[q.Peer] {
			t.Fatalf("OpenQueues gives another store for %s", q.Peer)
		}
		if want := filepath.Join(root, q.Peer+".sqlite"); q.Path != want {
			t.Fatalf("OpenQueues gives %s the path %q; want %q", q.Peer, q.Path, want)
		}
	}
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
	if _, err := s.Queue(t.Context(), "down"); err != nil {
		t.Fatal(err)
	}
	s.Publish(Settings{})
	if err := s.DiscardQueue("down"); err != nil {
		t.Fatal(err)
	}
	s.ForgetQueue("down")
	if _, err := s.Queue(t.Context(), "down"); err == nil {
		t.Error("a queue opened for a peer that is not registered")
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Errorf("the removed peer has files in the queue directory: %v, %v", files, err)
	}
}
