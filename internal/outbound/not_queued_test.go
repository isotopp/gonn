package outbound

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/spool"
)

// An I/O error stops queuing for the peer at the first article, and is reported
// once. Every article for the peer counts as not queued from then on. Another
// peer's queue is not touched.
func TestBrokenQueueFailsOnceAndCountsEveryArticle(t *testing.T) {
	subscription, err := peers.CompileEffectiveSubscription("*", "*")
	if err != nil {
		t.Fatal(err)
	}
	var entries []peers.Peer
	for _, name := range []string{"broken", "fine"} {
		entries = append(entries, peers.Peer{
			Name:         name,
			Outbound:     &peers.Outbound{Address: "127.0.0.1:1", Username: "u", Password: "fixture"},
			Subscription: peers.Subscription{Allowed: "*", Requested: "*", Effective: subscription},
		})
	}
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var failures []error
	s := New(Options{
		QueueRoot: t.TempDir(), Flow: peerflow.New(registry), Settings: Settings{Registry: registry},
		QueueOptions: func(peer string) (options peerqueue.Options) {
			if peer == "broken" {
				options.Write = func(*os.File, []byte) (int, error) { return 0, syscall.EIO }
			}
			return options
		},
		OnQueueFailure: func(peer string, err error) {
			mu.Lock()
			defer mu.Unlock()
			if peer != "broken" {
				t.Errorf("queue failure reported for %s", peer)
			}
			failures = append(failures, err)
		},
	})
	t.Cleanup(func() { _ = s.Close() })

	for i := range 3 {
		s.Enqueue("up", article.Parsed{
			MessageID: fmt.Sprintf("<%d@not-queued.test>", i), Newsgroups: []string{"local.test"},
		}, spool.Token{}, time.Now())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(failures) != 1 || !errors.Is(failures[0], syscall.EIO) {
		t.Fatalf("queue failures %v; want one, the I/O error", failures)
	}
	if got := s.PeerCounters("broken").NotQueued; got != 3 {
		t.Fatalf("broken not queued %d; want 3", got)
	}
	if got := s.PeerCounters("fine").NotQueued; got != 0 {
		t.Fatalf("fine not queued %d; want 0", got)
	}
	waiting, err := s.Waiting("fine")
	if err != nil || waiting != 3 {
		t.Fatalf("fine waiting %d, %v; want 3", waiting, err)
	}
}

// An open that fails for another reason, here a file where the directory of the
// queue should be, is retried for each article and does not fail
// the queue; each article still counts as not queued.
func TestQueueThatCannotBeOpenedIsRetried(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "down"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	subscription, err := peers.CompileEffectiveSubscription("*", "*")
	if err != nil {
		t.Fatal(err)
	}
	registry, err := peers.NewRegistry([]peers.Peer{{
		Name:         "down",
		Outbound:     &peers.Outbound{Address: "127.0.0.1:1", Username: "u", Password: "fixture"},
		Subscription: peers.Subscription{Allowed: "*", Requested: "*", Effective: subscription},
	}})
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("no failure")
	s := New(Options{
		QueueRoot: root, Flow: peerflow.New(registry), Settings: Settings{Registry: registry},
		OnQueueFailure: func(_ string, err error) { failed = err },
	})
	t.Cleanup(func() { _ = s.Close() })
	for i := range 2 {
		s.Enqueue("up", article.Parsed{
			MessageID: fmt.Sprintf("<%d@retried.test>", i), Newsgroups: []string{"local.test"},
		}, spool.Token{}, time.Now())
	}
	if failed.Error() != "no failure" {
		t.Fatalf("the queue failed: %v", failed)
	}
	if got := s.PeerCounters("down").NotQueued; got != 2 {
		t.Fatalf("not queued %d; want 2", got)
	}
}
