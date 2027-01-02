package management

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/adminapi"
	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/attention"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/handbooks"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/listen"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamstats"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/syncround"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/webapi"
	"github.com/isotopp/gonn/internal/weblogin"
	"github.com/isotopp/gonn/internal/webserver"
	"github.com/isotopp/gonn/web"
)

const (
	// metricsConnections is how many connections the plain-HTTP metrics
	// listener has open at once. They do not count among those of the HTTPS
	// listener, so that the metrics can be read while that one is full.
	metricsConnections = 32

	peersPrefix              = "/peers/api/"
	subscriptionRoute        = "/peers/api/v1/{peer}/subscription"
	managementBasicChallenge = `Basic realm="gonn peer subscriptions", charset="UTF-8"`
	// managementService names the management API in login failure lines, and
	// the HTTPS listener in those about refused connections.
	managementService = "management"
)

// ArticleStore is what the stats and metrics need from the article store.
type ArticleStore interface {
	FilingStats() articles.FilingStats
	SyncStats() articles.SyncStats
	DiskStats() articles.DiskStats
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
	// FreeSpace, when set, returns how many bytes gonn may still write on the
	// filesystem of the storage directory.
	FreeSpace func() (uint64, error)
	// SyncRounds, when set, is the daemon's sync round, whose counts
	// gonn stats and the metrics report.
	SyncRounds *syncround.Runner
	// NNTP, when set, returns the numbers of the NNTP connections.
	NNTP func() counters.NNTPConnections
	// MinFree is disk.min-free in bytes, or 0 if it is off. CertificateEnds, when set,
	// returns when the first certificate of the chain in use ends.
	MinFree         int64
	CertificateEnds func() time.Time
	// BrokenOff, when set, returns how many articles a peer began to send and did not end.
	BrokenOff func(peer string) int64
	// Spam and SpamStats, when set, are the spam filter and what it found.
	Spam      *spamfilter.Filter
	SpamStats *spamstats.Stats
	// Search, when set, keeps the header file, whose state and searches the
	// metrics report.
	Search *headerfollow.Follower
	// LoginFailures counts failed logins, shared with the NNTP services.
	// Nil selects a counter of the service's own with the default
	// thresholds.
	LoginFailures *loginguard.Counter
	// Journal gets the changes that peers make to their subscriptions. Nil enters nothing.
	Journal *journal.Writer
	// VerifyLogin checks a management login's secret against the
	// credential that ManagementCredential returned for its name, the zero
	// credential for an unknown name. Nil selects
	// peers.ManagementCredential.Verify, one Argon2 hash. It is a test
	// seam, so package tests need not pay for the hash.
	VerifyLogin func(credential peers.ManagementCredential, secret string) bool
	// Readers is the reader core, and Users the readers' databases, for the
	// newsreader's interface. Without Readers there is none.
	Readers *reader.Service
	Users   *userdb.Set
	// Admins are the accounts of the admin interface. Without them there is none.
	Admins *admins.Registry
	// AdminContext, AdminAct, AdminSite, AdminConnected and AdminAttention are
	// Context, Act, Site, Connected and Attention of adminapi.Options.
	AdminContext   context.Context
	AdminAct       func(ctx context.Context, account string, req control.Request) (control.Response, error)
	AdminSite      func() any
	AdminConnected func() adminapi.Connected
	AdminAttention func(context.Context) (attention.List, error)
	// Metrics reads the history of metrics, for the admin interface (see History of
	// adminapi.Options) and the statistics for peers. Without it there is no past.
	Metrics func(context.Context, metrichistory.Query) (metrichistory.Answer, error)
	// PeersApp, ReadersApp and AdminApp are the web apps with their versions.
	PeersApp, ReadersApp, AdminApp web.App
	// Handbooks are the books at /handbooks/. Their pages are made when the
	// listener opens for the first time.
	Handbooks []handbooks.Handbook
	// Version is the release of gonn, for the welcome page.
	Version string
	// MaxConnections is how many connections the HTTPS listener has open at
	// once. Zero is no limit.
	MaxConnections int
}

// Daemon is the daemon state the management handlers read and change. It
// is valid only inside the function passed to Options.Locked.
type Daemon struct {
	Registry peers.Registry
	Web      site.WebSettings
	// PeerRoot is the directory of the peer directories.
	PeerRoot string
	// PublishRegistry replaces the daemon's peer registry.
	PublishRegistry func(peers.Registry)
}

// Service serves the web apps, the peers' subscription API, and the
// metrics endpoints, and renders the stats and metrics text.
type Service struct {
	site            string
	certificate     func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	locked          func(func(Daemon))
	started         time.Time
	admission       *admission.Service
	history         ArticleStore
	controls        *metadata.Store
	storage         *storage.Manager
	outbound        *outbound.Service
	metrics         func(context.Context, metrichistory.Query) (metrichistory.Answer, error)
	freeSpace       func() (uint64, error)
	syncRounds      *syncround.Runner
	search          *headerfollow.Follower
	nntp            func() counters.NNTPConnections
	brokenOff       func(peer string) int64
	minFree         int64
	certificateEnds func() time.Time
	failures        *loginguard.Counter
	spam            *spamfilter.Filter
	spamStats       *spamstats.Stats

	journal     *journal.Writer
	peerEntries journal.Daily
	peerLogins  journal.Daily

	management *managementEndpoint
	// webLimits and metricsLimits bound the open connections of the two
	// listeners.
	webLimits, metricsLimits *webserver.Limits
	// webMux has the routes of the HTTPS listener for the settings in use.
	webApps counters.WebAppCounts
	webMux  atomic.Pointer[http.ServeMux]
	// metricsListener serves metrics over plain HTTP when enabled.
	metricsListener *managementEndpoint
	// metricsSettings are those in use, for the token of the HTTPS listener.
	metricsSettings atomic.Pointer[site.MetricsSettings]
	// wrongTokens and tokenErrors are the requests with a token that got no metrics.
	wrongTokens    repeats[netip.Addr]
	tokenErrors    repeats[error]
	managementWork managementRequests
	// stopping is closed by Close, and ends the waits for a hashing slot.
	stopping chan struct{}
	// logins is the way in for the logins of all web apps.
	logins *weblogin.Gate
	verify func(peers.ManagementCredential, string) bool
	// readerAPI is the newsreader's interface, or nil without one.
	readerAPI http.Handler
	// users are the readers' databases, or nil, and webReader counts the
	// requests of their interface.
	users     *userdb.Set
	webReader counters.WebReader
	// adminAPI is the interface of the admin app, or nil without one.
	adminAPI *adminapi.Service
	// peersApp, readersApp and adminApp are the web apps with their versions.
	peersApp, readersApp, adminApp web.App
	// handbooks are for the page at /.
	handbooks []handbooks.Handbook
	// version is for the welcome page.
	version string
	// handbookPages makes the pages of the handbooks at its first call, and
	// returns the same ones after that.
	handbookPages func() (map[string]handbooks.File, error)
}

// SetLoginWait sets how long a login waits for a hashing slot before it
// gets 503 (web.login-wait). It applies to logins that start
// waiting after the call; zero selects site.DefaultLoginWait.
func (s *Service) SetLoginWait(wait time.Duration) {
	s.logins.SetWait(site.WebSettings{LoginWait: wait}.LoginWaitTime())
}

// WebReaders is how many sessions of the newsreader were used in the last ten minutes.
func (s *Service) WebReaders() int { return s.webReader.Snapshot().Sessions }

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
	freeSpace := options.FreeSpace
	if freeSpace == nil {
		freeSpace = func() (uint64, error) { return 0, errors.New("nobody reads it") }
	}
	metrics := options.Metrics
	if metrics == nil {
		metrics = func(context.Context, metrichistory.Query) (metrichistory.Answer, error) {
			return metrichistory.Answer{}, metrichistory.ErrUnavailable
		}
	}
	stopping := make(chan struct{})
	s := &Service{
		site: options.Site, certificate: options.Certificate, locked: options.Locked, started: options.Started,
		admission: options.Admission, history: options.History, controls: options.Controls, storage: options.Storage, outbound: options.Outbound,
		metrics:    metrics,
		freeSpace:  freeSpace,
		syncRounds: options.SyncRounds,
		nntp:       options.NNTP,
		brokenOff:  options.BrokenOff, minFree: options.MinFree, certificateEnds: options.CertificateEnds,
		search:    options.Search,
		spam:      options.Spam,
		spamStats: options.SpamStats,
		stopping:  stopping,
		wrongTokens: repeats[netip.Addr]{log: func(count int, latest netip.Addr) {
			slog.Warn("metrics token refused", "count", count, "addr", latest)
		}},
		tokenErrors: repeats[error]{log: func(count int, latest error) {
			slog.Warn("metrics token unavailable", "count", count, "error", latest)
		}},
		logins:   weblogin.New(failures, stopping),
		failures: failures,
		journal:  options.Journal, peerEntries: journal.Daily{Max: maxPerDay}, peerLogins: journal.Daily{Max: 1},
		verify:   verify,
		users:    options.Users,
		peersApp: options.PeersApp, readersApp: options.ReadersApp, adminApp: options.AdminApp,
		handbooks: options.Handbooks, version: options.Version,
		webLimits:     webserver.NewLimits(managementService, options.MaxConnections),
		metricsLimits: webserver.NewLimits("metrics", metricsConnections),
		handbookPages: sync.OnceValues(func() (map[string]handbooks.File, error) {
			return handbooks.Render(options.Handbooks, stylesheet)
		}),
	}
	s.SetLoginWait(0)
	if options.Readers != nil {
		s.readerAPI = readerapi.New(readerapi.Options{Readers: options.Readers, Users: options.Users, Logins: s.logins, Journal: s.journal, Counters: &s.webReader, Stopping: stopping})
	}
	if options.Admins != nil {
		var builds []string
		for _, version := range options.AdminApp.Versions {
			builds = append(builds, version.Build())
		}
		s.adminAPI = adminapi.New(adminapi.Options{
			Accounts: options.Admins, Logins: s.logins, Journal: s.journal, Builds: builds,
			Context: options.AdminContext, Act: options.AdminAct, Site: options.AdminSite,
			Attention: options.AdminAttention, History: metrics, Connected: options.AdminConnected,
			Overview: func(ctx context.Context) any { return s.overview(ctx, s.metrics) },
		})
	}
	return s
}

// AdminSessions is how many sessions an admin has open.
func (s *Service) AdminSessions(name string) int {
	if s == nil || s.adminAPI == nil {
		return 0
	}
	return s.adminAPI.Sessions(name)
}

type managementRequests struct {
	mu     sync.Mutex
	closed bool
	active sync.WaitGroup
}

type managementEndpoint struct {
	bind     string
	listener net.Listener
	limits   *webserver.Limits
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
	// publish, when set, puts the routes, the trusted proxies and the limit for
	// the connections of an address of the new settings in use, and offers the
	// admin interface or ends its sessions. For metrics it does so with the settings.
	publish func()
}

// PrepareHTTPS opens the HTTPS management listener when it is enabled,
// reusing the running one if its address is unchanged. The change also
// switches the web apps on or off and sets the trusted proxies.
func (s *Service) PrepareHTTPS(cfg site.WebSettings) (*Change, error) {
	change := &Change{slot: &s.management}
	offerAdmin := func(on bool) {
		if s.adminAPI != nil {
			s.adminAPI.Offer(on)
		}
	}
	if !cfg.Enabled {
		change.publish = func() { offerAdmin(false) }
		return change, nil
	}
	proxies, err := site.ParseProxies(cfg.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("web.trusted-proxies: %w", err)
	}
	mux, err := s.newWebMux(cfg)
	if err != nil {
		return nil, fmt.Errorf("prepare the web pages: %w", err)
	}
	change.publish = func() {
		s.logins.SetTrustedProxies(proxies)
		s.webLimits.SetPerAddress(cfg.ConnectionsPerAddress(), proxies)
		s.webMux.Store(mux)
		offerAdmin(cfg.Admin)
	}
	if active := s.management; active != nil && active.bind == cfg.Address {
		change.next = active
		return change, nil
	}

	socket, err := s.management.replace(cfg.Address)
	if err != nil {
		return nil, fmt.Errorf("bind HTTPS management listener: %w", err)
	}
	server := webserver.New(s.trackManagementRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The interfaces of readers and admins set these themselves. Here the peers' one
		// has them on every answer, also where no call takes the request.
		if strings.HasPrefix(r.URL.Path, peersPrefix) {
			webapi.SetHeaders(w.Header())
		}
		// ServeMux would redirect to the path without the dots. Browsers
		// resolve them before they ask, so no link needs that.
		if leadsUpwards(r.URL.EscapedPath()) {
			http.NotFound(w, r)
			return
		}
		s.countRequests(w, r, s.webMux.Load())
	})))
	server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: s.certificate}
	change.next = &managementEndpoint{bind: cfg.Address, listener: socket, limits: s.webLimits, server: server}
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
			listener := next.limits.Listener(next.listener)
			if next.plain {
				err = next.server.Serve(listener)
			} else {
				err = next.server.ServeTLS(listener, "", "")
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				slog.Warn("management listener stopped", "address", next.bind, "error", err)
			}
		}()
		c.opened = false
	}
}

// replace opens a listener that takes the place of m, which may be nil and serves until
// it is closed.
func (m *managementEndpoint) replace(address string) (net.Listener, error) {
	var leaving []net.Listener
	if m != nil {
		leaving = append(leaving, m.listener)
	}
	return listen.Listen(context.Background(), address, leaving...)
}

func (m *managementEndpoint) close() {
	_ = m.listener.Close()
	_ = m.server.Close()
}

// leadsUpwards reports whether a path as it was sent has "..", also encoded, as
// a whole part. Dots between encoded slashes belong to a name, such as a
// Message-ID.
func leadsUpwards(escapedPath string) bool {
	for part := range strings.SplitSeq(escapedPath, "/") {
		if name, err := url.PathUnescape(part); err == nil && name == ".." {
			return true
		}
	}
	return false
}

func (s *Service) trackManagementRequests(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		work := &s.managementWork
		work.mu.Lock()
		if work.closed {
			work.mu.Unlock()
			webapi.SetHeaders(w.Header())
			if strings.HasPrefix(r.URL.Path, readerapi.Prefix) {
				readerapi.RefuseUnavailable(w, r)
				return
			}
			if strings.HasPrefix(r.URL.Path, adminapi.Prefix) {
				adminapi.RefuseUnavailable(w, r)
				return
			}
			refuse(w, stopping)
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
// site lock. The daemon has ended the context of the admin interface's actions
// before.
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
	if s.adminAPI != nil {
		// Its actions can outlast their requests.
		s.adminAPI.Wait()
	}
}

// Address is the address of the HTTPS management listener, or empty.
func (s *Service) Address() string {
	if s.management == nil {
		return ""
	}
	return s.management.listener.Addr().String()
}

// authenticateManagement verifies outside the daemon lock. The caller checks
// that the exact verifier and scope still belong to the user while holding the
// lock at the point it reads or changes the peer's subscription.
func (s *Service) authenticateManagement(w http.ResponseWriter, r *http.Request, peer string) (peers.ManagementCredential, bool) {
	if r.TLS == nil {
		// The listener has nothing but HTTPS, so no client sees this.
		http.Error(w, "HTTPS required", http.StatusBadRequest)
		return peers.ManagementCredential{}, false
	}
	username, secret, ok := r.BasicAuth()
	if !ok {
		refuse(w, unauthenticated)
		return peers.ManagementCredential{}, false
	}
	var credential peers.ManagementCredential
	login := s.logins.CheckPeer(w, r, managementService, username, func() bool {
		s.locked(func(d Daemon) { credential, _ = d.Registry.ManagementCredential(username) })
		return s.verify(credential, secret)
	})
	switch {
	case login == nil:
	case login.Status == http.StatusUnauthorized:
		refuse(w, unauthenticated)
		return peers.ManagementCredential{}, false
	default:
		w.Header().Set("Retry-After", strconv.Itoa(login.RetryAfterSeconds()))
		if login.Status == http.StatusTooManyRequests {
			refuse(w, lockedOut)
		} else {
			refuse(w, noLoginSlot)
		}
		return peers.ManagementCredential{}, false
	}
	if credential.Peer != peer {
		refuse(w, wrongPeer)
		return peers.ManagementCredential{}, false
	}
	s.enterPeerLogin(credential, s.logins.ClientAddress(r))
	return credential, true
}

func (d Daemon) managementCredentialCurrent(credential peers.ManagementCredential) bool {
	current, found := d.Registry.ManagementCredential(credential.Username)
	return d.Web.Enabled && d.Web.Peers && found && current == credential
}
