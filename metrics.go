package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// inboundCounters count articles by the decision made for them since the
// daemon started, whether they came from a feed or a reader post.
type inboundCounters struct {
	accepted, rejected, deferred atomic.Int64
	acceptedBytes                atomic.Int64
	// refused counts offers declined because the article is already known.
	refused atomic.Int64
}

func (c *inboundCounters) record(disposition transferDisposition, size int) {
	switch disposition {
	case transferAccepted:
		c.accepted.Add(1)
		c.acceptedBytes.Add(int64(size))
	case transferRefused:
		c.refused.Add(1)
	case transferRejected:
		c.rejected.Add(1)
	case transferDeferred:
		c.deferred.Add(1)
	}
}

// deliveryCounters count one downstream's replies since the daemon started.
type deliveryCounters struct {
	accepted, refused, deferred atomic.Int64
}

func (c *deliveryCounters) record(result deliveryResult) {
	switch result {
	case deliveryAccepted:
		c.accepted.Add(1)
	case deliveryRefused:
		c.refused.Add(1)
	case deliveryDeferred:
		c.deferred.Add(1)
	}
}

type outboundCounters struct {
	mu    sync.Mutex
	peers map[string]*deliveryCounters
}

func (c *outboundCounters) forPeer(name string) *deliveryCounters {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == nil {
		c.peers = make(map[string]*deliveryCounters)
	}
	counters := c.peers[name]
	if counters == nil {
		counters = &deliveryCounters{}
		c.peers[name] = counters
	}
	return counters
}

// countersText reports the counters as stable "name: value" lines, for the
// stats command. Queue depths are read from each peer's queue.
func (s *controlServer) countersText(ctx context.Context) string {
	var out strings.Builder
	in := &s.inbound
	fmt.Fprintf(&out, "uptime: %s\n", time.Since(s.started).Round(time.Second))
	fmt.Fprintf(&out, "articles accepted: %d\narticles accepted bytes: %d\narticles refused: %d\narticles rejected: %d\narticles deferred: %d\n",
		in.accepted.Load(), in.acceptedBytes.Load(), in.refused.Load(), in.rejected.Load(), in.deferred.Load())

	filings := s.admission.history.FilingStats()
	fmt.Fprintf(&out, "filing batches: %d\nfiling batch items: %d\nfiling busy: %s\n",
		filings.Batches, filings.Items, filings.Busy.Round(time.Millisecond))

	s.mu.Lock()
	active := s.storage.active
	registry := s.peers
	s.mu.Unlock()
	names := make([]string, 0, len(active.buffers))
	for name := range active.buffers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		syncs := active.buffers[name].SyncStats()
		fmt.Fprintf(&out, "spool %s syncs: %d\nspool %s sync time: %s\n", name, syncs.Syncs, name, syncs.Time.Round(time.Millisecond))
	}

	for _, peer := range registry.Entries() {
		if peer.Outbound == nil {
			continue
		}
		delivery := s.outboundStats.forPeer(peer.Name)
		fmt.Fprintf(&out, "outbound %s accepted: %d\noutbound %s refused: %d\noutbound %s deferred: %d\n",
			peer.Name, delivery.accepted.Load(), peer.Name, delivery.refused.Load(), peer.Name, delivery.deferred.Load())
		waiting, err := s.waitingDeliveries(ctx, peer.Name)
		if err != nil {
			fmt.Fprintf(&out, "outbound %s waiting: unknown (%v)\n", peer.Name, err)
			continue
		}
		fmt.Fprintf(&out, "outbound %s waiting: %d\n", peer.Name, waiting)
	}
	return out.String()
}
