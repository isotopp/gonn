package management

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/process"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/webserver"
)

// proposalsWait is how long counters waits for the number of proposals.
const proposalsWait = 2 * time.Second

// Snapshot returns all that gonn stats and a scrape show, but for the searches. It
// takes the daemon's mutex for a moment.
func (s *Service) Snapshot() counters.Snapshot { return s.counters() }

// counters reads all that gonn stats and a scrape show.
func (s *Service) counters() counters.Snapshot {
	snapshot := s.countersInMemory()
	// It reads the metadata database, which must not hold up the other figures.
	ctx, cancel := context.WithTimeout(context.Background(), proposalsWait)
	defer cancel()
	snapshot.Proposals, snapshot.ProposalsErr = s.admission.CountProposals(ctx)
	snapshot.ControlsWaiting, snapshot.ControlsWaitingErr = s.controls.CountPendingControls(ctx)
	return snapshot
}

// countersInMemory reads all but the number of proposals, and asks no database.
func (s *Service) countersInMemory() counters.Snapshot {
	snapshot := s.admission.Counters()
	snapshot.Started = s.started
	snapshot.Filings = s.history.FilingStats()
	snapshot.ArticleStore = s.history.DiskStats()
	snapshot.StorageFree, snapshot.StorageFreeErr = s.freeSpace()
	active := s.storage.Active()
	var registry peers.Registry
	s.locked(func(d Daemon) { registry = d.Registry })
	for name, buffer := range active.Buffers {
		snapshot.Spools = append(snapshot.Spools, counters.Spool{Name: name, Syncs: buffer.SyncStats()})
	}
	slices.SortFunc(snapshot.Spools, func(a, b counters.Spool) int { return strings.Compare(a.Name, b.Name) })
	for _, metabuf := range s.storage.Usage() {
		snapshot.Metabufs = append(snapshot.Metabufs, counters.Metabuf(metabuf))
	}
	snapshot.LegacyPeers = LegacyPeers(registry)
	s.countSpam(&snapshot, registry)
	snapshot.WebApps = s.webApps.Snapshot()
	for _, peer := range registry.Entries() {
		if peer.HasInbound() && s.brokenOff != nil {
			snapshot.Inbound = append(snapshot.Inbound, counters.InboundPeer{Name: peer.Name, Aborted: s.brokenOff(peer.Name)})
		}
		if !peer.HasOutbound() {
			continue
		}
		snapshot.Peers = append(snapshot.Peers, s.outbound.PeerCounters(peer.Name))
	}
	if s.syncRounds != nil {
		rounds := s.syncRounds.Stats()
		snapshot.SyncRounds, snapshot.SyncRoundDurations, snapshot.SyncRoundWaiting = rounds.Rounds, rounds.Durations, rounds.Waiting
		snapshot.SyncRoundOverdue = rounds.Overdue
	}
	filed, controls := s.history.SyncStats(), s.controls.SyncStats()
	snapshot.Databases = append(snapshot.Databases,
		counters.Database{Database: admissionstate.ArticlesStore, Syncs: filed.Syncs, Durations: filed.Durations},
		counters.Database{Database: admissionstate.MetadataStore, Syncs: controls.Syncs, Durations: controls.Durations})
	for _, open := range s.outbound.OpenQueues() {
		durations := open.Queue.SyncDurations()
		snapshot.Databases = append(snapshot.Databases, counters.Database{Database: "queue", Peer: open.Peer, Syncs: durations.Count, Durations: durations})
	}
	if s.nntp != nil {
		snapshot.NNTP = s.nntp()
	}
	for _, limits := range []*webserver.Limits{s.webLimits, s.metricsLimits} {
		if limits == nil {
			continue
		}
		stats := limits.Stats()
		snapshot.Web = append(snapshot.Web, counters.WebConnections{Service: stats.Service, Open: stats.Open, Limit: stats.Total,
			OverTotal: int64(stats.OverTotal), OverAddress: int64(stats.OverAddress), AcceptFailed: stats.AcceptFailed})
	}
	snapshot.MinFree = s.minFree
	if s.certificateEnds != nil {
		snapshot.CertificateEnds = s.certificateEnds()
	}
	snapshot.Logins = s.failures.Stats()
	snapshot.Process = process.Read()
	snapshot.WebReader = s.webReader.Snapshot()
	if s.users != nil {
		snapshot.WebReader.Databases = s.users.Count()
	}
	return snapshot
}

// countSpam fills in what the spam filter found. A rule or an inbound peer that is
// gone has no counts.
func (s *Service) countSpam(snapshot *counters.Snapshot, registry peers.Registry) {
	if s.spam == nil || s.spamStats == nil {
		return
	}
	var inbound []string
	for _, peer := range registry.Entries() {
		if peer.HasInbound() {
			inbound = append(inbound, peer.Name)
		}
	}
	snapshot.SpamCounts = s.spamStats.Counts(inbound, s.spam.RuleNames())
	kept := s.spam.TopRules(SpamRulesKept)
	for i := range snapshot.SpamCounts.Rules {
		snapshot.SpamCounts.Rules[i].Kept = slices.Contains(kept, snapshot.SpamCounts.Rules[i].Name)
	}
	for _, table := range s.spam.Tables() {
		snapshot.SpamKeys = append(snapshot.SpamKeys, counters.SpamKeys{Check: string(table.Check), Keys: table.Keys, Dropped: table.Evicted})
	}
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
// format, version 0.0.4. Those of the header file come last, and are not in gonn
// stats: gonn search status has them.
func (s *Service) prometheusText(ctx context.Context) string {
	text := prometheusText(s.counters())
	if s.search != nil {
		stats, err := s.search.Stats(ctx)
		text += searchSeries(stats, err)
	}
	return text
}

func prometheusText(c counters.Snapshot) string {
	var out strings.Builder
	metric := func(name, kind, help string) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	histogram := func(name, labels string, d latency.Snapshot) { writeHistogram(&out, name, labels, d) }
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
	metric("gonn_storage_free_bytes", "gauge", "Bytes that gonn may still write on the filesystem of the storage directory. Absent if they cannot be read.")
	if c.StorageFreeErr == nil {
		fmt.Fprintf(&out, "gonn_storage_free_bytes %d\n", c.StorageFree)
	}
	metric("gonn_storage_min_free_bytes", "gauge", "Free space in bytes below which gonn takes no articles (disk.min-free), or 0 if it is off.")
	fmt.Fprintf(&out, "gonn_storage_min_free_bytes %d\n", c.MinFree)
	metric("gonn_certificate_expiry_timestamp_seconds", "gauge", "When the first certificate of the chain in use ends, in Unix seconds.")
	if !c.CertificateEnds.IsZero() {
		fmt.Fprintf(&out, "gonn_certificate_expiry_timestamp_seconds %d\n", c.CertificateEnds.Unix())
	}
	metric("gonn_expiry_runs_total", "counter", "Daily expiry runs, by result. Those that somebody asked for are not counted.")
	fmt.Fprintf(&out, "gonn_expiry_runs_total{result=\"ok\"} %d\ngonn_expiry_runs_total{result=\"failed\"} %d\n", c.Expiries.OK, c.Expiries.Failed)
	metric("gonn_expiry_failing", "gauge", "1 if a daily expiry run failed and no run has ended well since, also none that somebody asked for, and 0 otherwise.")
	failing := 0
	if !c.Expiries.LastFailed.IsZero() {
		failing = 1
	}
	fmt.Fprintf(&out, "gonn_expiry_failing %d\n", failing)
	metric("gonn_articles_total", "counter", "Articles offered by peers, by the decision made for them. Reader posts are not counted, except one refused as a duplicate.")
	for _, d := range []struct {
		name  string
		value int64
	}{{"accepted", c.Accepted}, {"refused", c.Refused}, {"rejected", c.Rejected}, {"deferred", c.Deferred}, {"junk", c.Junked}, {"spam", c.Spam}} {
		fmt.Fprintf(&out, "gonn_articles_total{decision=%q} %d\n", d.name, d.value)
	}
	metric("gonn_spam_errors_total", "counter", "Articles that went past the spam filter because it failed.")
	fmt.Fprintf(&out, "gonn_spam_errors_total %d\n", c.SpamErrors)
	spamHits := func(name, label string, list []counters.SpamHits) {
		for _, hits := range list {
			fmt.Fprintf(&out, "%s{%s=%s,action=\"report\"} %d\n", name, label, promLabel(hits.Name), hits.Reported)
			fmt.Fprintf(&out, "%s{%s=%s,action=\"drop\"} %d\n", name, label, promLabel(hits.Name), hits.Dropped)
		}
	}
	metric("gonn_spam_hits_total", "counter", "Hits of the spam filter on articles of peers and posts of readers, by check and action. An article counts once for each check that hits it.")
	spamHits("gonn_spam_hits_total", "check", c.SpamCounts.Checks)
	metric("gonn_spam_peer_hits_total", "counter", "Those on articles of peers, by peer and action.")
	spamHits("gonn_spam_peer_hits_total", "peer", c.SpamCounts.Peers)
	metric("gonn_spam_rule_hits_total", "counter", "Articles and posts that each rule of the spam filter hit.")
	for _, rule := range c.SpamCounts.Rules {
		fmt.Fprintf(&out, "gonn_spam_rule_hits_total{rule=%s} %d\n", promLabel(rule.Name), rule.Hits)
	}
	metric("gonn_spam_check_seconds", "histogram", "Time the spam filter took for each article of a peer and post of a reader.")
	histogram("gonn_spam_check_seconds", "", c.SpamChecks)
	metric("gonn_spam_keys", "gauge", "Keys that each counting check of the spam filter has in its table.")
	for _, table := range c.SpamKeys {
		fmt.Fprintf(&out, "gonn_spam_keys{check=%s} %d\n", promLabel(table.Check), table.Keys)
	}
	metric("gonn_spam_keys_dropped_total", "counter", "Keys that lost their place in a full table before their time.")
	for _, table := range c.SpamKeys {
		fmt.Fprintf(&out, "gonn_spam_keys_dropped_total{check=%s} %d\n", promLabel(table.Check), table.Dropped)
	}
	metric("gonn_offers_deferred_total", "counter", "Offers of peers put off, by reason. They are not in gonn_articles_total.")
	for _, reason := range counters.OfferDeferrals {
		fmt.Fprintf(&out, "gonn_offers_deferred_total{reason=%q} %d\n", reason.String(), c.OffersDeferred[reason])
	}
	metric("gonn_accepted_bytes_total", "counter", "Bytes of articles accepted from peers.")
	fmt.Fprintf(&out, "gonn_accepted_bytes_total %d\n", c.AcceptedBytes)
	metric("gonn_transit_reply_duration_seconds", "histogram", "Time from the end of a transit command, its article included, to its reply.")
	for _, command := range counters.Commands {
		histogram("gonn_transit_reply_duration_seconds", fmt.Sprintf("command=%q", command.String()), c.Replies[command])
	}
	metric("gonn_reader_post_duration_seconds", "histogram", "Time from the end of a reader post's article to its reply, including the sync round a 240 waits for.")
	histogram("gonn_reader_post_duration_seconds", "", c.ReaderPosts)
	metric("gonn_posts_over_limit_total", "counter", "Reader posts refused because the account reached its hourly limit, by limit.")
	for kind := range postlimit.Kinds {
		fmt.Fprintf(&out, "gonn_posts_over_limit_total{limit=%q} %d\n", kind.String(), c.PostsOverLimit[kind])
	}
	metric("gonn_posts_forwarded_total", "counter", "Reader posts mailed to the moderator of a moderated group.")
	fmt.Fprintf(&out, "gonn_posts_forwarded_total %d\n", c.Forwarded)
	metric("gonn_posts_forward_failed_total", "counter", "Reader posts that could not be mailed to the moderator, by the step that failed.")
	for i, step := range submission.Steps {
		fmt.Fprintf(&out, "gonn_posts_forward_failed_total{step=%q} %d\n", string(step), c.ForwardFailed[i])
	}
	metric("gonn_control_check_ready", "gauge", "1 if the signatures of group control messages can be checked, else 0.")
	ready := 0
	if c.ControlChecks.Ready {
		ready = 1
	}
	fmt.Fprintf(&out, "gonn_control_check_ready %d\n", ready)
	metric("gonn_mail_duration_seconds", "histogram", "Time that the mail server took for each post to a moderator, also if it failed.")
	histogram("gonn_mail_duration_seconds", "", c.Mails)
	metric("gonn_control_messages_checked_total", "counter", "Group control messages whose signature was checked, by the state found.")
	for i, state := range controlkeys.States {
		fmt.Fprintf(&out, "gonn_control_messages_checked_total{state=%q} %d\n", state.Label(), c.ControlChecks.States[i])
	}
	metric("gonn_control_messages_genuine_total", "counter", "Genuine group control messages that were applied, or not applied because a newer one was.")
	fmt.Fprintf(&out, "gonn_control_messages_genuine_total{result=\"applied\"} %d\n", c.ControlChecks.Applied)
	fmt.Fprintf(&out, "gonn_control_messages_genuine_total{result=\"older\"} %d\n", c.ControlChecks.Older)
	metric("gonn_group_proposals", "gauge", "Groups that the site does not carry and gonn proposes. Absent if they cannot be counted.")
	if c.ProposalsErr == nil {
		fmt.Fprintf(&out, "gonn_group_proposals %d\n", c.Proposals)
	}
	metric("gonn_control_messages_waiting", "gauge", "Control messages that wait for a decision. Absent if they cannot be counted.")
	if c.ControlsWaitingErr == nil {
		fmt.Fprintf(&out, "gonn_control_messages_waiting %d\n", c.ControlsWaiting)
	}
	metric("gonn_reader_commands_total", "counter", "Commands of newsreaders that have logged in, by group of commands and result.")
	for _, command := range counters.ReaderCommands {
		for _, result := range counters.ReaderResults {
			fmt.Fprintf(&out, "gonn_reader_commands_total{command=%q,result=%q} %d\n", command.String(), result.String(), c.NNTP.Commands[command].Results[result])
		}
	}
	metric("gonn_reader_command_duration_seconds", "histogram", "Time from an answered command of a newsreader to the end of its answer, which the newsreader has to take, by group of commands.")
	for _, command := range counters.ReaderCommands {
		if command.Timed() {
			histogram("gonn_reader_command_duration_seconds", fmt.Sprintf("command=%q", command.String()), c.NNTP.Commands[command].Duration)
		}
	}
	metric("gonn_web_requests_total", "counter", "Requests to the admin interface and to the interface for peers, by app and result. Files of the app count too.")
	for _, app := range counters.WebApps {
		for _, result := range counters.WebResults {
			fmt.Fprintf(&out, "gonn_web_requests_total{app=%q,result=%q} %d\n", app.String(), result.String(), c.WebApps[app][result])
		}
	}
	web := c.WebReader
	metric("gonn_web_reader_requests_total", "counter", "Requests of the web newsreader, by call and result.")
	for _, call := range web.Calls {
		for _, result := range counters.WebResults {
			fmt.Fprintf(&out, "gonn_web_reader_requests_total{call=%s,result=%q} %d\n", promLabel(call.Name), result.String(), call.Requests[result])
		}
	}
	metric("gonn_web_reader_request_duration_seconds", "histogram", "Time from the end of an answered request of the web newsreader to the beginning of its reply, by call. A call appears with its first answer.")
	for _, call := range web.Calls {
		if call.Duration.Count > 0 {
			histogram("gonn_web_reader_request_duration_seconds", "call="+promLabel(call.Name), call.Duration)
		}
	}
	metric("gonn_web_reader_requests_running", "gauge", "Requests of the web newsreader that gonn works on now.")
	fmt.Fprintf(&out, "gonn_web_reader_requests_running %d\n", web.Running)
	metric("gonn_web_reader_over_limit_total", "counter", "Requests of the web newsreader refused because there were too many at once, for the user or for the site.")
	fmt.Fprintf(&out, "gonn_web_reader_over_limit_total{limit=\"user\"} %d\ngonn_web_reader_over_limit_total{limit=\"site\"} %d\n", web.OverUser, web.OverSite)
	metric("gonn_web_reader_sessions_active", "gauge", "Sessions of the web newsreader with a request in the last ten minutes.")
	fmt.Fprintf(&out, "gonn_web_reader_sessions_active %d\n", web.Sessions)
	metric("gonn_web_reader_databases_open", "gauge", "Databases of web reader accounts that are open.")
	fmt.Fprintf(&out, "gonn_web_reader_databases_open %d\n", web.Databases)
	metric("gonn_nntp_sessions", "gauge", "Open NNTP sessions, by what they are for.")
	for _, state := range counters.SessionStates {
		fmt.Fprintf(&out, "gonn_nntp_sessions{state=%q} %d\n", state.String(), c.NNTP.Sessions[state])
	}
	metric("gonn_nntp_sessions_limit", "gauge", "NNTP sessions that may be open in all.")
	fmt.Fprintf(&out, "gonn_nntp_sessions_limit %d\n", c.NNTP.Limit)
	metric("gonn_nntp_connections_refused_total", "counter", "NNTP connections turned away, by reason, and accepts that failed.")
	for _, reason := range counters.Refusals {
		fmt.Fprintf(&out, "gonn_nntp_connections_refused_total{reason=%q} %d\n", reason.String(), c.NNTP.Refused[reason])
	}
	fmt.Fprintf(&out, "gonn_nntp_connections_refused_total{reason=%q} %d\n", counters.AcceptFailed, c.NNTP.AcceptFailed)
	metric("gonn_web_connections", "gauge", "Open connections of each web listener.")
	for _, web := range c.Web {
		fmt.Fprintf(&out, "gonn_web_connections{service=%q} %d\n", web.Service, web.Open)
	}
	metric("gonn_web_connections_limit", "gauge", "Connections that each web listener may have open in all.")
	for _, web := range c.Web {
		if web.Limit > 0 {
			fmt.Fprintf(&out, "gonn_web_connections_limit{service=%q} %d\n", web.Service, web.Limit)
		}
	}
	metric("gonn_web_connections_refused_total", "counter", "Web connections closed at once, by listener and reason, and accepts that failed.")
	for _, web := range c.Web {
		fmt.Fprintf(&out, "gonn_web_connections_refused_total{service=%[1]q,reason=\"full\"} %[2]d\ngonn_web_connections_refused_total{service=%[1]q,reason=\"address\"} %[3]d\n",
			web.Service, web.OverTotal, web.OverAddress)
		fmt.Fprintf(&out, "gonn_web_connections_refused_total{service=%q,reason=%q} %d\n", web.Service, counters.AcceptFailed, web.AcceptFailed)
	}
	metric("gonn_logins_total", "counter", "Logins of all services, by result.")
	for _, service := range loginguard.Services {
		for _, result := range loginguard.Results {
			fmt.Fprintf(&out, "gonn_logins_total{service=%q,result=%q} %d\n", service.String(), result.String(), c.Logins.Logins[service][result])
		}
	}
	metric("gonn_login_addresses_locked", "gauge", "Addresses that are locked out after too many failed logins.")
	fmt.Fprintf(&out, "gonn_login_addresses_locked %d\n", c.Logins.Locked)
	metric("gonn_filing_batches_total", "counter", "Transactions run by the batched filing writer.")
	fmt.Fprintf(&out, "gonn_filing_batches_total %d\n", c.Filings.Batches)
	metric("gonn_filing_items_total", "counter", "Filings committed through the batched writer.")
	fmt.Fprintf(&out, "gonn_filing_items_total %d\n", c.Filings.Items)
	metric("gonn_filing_busy_seconds_total", "counter", "Time the filing writer spent running batches. A rate near 1 means it is saturated.")
	fmt.Fprintf(&out, "gonn_filing_busy_seconds_total %g\n", c.Filings.Busy.Seconds())
	metric("gonn_filing_batch_duration_seconds", "histogram", "Time the filing writer took for each batch.")
	histogram("gonn_filing_batch_duration_seconds", "", c.Filings.Durations)
	metric("gonn_spool_syncs_total", "counter", "Data syncs of each buffer.")
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "gonn_spool_syncs_total{buffer=%s} %d\n", promLabel(spool.Name), spool.Syncs.Syncs)
	}
	metric("gonn_spool_sync_seconds_total", "counter", "Time spent syncing each buffer.")
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "gonn_spool_sync_seconds_total{buffer=%s} %g\n", promLabel(spool.Name), spool.Syncs.Time.Seconds())
	}
	metric("gonn_spool_sync_duration_seconds", "histogram", "Time each data sync of a buffer took.")
	for _, spool := range c.Spools {
		histogram("gonn_spool_sync_duration_seconds", "buffer="+promLabel(spool.Name), spool.Syncs.Durations)
	}
	metric("gonn_metabuf_size_bytes", "gauge", "Bytes that the records in the active buffers of each metabuf can fill.")
	for _, metabuf := range c.Metabufs {
		fmt.Fprintf(&out, "gonn_metabuf_size_bytes{metabuf=%s} %d\n", promLabel(metabuf.Name), metabuf.Size)
	}
	metric("gonn_metabuf_written_bytes_total", "counter", "Bytes of the records of articles stored in each metabuf.")
	for _, metabuf := range c.Metabufs {
		fmt.Fprintf(&out, "gonn_metabuf_written_bytes_total{metabuf=%s} %d\n", promLabel(metabuf.Name), metabuf.Written)
	}
	metric("gonn_sync_rounds_total", "counter", "Sync rounds run: each syncs the changed buffers, then the article store, then the metadata database, then the changed peer queues.")
	fmt.Fprintf(&out, "gonn_sync_rounds_total %d\n", c.SyncRounds)
	metric("gonn_sync_round_waiting", "gauge", "Reader posts waiting for a sync round that has not started yet.")
	fmt.Fprintf(&out, "gonn_sync_round_waiting %d\n", c.SyncRoundWaiting)
	metric("gonn_sync_round_overdue_seconds", "gauge", "For how long a sync round has been running or due. 0 between rounds.")
	fmt.Fprintf(&out, "gonn_sync_round_overdue_seconds %g\n", c.SyncRoundOverdue.Seconds())
	metric("gonn_sync_round_duration_seconds", "histogram", "Time each whole sync round took.")
	histogram("gonn_sync_round_duration_seconds", "", c.SyncRoundDurations)
	metric("gonn_database_sync_duration_seconds", "histogram", "Time each sync of the article store, of the metadata database or of a peer queue took. Rounds skip a database without commits.")
	for _, database := range c.Databases {
		labels := "database=" + promLabel(database.Database)
		if database.Peer != "" {
			labels += ",peer=" + promLabel(database.Peer)
		}
		histogram("gonn_database_sync_duration_seconds", labels, database.Durations)
	}
	out.WriteString(articleStoreSeries(c.ArticleStore))
	metric("gonn_legacy_peer", "gauge", "Feeds without TLS and login, each at 1, by peer and direction.")
	for _, peer := range c.LegacyPeers {
		if len(peer.From) > 0 {
			fmt.Fprintf(&out, "gonn_legacy_peer{peer=%s,direction=\"inbound\"} 1\n", promLabel(peer.Name))
		}
		if peer.Outbound != "" {
			fmt.Fprintf(&out, "gonn_legacy_peer{peer=%s,direction=\"outbound\"} 1\n", promLabel(peer.Name))
		}
	}
	metric("gonn_inbound_aborted_total", "counter", "Articles that each peer began to send and did not end.")
	for _, peer := range c.Inbound {
		fmt.Fprintf(&out, "gonn_inbound_aborted_total{peer=%s} %d\n", promLabel(peer.Name), peer.Aborted)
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
	metric("gonn_outbound_not_queued_total", "counter", "Accepted articles for each peer that its queue did not take: it could not be opened, had failed, or the append failed.")
	for _, peer := range c.Peers {
		fmt.Fprintf(&out, "gonn_outbound_not_queued_total{peer=%s} %d\n", promLabel(peer.Name), peer.NotQueued)
	}
	metric("gonn_outbound_aborted_total", "counter", "Offers that each peer accepted, and that gonn ended with the connection since the article had gone meanwhile.")
	for _, peer := range c.Peers {
		fmt.Fprintf(&out, "gonn_outbound_aborted_total{peer=%s} %d\n", promLabel(peer.Name), peer.Aborted)
	}
	metric("gonn_outbound_failures_total", "counter", "Connections to each peer that failed, by the step.")
	for _, peer := range c.Peers {
		for _, step := range counters.DeliverySteps {
			fmt.Fprintf(&out, "gonn_outbound_failures_total{peer=%s,step=%q} %d\n", promLabel(peer.Name), step.String(), peer.Failures[step])
		}
	}
	metric("gonn_outbound_dropped_total", "counter", "Articles that left each peer's queue without a delivery, by reason.")
	for _, peer := range c.Peers {
		for _, reason := range counters.DropReasons {
			fmt.Fprintf(&out, "gonn_outbound_dropped_total{peer=%s,reason=%q} %d\n", promLabel(peer.Name), reason.String(), peer.Dropped[reason])
		}
	}
	metric("gonn_outbound_waiting", "gauge", "Deliveries waiting in each peer's queue.")
	for _, peer := range c.Peers {
		if peer.WaitingErr == nil {
			fmt.Fprintf(&out, "gonn_outbound_waiting{peer=%s} %d\n", promLabel(peer.Name), peer.Waiting)
		}
	}
	metric("gonn_outbound_connections", "gauge", "Connections open to each peer.")
	for _, peer := range c.Peers {
		fmt.Fprintf(&out, "gonn_outbound_connections{peer=%s} %d\n", promLabel(peer.Name), peer.Connections)
	}
	optional := func(name, help string, value *uint64) {
		metric(name, "gauge", help)
		if value != nil {
			fmt.Fprintf(&out, "%s %d\n", name, *value)
		}
	}
	optional("process_open_fds", "Open files of gonn, sockets included. Absent if the system does not tell.", c.Process.OpenFiles)
	optional("process_max_fds", "Files that gonn may have open. Absent if the system does not tell.", c.Process.MaxFiles)
	optional("process_resident_memory_bytes", "Memory of gonn that is in RAM. Absent if the system does not tell.", c.Process.Memory)
	metric("process_cpu_seconds_total", "counter", "Time that gonn has used the processors, also in the system. Absent if the system does not tell.")
	if c.Process.CPU != nil {
		fmt.Fprintf(&out, "process_cpu_seconds_total %s\n", strconv.FormatFloat(c.Process.CPU.Seconds(), 'f', -1, 64))
	}
	metric("go_goroutines", "gauge", "Goroutines that exist.")
	fmt.Fprintf(&out, "go_goroutines %d\n", c.Process.Goroutines)
	return out.String()
}

// writeHistogram writes one histogram's series; labels is empty or a list of
// name="value" pairs without braces.
func writeHistogram(out *strings.Builder, name, labels string, d latency.Snapshot) {
	prefix := labels
	if prefix != "" {
		prefix += ","
	}
	for i, bound := range latency.Bounds {
		fmt.Fprintf(out, "%s_bucket{%sle=%q} %d\n", name, prefix, strconv.FormatFloat(bound.Seconds(), 'g', -1, 64), d.Buckets[i])
	}
	fmt.Fprintf(out, "%s_bucket{%sle=\"+Inf\"} %d\n", name, prefix, d.Count)
	if labels != "" {
		labels = "{" + labels + "}"
	}
	fmt.Fprintf(out, "%s_sum%s %g\n%s_count%s %d\n", name, labels, d.Sum.Seconds(), name, labels, d.Count)
}

// promLabel quotes a label value, escaping backslash, quote and newline.
func promLabel(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(value) + `"`
}
