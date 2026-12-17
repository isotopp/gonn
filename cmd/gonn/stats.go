package main

import (
	"context"
	"fmt"

	"gonn/internal/management"
	"gonn/internal/nntp"
	"gonn/internal/storage"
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
	TransitImplicitTLS string `json:"transit_implicit_tls"`
	TransitStartTLS    string `json:"transit_starttls"`
	ReaderImplicitTLS  string `json:"reader_implicit_tls"`
	ReaderStartTLS     string `json:"reader_starttls"`
	ManagementHTTPS    string `json:"management_https"`
	MetricsHTTP        string `json:"metrics_http"`
}

func (s statsReply) Text() string {
	l := s.Listeners
	return fmt.Sprintf("gonn is running\ntransit implicit TLS: %s\ntransit STARTTLS: %s\nreader implicit TLS: %s\nreader STARTTLS: %s\nmanagement HTTPS: %s\nmetrics HTTP: %s\n",
		l.TransitImplicitTLS, l.TransitStartTLS, l.ReaderImplicitTLS, l.ReaderStartTLS, l.ManagementHTTPS, l.MetricsHTTP) +
		s.Counters.Text() + s.Storage.Text()
}

func (s *daemon) stats(ctx context.Context) statsReply {
	// The listener addresses change only under the daemon's mutex, so they
	// are read under it as one snapshot. The counters are read without it,
	// because counting can open a peer queue.
	s.mu.Lock()
	addresses := listenerAddresses{
		TransitImplicitTLS: s.transit.Address(nntp.ImplicitTLS), TransitStartTLS: s.transit.Address(nntp.StartTLS),
		ReaderImplicitTLS: s.reader.Address(nntp.ImplicitTLS), ReaderStartTLS: s.reader.Address(nntp.StartTLS),
		ManagementHTTPS: s.management.Address(), MetricsHTTP: s.management.MetricsAddress(),
	}
	s.mu.Unlock()
	return statsReply{Listeners: addresses, Counters: s.management.StatsCounters(), Storage: s.storage.Stats(ctx)}
}
