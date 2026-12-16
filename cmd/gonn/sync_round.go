package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"gonn/internal/admissionstate"
	"gonn/internal/metadata"
	"gonn/internal/outbound"
	"gonn/internal/queue"
	"gonn/internal/spool"
	"gonn/internal/storage"
	"gonn/internal/syncround"
)

// siteRound is the daemon's sync round (ADR 0001 of the durability epic).
// Each round syncs, in this order, every changed cycbuff, active or
// retired, then the metadata database, which holds the article store and the
// control tables, then every changed peer queue. The groups are read at the
// start of each round, so buffers added by storage sync and queues opened
// for new peers are included from the next round.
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
// also stops queuing for its peer. afterRound, when not nil, runs after
// every round: the free-space check.
func (r *siteRound) start(interval time.Duration, buffers *storage.Manager, controls *metadata.Store, queues *outbound.Service, state *admissionstate.Tracker, afterRound func()) *syncround.Runner {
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
	runner := syncround.Start(syncround.Config{
		Interval: interval,
		Groups: []syncround.Group{
			func() []syncround.Store { return cycbuffStores(buffers.Active().Buffers) },
			func() []syncround.Store {
				return []syncround.Store{databaseStore{name: admissionstate.MetadataStore, store: controls}}
			},
			func() []syncround.Store { return queueStores(queues.OpenQueues()) },
		},
		OnFailure: func(name string, err error) {
			if !logged[name] {
				logged[name] = true
				slog.Error("sync failed", "store", name, "error", err)
				failed(name, err)
			}
		},
		AfterRound: afterRound,
	})
	r.runner.Store(runner)
	return runner
}

// postSync is a reader post's wait for a round (reader's SyncNow). It
// returns the round's error less the errors of peer queues. The post is
// durable once the cycbuffs and the metadata database are: a history row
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
		stores = append(stores, databaseStore{name: admissionstate.QueueStore(q.Peer), store: q.Store})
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

// database is what the metadata store and a peer queue share for the round.
type database interface {
	Changed() bool
	CheckpointPending() bool
	Sync(context.Context) error
}

var (
	_ database = (*metadata.Store)(nil)
	_ database = (*queue.Store)(nil)
)

// databaseStore is the metadata database or a peer queue in the round. Its
// Sync also checkpoints, so commits never do. A checkpoint that a reader
// held back counts as a change, so the next round tries it again.
type databaseStore struct {
	name  string
	store database
}

func (s databaseStore) Name() string                   { return s.name }
func (s databaseStore) Changed() bool                  { return s.store.Changed() || s.store.CheckpointPending() }
func (s databaseStore) Sync(ctx context.Context) error { return s.store.Sync(ctx) }
