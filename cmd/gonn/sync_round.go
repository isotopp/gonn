package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/syncround"
	"github.com/isotopp/gonn/internal/walsync"
)

// slowSync is how long the sync of a store may take before the log names it.
const slowSync = 10 * time.Second

// siteRound is the daemon's sync round (ADR 0001 of the durability epic).
// Each round syncs, in this order, every changed cycbuff, active or
// retired, then the article store, then the metadata database with the
// control tables, then every changed peer queue. So what a round has synced is
// complete: an article in the store has its body, and a delivery its article.
// After a power loss, articles filed since can lack their bodies, because the
// article store also syncs its log when it begins a new one. The groups are read at the start of each round, so buffers added by storage sync
// and queues opened for new peers are included from the next round.
//
// The cycbuffs are opened before the round can start, since its groups
// read the open storage. Their Kick goes through the round's pointer, which
// start sets; a kick before that has nothing to sync yet.
type siteRound struct {
	runner atomic.Pointer[syncround.Runner]
}

// spoolOptions returns options that hand the cycbuffs' syncs to the round.
func (r *siteRound) spoolOptions(options spool.Options) spool.Options {
	options.Kick = r.kick
	return options
}

func (r *siteRound) kick() {
	if runner := r.runner.Load(); runner != nil {
		runner.Kick()
	}
}

// start starts rounds every interval over the site's stores. A failed
// sync is permanent: the admission state records it, and a failed queue
// also stops queuing for its peer. A sync that only waits for space is no
// failure: the round returns its error, which keeps the posts that wait for the
// round from being confirmed, and the next round tries again. afterRound, when
// not nil, runs after every round: it looks at the space and the admission state.
func (r *siteRound) start(interval time.Duration, buffers *storage.Manager, history *articles.Store, controls *metadata.Store, queues *outbound.Service, state *admissionstate.Tracker, afterRound func()) *syncround.Runner {
	if interval <= 0 {
		interval = spool.DefaultSyncInterval
	}
	// Failures are kept by the stores themselves: a cycbuff refuses
	// appends, and a database keeps returning its error. Log each store's
	// first failure only, so a failed store does not log every round.
	logged := map[string]bool{} // Only the round's goroutine uses it.
	failed := func(name string, err error) {
		if kind, peer := admissionstate.ParseStore(name); kind == admissionstate.StoreQueue {
			queues.FailQueue(peer, err) // Reports it to the state.
			return
		}
		state.StoreFailed(name, err)
	}
	waiting := map[string]bool{} // The stores that wait for space or files, for the log.
	waited := map[string]bool{}  // Those of this round.
	runner := syncround.Start(syncround.Config{
		Interval: interval,
		Groups: []syncround.Group{
			func() []syncround.Store { return cycbuffStores(buffers.Active().Buffers) },
			func() []syncround.Store { return []syncround.Store{articleRound{store: history}} },
			func() []syncround.Store {
				return []syncround.Store{metadataRound{store: controls}}
			},
			func() []syncround.Store { return queueStores(queues.OpenQueues()) },
		},
		OnFailure: func(name string, err error) {
			// The state of the article store tells whether it waits, and not
			// the error: a sync of it that fails with ENOSPC is a failure.
			waits := checkpointWaits(err)
			if name == admissionstate.ArticlesStore {
				state, _ := history.State()
				waits = state != articles.Failed
			}
			if waits {
				waited[name] = true
				if !waiting[name] {
					waiting[name] = true
					if admissionstate.LacksFiles(err) {
						slog.Warn("sync waits, too many files are open", "store", name, "error", err)
					} else {
						slog.Warn("sync waits for space", "store", name, "error", err)
					}
				}
				return
			}
			delete(waiting, name)
			if !logged[name] {
				logged[name] = true
				slog.Error("sync failed", "store", name, "error", err)
				failed(name, err)
			}
		},
		SlowAfter: slowSync,
		OnSlow:    func(name string) { slog.Warn("sync takes long", "store", name) },
		AfterRound: func() {
			for name := range waiting {
				if !waited[name] {
					delete(waiting, name)
					slog.Info("sync succeeded again", "store", name)
				}
			}
			clear(waited)
			if afterRound != nil {
				afterRound()
			}
		},
	})
	r.runner.Store(runner)
	return runner
}

// postSync is a reader post's wait for a round (reader's SyncNow). It
// returns the round's error less the errors of peer queues. The post is
// durable once the cycbuffs and the article store are: an article
// without its delivery entries is accepted after a crash (US-04 of the
// durability epic), and a failed queue stops queuing for its peer without
// affecting admission (US-06). A failed queue keeps returning its error
// from every round, so without the filter one failed queue would refuse
// every later post.
func postSync(runner *syncround.Runner) func(context.Context) error {
	return func(ctx context.Context) error {
		err := runner.SyncNow(ctx)
		joined, ok := err.(interface{ Unwrap() []error })
		if !ok {
			if failsPost(err) {
				return err
			}
			return nil
		}
		var kept []error
		for _, storeErr := range joined.Unwrap() {
			if failsPost(storeErr) {
				kept = append(kept, storeErr)
			}
		}
		return errors.Join(kept...)
	}
}

// failsPost reports whether an error of SyncNow means a post may not be
// durable: any error but a peer queue's failed sync.
func failsPost(err error) bool {
	var failed *syncround.StoreError
	if err == nil || !errors.As(err, &failed) {
		return err != nil
	}
	kind, _ := admissionstate.ParseStore(failed.Name)
	return kind != admissionstate.StoreQueue
}

// stop runs the final round and stops the rounds. The daemon calls it
// once nothing writes any more, before the stores close.
func (r *siteRound) stop() {
	runner := r.runner.Load()
	if runner == nil {
		return
	}
	err := runner.Close()
	rounds := runner.Stats().Rounds
	if err != nil {
		slog.Error("final sync round failed", "rounds", rounds, "error", err)
		return
	}
	slog.Info("sync rounds stopped", "rounds", rounds)
}

func cycbuffStores(buffers map[string]*storage.Buffer) []syncround.Store {
	names := slices.Sorted(maps.Keys(buffers))
	stores := make([]syncround.Store, 0, len(names))
	for _, name := range names {
		stores = append(stores, cycbuffStore{name: admissionstate.CycbuffStore(name), buffer: buffers[name].Buffer})
	}
	return stores
}

func queueStores(open []outbound.OpenQueue) []syncround.Store {
	stores := make([]syncround.Store, 0, len(open))
	for _, q := range open {
		stores = append(stores, queueRound{name: admissionstate.QueueStore(q.Peer), queue: q.Queue})
	}
	return stores
}

// cycbuffStore is a cycbuff in the round. A buffer's sync takes no
// context: it is one data sync of the file.
type cycbuffStore struct {
	name   string
	buffer *spool.Buffer
}

func (s cycbuffStore) Name() string                 { return s.name }
func (s cycbuffStore) Changed() bool                { return s.buffer.Changed() }
func (s cycbuffStore) Sync(_ context.Context) error { return s.buffer.Sync() }

// checkpointWaits reports whether a database in the round only needs space to
// go on: its commits are durable, but its checkpoint found the disk full. SQLite
// keeps the log until it is copied, so a later round can do it.
func checkpointWaits(err error) bool {
	var checkpoint *walsync.CheckpointError
	return errors.As(err, &checkpoint) && admissionstate.Classify(err) == admissionstate.Temporary
}

// articleRound is the article store in the round.
type articleRound struct{ store *articles.Store }

func (r articleRound) Name() string                   { return admissionstate.ArticlesStore }
func (r articleRound) Changed() bool                  { return r.store.Changed() }
func (r articleRound) Sync(ctx context.Context) error { return r.store.Sync(ctx) }

// metadataRound is the metadata database in the round. Its Sync also
// checkpoints, so commits never do. A checkpoint that a reader held back counts
// as a change, so the next round tries it again.
type metadataRound struct{ store *metadata.Store }

func (r metadataRound) Name() string                   { return admissionstate.MetadataStore }
func (r metadataRound) Changed() bool                  { return r.store.Changed() || r.store.CheckpointPending() }
func (r metadataRound) Sync(ctx context.Context) error { return r.store.Sync(ctx) }

// queueRound is a peer queue in the round.
type queueRound struct {
	name  string
	queue *peerqueue.Queue
}

func (r queueRound) Name() string                 { return r.name }
func (r queueRound) Changed() bool                { return r.queue.Changed() }
func (r queueRound) Sync(_ context.Context) error { return r.queue.Sync() }
