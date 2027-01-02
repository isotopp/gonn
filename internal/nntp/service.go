package nntp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/listen"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/storage"
)

const (
	maxNNTPAuth = 4
)

// sessionMode is what a session serves: transit for peers, which every
// session starts in, or reader for newsreaders, which MODE READER switches
// it to. The service is a mode-switching server in the sense of RFC 3977
// §3.4.2 (ADR 0001 of the one-nntp-listener epic). The mode is also the
// service that a session's log lines name.
type sessionMode string

const (
	transitMode sessionMode = "transit"
	readerMode  sessionMode = metadata.ReaderService
)

// serviceName is what the log lines name before a session has a mode, and
// the errors of the listeners.
const serviceName = "nntp"

// Transport is how a listener starts TLS.
type Transport uint8

const (
	StartTLS Transport = iota
	ImplicitTLS
)

type nntpListenerKey struct {
	address   string
	ephemeral Transport
}

type nntpListener struct {
	ctx      context.Context
	cancel   context.CancelFunc
	listener net.Listener
	implicit atomic.Bool
}

type activeNNTPListener struct {
	transport Transport
	endpoint  *nntpListener
}

// ArticleStore is what the sessions themselves need from the article store.
// Groups and articles are read through the reader core, offers go through
// admission.
type ArticleStore interface {
	// ArrivalsSince returns a page of the articles that arrived at or after
	// since, newest first, and the before of the next page, 0 after the
	// last one.
	ArrivalsSince(ctx context.Context, since time.Time, before int64, limit int) (arrivals []articles.Arrival, next int64, err error)
}

// Service is the NNTP service for peers and readers: its listeners and
// their sessions. Use New to create one.
type Service struct {
	ctx        context.Context
	cancel     context.CancelFunc
	tls        *tls.Config
	admission  *admission.Service
	access     *Access
	readers    *reader.Service
	flow       *peerflow.Flow
	legacyPeer func(netip.Addr) (peer string, found bool)
	history    ArticleStore
	controls   *metadata.Store
	storage    *storage.Manager
	bindings   map[nntpListenerKey]activeNNTPListener
	places     *sessionPlaces // One for each open session.
	connected  *connected
	refusals   chan struct{} // Refused connections being greeted.
	refusalLog *refusalLog
	// failedAccepts counts those of all listeners.
	failedAccepts  listen.Failures
	auth           *loginguard.Slots
	ingest         chan struct{} // Limits concurrent article filings.
	readerCommands counters.ReaderCommandCounts
	// brokenOff counts by peer the articles whose transfer the peer broke off.
	brokenOff counters.ByName
	searches  *searchlimit.Limit
	// searchReading has a place for each goroutine that reads articles at this
	// moment for any XPAT command or long range. The places leave half of the
	// processors to everything else.
	searchReading chan struct{}
	workers       sync.WaitGroup

	failures *loginguard.Counter // Failed logins, shared with the other services.

	// readersOn says whether MODE READER switches a session to reader
	// mode. The reader-mode sessions end with readerSessions, which
	// turning reader mode off cancels.
	readerMu       sync.Mutex
	readersOn      bool
	readerSessions context.Context
	endReaders     context.CancelFunc
}

// Options are what a Service needs from the daemon.
type Options struct {
	// Certificate returns the site's current TLS certificate.
	Certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// Access holds the settings the sessions work from.
	Access *Access
	// Readers is the reader core. Transit serves HEAD and STAT through it.
	Readers   *reader.Service
	Admission *admission.Service
	Flow      *peerflow.Flow
	// LegacyPeer returns the legacy peer that an address belongs to. It must
	// not wait or take a lock, and must know a registry before Flow does. Nil
	// stands for a site without legacy peers.
	LegacyPeer func(netip.Addr) (peer string, found bool)
	History    ArticleStore
	// Controls keeps the creation times of the groups.
	Controls *metadata.Store
	Storage  *storage.Manager
	// SessionLimit bounds the open sessions, IngestLimit the concurrent
	// article filings. LoginSessionsPerAddress sessions from one address may
	// wait for their login. sessionPlaces has the shares of SessionLimit.
	SessionLimit            int
	LoginSessionsPerAddress int
	IngestLimit             int

	// LoginFailures counts failed logins. The daemon shares one between
	// the NNTP service and management. Nil selects a counter of the
	// service's own with the default thresholds.
	LoginFailures *loginguard.Counter

	// ReaderMode says whether MODE READER switches a session to reader
	// mode at first; SetReaderMode changes it.
	ReaderMode bool
}

// New returns a service with no listeners. Prepare and commit a Change to
// open them; Close ends the service and its sessions.
func New(ctx context.Context, options Options) *Service {
	ctx, cancel := context.WithCancel(ctx)
	failures := options.LoginFailures
	if failures == nil {
		failures = loginguard.New(loginguard.DefaultOptions(), nil, nil)
	}
	readerSessions, endReaders := context.WithCancel(ctx)
	return &Service{
		ctx:    ctx,
		cancel: cancel,
		tls: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: options.Certificate,
		},
		admission:  options.Admission,
		access:     options.Access,
		readers:    options.Readers,
		flow:       options.Flow,
		legacyPeer: options.LegacyPeer,
		history:    options.History,
		controls:   options.Controls,
		storage:    options.Storage,
		places:     newSessionPlaces(options.SessionLimit, options.LoginSessionsPerAddress),
		connected:  newConnected(),
		failures:   failures,
		refusals:   make(chan struct{}, maxRefusals),
		refusalLog: newRefusalLog(time.Now),
		auth:       loginguard.NewSlots(maxNNTPAuth),
		ingest:     make(chan struct{}, options.IngestLimit),
		searches:   options.Readers.Searches(),

		searchReading: make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2)),

		readersOn:      options.ReaderMode,
		readerSessions: readerSessions,
		endReaders:     endReaders,
	}
}

// SetReaderMode turns reader mode on or off. Turning it off ends the
// sessions in reader mode, and MODE READER then answers 502 and closes.
// The transit-mode sessions keep running.
func (s *Service) SetReaderMode(enabled bool) {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	if s.readersOn && !enabled {
		s.endReaders()
		s.readerSessions, s.endReaders = context.WithCancel(s.ctx)
	}
	s.readersOn = enabled
}

// readerEnabled says whether readers may log in and read: while reader
// mode is on.
func (s *Service) readerEnabled() bool {
	_, ok := s.readerModeSessions()
	return ok
}

// readerModeSessions returns the context that ends the reader-mode
// sessions, or false while reader mode is off.
func (s *Service) readerModeSessions() (context.Context, bool) {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	return s.readerSessions, s.readersOn
}

// Change is a prepared listener change. Commit it or Discard it.
type Change struct {
	service *Service
	next    map[nntpListenerKey]activeNNTPListener
	opened  []*nntpListener
}

// Prepare binds new endpoints without changing any active listener. Port zero
// is keyed by transport because each such binding receives its own port.
// Prepare, a Change's Commit and Discard, and Address must not run
// concurrently; the daemon runs them under its mutex, and Close after them.
func (s *Service) Prepare(settings site.NNTPSettings) (*Change, error) {
	change := &Change{service: s, next: make(map[nntpListenerKey]activeNNTPListener)}
	if !settings.Enabled {
		return change, nil
	}
	for _, requested := range []struct {
		transport Transport
		address   string
	}{{ImplicitTLS, settings.Implicit}, {StartTLS, settings.StartTLS}} {
		if requested.address == "" {
			continue
		}
		key := nntpListenerKey{address: requested.address}
		if _, port, _ := net.SplitHostPort(key.address); port == "0" {
			key.ephemeral = requested.transport
		}
		if _, exists := change.next[key]; exists {
			change.Discard()
			return nil, fmt.Errorf("both %s transports specify %s", serviceName, requested.address)
		}
		endpoint := s.bindings[key].endpoint
		if endpoint == nil {
			listener, err := listen.Listen(s.ctx, requested.address, s.leaving(settings)...)
			if err != nil {
				change.Discard()
				return nil, fmt.Errorf("bind %s listener: %w", serviceName, err)
			}
			ctx, cancel := context.WithCancel(s.ctx)
			endpoint = &nntpListener{listener: listener, ctx: ctx, cancel: cancel}
			change.opened = append(change.opened, endpoint)
		}
		change.next[key] = activeNNTPListener{transport: requested.transport, endpoint: endpoint}
	}
	return change, nil
}

// leaving are the listeners that Commit closes after a Prepare with these settings.
func (s *Service) leaving(settings site.NNTPSettings) []net.Listener {
	var leaving []net.Listener
	for key, active := range s.bindings {
		if key.address != settings.Implicit && key.address != settings.StartTLS {
			leaving = append(leaving, active.endpoint.listener)
		}
	}
	return leaving
}

func (endpoint *nntpListener) close() {
	endpoint.cancel()
	_ = endpoint.listener.Close()
}

// Discard closes the endpoints the change opened.
func (c *Change) Discard() {
	for _, endpoint := range c.opened {
		endpoint.close()
	}
}

// Commit closes the endpoints the change does not keep and serves the new
// ones.
func (c *Change) Commit() {
	for key, active := range c.service.bindings {
		if _, retained := c.next[key]; !retained {
			active.endpoint.close()
		}
	}
	for _, active := range c.next {
		active.endpoint.implicit.Store(active.transport == ImplicitTLS)
	}
	c.service.bindings = c.next
	for _, endpoint := range c.opened {
		c.service.workers.Go(func() {
			c.service.accept(endpoint)
		})
	}
	c.opened = nil
}

// Connections returns the numbers of the open sessions and of the connections that were
// turned away.
func (s *Service) Connections() counters.NNTPConnections {
	return counters.NNTPConnections{
		Sessions: s.places.count(), Limit: s.places.limit, Refused: s.refusalLog.counts.Snapshot(), AcceptFailed: s.failedAccepts.Count(),
		Commands: s.readerCommands.Snapshot(),
	}
}

// Address returns the address of the active listener with the transport,
// or the empty string.
func (s *Service) Address(transport Transport) string {
	for _, active := range s.bindings {
		if active.transport == transport {
			return active.endpoint.listener.Addr().String()
		}
	}
	return ""
}

// Close stops the listeners and waits for the sessions to end.
func (s *Service) Close() {
	s.cancel()
	for _, active := range s.bindings {
		active.endpoint.close()
	}
	s.workers.Wait()
}

func (s *Service) accept(endpoint *nntpListener) {
	accepts := s.failedAccepts.Watch(serviceName, endpoint.listener)
	for {
		conn, err := endpoint.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || s.ctx.Err() != nil {
				return
			}
			accepts.Failed(err)
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(listen.RetryAfter):
			}
			continue
		}
		accepts.Worked()
		s.admit(endpoint.ctx, conn, endpoint.implicit.Load())
	}
}
