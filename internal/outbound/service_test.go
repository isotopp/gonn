package outbound

import (
	"testing"

	"gonn/internal/peerflow"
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
	s.Publish(Settings{Registry: registry, TransitEnabled: true, PathIdentity: "gonn.example"})
	link := s.attach(t.Context(), "down")
	if link == nil {
		t.Fatal("no worker attached after transit was enabled")
	}
	if !s.isCurrent(registry.Entries()[0], "gonn.example") {
		t.Fatal("the published settings are not current")
	}
	flow.DetachOutbound("down", link)

	s.Publish(Settings{Registry: registry, PathIdentity: "gonn.example"})
	if s.isCurrent(registry.Entries()[0], "gonn.example") {
		t.Fatal("a worker stays current after transit was disabled")
	}
	if link := s.attach(t.Context(), "down"); link != nil {
		t.Fatal("a worker attached after transit was disabled")
	}
}
