package outbound

import (
	"net"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

// A legacy peer has a queue like any other. Until gonn can feed it without a
// login, the queue waits and nothing connects.
func TestLegacyPeerHasAQueueAndNoConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	everything, err := peers.CompileEffectiveSubscription("*", "*")
	if err != nil {
		t.Fatal(err)
	}
	host, port, err := peers.ParseLegacyAddress(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	registry, err := peers.NewRegistry([]peers.Peer{{
		Name: "inn", Subscription: peers.Subscription{Effective: everything},
		Legacy: &peers.Legacy{Outbound: &peers.LegacyOutbound{Host: host, Port: port, QueueWindow: time.Hour}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{
		QueueRoot: t.TempDir(), Flow: peerflow.New(registry), Settings: Settings{Registry: registry, TransitEnabled: true},
		Storage: storage.Fixed(storage.Configuration{}, map[string]*spool.Buffer{}, nil),
	})
	t.Cleanup(func() { _ = s.Close() })
	enqueue := func(id string, at time.Time) {
		s.Enqueue("source", article.Parsed{MessageID: id, Newsgroups: []string{"local.test"}}, spool.Token{}, at)
	}
	waiting := func(want int) {
		t.Helper()
		if n, err := s.Waiting("inn"); n != want || err != nil {
			t.Errorf("%d wait, %v; want %d", n, err, want)
		}
	}

	if s.attach(t.Context(), "inn") != nil {
		t.Error("a delivery worker attached to a legacy peer")
	}
	enqueue("<1@test>", time.Now())
	ticks := make(chan time.Time, 2)
	ticks <- time.Now()
	ticks <- time.Now()
	close(ticks)
	s.Run(t.Context(), time.Now, ticks)
	_ = listener.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Millisecond))
	if conn, err := listener.Accept(); err == nil {
		conn.Close()
		t.Error("gonn connected to a legacy peer")
	}
	waiting(1)

	if n, err := s.Purge("inn"); n != 1 || err != nil {
		t.Errorf("Purge = %d, %v; want 1", n, err)
	}
	waiting(0)

	peer, _ := registry.Lookup("inn")
	now := time.Now()
	if got := now.Sub(queueCutoff(peer, now)); got != time.Hour {
		t.Errorf("the queue window is %v; want that of the agreement", got)
	}
}
