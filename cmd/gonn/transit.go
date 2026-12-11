package main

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
	"gonn/internal/site"
)

const (
	maxNNTPAuth = 4
)

type nntpRole string

const (
	transitRole nntpRole = "transit"
	readerRole  nntpRole = "reader"
)

type nntpTransport uint8

const (
	startTLSTransport nntpTransport = iota
	implicitTLSTransport
)

type nntpListenerKey struct {
	address   string
	ephemeral nntpTransport
}

type nntpListener struct {
	ctx      context.Context
	cancel   context.CancelFunc
	listener net.Listener
	implicit atomic.Bool
}

type activeNNTPListener struct {
	transport nntpTransport
	endpoint  *nntpListener
}

type nntpService struct {
	role      nntpRole
	ctx       context.Context
	cancel    context.CancelFunc
	tls       *tls.Config
	admission *admission.Service
	control   *controlServer
	bindings  map[nntpListenerKey]activeNNTPListener
	sessions  chan struct{}
	auth      chan struct{}
	ingest    chan struct{} // Limits concurrent article filings.
	workers   sync.WaitGroup
}

func newNNTPService(ctx context.Context, server *controlServer, role nntpRole) *nntpService {
	ctx, cancel := context.WithCancel(ctx)
	return &nntpService{
		role:   role,
		ctx:    ctx,
		cancel: cancel,
		tls: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: server.currentCertificate,
		},
		admission: server.admission,
		control:   server,
		sessions:  make(chan struct{}, server.runtime.SessionLimit()),
		auth:      make(chan struct{}, maxNNTPAuth),
		ingest:    make(chan struct{}, server.runtime.IngestLimit()),
	}
}

type nntpChange struct {
	service *nntpService
	next    map[nntpListenerKey]activeNNTPListener
	opened  []*nntpListener
}

// prepare binds new endpoints without changing any active listener. Port zero
// is keyed by transport because each such binding receives its own port.
func (s *nntpService) prepare(settings site.NNTPSettings) (*nntpChange, error) {
	change := &nntpChange{service: s, next: make(map[nntpListenerKey]activeNNTPListener)}
	if !settings.Enabled {
		return change, nil
	}
	for _, requested := range []struct {
		transport nntpTransport
		address   string
	}{{implicitTLSTransport, settings.Implicit}, {startTLSTransport, settings.StartTLS}} {
		if requested.address == "" {
			continue
		}
		key := nntpListenerKey{address: requested.address}
		if _, port, _ := net.SplitHostPort(key.address); port == "0" {
			key.ephemeral = requested.transport
		}
		if _, exists := change.next[key]; exists {
			change.discard()
			return nil, fmt.Errorf("both %s transports specify %s", s.role, requested.address)
		}
		endpoint := s.bindings[key].endpoint
		if endpoint == nil {
			listener, err := (&net.ListenConfig{}).Listen(s.ctx, "tcp", requested.address)
			if err != nil {
				change.discard()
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

func (c *nntpChange) discard() {
	for _, endpoint := range c.opened {
		endpoint.close()
	}
}

func (c *nntpChange) commit() {
	for key, active := range c.service.bindings {
		if _, retained := c.next[key]; !retained {
			active.endpoint.close()
		}
	}
	for _, active := range c.next {
		active.endpoint.implicit.Store(active.transport == implicitTLSTransport)
	}
	c.service.bindings = c.next
	for _, endpoint := range c.opened {
		c.service.workers.Go(func() {
			c.service.accept(endpoint)
		})
	}
	c.opened = nil
}

func (s *nntpService) address(transport nntpTransport) string {
	for _, active := range s.bindings {
		if active.transport == transport {
			return active.endpoint.listener.Addr().String()
		}
	}
	return ""
}

func (s *nntpService) close() {
	s.cancel()
	for _, active := range s.bindings {
		active.endpoint.close()
	}
	s.workers.Wait()
}

func (s *nntpService) accept(endpoint *nntpListener) {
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
		implicit := endpoint.implicit.Load()
		ctx := s.ctx
		if s.role == readerRole {
			ctx = endpoint.ctx
		}
		select {
		case s.sessions <- struct{}{}:
			s.workers.Go(func() {
				defer func() { <-s.sessions }()
				s.serveSession(ctx, conn, implicit)
			})
		default:
			_ = conn.Close()
		}
	}
}
