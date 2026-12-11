package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"gonn/internal/peers"

	"gonn/internal/site"
)

const (
	managementSubscriptionRoute = "/api/v1/peers/{peer}/subscription"
	maxManagementAuth           = 4
	managementBasicChallenge    = `Basic realm="gonn peer subscriptions", charset="UTF-8"`
)

type managementRequests struct {
	mu     sync.Mutex
	closed bool
	active sync.WaitGroup
}

type managementEndpoint struct {
	bind     string
	listener net.Listener
	server   *http.Server
	plain    bool // Serve plain HTTP, for the metrics listener.
}

// managementChange replaces the endpoint in slot when committed.
type managementChange struct {
	slot   **managementEndpoint
	next   *managementEndpoint
	opened bool
}

func (s *controlServer) prepareManagement(cfg site.Listener) (*managementChange, error) {
	change := &managementChange{slot: &s.management}
	if !cfg.Enabled {
		return change, nil
	}
	if active := s.management; active != nil && active.bind == cfg.Address {
		change.next = active
		return change, nil
	}

	socket, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return nil, fmt.Errorf("bind HTTPS management listener: %w", err)
	}
	if s.managementAuth == nil {
		s.managementAuth = make(chan struct{}, maxManagementAuth)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(managementSubscriptionRoute, s.servePeerSubscription)
	mux.HandleFunc("GET /metrics", s.serveAuthenticatedMetrics)
	registerSubscriptionApp(mux)
	change.next = &managementEndpoint{
		bind:     cfg.Address,
		listener: socket,
		server: &http.Server{
			Handler:           s.trackManagementRequests(mux),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    16 << 10,
			TLSConfig: &tls.Config{
				MinVersion:     tls.VersionTLS12,
				GetCertificate: s.currentCertificate,
			},
		},
	}
	change.opened = true
	return change, nil
}

func (c *managementChange) discard() {
	if c.opened {
		_ = c.next.listener.Close()
	}
}

func (c *managementChange) commit() {
	previous := *c.slot
	*c.slot = c.next
	if previous != c.next && previous != nil {
		previous.close()
	}
	if c.opened {
		next := c.next
		go func() {
			var err error
			if next.plain {
				err = next.server.Serve(next.listener)
			} else {
				err = next.server.ServeTLS(next.listener, "", "")
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				slog.Warn("management listener stopped", "address", next.bind, "error", err)
			}
		}()
		c.opened = false
	}
}

func (m *managementEndpoint) close() {
	_ = m.listener.Close()
	_ = m.server.Close()
}

func (s *controlServer) trackManagementRequests(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		work := &s.managementWork
		work.mu.Lock()
		if work.closed {
			work.mu.Unlock()
			http.Error(w, "Management service stopping", http.StatusServiceUnavailable)
			return
		}
		work.active.Add(1)
		work.mu.Unlock()
		defer work.active.Done()
		handler.ServeHTTP(w, r)
	})
}

// A listener may be retired under the configuration lock. At process exit,
// wait for all requests, including requests from previously retired listeners,
// before releasing the exclusive site lock.
func (s *controlServer) closeManagement() {
	work := &s.managementWork
	work.mu.Lock()
	work.closed = true
	work.mu.Unlock()
	if s.management != nil {
		s.management.close()
	}
	if s.metricsListener != nil {
		s.metricsListener.close()
	}
	work.active.Wait()
}

func (s *controlServer) managementAddress() string {
	if s.management == nil {
		return ""
	}
	return s.management.listener.Addr().String()
}

func rejectManagementCredential(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", managementBasicChallenge)
	http.Error(w, "Authentication required", http.StatusUnauthorized)
}

// authenticateManagement verifies outside the daemon lock. The caller checks
// that the exact verifier and scope still belong to the user while holding the
// lock at the point it reads or changes the peer's subscription.
func (s *controlServer) authenticateManagement(w http.ResponseWriter, r *http.Request, peer string) (peers.ManagementCredential, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if r.TLS == nil {
		http.Error(w, "HTTPS required", http.StatusBadRequest)
		return peers.ManagementCredential{}, false
	}
	username, secret, ok := r.BasicAuth()
	if !ok {
		rejectManagementCredential(w)
		return peers.ManagementCredential{}, false
	}
	s.mu.Lock()
	credential, exists := s.peers.ManagementCredential(username)
	s.mu.Unlock()
	if !exists {
		rejectManagementCredential(w)
		return peers.ManagementCredential{}, false
	}

	select {
	case s.managementAuth <- struct{}{}:
		defer func() { <-s.managementAuth }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Authentication temporarily unavailable", http.StatusServiceUnavailable)
		return peers.ManagementCredential{}, false
	}
	if !credential.Verify(secret) {
		rejectManagementCredential(w)
		return peers.ManagementCredential{}, false
	}
	if credential.Peer != peer {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return peers.ManagementCredential{}, false
	}
	return credential, true
}

func (s *controlServer) managementCredentialCurrentLocked(credential peers.ManagementCredential) bool {
	current, found := s.peers.ManagementCredential(credential.Username)
	return s.cfg.Management.Enabled && found && current == credential
}
