package nntp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"gonn/internal/admission"
	"gonn/internal/articles"
	"gonn/internal/loginguard"
	"gonn/internal/metadata"
	"gonn/internal/peerflow"
	"gonn/internal/reader"
	"gonn/internal/site"
	"gonn/internal/storage"
)

const (
	maxNNTPAuth = 4
)

// Role is the kind of NNTP service: transit for peers, reader for local
// readers, or the service that switches between them.
//
// TransitRole and ReaderRole are also the modes of a session: a session of
// the transit or the reader service has that mode for good, one of the
// switching service starts in transit mode and MODE READER switches it to
// reader mode.
type Role string

const (
	TransitRole Role = "transit"
	ReaderRole  Role = "reader"
	// SwitchingRole is the one service for peers and readers of ADR 0001
	// of the one-nntp-listener epic: a mode-switching server in the sense
	// of RFC 3977 §3.4.2. Options.ReaderMode and SetReaderMode decide
	// whether MODE READER switches.
	SwitchingRole Role = "nntp"
)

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

// Service is the transit or the reader NNTP service: its listeners and
// their sessions. Use New to create one.
type Service struct {
	role       Role
	ctx        context.Context
	cancel     context.CancelFunc
	tls        *tls.Config
	admission  *admission.Service
	access     *Access
	readers    *reader.Service
	flow       *peerflow.Flow
	history    ArticleStore
	controls   *metadata.Store
	storage    *storage.Manager
	bindings   map[nntpListenerKey]activeNNTPListener
	sessions   chan struct{}
	logins     *waitingLogins // Sessions that have not logged in.
	refusals   chan struct{}  // Refused connections being greeted.
	refusalLog *refusalLog
	auth       chan struct{}
	ingest     chan struct{} // Limits concurrent article filings.
	workers    sync.WaitGroup

	failures *loginguard.Counter // Failed logins, shared with the other services.

	// readerMode says whether MODE READER switches a session of the
	// switching service to reader mode. The reader-mode sessions end with
	// readerSessions, which turning reader mode off cancels.
	readerMu       sync.Mutex
	readerMode     bool
	readerSessions context.Context
	endReaders     context.CancelFunc
}

// Options are what a Service needs from the daemon.
type Options struct {
	Role Role
	// Certificate returns the site's current TLS certificate.
	Certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// Access is shared by the transit and the reader service.
	Access *Access
	// Readers is the reader core. Transit serves HEAD and STAT through it.
	Readers   *reader.Service
	Admission *admission.Service
	Flow      *peerflow.Flow
	History   ArticleStore
	// Controls keeps the creation times of the groups.
	Controls *metadata.Store
	Storage  *storage.Manager
	// SessionLimit bounds the open sessions, IngestLimit the concurrent
	// article filings. Sessions that have not logged in may use half of
	// SessionLimit, and LoginSessionsPerAddress of them may come from one
	// address, IPv6 grouped by /64.
	SessionLimit            int
	LoginSessionsPerAddress int
	IngestLimit             int

	// LoginFailures counts failed logins. The daemon shares one between
	// transit, reader and management. Nil selects a counter of the
	// service's own with the default thresholds.
	LoginFailures *loginguard.Counter

	// ReaderMode says whether MODE READER switches a session to reader
	// mode at first, on the switching service; SetReaderMode changes it.
	// The other roles take it from Access.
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
		role:   options.Role,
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
		history:    options.History,
		controls:   options.Controls,
		storage:    options.Storage,
		sessions:   make(chan struct{}, options.SessionLimit),
		logins:     newWaitingLogins(options.SessionLimit, options.LoginSessionsPerAddress),
		failures:   failures,
		refusals:   make(chan struct{}, maxRefusals),
		refusalLog: newRefusalLog(options.Role, time.Now),
		auth:       make(chan struct{}, maxNNTPAuth),
		ingest:     make(chan struct{}, options.IngestLimit),

		readerMode:     options.ReaderMode,
		readerSessions: readerSessions,
		endReaders:     endReaders,
	}
}

// SetReaderMode turns reader mode of the switching service on or off.
// Turning it off ends the sessions in reader mode, and MODE READER then
// answers 502 and closes, as the transit service does. The transit-mode
// sessions keep running.
func (s *Service) SetReaderMode(enabled bool) {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	if s.readerMode && !enabled {
		s.endReaders()
		s.readerSessions, s.endReaders = context.WithCancel(s.ctx)
	}
	s.readerMode = enabled
}

// readerEnabled says whether readers may log in and read: on the switching
// service while reader mode is on, on the others while Access says so.
func (s *Service) readerEnabled() bool {
	if s.role != SwitchingRole {
		return s.access.current().ReaderEnabled
	}
	_, ok := s.readerModeSessions()
	return ok
}

// readerModeSessions returns the context that ends the reader-mode
// sessions, or false while reader mode is off.
func (s *Service) readerModeSessions() (context.Context, bool) {
	s.readerMu.Lock()
	defer s.readerMu.Unlock()
	return s.readerSessions, s.readerMode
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
			return nil, fmt.Errorf("both %s transports specify %s", s.role, requested.address)
		}
		endpoint := s.bindings[key].endpoint
		if endpoint == nil {
			listener, err := (&net.ListenConfig{}).Listen(s.ctx, "tcp", requested.address)
			if err != nil {
				change.Discard()
				return nil, fmt.Errorf("bind %s listener: %w", s.role, err)
			}
			ctx, cancel := context.WithCancel(s.ctx)
			endpoint = &nntpListener{listener: listener, ctx: ctx, cancel: cancel}
			change.opened = append(change.opened, endpoint)
		}
		change.next[key] = activeNNTPListener{transport: requested.transport, endpoint: endpoint}
	}
	return change, nil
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
	for {
		conn, err := endpoint.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || s.ctx.Err() != nil {
				return
			}
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
			continue
		}
		s.admit(endpoint.ctx, conn, endpoint.implicit.Load())
	}
}
