package main

import (
	"context"
	"io"
	"log/slog"
	"time"
)

const certificateCheckInterval = 12 * time.Hour

func serveSite(ctx context.Context, site string, out io.Writer) error {
	ticker := time.NewTicker(certificateCheckInterval)
	defer ticker.Stop()
	return serveSiteWithCertificateChecks(ctx, site, out, ticker.C)
}

func (s *controlServer) watchCertificate(ctx context.Context, ticks <-chan time.Time) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-ticks:
				if !ok {
					return
				}
				if err := s.refreshCertificate(); err != nil {
					slog.Warn("TLS certificate refresh failed", "error", err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *controlServer) refreshCertificate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	certificate, err := s.cfg.LoadCertificate(s.site)
	if err != nil {
		return err
	}
	s.certificate.Store(&certificate)
	return nil
}
