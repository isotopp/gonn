package management

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"gonn/internal/admission"
	"gonn/internal/articles"
	"gonn/internal/loginguard"
	"gonn/internal/metadata"
	"gonn/internal/outbound"
	"gonn/internal/peers"
	"gonn/internal/site"
	"gonn/internal/storage"
	"gonn/internal/syncround"
)

const (
	subscriptionRoute        = "/peers/api/v1/{peer}/subscription"
	maxManagementAuth        = 4
	managementBasicChallenge = `Basic realm="gonn peer subscriptions", charset="UTF-8"`
	// managementReplyTime is the time left to read the request and write
	// the reply after a login waited for its slot, as the server's
	// ReadTimeout and WriteTimeout allow without a wait.
	managementReplyTime = 15 * time.Second
	// managementService names the management API in login failure lines.
	managementService = "management"
)

// ArticleStore is what the stats and metrics need from the article store.
type ArticleStore interface {
	FilingStats() articles.FilingStats
}

// Options are what New needs: the site directory, the TLS certificate
// callback, the daemon's state through Locked, and the subsystems whose
// counters the stats and metrics report.
type Options struct {
	Site        string
	Certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// Locked calls its function while holding the daemon's mutex, with the
	// daemon's state of that moment. The function must not call Locked.
	Locked    func(func(Daemon))
	Started   time.Time
	Admission *admission.Service
	History   ArticleStore
	// Controls is metadata.sqlite, whose syncs the stats report.
	Controls *metadata.Store
	Storage  *storage.Manager
	Outbound *outbound.Service
	// SyncRounds, when set, is the daemon's sync round, whose counts
	// gonn stats and the metrics report.
	SyncRounds *syncround.Runner
	// LoginFailures counts failed logins, shared with the NNTP services.
	// Nil selects a counter of the service's own with the default
	// thresholds.
	LoginFailures *loginguard.Counter
	// VerifyLogin checks a management login's secret against the
	// credential that ManagementCredential returned for its name, the zero
	// credential for an unknown name. Nil selects
	// peers.ManagementCredential.Verify, one Argon2 hash. It is a test
	// seam, so package tests need not pay for the hash.
	VerifyLogin func(credential peers.ManagementCredential, secret string) bool
}

// Daemon is the daemon state the management handlers read and change. It
// is valid only inside the function passed to Options.Locked.
type Daemon struct {
	Registry         peers.Registry
	Web              site.WebSettings
	MetricsTokenFile string
	// PeerRoot is the directory of the peer directories.
	PeerRoot string
	// PublishRegistry replaces the daemon's peer registry.
	PublishRegistry func(peers.Registry)
}

// Service serves the web apps, the peers' subscription API, and the
// metrics endpoints, and renders the stats and metrics text.
type Service struct {
	site        string
	certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	locked      func(func(Daemon))
	started     time.Time
	admission   *admission.Service
	history     ArticleStore
	controls    *metadata.Store
	storage     *storage.Manager
	outbound    *outbound.Service
	syncRounds  *syncround.Runner

	management *managementEndpoint
	// webMux has the routes of the HTTPS listener for the settings in use.
	webMux atomic.Pointer[http.ServeMux]
	// metricsListener serves metrics over plain HTTP when enabled.
	metricsListener *managementEndpoint
	managementAuth  chan struct{}
	managementWork  managementRequests
	// stopping is closed by Close, and ends the waits for a hashing slot.
	stopping chan struct{}
	failures *loginguard.Counter
	verify   func(peers.ManagementCredential, string) bool
	// loginWait is how long a login waits for a hashing slot before it
	// gets 503, in nanoseconds; zero selects site.DefaultLoginWait.
	loginWait atomic.Int64
}

// SetLoginWait sets how long a login waits for a hashing slot before it
// gets 503 (web.login-wait). It applies to logins that start
// waiting after the call; zero selects site.DefaultLoginWait.
func (s *Service) SetLoginWait(wait time.Duration) {
	s.loginWait.Store(int64(wait))
}

func (s *Service) loginWaitTime() time.Duration {
	if wait := time.Duration(s.loginWait.Load()); wait > 0 {
		return wait
	}
	return site.DefaultLoginWait
}

// New returns a Service with no listener open.
func New(options Options) *Service {
	failures := options.LoginFailures
	if failures == nil {
		failures = loginguard.New(loginguard.DefaultOptions(), nil, nil)
	}
	verify := options.VerifyLogin
	if verify == nil {
		verify = peers.ManagementCredential.Verify
	}
	return &Service{
		site: options.Site, certificate: options.Certificate, locked: options.Locked, started: options.Started,
		admission: options.Admission, history: options.History, controls: options.Controls, storage: options.Storage, outbound: options.Outbound,
		syncRounds:     options.SyncRounds,
		managementAuth: make(chan struct{}, maxManagementAuth),
		stopping:       make(chan struct{}),
		failures:       failures,
		verify:         verify,
	}
}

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

// Change replaces a listener when committed. PrepareHTTPS, PrepareMetrics,
// Commit, Discard and the address methods must not run concurrently; the
// daemon serializes them under its mutex.
type Change struct {
	slot   **managementEndpoint
	next   *managementEndpoint
	opened bool
	// publish, when set, puts the routes of the new settings in use.
	publish func()
}

// PrepareHTTPS opens the HTTPS management listener when it is enabled,
// reusing the running one if its address is unchanged. The change also
// switches the web apps on or off.
func (s *Service) PrepareHTTPS(cfg site.WebSettings) (*Change, error) {
	change := &Change{slot: &s.management}
	if !cfg.Enabled {
		return change, nil
	}
	mux, err := s.newWebMux(cfg)
	if err != nil {
		return nil, fmt.Errorf("prepare the start page: %w", err)
	}
	change.publish = func() { s.webMux.Store(mux) }
	if active := s.management; active != nil && active.bind == cfg.Address {
		change.next = active
		return change, nil
	}

	socket, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return nil, fmt.Errorf("bind HTTPS management listener: %w", err)
	}
	change.next = &managementEndpoint{
		bind:     cfg.Address,
		listener: socket,
		server: &http.Server{
			Handler: s.trackManagementRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				s.webMux.Load().ServeHTTP(w, r)
			})),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    16 << 10,
			TLSConfig: &tls.Config{
				MinVersion:     tls.VersionTLS12,
				GetCertificate: s.certificate,
			},
		},
	}
	change.opened = true
	return change, nil
}

// Discard closes a listener the change opened.
func (c *Change) Discard() {
	if c.opened {
		_ = c.next.listener.Close()
	}
}

// Commit replaces the running listener, closing the previous one, and
// starts serving on a newly opened one.
func (c *Change) Commit() {
	if c.publish != nil {
		c.publish()
	}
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

func (s *Service) trackManagementRequests(handler http.Handler) http.Handler {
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

// Close closes both listeners. A listener may be retired under the
// configuration lock. At process exit, wait for all requests, including
// requests from previously retired listeners, before releasing the exclusive
// site lock.
func (s *Service) Close() {
	work := &s.managementWork
	work.mu.Lock()
	if !work.closed {
		close(s.stopping)
	}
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

// Address is the address of the HTTPS management listener, or empty.
func (s *Service) Address() string {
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
func (s *Service) authenticateManagement(w http.ResponseWriter, r *http.Request, peer string) (peers.ManagementCredential, bool) {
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
	// The login failure counter may delay the attempt, without a hashing
	// slot, or refuse a locked-out address without a password check.
	var addr netip.Addr
	if remote, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		addr = remote.Addr()
	}
	delay, lockedOut := s.failures.Check(addr, username)
	if lockedOut {
		loginguard.LogFailure(managementService, username, addr)
		lockout := s.failures.Options().Lockout
		w.Header().Set("Retry-After", strconv.Itoa(int((lockout+time.Second-1)/time.Second)))
		http.Error(w, "Too many failed logins", http.StatusTooManyRequests)
		return peers.ManagementCredential{}, false
	}
	if !s.waitLoginDelay(w, r, delay) {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Authentication temporarily unavailable", http.StatusServiceUnavailable)
		return peers.ManagementCredential{}, false
	}
	// The slot comes before the lookup, so an unknown name waits and hashes
	// as a known one does and its reply does not tell it apart.
	free, ok := s.waitForHashSlot(w, r)
	if !ok {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Authentication temporarily unavailable", http.StatusServiceUnavailable)
		return peers.ManagementCredential{}, false
	}
	defer free()
	var credential peers.ManagementCredential
	s.locked(func(d Daemon) { credential, _ = d.Registry.ManagementCredential(username) })
	if !s.verify(credential, secret) {
		loginguard.LogFailure(managementService, username, addr)
		s.failures.Fail(addr, username)
		rejectManagementCredential(w)
		return peers.ManagementCredential{}, false
	}
	s.failures.Succeed(addr, username)
	if credential.Peer != peer {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return peers.ManagementCredential{}, false
	}
	return credential, true
}

// waitForHashSlot waits up to web.login-wait for a hashing slot, so a
// few clients cannot lock out logins. It returns the function that frees
// the slot, or false if the wait ran out or the request ended. A wait moves
// the request's read and write deadlines on, so the time it took does not
// cut the reply short.
func (s *Service) waitForHashSlot(w http.ResponseWriter, r *http.Request) (func(), bool) {
	free := func() { <-s.managementAuth }
	select {
	case s.managementAuth <- struct{}{}:
		return free, true
	default:
	}
	wait := time.NewTimer(s.loginWaitTime())
	defer wait.Stop()
	acquired := false
	select {
	case s.managementAuth <- struct{}{}:
		acquired = true
	case <-wait.C:
	case <-r.Context().Done():
		return nil, false
	case <-s.stopping:
		return nil, false
	}
	extendRequestDeadlines(w)
	if !acquired {
		return nil, false
	}
	return free, true
}

// waitLoginDelay waits the delay the login failure counter asks for before
// a login is checked. It returns false if the request ended or the service
// stopped first. A wait moves the request's read and write deadlines on,
// as a wait for a hashing slot does.
func (s *Service) waitLoginDelay(w http.ResponseWriter, r *http.Request, delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-r.Context().Done():
		return false
	case <-s.stopping:
		return false
	}
	extendRequestDeadlines(w)
	return true
}

// extendRequestDeadlines gives a request that waited the time to read its
// body and write its reply that the server's timeouts allow without a wait.
func extendRequestDeadlines(w http.ResponseWriter) {
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(managementReplyTime)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
}

func (d Daemon) managementCredentialCurrent(credential peers.ManagementCredential) bool {
	current, found := d.Registry.ManagementCredential(credential.Username)
	return d.Web.Enabled && d.Web.Peers && found && current == credential
}
