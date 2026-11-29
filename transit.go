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

	"gonn/internal/peers"
)

const (
	maxTransitSessions = 128
	maxTransitAuth     = 4
)

type transitTransport uint8

const (
	startTLSTransport transitTransport = iota
	implicitTLSTransport
)

type transitListenerKey struct {
	address   string
	ephemeral transitTransport
}

type transitListener struct {
	listener net.Listener
	implicit atomic.Bool
}

type activeTransitListener struct {
	transport transitTransport
	endpoint  *transitListener
}

type transitService struct {
	ctx          context.Context
	cancel       context.CancelFunc
	tls          *tls.Config
	authenticate func(username, password string) (peers.FeedIdentity, bool)
	admission    *articleAdmission
	control      *controlServer
	bindings     map[transitListenerKey]activeTransitListener
	sessions     chan struct{}
	auth         chan struct{}
	workers      sync.WaitGroup
}

func newTransitService(ctx context.Context, server *controlServer) *transitService {
	ctx, cancel := context.WithCancel(ctx)
	return &transitService{
		ctx:    ctx,
		cancel: cancel,
		tls: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: server.currentCertificate,
		},
		authenticate: server.authenticateInbound,
		admission:    server.admission,
		control:      server,
		sessions:     make(chan struct{}, maxTransitSessions),
		auth:         make(chan struct{}, maxTransitAuth),
	}
}

type transitChange struct {
	service *transitService
	next    map[transitListenerKey]activeTransitListener
	opened  []*transitListener
}

// prepare binds new endpoints without changing any active listener. Port zero
// is keyed by transport because each such binding receives its own port.
func (s *transitService) prepare(settings nntpSettings) (*transitChange, error) {
	change := &transitChange{service: s, next: make(map[transitListenerKey]activeTransitListener)}
	if !settings.Enabled {
		return change, nil
	}
	for _, requested := range []struct {
		transport transitTransport
		address   string
	}{{implicitTLSTransport, settings.Implicit}, {startTLSTransport, settings.StartTLS}} {
		if requested.address == "" {
			continue
		}
		key := transitListenerKey{address: requested.address}
		if _, port, _ := net.SplitHostPort(key.address); port == "0" {
			key.ephemeral = requested.transport
		}
		if _, exists := change.next[key]; exists {
			change.discard()
			return nil, fmt.Errorf("both transit transports specify %s", requested.address)
		}
		endpoint := s.bindings[key].endpoint
		if endpoint == nil {
			listener, err := (&net.ListenConfig{}).Listen(s.ctx, "tcp", requested.address)
			if err != nil {
				change.discard()
				return nil, fmt.Errorf("bind transit listener: %w", err)
			}
			endpoint = &transitListener{listener: listener}
			change.opened = append(change.opened, endpoint)
		}
		change.next[key] = activeTransitListener{transport: requested.transport, endpoint: endpoint}
	}
	return change, nil
}

func (c *transitChange) discard() {
	for _, endpoint := range c.opened {
		_ = endpoint.listener.Close()
	}
}

func (c *transitChange) commit() {
	for key, active := range c.service.bindings {
		if _, retained := c.next[key]; !retained {
			_ = active.endpoint.listener.Close()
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

func (s *transitService) address(transport transitTransport) string {
	for _, active := range s.bindings {
		if active.transport == transport {
			return active.endpoint.listener.Addr().String()
		}
	}
	return ""
}

func (s *transitService) close() {
	s.cancel()
	for _, active := range s.bindings {
		_ = active.endpoint.listener.Close()
	}
	s.workers.Wait()
}

func (s *transitService) accept(endpoint *transitListener) {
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
		select {
		case s.sessions <- struct{}{}:
			s.workers.Go(func() {
				defer func() { <-s.sessions }()
				s.serveSession(conn, implicit)
			})
		default:
			_ = conn.Close()
		}
	}
}
