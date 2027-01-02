package management

import (
	"context"
	"fmt"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/storage"
)

// SpamRulesKept is how many rules of the spam filter the history has. A site may have
// 1,000 of them, which is all the room there is. One request of the web admin
// interface can ask for so many series.
const SpamRulesKept = 50

// HistoryReadings returns the readings that the history of metrics keeps, as they
// are now. It costs as much as a scrape, and like that takes the daemon's mutex for a
// moment.
func (s *Service) HistoryReadings(ctx context.Context) []metrichistory.Reading {
	var search *headerfollow.Stats
	known := false
	if s.search != nil {
		stats, err := s.search.Stats(ctx)
		search, known = &stats, err == nil && stats.Enabled
	}
	return historyReadings(s.countersInMemory(), search, known)
}

// historyReadings chooses what the history keeps, for the charts of the web
// interfaces. The names are those of prometheusText and searchSeries. One without a
// label that the metric has is the sum over that label, since the history has
// only so much room. Series.Peer is set for each series about one peer, and for no
// other. behindKnown says that the search statistics know how far the header file is
// behind.
func historyReadings(c counters.Snapshot, search *headerfollow.Stats, behindKnown bool) []metrichistory.Reading {
	var out []metrichistory.Reading
	peer, needed := "", false
	add := func(kind metrichistory.Kind, value float64, name string, args ...any) {
		out = append(out, metrichistory.Reading{Name: fmt.Sprintf(name, args...), Peer: peer, Kind: kind, Needed: needed, Value: value})
	}
	rate := func(total int64, name string, args ...any) {
		add(metrichistory.Rate, float64(total), name, args...)
	}
	gauge := func(value float64, name string, args ...any) { add(metrichistory.Gauge, value, name, args...) }
	p99 := func(times latency.Snapshot, name string, args ...any) {
		out = append(out, metrichistory.Reading{Name: fmt.Sprintf(name, args...), Peer: peer, Kind: metrichistory.P99, Times: times})
	}

	// The feed.
	running := 0.0
	if c.Admission.State == admissionstate.Running {
		running = 1
	}
	gauge(running, `gonn_admission_state{state="running"}`)
	rate(c.Accepted, `gonn_articles_total{decision="accepted"}`)
	rate(c.Refused, `gonn_articles_total{decision="refused"}`)
	rate(c.Rejected, `gonn_articles_total{decision="rejected"}`)
	rate(c.Deferred, `gonn_articles_total{decision="deferred"}`)
	rate(c.Junked, `gonn_articles_total{decision="junk"}`)
	rate(c.Spam, `gonn_articles_total{decision="spam"}`)
	for _, reason := range counters.OfferDeferrals {
		rate(c.OffersDeferred[reason], "gonn_offers_deferred_total{reason=%q}", reason.String())
	}
	rate(c.AcceptedBytes, "gonn_accepted_bytes_total")
	for _, command := range counters.Commands {
		p99(c.Replies[command], "gonn_transit_reply_duration_seconds{command=%q}", command.String())
	}

	// Storage.
	if c.StorageFreeErr == nil {
		gauge(float64(c.StorageFree), "gonn_storage_free_bytes")
	}
	if c.ArticleStore.SizeErr == nil {
		gauge(float64(c.ArticleStore.Size), "gonn_article_store_size_bytes")
	}
	if c.ArticleStore.CompactionDebtErr == nil {
		gauge(float64(c.ArticleStore.CompactionDebt), "gonn_article_store_compaction_debt_bytes")
	}
	rate(c.ArticleStore.Logged+c.ArticleStore.Flushed+c.ArticleStore.Compacted, "gonn_article_store_written_bytes_total")
	rate(c.Filings.Batches, "gonn_filing_batches_total")
	rate(c.Filings.Items, "gonn_filing_items_total")
	add(metrichistory.Rate, c.Filings.Busy.Seconds(), "gonn_filing_busy_seconds_total")
	p99(c.Filings.Durations, "gonn_filing_batch_duration_seconds")
	rate(c.SyncRounds, "gonn_sync_rounds_total")
	gauge(float64(c.SyncRoundWaiting), "gonn_sync_round_waiting")
	p99(c.SyncRoundDurations, "gonn_sync_round_duration_seconds")
	for _, database := range c.Databases {
		if database.Peer == "" {
			label := promLabel(database.Database)
			p99(database.Durations, "gonn_database_sync_duration_seconds{database=%s}", label)
			rate(database.Durations.Count, "gonn_database_sync_duration_seconds_count{database=%s}", label)
			add(metrichistory.Rate, database.Durations.Sum.Seconds(), "gonn_database_sync_duration_seconds_sum{database=%s}", label)
		}
	}

	// Readers.
	rate(c.ReaderPosts.Count, "gonn_reader_post_duration_seconds_count")
	p99(c.ReaderPosts, "gonn_reader_post_duration_seconds")
	for kind := range postlimit.Kinds {
		rate(c.PostsOverLimit[kind], "gonn_posts_over_limit_total{limit=%q}", kind.String())
	}
	rate(c.Forwarded, "gonn_posts_forwarded_total")
	failed := int64(0)
	for _, n := range c.ForwardFailed {
		failed += n
	}
	rate(failed, "gonn_posts_forward_failed_total")
	open, failedAccepts := 0, int64(0)
	for _, n := range c.NNTP.Sessions {
		open += n
	}
	for _, web := range c.Web {
		failedAccepts += web.AcceptFailed
	}
	gauge(float64(open), "gonn_nntp_sessions")
	rate(c.NNTP.AcceptFailed, "gonn_nntp_connections_refused_total{reason=%q}", counters.AcceptFailed)
	rate(failedAccepts, "gonn_web_connections_refused_total{reason=%q}", counters.AcceptFailed)
	for _, result := range loginguard.Results {
		logins := int64(0)
		for _, service := range loginguard.Services {
			logins += c.Logins.Logins[service][result]
		}
		rate(logins, "gonn_logins_total{result=%q}", result.String())
	}
	web := c.WebReader
	var requests [len(counters.WebResults)]int64
	for _, call := range web.Calls {
		for i, n := range call.Requests {
			requests[i] += n
		}
		if call.Name == readerapi.MenuCall {
			p99(call.Duration, "gonn_web_reader_request_duration_seconds{call=%s}", promLabel(call.Name))
		}
	}
	for _, result := range counters.WebResults {
		rate(requests[result], "gonn_web_reader_requests_total{result=%q}", result.String())
	}
	gauge(float64(web.Running), "gonn_web_reader_requests_running")
	rate(web.OverUser, `gonn_web_reader_over_limit_total{limit="user"}`)
	rate(web.OverSite, `gonn_web_reader_over_limit_total{limit="site"}`)
	gauge(float64(web.Sessions), "gonn_web_reader_sessions_active")

	// Searches.
	if search != nil {
		for _, kind := range []struct {
			name   string
			counts headerfollow.Questions
		}{{"search", search.Searches}, {"thread", search.Threads}} {
			rate(kind.counts.Answered.Count, `gonn_searches_total{kind=%q,result="ok"}`, kind.name)
			rate(kind.counts.Failed, `gonn_searches_total{kind=%q,result="failed"}`, kind.name)
			rate(kind.counts.Aborted, `gonn_searches_total{kind=%q,result="aborted"}`, kind.name)
			p99(kind.counts.Answered, "gonn_search_duration_seconds{kind=%q}", kind.name)
		}
		gauge(float64(search.File.Bytes), "gonn_search_size_bytes")
		if behindKnown {
			gauge(float64(search.Behind), "gonn_search_behind_articles")
			gauge(search.Lag.Seconds(), "gonn_search_lag_seconds")
		}
	}

	// The web admin interface makes of these how long each metabuf keeps articles.
	for _, metabuf := range c.Metabufs {
		gauge(float64(metabuf.Size), "%s", storage.SizeSeries(metabuf.Name))
		rate(metabuf.Written, "%s", storage.WrittenSeries(metabuf.Name))
	}

	// The spam filter. That of each peer is below.
	for _, check := range c.SpamCounts.Checks {
		rate(check.Reported, `gonn_spam_hits_total{check=%q,action="report"}`, check.Name)
		rate(check.Dropped, `gonn_spam_hits_total{check=%q,action="drop"}`, check.Name)
	}
	rate(c.SpamErrors, "gonn_spam_errors_total")
	for _, rule := range c.SpamCounts.Rules {
		if rule.Kept {
			rate(rule.Hits, "gonn_spam_rule_hits_total{rule=%s}", promLabel(rule.Name))
		}
	}

	// The buffers, last of the site's own, since a site may have very many.
	for _, spool := range c.Spools {
		rate(spool.Syncs.Syncs, "gonn_spool_syncs_total{buffer=%s}", promLabel(spool.Name))
		add(metrichistory.Rate, spool.Syncs.Time.Seconds(), "gonn_spool_sync_seconds_total{buffer=%s}", promLabel(spool.Name))
		p99(spool.Syncs.Durations, "gonn_spool_sync_duration_seconds{buffer=%s}", promLabel(spool.Name))
	}

	for _, p := range c.Peers {
		peer = p.Name
		label := promLabel(p.Name)
		// Those that the rules of internal/attention look at.
		needed = true
		rate(p.Accepted, `gonn_outbound_replies_total{peer=%s,result="accepted"}`, label)
		rate(p.Refused, `gonn_outbound_replies_total{peer=%s,result="refused"}`, label)
		needed = false
		rate(p.Deferred, `gonn_outbound_replies_total{peer=%s,result="deferred"}`, label)
		needed = true
		rate(p.NotQueued, "gonn_outbound_not_queued_total{peer=%s}", label)
		for _, reason := range counters.DropReasons {
			if reason.Lost() {
				rate(p.Dropped[reason], "gonn_outbound_dropped_total{peer=%s,reason=%q}", label, reason.String())
			}
		}
		if p.WaitingErr == nil {
			gauge(float64(p.Waiting), "gonn_outbound_waiting{peer=%s}", label)
		}
		needed = false
		gauge(float64(p.Connections), "gonn_outbound_connections{peer=%s}", label)
		for _, command := range counters.Commands {
			p99(p.RoundTrips[command], "gonn_outbound_round_trip_seconds{peer=%s,command=%q}", label, command.String())
		}
	}
	for _, p := range c.SpamCounts.Peers {
		peer = p.Name
		rate(p.Reported+p.Dropped, "gonn_spam_peer_hits_total{peer=%s}", promLabel(p.Name))
	}
	return out
}
