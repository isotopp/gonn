package outbound

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spool"
)

// QueueDir is the directory of the peer queues in the storage directory.
const QueueDir = "queues"

// queues holds the open queue of each peer.
type queues struct {
	root string
	// options, if set, returns the options of a peer's queue.
	options func(peer string) peerqueue.Options
	// dropped counts entries that the queue settled by itself.
	dropped func(peer string, expired, gone int)
	// registered reports whether the published registry has the peer. Only
	// then is a queue made.
	registered func(peer string) bool
	mu         sync.Mutex
	slots      map[string]*queueSlot
}

type queueSlot struct {
	mu    sync.Mutex
	queue *peerqueue.Queue // nil until it is open
	// discarded is set while the peer is being removed or made: the queue is
	// closed and its directory deleted, and it does not open again until
	// ForgetQueue drops the slot.
	discarded bool

	// stopped holds the permanent failure that stopped queuing for the
	// peer until a restart, and full is set while appends fail for lack of
	// space. Both are used without the lock.
	stopped atomic.Pointer[error]
	full    atomic.Bool
}

// dir returns the directory of the peer's queue.
func (q *queues) dir(peer string) string {
	return filepath.Join(q.root, peer)
}

// slot returns the peer's slot, making it if needed.
func (q *queues) slot(peer string) *queueSlot {
	q.mu.Lock()
	defer q.mu.Unlock()
	slot := q.slots[peer]
	if slot == nil {
		slot = &queueSlot{}
		q.slots[peer] = slot
	}
	return slot
}

// open returns the peer's queue, opening it on first use. Without create it
// returns nil when the peer has no queue yet. With it, open makes the directory
// of the queues if this is the first one; the first append makes the queue's own.
// A failed open can be tried again, and affects no other peer's queue.
func (q *queues) open(peer string, create bool) (*peerqueue.Queue, error) {
	if !peers.ValidName(peer) {
		return nil, errors.New("invalid peer name for outbound queue")
	}
	slot := q.slot(peer)
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.discarded {
		return nil, errors.New("outbound queue is discarded: its peer is being removed or made")
	}
	if slot.queue != nil {
		return slot.queue, nil
	}
	if create {
		// An append can still read the registry from before a removal. The
		// peer leaves the published one before its queue is discarded, so
		// under the slot's lock this check keeps the queue from coming back.
		if !q.registered(peer) {
			return nil, errors.New("no outbound queue is made: its peer is removed")
		}
		if err := q.makeRoot(); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(q.dir(peer)); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var options peerqueue.Options
	if q.options != nil {
		options = q.options(peer)
	}
	options.Dropped = func(expired, gone int) { q.dropped(peer, expired, gone) }
	queue, err := peerqueue.Open(q.dir(peer), options)
	if err != nil {
		return nil, err
	}
	slot.queue = queue
	return queue, nil
}

// makeRoot makes the directory of the queues. The queues sync all that is in it.
func (q *queues) makeRoot() error {
	if err := os.Mkdir(q.root, 0700); errors.Is(err, os.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	return sitefile.SyncDirectory(filepath.Dir(q.root))
}

func (q *queues) list() []OpenQueue {
	q.mu.Lock()
	defer q.mu.Unlock()
	var open []OpenQueue
	for peer, slot := range q.slots {
		slot.mu.Lock()
		if slot.queue != nil {
			open = append(open, OpenQueue{Peer: peer, Queue: slot.queue})
		}
		slot.mu.Unlock()
	}
	slices.SortFunc(open, func(a, b OpenQueue) int { return strings.Compare(a.Peer, b.Peer) })
	return open
}

func (q *queues) close() error {
	var err error
	for _, open := range q.list() {
		err = errors.Join(err, open.Queue.Close())
	}
	return err
}

// Enqueue queues an accepted article, whose body is at token, for every
// downstream whose effective subscription matches it, which is not its source,
// and none of whose Path identities is one of the article's (RFC 5537 section
// 3.6). A queue that cannot take it is skipped; the article stays accepted, and
// is counted as not queued for the peer. An append that fails for lack of
// space is logged once while such failures last. One that fails permanently, with
// an I/O error say, stops queuing for the peer until a restart. Any other failure
// is logged for each article.
func (s *Service) Enqueue(source string, parsed article.Parsed, token spool.Token, at time.Time) {
	entry := peerqueue.Entry{QueuedAt: at, Token: token, MessageID: parsed.MessageID}
	for _, peer := range s.current().Registry.Entries() {
		if !peer.HasOutbound() || peer.Name == source || parsed.PathNames(peer.Identities()) ||
			!peer.Subscription.Effective.MatchAny(parsed.Newsgroups) {
			continue
		}
		slot := s.queues.slot(peer.Name)
		if slot.stopped.Load() != nil {
			s.stats.ForPeer(peer.Name).NotQueued()
			continue
		}
		queue, err := s.queues.open(peer.Name, true)
		if err == nil {
			err = queue.Append(entry)
		}
		if err == nil {
			if slot.full.Load() && slot.full.CompareAndSwap(true, false) {
				slog.Info("outbound queue appends resumed", "peer", peer.Name)
			}
			s.wake.notify(peer.Name)
			continue
		}
		s.stats.ForPeer(peer.Name).NotQueued()
		switch kind := admissionstate.Classify(err); {
		case kind == admissionstate.Permanent:
			s.FailQueue(peer.Name, err)
		case kind != admissionstate.Temporary || slot.full.CompareAndSwap(false, true):
			slog.Warn("append outbound queue after article acceptance", "peer", peer.Name, "message-id", parsed.MessageID, "error", err)
		}
	}
}

// FailQueue stops queuing for the peer until a restart, logs it once, and
// reports it to OnQueueFailure. The sync round calls it when the queue's sync fails.
func (s *Service) FailQueue(peer string, err error) {
	if !s.queues.slot(peer).stopped.CompareAndSwap(nil, &err) {
		return
	}
	slog.Error("outbound queue failed, queuing stopped until a restart", "peer", peer, "error", err)
	if s.onQueueFailure != nil {
		s.onQueueFailure(peer, err)
	}
}

// DiscardQueue closes the named peer's queue, if open, deletes its directory,
// and keeps it from opening again until ForgetQueue. The caller removes the
// peer from the published registry and stops its delivery worker first, so
// nothing else uses the queue. An error names a file that is left.
func (s *Service) DiscardQueue(peer string) error {
	if !peers.ValidName(peer) {
		return errors.New("invalid peer name for outbound queue")
	}
	slot := s.queues.slot(peer)
	slot.mu.Lock()
	defer slot.mu.Unlock()
	slot.discarded = true
	if slot.queue != nil {
		_ = slot.queue.Close() // What it cannot save is deleted.
		slot.queue = nil
	}
	return os.RemoveAll(s.queues.dir(peer))
}

// DiscardLeftQueue deletes a queue that an earlier peer left under the name of
// a new one, and logs that it did. The caller makes sure that nothing uses the
// queue, as for DiscardQueue, and publishes the new peer afterwards. After an
// error it must not: the peer would get what is left of the queue.
func (s *Service) DiscardLeftQueue(peer string) error {
	defer s.ForgetQueue(peer)
	dir := s.queues.dir(peer)
	_, missing := os.Lstat(dir)
	if err := s.DiscardQueue(peer); err != nil {
		return fmt.Errorf("delete the queue left by an earlier peer %q: %w", peer, err)
	}
	if missing == nil {
		slog.Info("deleted the queue left by an earlier peer", "peer", peer, "directory", dir)
	}
	return nil
}

// ForgetQueue drops the named peer's queue slot after DiscardQueue, once
// the peer is gone or restored, so the next use of the name opens its queue
// afresh, empty after a removal.
func (s *Service) ForgetQueue(peer string) {
	s.queues.mu.Lock()
	defer s.queues.mu.Unlock()
	delete(s.queues.slots, peer)
}

// FindQueues opens the queues that exist, so that counting a long backlog does
// not hold up the first article for its peer. It logs a warning for each queue
// whose peer is not in the registry: somebody deleted the peer's directory by
// hand, or the site directory is incomplete. Such a queue stays, because the
// peer may come back.
func (s *Service) FindQueues() {
	found, err := os.ReadDir(s.queues.root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("look for outbound queues", "error", err)
	}
	for _, entry := range found {
		peer := entry.Name()
		if !entry.IsDir() || !peers.ValidName(peer) {
			continue
		}
		if !s.registered(peer) {
			slog.Warn("outbound queue without a peer, it is kept", "peer", peer, "directory", s.queues.dir(peer))
		} else if _, err := s.queues.open(peer, false); err != nil {
			slog.Warn("open outbound queue", "peer", peer, "error", err) // Its next use tries again.
		}
	}
}
