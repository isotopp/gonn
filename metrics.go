package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gonn/internal/spool"
	"gonn/internal/sqlbatch"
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

// countersSnapshot is one reading of the counters, for both renderings.
type countersSnapshot struct {
	started                               time.Time
	accepted, refused, rejected, deferred int64
	acceptedBytes                         int64
	filings                               sqlbatch.Stats
	spools                                []spoolSnapshot
	peers                                 []peerSnapshot
}

type spoolSnapshot struct {
	name  string
	syncs spool.SyncStats
}

type peerSnapshot struct {
	name                        string
	accepted, refused, deferred int64
	waiting                     int64
	waitingErr                  error
}

func (s *controlServer) counters(ctx context.Context) countersSnapshot {
	in := &s.inbound
	snapshot := countersSnapshot{
		started: s.started, accepted: in.accepted.Load(), refused: in.refused.Load(),
		rejected: in.rejected.Load(), deferred: in.deferred.Load(), acceptedBytes: in.acceptedBytes.Load(),
		filings: s.admission.history.FilingStats(),
	}
	s.mu.Lock()
	active := s.storage.active
	registry := s.peers
	s.mu.Unlock()
	for name, buffer := range active.buffers {
		snapshot.spools = append(snapshot.spools, spoolSnapshot{name: name, syncs: buffer.SyncStats()})
	}
	slices.SortFunc(snapshot.spools, func(a, b spoolSnapshot) int { return strings.Compare(a.name, b.name) })
	for _, peer := range registry.Entries() {
		if peer.Outbound == nil {
			continue
		}
		delivery := s.outboundStats.forPeer(peer.Name)
		waiting, err := s.waitingDeliveries(ctx, peer.Name)
		snapshot.peers = append(snapshot.peers, peerSnapshot{
			name: peer.Name, accepted: delivery.accepted.Load(), refused: delivery.refused.Load(),
			deferred: delivery.deferred.Load(), waiting: waiting, waitingErr: err,
		})
	}
	return snapshot
}

// countersText reports the counters as stable "name: value" lines, for the
// stats command.
func (s *controlServer) countersText(ctx context.Context) string {
	c := s.counters(ctx)
	var out strings.Builder
	fmt.Fprintf(&out, "uptime: %s\n", time.Since(c.started).Round(time.Second))
	fmt.Fprintf(&out, "articles accepted: %d\narticles accepted bytes: %d\narticles refused: %d\narticles rejected: %d\narticles deferred: %d\n",
		c.accepted, c.acceptedBytes, c.refused, c.rejected, c.deferred)
	fmt.Fprintf(&out, "filing batches: %d\nfiling batch items: %d\nfiling busy: %s\n",
		c.filings.Batches, c.filings.Items, c.filings.Busy.Round(time.Millisecond))
	for _, spool := range c.spools {
		fmt.Fprintf(&out, "spool %s syncs: %d\nspool %s sync time: %s\n", spool.name, spool.syncs.Syncs, spool.name, spool.syncs.Time.Round(time.Millisecond))
	}
	for _, peer := range c.peers {
		fmt.Fprintf(&out, "outbound %s accepted: %d\noutbound %s refused: %d\noutbound %s deferred: %d\n",
			peer.name, peer.accepted, peer.name, peer.refused, peer.name, peer.deferred)
		if peer.waitingErr != nil {
			fmt.Fprintf(&out, "outbound %s waiting: unknown (%v)\n", peer.name, peer.waitingErr)
			continue
		}
		fmt.Fprintf(&out, "outbound %s waiting: %d\n", peer.name, peer.waiting)
	}
	return out.String()
}

// prometheusText renders the counters in the Prometheus text exposition
// format, version 0.0.4.
func (s *controlServer) prometheusText(ctx context.Context) string {
	c := s.counters(ctx)
	var out strings.Builder
	metric := func(name, kind, help string) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	metric("gonn_start_time_seconds", "gauge", "Start time of the daemon since the Unix epoch.")
	fmt.Fprintf(&out, "gonn_start_time_seconds %d\n", c.started.Unix())
	metric("gonn_articles_total", "counter", "Articles offered or posted, by the decision made for them.")
	for _, d := range []struct {
		name  string
		value int64
	}{{"accepted", c.accepted}, {"refused", c.refused}, {"rejected", c.rejected}, {"deferred", c.deferred}} {
		fmt.Fprintf(&out, "gonn_articles_total{decision=%q} %d\n", d.name, d.value)
	}
	metric("gonn_accepted_bytes_total", "counter", "Bytes of accepted articles.")
	fmt.Fprintf(&out, "gonn_accepted_bytes_total %d\n", c.acceptedBytes)
	metric("gonn_filing_batches_total", "counter", "Transactions run by the batched filing writer.")
	fmt.Fprintf(&out, "gonn_filing_batches_total %d\n", c.filings.Batches)
	metric("gonn_filing_items_total", "counter", "Filings committed through the batched writer.")
	fmt.Fprintf(&out, "gonn_filing_items_total %d\n", c.filings.Items)
	metric("gonn_filing_busy_seconds_total", "counter", "Time the filing writer spent running batches. A rate near 1 means it is saturated.")
	fmt.Fprintf(&out, "gonn_filing_busy_seconds_total %g\n", c.filings.Busy.Seconds())
	metric("gonn_spool_syncs_total", "counter", "Data syncs of each cycbuff.")
	for _, spool := range c.spools {
		fmt.Fprintf(&out, "gonn_spool_syncs_total{buffer=%s} %d\n", promLabel(spool.name), spool.syncs.Syncs)
	}
	metric("gonn_spool_sync_seconds_total", "counter", "Time spent syncing each cycbuff.")
	for _, spool := range c.spools {
		fmt.Fprintf(&out, "gonn_spool_sync_seconds_total{buffer=%s} %g\n", promLabel(spool.name), spool.syncs.Time.Seconds())
	}
	metric("gonn_outbound_replies_total", "counter", "Downstream replies to offered articles, by peer and result.")
	for _, peer := range c.peers {
		for _, r := range []struct {
			name  string
			value int64
		}{{"accepted", peer.accepted}, {"refused", peer.refused}, {"deferred", peer.deferred}} {
			fmt.Fprintf(&out, "gonn_outbound_replies_total{peer=%s,result=%q} %d\n", promLabel(peer.name), r.name, r.value)
		}
	}
	metric("gonn_outbound_waiting", "gauge", "Deliveries waiting in each peer's queue.")
	for _, peer := range c.peers {
		if peer.waitingErr == nil {
			fmt.Fprintf(&out, "gonn_outbound_waiting{peer=%s} %d\n", promLabel(peer.name), peer.waiting)
		}
	}
	return out.String()
}

// promLabel quotes a label value, escaping backslash, quote and newline.
func promLabel(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(value) + `"`
}
