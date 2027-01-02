package main

import (
	"context"
	"fmt"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/storage"
)

// statsReply is the reply of gonn stats: the listener addresses, the
// counters and the storage figures. In JSON the counters' fields sit at
// the top level beside listeners and storage.
type statsReply struct {
	Listeners listenerAddresses `json:"listeners"`
	management.Counters
	Storage storage.Stats `json:"storage"`
}

// listenerAddresses holds the address of each listener, empty for one
// that is not configured.
type listenerAddresses struct {
	NNTPImplicitTLS string `json:"nntp_implicit_tls"`
	NNTPStartTLS    string `json:"nntp_starttls"`
	ManagementHTTPS string `json:"management_https"`
	MetricsHTTP     string `json:"metrics_http"`
}

func (s statsReply) Text() string {
	l := s.Listeners
	return fmt.Sprintf("gonn is running\nNNTP implicit TLS: %s\nNNTP STARTTLS: %s\nmanagement HTTPS: %s\nmetrics HTTP: %s\n",
		l.NNTPImplicitTLS, l.NNTPStartTLS, l.ManagementHTTPS, l.MetricsHTTP) +
		s.Counters.Text() + s.Storage.Text()
}

func (s *daemon) stats(ctx context.Context) statsReply {
	// The listener addresses change only under the daemon's mutex, so they
	// are read under it as one snapshot. The counters are read without it,
	// because counting can open a peer queue.
	s.mu.Lock()
	addresses := s.listenerAddresses()
	s.mu.Unlock()
	return statsReply{Listeners: addresses, Counters: s.management.StatsCounters(), Storage: s.storage.Stats(ctx)}
}

// listenerAddresses requires the daemon's mutex.
func (s *daemon) listenerAddresses() listenerAddresses {
	return listenerAddresses{
		NNTPImplicitTLS: s.nntp.Address(nntp.ImplicitTLS), NNTPStartTLS: s.nntp.Address(nntp.StartTLS),
		ManagementHTTPS: s.management.Address(), MetricsHTTP: s.management.MetricsAddress(),
	}
}
