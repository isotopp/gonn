package management

import (
	"bytes"
	"crypto/tls"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/site"
)

// scraper asks a service for its metrics as the HTTPS listener does, and has what the
// service logged.
type scraper struct {
	t       *testing.T
	service *Service
	file    string
	log     lockedLog
}

// lockedLog takes lines from timers too.
type lockedLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lockedLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

// take returns the lines and forgets them.
func (l *lockedLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	lines := slices.Collect(strings.Lines(l.text.String()))
	l.text.Reset()
	return lines
}

func newScraper(t *testing.T) *scraper {
	s := &scraper{t: t, file: "metrics.token"}
	dir := t.TempDir()
	s.service = New(Options{Site: dir})
	change, err := s.service.PrepareMetrics(site.MetricsSettings{TokenFile: s.file})
	if err != nil {
		t.Fatal(err)
	}
	change.Commit()
	s.file = filepath.Join(dir, s.file)
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&s.log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return s
}

func (s *scraper) ask(authorization string, want int) {
	s.t.Helper()
	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodGet, "/metrics", nil)
	r.TLS = new(tls.ConnectionState)
	r.RemoteAddr = "192.0.2.7:4711"
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	s.service.serveAuthenticatedMetrics(w, r)
	if w.Code != want {
		s.t.Fatalf("%q got %d, want %d: %s", authorization, w.Code, want, w.Body)
	}
}

// logged checks and forgets what was logged. want has a part of each line.
func (s *scraper) logged(want ...string) {
	s.t.Helper()
	lines := s.log.take()
	if len(lines) != len(want) {
		s.t.Fatalf("logged %q, want %q", lines, want)
	}
	for i, line := range lines {
		if !strings.Contains(line, want[i]) {
			s.t.Errorf("logged %q, want %q", line, want[i])
		}
	}
}

// Somebody who tries tokens is in the log, and cannot fill it. Nobody is locked out: a
// Prometheus that still has the old token must not lose its address for all logins.
func TestWrongMetricsTokensAreLoggedOnceAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScraper(t)
		if err := os.WriteFile(s.file, []byte("the-right-token\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// These try no token.
		s.ask("", http.StatusUnauthorized)
		s.ask("Basic eDp5", http.StatusUnauthorized)
		s.logged()

		s.ask("Bearer guess-1", http.StatusUnauthorized)
		s.logged(`level=WARN msg="metrics token refused" count=1 addr=192.0.2.7`)
		for range 1000 {
			s.ask("Bearer guess-2", http.StatusUnauthorized)
		}
		s.logged()
		time.Sleep(time.Minute)
		synctest.Wait()
		s.logged(`msg="metrics token refused" count=1000 addr=192.0.2.7`)
		time.Sleep(time.Hour)
		synctest.Wait()
		s.logged()
		s.ask("Bearer guess-3", http.StatusUnauthorized)
		s.logged("count=1 ")
		time.Sleep(time.Minute) // The timer of the last line ends.
	})
}

// A file that cannot be used is the operator's fault, and others can ask as often as
// they like. Who shows no token does not make gonn look at the file.
func TestAnUnusableMetricsTokenFileIsLoggedOnceAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScraper(t)
		s.ask("", http.StatusUnauthorized)
		s.logged()
		for range 100 {
			s.ask("Bearer a-token", http.StatusServiceUnavailable)
		}
		s.logged(`level=WARN msg="metrics token unavailable" count=1 error="the file of metrics.token-file is not there"`)
		if err := os.WriteFile(s.file, []byte(" \n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s.ask("Bearer ", http.StatusServiceUnavailable)
		time.Sleep(time.Minute)
		synctest.Wait()
		s.logged(`count=100 error="the file of metrics.token-file cannot be used: it is empty"`)
		time.Sleep(time.Minute)
	})
}
