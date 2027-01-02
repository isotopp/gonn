package outbound

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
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
	// QueueRoot is the directory of the queues, with a directory for each
	// peer. It is made with the first queue, in a directory that exists.
	QueueRoot string
	// QueueOptions, if set, returns the options a peer's queue opens with.
	// The daemon sets the fault hooks of a gonnfaults build through it.
	QueueOptions func(peer string) peerqueue.Options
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
	offerTimeout time.Duration // outboundOfferTimeout, but in tests.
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

// New returns a Service that delivers under the given settings. Queues open
// with FindQueues or on first use; Close closes them.
func New(o Options) *Service {
	s := &Service{
		site: o.Site, streamWindow: o.StreamWindow, offerTimeout: outboundOfferTimeout,
		flow: o.Flow, history: o.History, storage: o.Storage, settings: o.Settings, onQueueFailure: o.OnQueueFailure,
	}
	s.queues = &queues{root: o.QueueRoot, options: o.QueueOptions, registered: s.registered, dropped: s.dropped, slots: map[string]*queueSlot{}}
	return s
}

// Close saves which entries are settled, and closes every open queue. The
// delivery workers must have ended.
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
func (s *Service) attach(ctx context.Context, name string, kind peerflow.Kind) *peerflow.OutboundLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.TransitEnabled {
		return nil
	}
	return s.flow.AttachOutbound(ctx, name, kind)
}

// OpenQueue is one peer's open queue.
type OpenQueue struct {
	Peer  string
	Queue *peerqueue.Queue
}

// OpenQueues returns the queues opened so far, sorted by peer. A queue stays
// open until Close or DiscardQueue; a peer that loses its outbound agreement
// keeps it. The daemon's sync round reads them at the start of each round.
func (s *Service) OpenQueues() []OpenQueue {
	return s.queues.list()
}

// PeerCounters returns the named downstream's reply counts, over all
// connections, its waiting deliveries and its open connections.
func (s *Service) PeerCounters(name string) counters.Peer {
	delivery := s.stats.ForPeer(name).Peer(name)
	waiting, err := s.Waiting(name)
	delivery.Waiting, delivery.WaitingErr = int64(waiting), err
	return delivery
}

// OpenConnections is the number of connections open to the named peer that
// are logged in, or for a legacy peer that have had its greeting. It is 0 for a peer without a delivery worker.
func (s *Service) OpenConnections(name string) int {
	return s.stats.ForPeer(name).Connections()
}

// dropped counts entries that a peer's queue settled by itself.
func (s *Service) dropped(peer string, expired, gone int) {
	delivery := s.stats.ForPeer(peer)
	delivery.Dropped(counters.DroppedExpired, expired)
	delivery.Dropped(counters.DroppedOverwritten, gone)
}

// LastFailure returns why the latest connection to the named peer failed, or nil if none
// has since the start.
func (s *Service) LastFailure(name string) *counters.DeliveryFailure {
	return s.stats.ForPeer(name).LastFailure()
}

// Waiting counts a peer's queued articles that are not in transfer. One past the
// queue window counts until all of its segment is, and one whose article is gone
// until delivery reaches it or it expires.
func (s *Service) Waiting(name string) (int, error) {
	queue, err := s.queues.open(name, false)
	if err != nil || queue == nil {
		return 0, err
	}
	_, inFlight, _ := s.flow.Status(name)
	peer, _ := s.current().Registry.Lookup(name)
	return max(0, queue.Waiting(queueCutoff(peer, time.Now()))-len(inFlight)), nil
}

// Purge removes a peer's waiting deliveries, keeping the ones in transfer,
// and returns how many it removed. The peer's worker stays away until the
// purge ends.
func (s *Service) Purge(name string) (int, error) {
	_, inFlight, err := s.flow.BeginPurge(name)
	if err != nil {
		return 0, err
	}
	defer s.flow.EndPurge(name)
	queue, err := s.queues.open(name, false)
	if err != nil || queue == nil {
		return 0, err
	}
	count, err := queue.Purge(inFlight)
	if err != nil {
		return count, fmt.Errorf("purged %d waiting deliveries before error: %w", count, err)
	}
	return count, nil
}
