package management

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gonn/internal/admissionstate"
	"gonn/internal/counters"
	"gonn/internal/latency"
	"gonn/internal/peers"
)

func (s *Service) counters(ctx context.Context) counters.Snapshot {
	snapshot := s.admission.Counters()
	snapshot.Started = s.started
	snapshot.Filings = s.history.FilingStats()
	active := s.storage.Active()
	var registry peers.Registry
	s.locked(func(d Daemon) { registry = d.Registry })
	for name, buffer := range active.Buffers {
		snapshot.Spools = append(snapshot.Spools, counters.Spool{Name: name, Syncs: buffer.SyncStats()})
	}
	slices.SortFunc(snapshot.Spools, func(a, b counters.Spool) int { return strings.Compare(a.Name, b.Name) })
	for _, peer := range registry.Entries() {
		if peer.Outbound == nil {
			continue
		}
		snapshot.Peers = append(snapshot.Peers, s.outbound.PeerCounters(ctx, peer.Name))
	}
	if s.syncRounds != nil {
		rounds := s.syncRounds.Stats()
		snapshot.SyncRounds, snapshot.SyncRoundDurations, snapshot.SyncRoundWaiting = rounds.Rounds, rounds.Durations, rounds.Waiting
	}
	snapshot.Databases = append(snapshot.Databases, counters.Database{Database: "metadata", Syncs: s.history.SyncStats()})
	for _, open := range s.outbound.OpenQueues() {
		snapshot.Databases = append(snapshot.Databases, counters.Database{Database: "queue", Peer: open.Peer, Syncs: open.Store.SyncStats()})
	}
	return snapshot
}

// CountersText reports the counters as stable "name: value" lines, for the
// stats command.
func (s *Service) CountersText(ctx context.Context) string {
	return countersText(s.counters(ctx))
}

func countersText(c counters.Snapshot) string {
	var out strings.Builder
	percentiles := func(name string, d latency.Snapshot) {
		for _, q := range []struct {
			label string
			value float64
		}{{"p50", 0.5}, {"p99", 0.99}} {
			v, ok := d.Quantile(q.value)
			if !ok {
				fmt.Fprintf(&out, "%s %s: none\n", name, q.label)
				continue
			}
			fmt.Fprintf(&out, "%s %s: %s\n", name, q.label, significant(v))
		}
	}
	fmt.Fprintf(&out, "uptime: %s\n", time.Since(c.Started).Round(time.Second))
	fmt.Fprintf(&out, "admission: %s\n", admissionText(c.Admission))
	fmt.Fprintf(&out, "articles accepted: %d\narticles accepted bytes: %d\narticles refused: %d\narticles rejected: %d\narticles deferred: %d\n",
		c.Accepted, c.AcceptedBytes, c.Refused, c.Rejected, c.Deferred)
	for _, command := range counters.Commands {
		percentiles("transit "+command.String()+" reply", c.Replies[command])
	}
	percentiles("reader post", c.ReaderPosts)
	fmt.Fprintf(&out, "filing batches: %d\nfiling batch items: %d\nfiling busy: %s\n",
		c.Filings.Batches, c.Filings.Items, c.Filings.Busy.Round(time.Millisecond))
	percentiles("filing batch", c.Filings.Durations)
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "spool %s syncs: %d\nspool %s sync time: %s\n", spool.Name, spool.Syncs.Syncs, spool.Name, spool.Syncs.Time.Round(time.Millisecond))
		percentiles("spool "+spool.Name+" sync", spool.Syncs.Durations)
	}
	fmt.Fprintf(&out, "sync rounds: %d\nsync round waiting: %d\n", c.SyncRounds, c.SyncRoundWaiting)
	percentiles("sync round", c.SyncRoundDurations)
	for _, database := range c.Databases {
		name := "database " + database.Database
		if database.Peer != "" {
			name += " " + database.Peer
		}
		fmt.Fprintf(&out, "%s syncs: %d\n", name, database.Syncs.Syncs)
		percentiles(name+" sync", database.Syncs.Durations)
	}
	for _, peer := range c.Peers {
		fmt.Fprintf(&out, "outbound %s accepted: %d\noutbound %s refused: %d\noutbound %s deferred: %d\n",
			peer.Name, peer.Accepted, peer.Name, peer.Refused, peer.Name, peer.Deferred)
		if peer.WaitingErr != nil {
			fmt.Fprintf(&out, "outbound %s waiting: unknown (%v)\n", peer.Name, peer.WaitingErr)
		} else {
			fmt.Fprintf(&out, "outbound %s waiting: %d\n", peer.Name, peer.Waiting)
		}
		for _, command := range counters.Commands {
			percentiles("outbound "+peer.Name+" "+command.String()+" round trip", peer.RoundTrips[command])
		}
	}
	return out.String()
}

// admissionText is the admission line: the state, the reason, and each
// failed store with its first error.
func admissionText(a admissionstate.Snapshot) string {
	line := a.State.String()
	if a.Reason != "" {
		line += "; reason: " + oneLine(a.Reason)
	}
	if len(a.Failed) > 0 {
		stores := make([]string, 0, len(a.Failed))
		for _, failed := range a.Failed {
			stores = append(stores, failed.Store+" ("+oneLine(failed.Err.Error())+")")
		}
		line += "; failed: " + strings.Join(stores, ", ")
	}
	return line
}

// oneLine keeps an error on its stats line.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// significant rounds a duration to three significant digits.
func significant(d time.Duration) time.Duration {
	unit := time.Duration(1)
	for d/unit >= 1000 {
		unit *= 10
	}
	return d.Round(unit)
}

// prometheusText renders the counters in the Prometheus text exposition
// format, version 0.0.4.
func (s *Service) prometheusText(ctx context.Context) string {
	return prometheusText(s.counters(ctx))
}

func prometheusText(c counters.Snapshot) string {
	var out strings.Builder
	metric := func(name, kind, help string) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	// histogram writes one histogram's series; labels is empty or a list
	// of name="value" pairs without braces.
	histogram := func(name, labels string, d latency.Snapshot) {
		prefix := labels
		if prefix != "" {
			prefix += ","
		}
		for i, bound := range latency.Bounds {
			fmt.Fprintf(&out, "%s_bucket{%sle=%q} %d\n", name, prefix, strconv.FormatFloat(bound.Seconds(), 'g', -1, 64), d.Buckets[i])
		}
		fmt.Fprintf(&out, "%s_bucket{%sle=\"+Inf\"} %d\n", name, prefix, d.Count)
		if labels != "" {
			labels = "{" + labels + "}"
		}
		fmt.Fprintf(&out, "%s_sum%s %g\n%s_count%s %d\n", name, labels, d.Sum.Seconds(), name, labels, d.Count)
	}
	metric("gonn_start_time_seconds", "gauge", "Start time of the daemon since the Unix epoch.")
	fmt.Fprintf(&out, "gonn_start_time_seconds %d\n", c.Started.Unix())
	metric("gonn_admission_state", "gauge", "Admission state: the series of the current state is 1, the others 0.")
	for _, state := range admissionstate.States {
		value := 0
		if state == c.Admission.State {
			value = 1
		}
		fmt.Fprintf(&out, "gonn_admission_state{state=%q} %d\n", state.String(), value)
	}
	metric("gonn_store_failed", "gauge", "Stores that failed permanently since the start, each at 1. Only a restart clears them.")
	for _, failed := range c.Admission.Failed {
		fmt.Fprintf(&out, "gonn_store_failed{store=%s} 1\n", promLabel(failed.Store))
	}
	metric("gonn_articles_total", "counter", "Articles offered or posted, by the decision made for them.")
	for _, d := range []struct {
		name  string
		value int64
	}{{"accepted", c.Accepted}, {"refused", c.Refused}, {"rejected", c.Rejected}, {"deferred", c.Deferred}} {
		fmt.Fprintf(&out, "gonn_articles_total{decision=%q} %d\n", d.name, d.value)
	}
	metric("gonn_accepted_bytes_total", "counter", "Bytes of accepted articles.")
	fmt.Fprintf(&out, "gonn_accepted_bytes_total %d\n", c.AcceptedBytes)
	metric("gonn_transit_reply_duration_seconds", "histogram", "Time from the end of a transit command, its article included, to its reply.")
	for _, command := range counters.Commands {
		histogram("gonn_transit_reply_duration_seconds", fmt.Sprintf("command=%q", command.String()), c.Replies[command])
	}
	metric("gonn_reader_post_duration_seconds", "histogram", "Time from the end of a reader post's article to its reply, including the sync round a 240 waits for.")
	histogram("gonn_reader_post_duration_seconds", "", c.ReaderPosts)
	metric("gonn_filing_batches_total", "counter", "Transactions run by the batched filing writer.")
	fmt.Fprintf(&out, "gonn_filing_batches_total %d\n", c.Filings.Batches)
	metric("gonn_filing_items_total", "counter", "Filings committed through the batched writer.")
	fmt.Fprintf(&out, "gonn_filing_items_total %d\n", c.Filings.Items)
	metric("gonn_filing_busy_seconds_total", "counter", "Time the filing writer spent running batches. A rate near 1 means it is saturated.")
	fmt.Fprintf(&out, "gonn_filing_busy_seconds_total %g\n", c.Filings.Busy.Seconds())
	metric("gonn_filing_batch_duration_seconds", "histogram", "Time the filing writer took for each batch.")
	histogram("gonn_filing_batch_duration_seconds", "", c.Filings.Durations)
	metric("gonn_spool_syncs_total", "counter", "Data syncs of each cycbuff.")
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "gonn_spool_syncs_total{buffer=%s} %d\n", promLabel(spool.Name), spool.Syncs.Syncs)
	}
	metric("gonn_spool_sync_seconds_total", "counter", "Time spent syncing each cycbuff.")
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "gonn_spool_sync_seconds_total{buffer=%s} %g\n", promLabel(spool.Name), spool.Syncs.Time.Seconds())
	}
	metric("gonn_spool_sync_duration_seconds", "histogram", "Time each data sync of a cycbuff took.")
	for _, spool := range c.Spools {
		histogram("gonn_spool_sync_duration_seconds", "buffer="+promLabel(spool.Name), spool.Syncs.Durations)
	}
	metric("gonn_sync_rounds_total", "counter", "Sync rounds run: each syncs the changed cycbuffs, then the metadata database, then the changed peer queues.")
	fmt.Fprintf(&out, "gonn_sync_rounds_total %d\n", c.SyncRounds)
	metric("gonn_sync_round_waiting", "gauge", "Reader posts waiting for a sync round that has not started yet.")
	fmt.Fprintf(&out, "gonn_sync_round_waiting %d\n", c.SyncRoundWaiting)
	metric("gonn_sync_round_duration_seconds", "histogram", "Time each whole sync round took.")
	histogram("gonn_sync_round_duration_seconds", "", c.SyncRoundDurations)
	metric("gonn_database_sync_duration_seconds", "histogram", "Time each sync of the metadata database or of a peer queue took. Rounds skip a database without commits.")
	for _, database := range c.Databases {
		labels := "database=" + promLabel(database.Database)
		if database.Peer != "" {
			labels += ",peer=" + promLabel(database.Peer)
		}
		histogram("gonn_database_sync_duration_seconds", labels, database.Syncs.Durations)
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
	metric("gonn_outbound_round_trip_seconds", "histogram", "Time from sending a command to a downstream to its reply. For IHAVE, the whole offer.")
	for _, peer := range c.Peers {
		for _, command := range counters.Commands {
			histogram("gonn_outbound_round_trip_seconds", fmt.Sprintf("peer=%s,command=%q", promLabel(peer.Name), command.String()), peer.RoundTrips[command])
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
