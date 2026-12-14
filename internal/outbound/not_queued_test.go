package outbound

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/admissionstate"
	"gonn/internal/article"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
)

// A corrupt queue database fails the queue at the first article for the
// peer, once, as a permanent append failure does, and every article for
// the peer counts as not queued from then on. Another peer's queue is not
// touched.
func TestCorruptQueueFailsOnceAndCountsEveryArticle(t *testing.T) {
	root := t.TempDir()
	subscription, err := peers.CompileEffectiveSubscription("*", "*")
	if err != nil {
		t.Fatal(err)
	}
	var entries []peers.Peer
	for _, name := range []string{"broken", "fine"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, peers.Peer{
			Name:         name,
			Outbound:     &peers.Outbound{Address: "127.0.0.1:1", Username: "u", Password: "fixture"},
			Subscription: peers.Subscription{Allowed: "*", Requested: "*", Effective: subscription},
		})
	}
	if err := os.WriteFile(filepath.Join(root, "broken", QueueFile), bytes.Repeat([]byte("garbage!"), 16), 0o600); err != nil {
		t.Fatal(err)
	}
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var failures []error
	s := New(Options{
		QueueRoot: root, Flow: peerflow.New(registry), Settings: Settings{Registry: registry},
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
		s.Enqueue(t.Context(), "up", article.Parsed{
			MessageID: fmt.Sprintf("<%d@not-queued.test>", i), Newsgroups: []string{"local.test"},
		}, time.Now())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(failures) != 1 || admissionstate.Classify(failures[0]) != admissionstate.Permanent ||
		!strings.Contains(failures[0].Error(), "file is not a database") {
		t.Fatalf("queue failures %v; want one permanent failure for the corrupt file", failures)
	}
	if got := s.PeerCounters(t.Context(), "broken").NotQueued; got != 3 {
		t.Fatalf("broken not queued %d; want 3", got)
	}
	if got := s.PeerCounters(t.Context(), "fine").NotQueued; got != 0 {
		t.Fatalf("fine not queued %d; want 0", got)
	}
	waiting, err := s.Waiting(t.Context(), "fine")
	if err != nil || waiting != 3 {
		t.Fatalf("fine waiting %d, %v; want 3", waiting, err)
	}
}

// An open that fails for another reason, here a directory where the
// database file should be, is retried for each article and does not fail
// the queue; each article still counts as not queued.
func TestQueueThatCannotBeOpenedIsRetried(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "down", QueueFile), 0o700); err != nil {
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
		s.Enqueue(t.Context(), "up", article.Parsed{
			MessageID: fmt.Sprintf("<%d@retried.test>", i), Newsgroups: []string{"local.test"},
		}, time.Now())
	}
	if failed.Error() != "no failure" {
		t.Fatalf("the queue failed: %v", failed)
	}
	if got := s.PeerCounters(t.Context(), "down").NotQueued; got != 2 {
		t.Fatalf("not queued %d; want 2", got)
	}
}
