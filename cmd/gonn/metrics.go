package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gonn/internal/counters"
)

func (s *controlServer) counters(ctx context.Context) counters.Snapshot {
	snapshot := s.inbound.Snapshot()
	snapshot.Started = s.started
	snapshot.Filings = s.admission.history.FilingStats()
	active := s.storage.Active()
	s.mu.Lock()
	registry := s.peers
	s.mu.Unlock()
	for name, buffer := range active.Buffers {
		snapshot.Spools = append(snapshot.Spools, counters.Spool{Name: name, Syncs: buffer.SyncStats()})
	}
	slices.SortFunc(snapshot.Spools, func(a, b counters.Spool) int { return strings.Compare(a.Name, b.Name) })
	for _, peer := range registry.Entries() {
		if peer.Outbound == nil {
			continue
		}
		delivery := s.outboundStats.ForPeer(peer.Name).Peer(peer.Name)
		delivery.Waiting, delivery.WaitingErr = s.waitingDeliveries(ctx, peer.Name)
		snapshot.Peers = append(snapshot.Peers, delivery)
	}
	return snapshot
}

// countersText reports the counters as stable "name: value" lines, for the
// stats command.
func (s *controlServer) countersText(ctx context.Context) string {
	c := s.counters(ctx)
	var out strings.Builder
	fmt.Fprintf(&out, "uptime: %s\n", time.Since(c.Started).Round(time.Second))
	fmt.Fprintf(&out, "articles accepted: %d\narticles accepted bytes: %d\narticles refused: %d\narticles rejected: %d\narticles deferred: %d\n",
		c.Accepted, c.AcceptedBytes, c.Refused, c.Rejected, c.Deferred)
	fmt.Fprintf(&out, "filing batches: %d\nfiling batch items: %d\nfiling busy: %s\n",
		c.Filings.Batches, c.Filings.Items, c.Filings.Busy.Round(time.Millisecond))
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "spool %s syncs: %d\nspool %s sync time: %s\n", spool.Name, spool.Syncs.Syncs, spool.Name, spool.Syncs.Time.Round(time.Millisecond))
	}
	for _, peer := range c.Peers {
		fmt.Fprintf(&out, "outbound %s accepted: %d\noutbound %s refused: %d\noutbound %s deferred: %d\n",
			peer.Name, peer.Accepted, peer.Name, peer.Refused, peer.Name, peer.Deferred)
		if peer.WaitingErr != nil {
			fmt.Fprintf(&out, "outbound %s waiting: unknown (%v)\n", peer.Name, peer.WaitingErr)
			continue
		}
		fmt.Fprintf(&out, "outbound %s waiting: %d\n", peer.Name, peer.Waiting)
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
	fmt.Fprintf(&out, "gonn_start_time_seconds %d\n", c.Started.Unix())
	metric("gonn_articles_total", "counter", "Articles offered or posted, by the decision made for them.")
	for _, d := range []struct {
		name  string
		value int64
	}{{"accepted", c.Accepted}, {"refused", c.Refused}, {"rejected", c.Rejected}, {"deferred", c.Deferred}} {
		fmt.Fprintf(&out, "gonn_articles_total{decision=%q} %d\n", d.name, d.value)
	}
	metric("gonn_accepted_bytes_total", "counter", "Bytes of accepted articles.")
	fmt.Fprintf(&out, "gonn_accepted_bytes_total %d\n", c.AcceptedBytes)
	metric("gonn_filing_batches_total", "counter", "Transactions run by the batched filing writer.")
	fmt.Fprintf(&out, "gonn_filing_batches_total %d\n", c.Filings.Batches)
	metric("gonn_filing_items_total", "counter", "Filings committed through the batched writer.")
	fmt.Fprintf(&out, "gonn_filing_items_total %d\n", c.Filings.Items)
	metric("gonn_filing_busy_seconds_total", "counter", "Time the filing writer spent running batches. A rate near 1 means it is saturated.")
	fmt.Fprintf(&out, "gonn_filing_busy_seconds_total %g\n", c.Filings.Busy.Seconds())
	metric("gonn_spool_syncs_total", "counter", "Data syncs of each cycbuff.")
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "gonn_spool_syncs_total{buffer=%s} %d\n", promLabel(spool.Name), spool.Syncs.Syncs)
	}
	metric("gonn_spool_sync_seconds_total", "counter", "Time spent syncing each cycbuff.")
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "gonn_spool_sync_seconds_total{buffer=%s} %g\n", promLabel(spool.Name), spool.Syncs.Time.Seconds())
	}
	metric("gonn_outbound_replies_total", "counter", "Downstream replies to offered articles, by peer and result.")
	for _, peer := range c.Peers {
		for _, r := range []struct {
			name  string
			value int64
		}{{"accepted", peer.Accepted}, {"refused", peer.Refused}, {"deferred", peer.Deferred}} {
			fmt.Fprintf(&out, "gonn_outbound_replies_total{peer=%s,result=%q} %d\n", promLabel(peer.Name), r.name, r.value)
		}
	}
	metric("gonn_outbound_waiting", "gauge", "Deliveries waiting in each peer's queue.")
	for _, peer := range c.Peers {
		if peer.WaitingErr == nil {
			fmt.Fprintf(&out, "gonn_outbound_waiting{peer=%s} %d\n", promLabel(peer.Name), peer.Waiting)
		}
	}
	return out.String()
}

// promLabel quotes a label value, escaping backslash, quote and newline.
func promLabel(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(value) + `"`
}
