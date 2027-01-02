package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"time"

	"github.com/isotopp/gonn/internal/attention"
)

// attentionWait is how long the database and the header file may take to say what
// attention.State needs of them.
const attentionWait = time.Second

// lookForAttention returns what the list of what needs attention goes by. It holds the
// daemon's mutex only to copy the settings and the peers. An error of one source is in
// its field, and the others are read all the same.
func (s *daemon) lookForAttention(ctx context.Context) attention.State {
	s.mu.Lock()
	cfg, registry, rules, without := s.cfg, s.peers, s.spamRules.Rules(), s.dropsWithoutCopies()
	s.mu.Unlock()
	state := attention.State{
		Now: time.Now(), Counters: s.management.Snapshot(), CertificateEnds: firstEnd(s.certificate.Load()),
		MinFree: s.runtime.MinFree, ControlChecksOff: !cfg.Controls.CheckSignatures, Paused: map[string]bool{},
	}
	state.Floods, state.SpamRulesOver, state.DropsWithoutCopies = s.spamStats.Floods(state.Now), rulesOver(rules, state.Now), without != nil
	for _, peer := range registry.Entries() {
		state.Fed = state.Fed || peer.HasInbound()
		state.Paused[peer.Name] = peer.OutboundPaused
	}
	ctx, cancel := context.WithTimeout(ctx, attentionWait)
	defer cancel()
	state.Controls, state.ControlsErr = s.controls.CountPendingControls(ctx)
	state.Search, state.SearchErr = s.headers.Stats(ctx)
	return state
}

// firstEnd is when the first certificate of a chain ends. It goes by all of them, as
// the probe behind the alert GonnCertificateExpiring does. gonn has read the first
// one before it uses the chain. One of the others that cannot be read is left out.
func firstEnd(chain *tls.Certificate) time.Time {
	var first time.Time
	for _, der := range chain.Certificate {
		certificate, err := x509.ParseCertificate(der)
		if err == nil && (first.IsZero() || certificate.NotAfter.Before(first)) {
			first = certificate.NotAfter
		}
	}
	return first
}
