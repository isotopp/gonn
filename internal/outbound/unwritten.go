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
// older ones. Meanwhile the entries stay taken. It is lost when gonn stops: the
// peer then gets a second offer of what it has, which it refuses.
type unwritten struct {
	mu sync.Mutex
	// settled entries are done, and leave the queue when it can be written.
	settled map[int64]queue.Entry
	// deferred entries are offered again at their time. They need no write.
	deferred map[queue.Entry]time.Time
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
		u.deferred = make(map[queue.Entry]time.Time)
	}
	for _, entry := range entries {
		u.deferred[entry] = until
	}
	return nil
}

// write releases the deferred entries whose time has come, and removes the
// settled ones from the queue, as far as it can. It returns an error if there
// are too many to go on without.
func (u *unwritten) write(ctx context.Context, peer string, store *queue.Store, now time.Time) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	for entry, until := range u.deferred {
		if !until.After(now) {
			store.Release([]queue.Entry{entry})
			delete(u.deferred, entry)
		}
	}
	if len(u.settled) == 0 {
		return nil
	}
	for entries := range slices.Chunk(slices.Collect(maps.Values(u.settled)), outboundDeliveryBatch) {
		if err := store.Settle(ctx, entries); err != nil {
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

// onlyFull returns err unless it says that the disk is full.
func onlyFull(err error) error {
	if admissionstate.Classify(err) == admissionstate.Temporary {
		return nil
	}
	return err
}
