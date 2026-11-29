package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gonn/internal/article"
	"gonn/internal/peers"
	"gonn/internal/queue"
)

const outboundQueueFile = "outbound.sqlite"

type outboundQueues struct {
	root   string
	mu     sync.Mutex
	stores map[string]*queue.Store
}

func newOutboundQueues(root string) *outboundQueues {
	return &outboundQueues{root: root, stores: make(map[string]*queue.Store)}
}

// forPeer lazily opens an independent queue database. Failed opens can be
// retried without discarding any other peer's queue.
func (q *outboundQueues) forPeer(ctx context.Context, peer string) (*queue.Store, error) {
	return q.openPeer(ctx, peer, true)
}

func (q *outboundQueues) existingForPeer(ctx context.Context, peer string) (*queue.Store, error) {
	return q.openPeer(ctx, peer, false)
}

func (q *outboundQueues) openPeer(ctx context.Context, peer string, create bool) (*queue.Store, error) {
	if !peers.ValidName(peer) {
		return nil, errors.New("invalid peer name for outbound queue")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if store := q.stores[peer]; store != nil {
		return store, nil
	}
	filename := filepath.Join(q.root, peer, outboundQueueFile)
	if !create {
		if _, err := os.Stat(filename); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	store, err := queue.Open(ctx, filename)
	if err != nil {
		return nil, err
	}
	q.stores[peer] = store
	return store, nil
}

func (q *outboundQueues) close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	var err error
	for _, store := range q.stores {
		err = errors.Join(err, store.Close())
	}
	return err
}

func (s *controlServer) enqueueRetained(ctx context.Context, source string, parsed article.Parsed, at time.Time) {
	s.mu.Lock()
	registry := s.peers
	s.mu.Unlock()
	visited := make(map[string]bool, len(parsed.Path)+1)
	visited[strings.ToLower(source)] = true
	for _, name := range parsed.Path {
		visited[strings.ToLower(name)] = true
	}

	for _, peer := range registry.Entries() {
		if peer.Outbound == nil || visited[peer.Name] || !peer.Subscription.Effective.MatchAny(parsed.Newsgroups) {
			continue
		}
		store, err := s.queues.forPeer(ctx, peer.Name)
		if err != nil {
			slog.Warn("open outbound queue after article acceptance", "peer", peer.Name, "message-id", parsed.MessageID, "error", err)
			continue
		}
		if err := store.Enqueue(ctx, parsed.MessageID, at, at.Add(-peer.Outbound.QueueRetention())); err != nil {
			slog.Warn("append outbound queue after article acceptance", "peer", peer.Name, "message-id", parsed.MessageID, "error", err)
		}
	}
}
