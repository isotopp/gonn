package management

import (
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"gonn/internal/site"
	"gonn/internal/sitefile"
)

const prometheusContentType = "text/plain; version=0.0.4; charset=utf-8"

// serveAuthenticatedMetrics serves GET /metrics on the management HTTPS
// listener to a client presenting the token from metrics.token-file. The
// file is read for each request, so the token can be rotated in place.
// Without a token file the endpoint does not exist.
func (s *Service) serveAuthenticatedMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var tokenFile string
	s.locked(func(d Daemon) { tokenFile = d.MetricsTokenFile })
	if tokenFile == "" {
		http.NotFound(w, r)
		return
	}
	if r.TLS == nil {
		http.Error(w, "HTTPS required", http.StatusBadRequest)
		return
	}
	// The file can change between reloads, so its mode is checked here too.
	path := sitefile.Path(s.site, tokenFile)
	err := sitefile.CheckPrivate(path)
	var raw []byte
	if err == nil {
		raw, err = os.ReadFile(path)
	}
	token := strings.TrimSpace(string(raw))
	if err != nil || token == "" {
		slog.Warn("metrics token unavailable", "file", tokenFile, "error", err)
		http.Error(w, "Metrics unavailable", http.StatusServiceUnavailable)
		return
	}
	presented, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found || subtle.ConstantTimeCompare([]byte(presented), []byte(token)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gonn metrics"`)
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	s.serveMetrics(w, r)
}

func (s *Service) serveMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", prometheusContentType)
	_, _ = w.Write([]byte(s.prometheusText(r.Context())))
}

// PrepareMetrics opens the plain-HTTP metrics listener when it is enabled,
// reusing the running one if its address is unchanged.
func (s *Service) PrepareMetrics(cfg site.MetricsSettings) (*Change, error) {
	change := &Change{slot: &s.metricsListener}
	if !cfg.Enabled {
		return change, nil
	}
	if active := s.metricsListener; active != nil && active.bind == cfg.Address {
		change.next = active
		return change, nil
	}
	socket, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", s.serveMetrics)
	change.next = &managementEndpoint{
		bind:     cfg.Address,
		listener: socket,
		plain:    true,
		server: &http.Server{
			Handler:           s.trackManagementRequests(mux),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    16 << 10,
		},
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
