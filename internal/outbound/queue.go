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
	"sync/atomic"
	"time"

	"gonn/internal/admissionstate"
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
	path  string // of the database file, set with store
	// stopped holds the permanent failure that stopped queuing for the
	// peer until a restart, and full is set while appends fail for lack of
	// space. Enqueue reads both without the lock.
	stopped atomic.Pointer[error]
	full    atomic.Bool
}

func newQueues(root string, options queue.Options, perPeer func(string, queue.Options) queue.Options) *queues {
	return &queues{root: root, options: options, perPeer: perPeer, slots: make(map[string]*queueSlot)}
}

// forPeer lazily opens an independent queue database. Failed opens can be
// retried without discarding any other peer's queue.
func (q *queues) forPeer(ctx context.Context, peer string) (*queue.Store, error) {
	slot, err := q.openPeer(ctx, peer, true)
	if err != nil {
		return nil, err
	}
	return slot.store, nil
}

func (q *queues) existingForPeer(ctx context.Context, peer string) (*queue.Store, error) {
	slot, err := q.openPeer(ctx, peer, false)
	if err != nil || slot == nil {
		return nil, err
	}
	return slot.store, nil
}

// slot returns the peer's slot, making it if needed.
func (q *queues) slot(peer string) (*queueSlot, error) {
	if !peers.ValidName(peer) {
		return nil, errors.New("invalid peer name for outbound queue")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	slot := q.slots[peer]
	if slot == nil {
		slot = &queueSlot{}
		q.slots[peer] = slot
	}
	return slot, nil
}

// openPeer returns the peer's slot with its queue open. Without create it
// returns nil when the peer has no queue database yet.
func (q *queues) openPeer(ctx context.Context, peer string, create bool) (*queueSlot, error) {
	slot, err := q.slot(peer)
	if err != nil {
		return nil, err
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.store != nil {
		return slot, nil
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
	slot.store, slot.path = store, filename
	return slot, nil
}

func (q *queues) open() []OpenQueue {
	q.mu.Lock()
	defer q.mu.Unlock()
	var open []OpenQueue
	for peer, slot := range q.slots {
		slot.mu.Lock()
		if slot.store != nil {
			open = append(open, OpenQueue{Peer: peer, Store: slot.store, Path: slot.path})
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
// queue that cannot take it is skipped; the article stays accepted. An
// append that fails for lack of space is logged once while such failures
// last. One that fails permanently stops queuing for the peer until a
// restart. Any other failure is logged for each article.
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
		slot *queueSlot
		wait func() error
	}
	var pending []appended
	for _, peer := range registry.Entries() {
		if peer.Outbound == nil || visited[peer.Name] || !peer.Subscription.Effective.MatchAny(parsed.Newsgroups) {
			continue
		}
		slot, err := s.queues.openPeer(ctx, peer.Name, true)
		if err != nil {
			slog.Warn("open outbound queue after article acceptance", "peer", peer.Name, "message-id", parsed.MessageID, "error", err)
			continue
		}
		if slot.stopped.Load() != nil {
			continue
		}
		pending = append(pending, appended{peer.Name, slot, slot.store.EnqueueAsync(ctx, parsed.MessageID, at, at.Add(-peer.Outbound.QueueRetention()))})
	}
	for _, queued := range pending {
		err := queued.wait()
		if err == nil {
			if queued.slot.full.Load() && queued.slot.full.CompareAndSwap(true, false) {
				slog.Info("outbound queue appends resumed", "peer", queued.peer)
			}
			s.wake.notify(queued.peer)
			continue
		}
		switch admissionstate.Classify(err) {
		case admissionstate.Temporary:
			if queued.slot.full.CompareAndSwap(false, true) {
				slog.Warn("append outbound queue after article acceptance", "peer", queued.peer, "message-id", parsed.MessageID, "error", err)
			}
		case admissionstate.Permanent:
			s.stopQueue(queued.peer, queued.slot, err)
		default:
			slog.Warn("append outbound queue after article acceptance", "peer", queued.peer, "message-id", parsed.MessageID, "error", err)
		}
	}
}

// FailQueue stops queuing for the peer until a restart, after its queue
// failed permanently: the sync round calls it when the queue's sync fails.
// A peer whose queue was removed has no slot, and the failure of its
// closed queue in a round that started before the removal is ignored.
func (s *Service) FailQueue(peer string, err error) {
	s.queues.mu.Lock()
	slot := s.queues.slots[peer]
	s.queues.mu.Unlock()
	if slot == nil {
		return
	}
	s.stopQueue(peer, slot, err)
}

// RemoveQueue forgets the named peer's queue database: it syncs and closes
// it, so the peer's directory can be moved, and the next use of the name
// opens a new database. The caller removes the peer from the published
// registry first, so nothing queues for it meanwhile.
func (s *Service) RemoveQueue(ctx context.Context, peer string) error {
	s.queues.mu.Lock()
	slot := s.queues.slots[peer]
	delete(s.queues.slots, peer)
	s.queues.mu.Unlock()
	if slot == nil {
		return nil
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.store == nil {
		return nil
	}
	return errors.Join(slot.store.Sync(ctx), slot.store.Close())
}

// stopQueue stops queuing for the peer, logs it once, and reports it to
// OnQueueFailure.
func (s *Service) stopQueue(peer string, slot *queueSlot, err error) {
	if !slot.stopped.CompareAndSwap(nil, &err) {
		return
	}
	slog.Error("outbound queue failed, queuing stopped until a restart", "peer", peer, "error", err)
	if s.onQueueFailure != nil {
		s.onQueueFailure(peer, err)
	}
}
