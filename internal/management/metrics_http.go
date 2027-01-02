package management

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/webserver"
)

const prometheusContentType = "text/plain; version=0.0.4; charset=utf-8"

// serveAuthenticatedMetrics serves GET /metrics on the management HTTPS
// listener to a client presenting the token from metrics.token-file. The
// file is read for each request, so the token can be rotated in place.
// Without a token file the endpoint does not exist.
//
// Anybody can ask, so without a token there is no look at the disk, and never
// one at the daemon's mutex. Wrong tokens lock nobody out: after a change of the
// token, Prometheus would lose its address for all logins.
func (s *Service) serveAuthenticatedMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	settings := s.metricsSettings.Load()
	if settings == nil || settings.TokenFile == "" {
		http.NotFound(w, r)
		return
	}
	if r.TLS == nil {
		http.Error(w, "HTTPS required", http.StatusBadRequest)
		return
	}
	presented, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		refuseMetrics(w)
		return
	}
	token, err := settings.Token(s.site)
	if err != nil {
		s.tokenErrors.add(err)
		http.Error(w, "Metrics unavailable", http.StatusServiceUnavailable)
		return
	}
	if subtle.ConstantTimeCompare([]byte(presented), []byte(token)) != 1 {
		s.wrongTokens.add(s.logins.ClientAddress(r))
		refuseMetrics(w)
		return
	}
	s.serveMetrics(w, r)
}

func refuseMetrics(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="gonn metrics"`)
	http.Error(w, "Authentication required", http.StatusUnauthorized)
}

// repeatsLogInterval is how often a repeats logs at most.
const repeatsLogInterval = time.Minute

// repeats logs what others can make happen as often as they like: the first at once, and
// what comes in the time after a line together at its end.
type repeats[T any] struct {
	// log gets how many there were since the last line, and the latest.
	log func(count int, latest T)

	mu     sync.Mutex
	count  int
	latest T
	// logging is true until repeatsLogInterval after the last line.
	logging bool
}

func (r *repeats[T]) add(latest T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	r.latest = latest
	if !r.logging {
		r.flush()
	}
}

// flush requires mu. It logs what is not logged yet, if there is anything, and looks
// again after repeatsLogInterval.
func (r *repeats[T]) flush() {
	r.logging = r.count > 0
	if !r.logging {
		return
	}
	r.log(r.count, r.latest)
	r.count = 0
	time.AfterFunc(repeatsLogInterval, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.flush()
	})
}

func (s *Service) serveMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", prometheusContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(s.prometheusText(r.Context())))
}

// PrepareMetrics opens the plain-HTTP metrics listener when it is enabled,
// reusing the running one if its address is unchanged. The change also sets the
// token file of the HTTPS listener.
func (s *Service) PrepareMetrics(cfg site.MetricsSettings) (*Change, error) {
	change := &Change{slot: &s.metricsListener, publish: func() { s.metricsSettings.Store(&cfg) }}
	if !cfg.Enabled {
		return change, nil
	}
	if active := s.metricsListener; active != nil && active.bind == cfg.Address {
		change.next = active
		return change, nil
	}
	socket, err := s.metricsListener.replace(cfg.Address)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", s.serveMetrics)
	change.next = &managementEndpoint{
		bind:     cfg.Address,
		listener: socket,
		limits:   s.metricsLimits,
		plain:    true,
		server:   webserver.New(s.trackManagementRequests(mux)),
	}
	change.opened = true
	return change, nil
}

// MetricsAddress is the address of the plain-HTTP metrics listener, or
// empty.
func (s *Service) MetricsAddress() string {
	if s.metricsListener == nil {
		return ""
	}
	return s.metricsListener.listener.Addr().String()
}
