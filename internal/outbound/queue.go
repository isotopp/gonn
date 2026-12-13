package outbound

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gonn/internal/article"
	"gonn/internal/peers"
	"gonn/internal/queue"
)

// QueueFile is the name of a peer's queue database in its peer directory.
const QueueFile = "outbound.sqlite"

// queues holds the open queue database of each peer.
type queues struct {
	root    string
	options queue.Options
	perPeer func(peer string, options queue.Options) queue.Options
	mu      sync.Mutex
	slots   map[string]*queueSlot
}

type queueSlot struct {
	mu    sync.Mutex
	store *queue.Store
}

func newQueues(root string, options queue.Options, perPeer func(string, queue.Options) queue.Options) *queues {
	return &queues{root: root, options: options, perPeer: perPeer, slots: make(map[string]*queueSlot)}
}

// forPeer lazily opens an independent queue database. Failed opens can be
// retried without discarding any other peer's queue.
func (q *queues) forPeer(ctx context.Context, peer string) (*queue.Store, error) {
	return q.openPeer(ctx, peer, true)
}

func (q *queues) existingForPeer(ctx context.Context, peer string) (*queue.Store, error) {
	return q.openPeer(ctx, peer, false)
}

func (q *queues) openPeer(ctx context.Context, peer string, create bool) (*queue.Store, error) {
	if !peers.ValidName(peer) {
		return nil, errors.New("invalid peer name for outbound queue")
	}
	q.mu.Lock()
	slot := q.slots[peer]
	if slot == nil {
		slot = &queueSlot{}
		q.slots[peer] = slot
	}
	q.mu.Unlock()

	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.store != nil {
		return slot.store, nil
	}
	filename := filepath.Join(q.root, peer, QueueFile)
	if !create {
		if _, err := os.Stat(filename); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	options := q.options
	if q.perPeer != nil {
		options = q.perPeer(peer, options)
	}
	store, err := queue.OpenWithOptions(ctx, filename, options)
	if err != nil {
		return nil, err
	}
	slot.store = store
	return store, nil
}

func (q *queues) open() []OpenQueue {
	q.mu.Lock()
	defer q.mu.Unlock()
	var open []OpenQueue
	for peer, slot := range q.slots {
		slot.mu.Lock()
		if slot.store != nil {
			open = append(open, OpenQueue{Peer: peer, Store: slot.store})
		}
		slot.mu.Unlock()
	}
	slices.SortFunc(open, func(a, b OpenQueue) int { return strings.Compare(a.Peer, b.Peer) })
	return open
}

func (q *queues) close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	var err error
	for _, slot := range q.slots {
		slot.mu.Lock()
		if slot.store != nil {
			err = errors.Join(err, slot.store.Close())
		}
		slot.mu.Unlock()
	}
	return err
}

// Enqueue queues an accepted article for every downstream whose effective
// subscription matches it and which is not in its Path or its source. A
// queue that cannot take it is logged and skipped; the article stays
// accepted.
func (s *Service) Enqueue(ctx context.Context, source string, parsed article.Parsed, at time.Time) {
	registry := s.current().Registry
	visited := make(map[string]bool, len(parsed.Path)+1)
	visited[strings.ToLower(source)] = true
	for _, name := range parsed.Path {
		visited[strings.ToLower(name)] = true
	}

	// Hand the article to every matching queue before waiting, so the
	// per-peer writers commit in parallel.
	type appended struct {
		peer string
		wait func() error
	}
	var pending []appended
	for _, peer := range registry.Entries() {
		if peer.Outbound == nil || visited[peer.Name] || !peer.Subscription.Effective.MatchAny(parsed.Newsgroups) {
			continue
		}
		store, err := s.queues.forPeer(ctx, peer.Name)
		if err != nil {
			slog.Warn("open outbound queue after article acceptance", "peer", peer.Name, "message-id", parsed.MessageID, "error", err)
			continue
		}
		pending = append(pending, appended{peer.Name, store.EnqueueAsync(ctx, parsed.MessageID, at, at.Add(-peer.Outbound.QueueRetention()))})
	}
	for _, queued := range pending {
		if err := queued.wait(); err != nil {
			slog.Warn("append outbound queue after article acceptance", "peer", queued.peer, "message-id", parsed.MessageID, "error", err)
			continue
		}
		s.wake.notify(queued.peer)
	}
}
