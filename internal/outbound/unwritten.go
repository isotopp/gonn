package outbound

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"gonn/internal/admissionstate"
	"gonn/internal/queue"
)

// maxUnwritten is how many delivered entries a peer may have that its queue
// could not remove. Delivery to the peer then waits until it can. Each takes
// some hundred bytes.
const maxUnwritten = 10_000

// unwritten remembers what delivery could not write to a peer's queue because
// the disk is full. The entries are still in the queue, and without this
// delivery would offer the newest of them again and again, and never reach the
// older ones. It is lost when gonn stops: the peer then gets a second offer of
// what it has, which it refuses.
type unwritten struct {
	mu sync.Mutex
	// settled entries are done, and leave the queue when it can be written.
	settled map[int64]queue.Entry
	// deferred entries are offered again at their time. They need no write.
	deferred map[int64]time.Time
}

// settle remembers entries that could not be removed because of err. It returns
// an error that remembering does not help against.
func (u *unwritten) settle(peer string, entries []queue.Entry, err error) error {
	if err == nil || admissionstate.Classify(err) != admissionstate.Temporary {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.settled) == 0 {
		u.settled = make(map[int64]queue.Entry)
		slog.Warn("outbound queue cannot be written, delivered articles are remembered until it can", "peer", peer, "error", err)
	}
	for _, entry := range entries {
		u.settled[entry.Sequence] = entry
	}
	return nil
}

// postpone does the same for entries that are offered again at a later time.
func (u *unwritten) postpone(entries []queue.Entry, until time.Time, err error) error {
	if err == nil || admissionstate.Classify(err) != admissionstate.Temporary {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.deferred == nil {
		u.deferred = make(map[int64]time.Time)
	}
	for _, entry := range entries {
		u.deferred[entry.Sequence] = until
	}
	return nil
}

// write removes the settled entries from the queue, as far as it can. It
// returns an error if there are too many to go on without.
func (u *unwritten) write(ctx context.Context, peer string, store *queue.Store, now time.Time) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	maps.DeleteFunc(u.deferred, func(_ int64, until time.Time) bool { return !until.After(now) })
	if len(u.settled) == 0 {
		return nil
	}
	for entries := range slices.Chunk(slices.Collect(maps.Values(u.settled)), outboundDeliveryBatch) {
		if _, err := store.AckAll(ctx, entries); err != nil {
			if admissionstate.Classify(err) != admissionstate.Temporary || len(u.settled) >= maxUnwritten {
				return fmt.Errorf("remove %d delivered articles from the queue: %w", len(u.settled), err)
			}
			return nil
		}
		for _, entry := range entries {
			delete(u.settled, entry.Sequence)
		}
	}
	slog.Info("outbound queue can be written again", "peer", peer)
	return nil
}

// count is how many entries of the queue has finds.
func (u *unwritten) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.settled) + len(u.deferred)
}

// has reports whether an entry in the queue is not to be offered now.
func (u *unwritten) has(entry queue.Entry) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, settled := u.settled[entry.Sequence]
	_, deferred := u.deferred[entry.Sequence]
	return settled || deferred
}

// onlyFull returns err unless it says that the disk is full.
func onlyFull(err error) error {
	if admissionstate.Classify(err) == admissionstate.Temporary {
		return nil
	}
	return err
}
