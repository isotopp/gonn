package outbound

import (
	"context"
	"fmt"
	"sync"
	"time"

	"gonn/internal/counters"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

// Settings are the parts of the daemon's configuration that delivery reads.
type Settings struct {
	Registry       peers.Registry
	TransitEnabled bool
}

// Options are what New needs to build a Service.
type Options struct {
	// Site is the site directory; a peer's TLS CA file is relative to it.
	Site string
	// QueueRoot is the directory of the queue databases, <peer>.sqlite for
	// each peer. It is made with the first queue, in a directory that exists.
	QueueRoot    string
	QueueOptions queue.Options
	// PeerQueueOptions, if set, returns the options a peer's queue opens
	// with, given QueueOptions. The daemon sets the fault hooks of a
	// gonnfaults build through it.
	PeerQueueOptions func(peer string, options queue.Options) queue.Options
	// OnQueueFailure, if set, is told once of each peer whose queue failed
	// permanently, after queuing for it stopped.
	OnQueueFailure func(peer string, err error)
	// StreamWindow is the number of CHECKs outstanding on each streaming
	// connection.
	StreamWindow int
	Flow         *peerflow.Flow
	History      ArticleStore
	Storage      *storage.Manager
	Settings     Settings
}

// ArticleStore is what outbound needs from the article store.
type ArticleStore interface {
	// Token returns where the article's body is, or spool.ErrUnavailable.
	Token(ctx context.Context, messageID string) (spool.Token, error)
}

// Service is the outbound side of the daemon: the peer queues, the delivery
// workers, and their counters. Use New to create one.
type Service struct {
	site         string
	streamWindow int
	queues       *queues
	stats        counters.Outbound
	wake         wakeups
	connections  connectionLog
	flow         *peerflow.Flow
	history      ArticleStore
	storage      *storage.Manager
	// onQueueFailure is Options.OnQueueFailure.
	onQueueFailure func(peer string, err error)

	mu       sync.Mutex
	settings Settings
}

// New returns a Service that delivers under the given settings. Queue
// databases open on first use; Close closes them.
func New(o Options) *Service {
	s := &Service{
		site: o.Site, streamWindow: o.StreamWindow,
		flow: o.Flow, history: o.History, storage: o.Storage, settings: o.Settings, onQueueFailure: o.OnQueueFailure,
	}
	s.queues = newQueues(o.QueueRoot, o.QueueOptions, o.PeerQueueOptions, s.registered)
	return s
}

// Close closes every open queue database.
func (s *Service) Close() error {
	return s.queues.close()
}

// Publish replaces the settings. Workers attach under the new settings from
// now on, and a running worker ends after its connections' batches when its
// peer's agreement or pause state, or transit, changed.
func (s *Service) Publish(settings Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = settings
}

func (s *Service) current() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// registered reports whether the published registry has the named peer.
func (s *Service) registered(name string) bool {
	_, found := s.current().Registry.Lookup(name)
	return found
}

// attach registers the named peer's delivery worker while transit is
// enabled. It reads the settings and attaches under the Service's lock, as
// one step, so a worker cannot attach after transit was disabled.
func (s *Service) attach(ctx context.Context, name string) *peerflow.OutboundLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.TransitEnabled {
		return nil
	}
	return s.flow.AttachOutbound(ctx, name)
}

// Queue returns the named peer's queue database, opening and creating it
// on first use. It makes none for a peer that is not registered. A failed
// open can be retried without affecting any other peer's queue.
func (s *Service) Queue(ctx context.Context, peer string) (*queue.Store, error) {
	return s.queues.forPeer(ctx, peer)
}

// ExistingQueue returns the named peer's queue database, or nil when the
// peer has none yet.
func (s *Service) ExistingQueue(ctx context.Context, peer string) (*queue.Store, error) {
	return s.queues.existingForPeer(ctx, peer)
}

// OpenQueue is one peer's open queue database, and the path of its file.
type OpenQueue struct {
	Peer  string
	Store *queue.Store
	Path  string
}

// OpenQueues returns the queue databases opened so far, sorted by peer. A
// queue stays open until Close or DiscardQueue; a peer that loses its
// outbound agreement keeps it. The daemon's sync round reads them at the
// start of each round.
func (s *Service) OpenQueues() []OpenQueue {
	return s.queues.open()
}

// PeerCounters returns the named downstream's reply counts, over all
// connections, its waiting deliveries and its open connections.
func (s *Service) PeerCounters(ctx context.Context, name string) counters.Peer {
	delivery := s.stats.ForPeer(name).Peer(name)
	delivery.Waiting, delivery.WaitingErr = s.Waiting(ctx, name)
	return delivery
}

// OpenConnections is the number of connections open to the named peer that
// are logged in. It is 0 for a peer without a delivery worker.
func (s *Service) OpenConnections(name string) int {
	return s.stats.ForPeer(name).Connections()
}

// Waiting counts a peer's queued articles that are not in transfer.
func (s *Service) Waiting(ctx context.Context, name string) (int64, error) {
	peer, inFlight, _ := s.flow.Status(name)
	store, err := s.queues.existingForPeer(ctx, name)
	if err != nil || store == nil {
		return 0, err
	}
	return store.CountWaiting(ctx, queueCutoff(peer), inFlight)
}

func queueCutoff(peer peers.Peer) time.Time {
	if peer.Outbound == nil {
		return time.Time{}
	}
	return time.Now().Add(-peer.Outbound.QueueRetention())
}

// Purge removes a peer's waiting deliveries, keeping the ones in transfer,
// and returns how many it removed. The peer's worker stays away until the
// purge ends.
func (s *Service) Purge(ctx context.Context, name string) (int64, error) {
	peer, inFlight, err := s.flow.BeginPurge(name)
	if err != nil {
		return 0, err
	}
	defer s.flow.EndPurge(name)

	store, err := s.queues.existingForPeer(ctx, name)
	if err != nil {
		return 0, err
	}
	var count int64
	if store != nil {
		count, err = store.PurgeWaiting(ctx, queueCutoff(peer), inFlight)
		if err != nil {
			return count, fmt.Errorf("purged %d waiting deliveries before error: %w", count, err)
		}
	}
	return count, nil
}
