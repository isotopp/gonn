package management

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/process"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/spamstats"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/submission"
)

func observed(durations ...time.Duration) latency.Snapshot {
	var h latency.Histogram
	for _, d := range durations {
		h.Observe(d)
	}
	return h.Snapshot()
}

func latencyFixture() counters.Snapshot {
	c := counters.Snapshot{Started: time.Now().Add(-time.Minute)}
	c.Spam = 11
	c.NNTP = counters.NNTPConnections{Sessions: [3]int{4, 5, 2}, Limit: 12, Refused: [7]int64{1, 2, 3, 4, 5, 6, 7}, AcceptFailed: 8}
	c.Web = []counters.WebConnections{{Service: "management", Open: 9, Limit: 256, OverTotal: 1, OverAddress: 2, AcceptFailed: 3}, {Service: "metrics", Open: 1}}
	c.Logins = loginguard.Stats{Locked: 2, Logins: [5][4]int64{{31, 32, 33, 34}, {35, 36, 37, 38}, {39, 40, 41, 42}, {43, 44, 45, 46}, {47, 48, 49, 50}}}
	open, most := uint64(47), uint64(1024)
	memory, cpu := uint64(98<<20), 1234*time.Second+500*time.Millisecond
	c.Process = process.Stats{OpenFiles: &open, MaxFiles: &most, Memory: &memory, CPU: &cpu, Goroutines: 53}
	c.MinFree, c.CertificateEnds = 1<<30, time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	c.Expiries = counters.Expiries{OK: 6, Failed: 2, LastFailed: time.Now()}
	c.Replies[counters.CommandTAKETHIS] = observed(150*time.Microsecond, 150*time.Microsecond, 30*time.Millisecond)
	c.Filings = articles.FilingStats{Batches: 2, Items: 3, Busy: 3 * time.Millisecond, Durations: observed(time.Millisecond+500*time.Microsecond, time.Millisecond+500*time.Microsecond)}
	c.Spools = []counters.Spool{{Name: "default", Syncs: spool.SyncStats{Syncs: 1, Time: 4 * time.Millisecond, Durations: observed(4 * time.Millisecond)}}}
	c.Metabufs = []counters.Metabuf{{Name: "default", Size: 1 << 30, Written: 98765}, {Name: "junk", Size: 256 << 20}}
	peer := counters.Peer{Name: "down.example", Connections: 3, Failures: [5]int64{11, 12, 13, 14, 15}, Dropped: [4]int64{21, 22, 23, 24}, Aborted: 62}
	peer.RoundTrips[counters.CommandCHECK] = observed(800 * time.Microsecond)
	c.Peers = []counters.Peer{peer, {Name: "idle.example"}}
	c.ReaderPosts = observed(3*time.Millisecond, 3*time.Millisecond, 300*time.Millisecond)
	c.PostsOverLimit[postlimit.Posts], c.PostsOverLimit[postlimit.Moderated] = 4, 1
	c.OffersDeferred[counters.OfferInTransfer], c.OffersDeferred[counters.OfferAdmissionStopped], c.OffersDeferred[counters.OfferStoreError] = 9, 8, 6
	c.Forwarded = 5
	c.Mails = observed(800*time.Millisecond, 9*time.Second)
	c.ControlsWaiting = 14
	c.WebApps = [2][4]int64{{51, 52, 53, 54}, {55, 56, 57, 58}}
	c.Inbound = []counters.InboundPeer{{Name: "sender.example", Aborted: 61}}
	for i := range c.NNTP.Commands {
		c.NNTP.Commands[i].Results = [4]int64{70, 71, 72, int64(80 + i)}
	}
	c.NNTP.Commands[counters.ReaderOverview].Duration = observed(30*time.Millisecond, 30*time.Millisecond)
	c.ForwardFailed[slices.Index(submission.Steps[:], submission.StepPrepare)] = 2
	c.ForwardFailed[slices.Index(submission.Steps[:], submission.StepConnect)] = 1
	c.ControlChecks = counters.ControlChecks{Reason: "no key is switched on", Applied: 3, Older: 1}
	c.ControlChecks.States[slices.Index(controlkeys.States[:], controlkeys.Unsigned)] = 6
	c.ControlChecks.States[slices.Index(controlkeys.States[:], controlkeys.CannotBeChecked)] = 2
	c.Proposals = 7
	c.WebReader = counters.WebReaderSnapshot{
		Running: 2, OverUser: 3, OverSite: 1, Sessions: 4, Databases: 5,
		Calls: []counters.WebCallSnapshot{
			{Name: "POST /marks", Requests: [4]int64{0, 6, 1, 0}},
			{Name: "GET /groups/{group}/menu", Requests: [4]int64{2, 1, 0, 7}, Duration: observed(30*time.Millisecond, 30*time.Millisecond)},
		},
	}
	c.LegacyPeers = []counters.LegacyPeer{
		{Name: "both.example", From: []string{"news.example.org", "192.0.2.0/28"}, Outbound: "news.example.org:119"},
		{Name: "sender.example", From: []string{"192.0.2.17"}},
		{Name: "taker.example", Outbound: "[2001:db8::1]:8119"},
	}
	c.SpamChecks = observed(4*time.Microsecond, 30*time.Microsecond)
	c.SpamCounts = counters.SpamCounts{
		Reported: 8, Checks: []counters.SpamHits{{Name: "body", Reported: 7, Dropped: 2}, {Name: "rule", Reported: 3}},
		Peers: []counters.SpamHits{{Name: "sender.example", Reported: 9, Dropped: 1}}, Rules: []counters.SpamRuleHits{{Name: "casino", Hits: 5, Kept: true}},
	}
	c.SpamKeys = []counters.SpamKeys{{Check: "body", Keys: 1234, Dropped: 6}}
	c.SyncRounds = 3
	c.SyncRoundWaiting = 2
	c.SyncRoundOverdue = 90 * time.Second
	c.SyncRoundDurations = observed(2*time.Millisecond, 2*time.Millisecond, 40*time.Millisecond)
	c.Databases = []counters.Database{
		{Database: "articles", Syncs: 3, Durations: observed(5*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond)},
		{Database: "metadata", Syncs: 2, Durations: observed(time.Millisecond+500*time.Microsecond, time.Millisecond+500*time.Microsecond)},
		{Database: "queue", Peer: "down.example", Syncs: 1, Durations: observed(600 * time.Microsecond)},
	}
	c.ArticleStore = articles.DiskStats{Size: 5_000_000, Logged: 300, Flushed: 200, Compacted: 1000, CompactionDebt: 70}
	return c
}

func TestCountersReportPercentiles(t *testing.T) {
	text := textOf(latencyFixture())
	for _, want := range []string{
		"transit ihave reply p50: none\n",
		"transit ihave reply p99: none\n",
		"transit takethis reply p50: 175µs\n",
		"transit takethis reply p99: 49.1ms\n",
		"reader post p50: 4.25ms\n",
		"reader post p99: 491ms\n",
		"reader posts over limit: 4\n",
		"reader moderated posts over limit: 1\n",
		"reader posts forwarded: 5\n",
		"reader posts forward failed prepare: 2\n",
		"reader posts forward failed message: 0\n",
		"control message check: not ready; reason: no key is switched on\n",
		"control messages unsigned: 6\n",
		"control messages cannot be checked: 2\n",
		"control messages good signature: 0\n",
		"web reader requests ok: 2\n",
		"web reader requests refused: 7\n",
		"web reader requests failed: 1\n",
		"web reader requests aborted: 7\n",
		"web reader requests running: 2\n",
		"web reader requests over user limit: 3\n",
		"web reader requests over site limit: 1\n",
		"web reader menu p50: 35ms\n",
		"web reader menu p99: 49.7ms\n",
		"web reader sessions active: 4\n",
		"web reader databases open: 5\n",
		"filing batch p50: 1.5ms\n",
		"filing batch p99: 1.99ms\n",
		"spool default sync p50: 3.5ms\n",
		"outbound down.example check round trip p50: 750µs\n",
		"outbound down.example takethis round trip p99: none\n",
		"outbound down.example open connections: 3\n",
		"outbound idle.example open connections: 0\n",
		"sync rounds: 3\n",
		"sync round waiting: 2\n",
		"sync round overdue seconds: 90\n",
		"sync round p50: 1.75ms\n",
		"sync round p99: 49.1ms\n",
		"database articles syncs: 3\n",
		"database articles sync p50: 3.5ms\n",
		"database metadata syncs: 2\n",
		"database metadata sync p50: 1.5ms\n",
		"database metadata sync p99: 1.99ms\n",
		"database queue down.example syncs: 1\n",
		"database queue down.example sync p50: 750µs\n",
		"article store size bytes: 5000000\n",
		"article store log written bytes: 300\n",
		"article store flush written bytes: 200\n",
		"article store compaction written bytes: 1000\n",
		"article store compaction debt bytes: 70\n",
		"expiry runs ok: 6\nexpiry runs failed: 2\nexpiry failing: yes\n",
		"nntp sessions login: 4\nnntp sessions reader: 5\nnntp sessions peer: 2\nnntp sessions limit: 12\n",
		"nntp connections refused login full: 2\n",
		"nntp connections refused accept failed: 8\n",
		"web management connections: 9\nweb management connections limit: 256\nweb management connections refused full: 1\n",
		"web metrics connections: 1\nweb metrics connections refused full: 0\n",
		"logins transit ok: 31\nlogins transit failed: 32\nlogins transit locked out: 33\nlogins transit busy: 34\n",
		"logins web reader busy: 42\n",
		"logins peer failed: 48\n",
		"login addresses locked: 2\n",
		"control messages waiting: 14\nreader commands ok: 560\nreader commands busy: 568\nreader commands failed: 576\nreader commands aborted: 668\n",
		"reader command overview p50: 35ms\n",
		"reader command search p99: none\n",
		"web app admin requests ok: 51\nweb app admin requests refused: 52\nweb app admin requests failed: 53\nweb app admin requests aborted: 54\n",
		"moderator mail p50: 1s\n",
		"inbound sender.example aborted: 61\n",
		"outbound down.example aborted: 62\n",
		"storage minimum free bytes: 1073741824\ncertificate ends: 2027-03-01T10:00:00Z\n",
		"outbound down.example failures connect: 11\noutbound down.example failures login: 12\n",
		"outbound down.example dropped overwritten: 22\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("stats lack %q:\n%s", strings.TrimSpace(want), text)
		}
	}
}

func TestPrometheusTextHasHistograms(t *testing.T) {
	text := prometheusText(latencyFixture())
	for _, want := range []string{
		"# TYPE gonn_transit_reply_duration_seconds histogram\n",
		`gonn_transit_reply_duration_seconds_bucket{command="takethis",le="0.0001"} 0` + "\n",
		`gonn_transit_reply_duration_seconds_bucket{command="takethis",le="0.0002"} 2` + "\n",
		`gonn_transit_reply_duration_seconds_bucket{command="takethis",le="+Inf"} 3` + "\n",
		`gonn_transit_reply_duration_seconds_sum{command="takethis"} 0.0303` + "\n",
		`gonn_transit_reply_duration_seconds_count{command="takethis"} 3` + "\n",
		`gonn_transit_reply_duration_seconds_count{command="ihave"} 0` + "\n",
		"# TYPE gonn_reader_post_duration_seconds histogram\n",
		`gonn_reader_post_duration_seconds_bucket{le="0.005"} 2` + "\n",
		`gonn_reader_post_duration_seconds_bucket{le="+Inf"} 3` + "\n",
		"gonn_reader_post_duration_seconds_sum 0.306\n",
		"gonn_reader_post_duration_seconds_count 3\n",
		"# TYPE gonn_offers_deferred_total counter\n",
		`gonn_offers_deferred_total{reason="in_transfer"} 9` + "\n",
		`gonn_offers_deferred_total{reason="admission_stopped"} 8` + "\n",
		`gonn_offers_deferred_total{reason="store_error"} 6` + "\n",
		"# TYPE gonn_posts_over_limit_total counter\n",
		`gonn_posts_over_limit_total{limit="posts"} 4` + "\n",
		`gonn_posts_over_limit_total{limit="moderated"} 1` + "\n",
		"# TYPE gonn_posts_forwarded_total counter\n",
		"gonn_posts_forwarded_total 5\n",
		"# TYPE gonn_posts_forward_failed_total counter\n",
		`gonn_posts_forward_failed_total{step="prepare"} 2` + "\n",
		`gonn_posts_forward_failed_total{step="message"} 0` + "\n",
		"# TYPE gonn_control_check_ready gauge\n",
		"gonn_control_check_ready 0\n",
		"# TYPE gonn_control_messages_checked_total counter\n",
		`gonn_control_messages_checked_total{state="unsigned"} 6` + "\n",
		`gonn_control_messages_checked_total{state="cannot_be_checked"} 2` + "\n",
		`gonn_control_messages_checked_total{state="bad_signature"} 0` + "\n",
		"# TYPE gonn_control_messages_genuine_total counter\n",
		`gonn_control_messages_genuine_total{result="applied"} 3` + "\n",
		`gonn_control_messages_genuine_total{result="older"} 1` + "\n",
		"# TYPE gonn_group_proposals gauge\n",
		"gonn_group_proposals 7\n",
		"# TYPE gonn_web_reader_requests_total counter\n",
		`gonn_web_reader_requests_total{call="GET /groups/{group}/menu",result="aborted"} 7` + "\n",
		`gonn_web_reader_requests_total{call="POST /marks",result="refused"} 6` + "\n",
		"# TYPE gonn_web_reader_request_duration_seconds histogram\n",
		`gonn_web_reader_request_duration_seconds_bucket{call="GET /groups/{group}/menu",le="0.05"} 2` + "\n",
		"# TYPE gonn_web_reader_requests_running gauge\n",
		"gonn_web_reader_requests_running 2\n",
		`gonn_web_reader_over_limit_total{limit="user"} 3` + "\n",
		`gonn_web_reader_over_limit_total{limit="site"} 1` + "\n",
		"gonn_web_reader_sessions_active 4\n",
		"gonn_web_reader_databases_open 5\n",
		"# TYPE gonn_filing_batch_duration_seconds histogram\n",
		`gonn_filing_batch_duration_seconds_bucket{le="0.002"} 2` + "\n",
		"gonn_filing_batch_duration_seconds_count 2\n",
		`gonn_spool_sync_duration_seconds_bucket{buffer="default",le="0.005"} 1` + "\n",
		`gonn_outbound_round_trip_seconds_bucket{peer="down.example",command="check",le="0.001"} 1` + "\n",
		`gonn_outbound_round_trip_seconds_count{peer="down.example",command="takethis"} 0` + "\n",
		"# TYPE gonn_legacy_peer gauge\n" +
			`gonn_legacy_peer{peer="both.example",direction="inbound"} 1` + "\n" +
			`gonn_legacy_peer{peer="both.example",direction="outbound"} 1` + "\n" +
			`gonn_legacy_peer{peer="sender.example",direction="inbound"} 1` + "\n" +
			`gonn_legacy_peer{peer="taker.example",direction="outbound"} 1` + "\n# ",
		"# TYPE gonn_outbound_connections gauge\n",
		`gonn_outbound_connections{peer="down.example"} 3` + "\n",
		`gonn_outbound_connections{peer="idle.example"} 0` + "\n",
		"# TYPE gonn_sync_rounds_total counter\n",
		"gonn_sync_rounds_total 3\n",
		"# TYPE gonn_sync_round_waiting gauge\n",
		"gonn_sync_round_waiting 2\n",
		"# TYPE gonn_sync_round_overdue_seconds gauge\n",
		"gonn_sync_round_overdue_seconds 90\n",
		"# TYPE gonn_sync_round_duration_seconds histogram\n",
		`gonn_sync_round_duration_seconds_bucket{le="0.005"} 2` + "\n",
		"gonn_sync_round_duration_seconds_count 3\n",
		"# TYPE gonn_database_sync_duration_seconds histogram\n",
		`gonn_database_sync_duration_seconds_count{database="articles"} 3` + "\n",
		`gonn_database_sync_duration_seconds_bucket{database="metadata",le="0.002"} 2` + "\n",
		`gonn_database_sync_duration_seconds_count{database="metadata"} 2` + "\n",
		`gonn_database_sync_duration_seconds_bucket{database="queue",peer="down.example",le="0.001"} 1` + "\n",
		`gonn_database_sync_duration_seconds_sum{database="queue",peer="down.example"} 0.0006` + "\n",
		"# TYPE gonn_article_store_size_bytes gauge\n",
		"gonn_article_store_size_bytes 5000000\n",
		"# TYPE gonn_article_store_written_bytes_total counter\n",
		`gonn_article_store_written_bytes_total{source="log"} 300` + "\n",
		`gonn_article_store_written_bytes_total{source="flush"} 200` + "\n",
		`gonn_article_store_written_bytes_total{source="compaction"} 1000` + "\n",
		"# TYPE gonn_article_store_compaction_debt_bytes gauge\n",
		"gonn_article_store_compaction_debt_bytes 70\n",
		"# TYPE gonn_expiry_runs_total counter\n",
		"# TYPE gonn_expiry_failing gauge\n",
		"gonn_expiry_failing 1\n",
		`gonn_nntp_sessions{state="login"} 4` + "\n",
		`gonn_logins_total{service="transit",result="ok"} 31` + "\n",
		`gonn_logins_total{service="reader",result="failed"} 36` + "\n",
		`gonn_logins_total{service="web_reader",result="locked_out"} 41` + "\n",
		`gonn_logins_total{service="admin",result="busy"} 46` + "\n",
		`gonn_logins_total{service="peer",result="ok"} 47` + "\n",
		"gonn_login_addresses_locked 2\n",
		`gonn_outbound_failures_total{peer="down.example",step="connect"} 11` + "\n",
		`gonn_outbound_failures_total{peer="down.example",step="negotiate"} 13` + "\n",
		`gonn_outbound_failures_total{peer="down.example",step="timeout"} 15` + "\n",
		`gonn_outbound_dropped_total{peer="down.example",reason="expired"} 21` + "\n",
		`gonn_outbound_dropped_total{peer="down.example",reason="withdrawn"} 24` + "\n",
		`gonn_nntp_sessions{state="peer"} 2` + "\n",
		"gonn_nntp_sessions_limit 12\n",
		`gonn_nntp_connections_refused_total{reason="full"} 1` + "\n",
		`gonn_nntp_connections_refused_total{reason="displaced"} 7` + "\n",
		`gonn_nntp_connections_refused_total{reason="accept_failed"} 8` + "\n",
		`gonn_web_connections{service="management"} 9` + "\n",
		"# TYPE gonn_web_connections_limit gauge\n" + `gonn_web_connections_limit{service="management"} 256` + "\n# ",
		`gonn_web_connections_refused_total{service="management",reason="address"} 2` + "\n",
		`gonn_web_connections_refused_total{service="management",reason="accept_failed"} 3` + "\n",
		"# TYPE process_open_fds gauge\nprocess_open_fds 47\n",
		"process_max_fds 1024\n",
		"gonn_control_messages_waiting 14\n",
		"gonn_reader_commands_total{command=\"overview\",result=\"busy\"} 71\n",
		"gonn_reader_commands_total{command=\"other\",result=\"aborted\"} 87\n",
		"gonn_reader_command_duration_seconds_count{command=\"overview\"} 2\n",
		"gonn_reader_command_duration_seconds_count{command=\"list\"} 0\n",
		"gonn_web_requests_total{app=\"admin\",result=\"refused\"} 52\n",
		"gonn_web_requests_total{app=\"peers\",result=\"aborted\"} 58\n",
		"gonn_mail_duration_seconds_count 2\n",
		"gonn_inbound_aborted_total{peer=\"sender.example\"} 61\n",
		"gonn_outbound_aborted_total{peer=\"down.example\"} 62\n",
		"process_resident_memory_bytes 102760448\n",
		"# TYPE process_cpu_seconds_total counter\nprocess_cpu_seconds_total 1234.5\n",
		"go_goroutines 53\n",
		"gonn_storage_min_free_bytes 1073741824\n",
		"gonn_certificate_expiry_timestamp_seconds 1803895200\n",
		`gonn_expiry_runs_total{result="ok"} 6` + "\n",
		`gonn_expiry_runs_total{result="failed"} 2` + "\n",
		"# TYPE gonn_metabuf_size_bytes gauge\n" + `gonn_metabuf_size_bytes{metabuf="default"} 1073741824` + "\n" + `gonn_metabuf_size_bytes{metabuf="junk"} 268435456` + "\n",
		"# TYPE gonn_metabuf_written_bytes_total counter\n" + `gonn_metabuf_written_bytes_total{metabuf="default"} 98765` + "\n",
		// The existing series stay.
		"gonn_spool_sync_seconds_total{buffer=\"default\"} 0.004\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("metrics lack %q", strings.TrimSpace(want))
		}
	}
	if strings.Contains(text, `gonn_web_reader_request_duration_seconds_count{call="POST /marks"}`) {
		t.Error("a call without an answer has a histogram")
	}
	if t.Failed() {
		t.Log(text)
	}
}

// With a working program, stats name its version and the gauge is 1.
func TestCountersReportThatControlMessagesAreChecked(t *testing.T) {
	c := latencyFixture()
	c.ControlChecks = counters.ControlChecks{Ready: true}
	if text := textOf(c); !strings.Contains(text, "\ncontrol message check: ready\n") {
		t.Errorf("stats do not say that messages are checked:\n%s", text)
	}
	if text := prometheusText(c); !strings.Contains(text, "\ngonn_control_check_ready 1\n") {
		t.Errorf("the gauge is not 1:\n%s", text)
	}
}

func TestSignificantDuration(t *testing.T) {
	for _, c := range []struct {
		in   time.Duration
		want string
	}{
		{1234 * time.Nanosecond, "1.23µs"},
		{150 * time.Microsecond, "150µs"},
		{1234567 * time.Nanosecond, "1.23ms"},
		{123456789 * time.Nanosecond, "123ms"},
		{2345678901 * time.Nanosecond, "2.35s"},
	} {
		if got := significant(c.in).String(); got != c.want {
			t.Errorf("significant(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}

func admissionFixture() counters.Snapshot {
	c := latencyFixture()
	c.Admission = admissionstate.Snapshot{
		State:  admissionstate.Failed,
		Reason: "metadata database failed",
		Failed: []admissionstate.FailedStore{
			{Store: "cycbuff:default", Err: errors.New("buffer sync failed: input/output error")},
			{Store: "metadata", Err: errors.New("database sync failed: sync metadata.sqlite-wal:\ninput/output error")},
		},
	}
	return c
}

func TestCountersReportTheAdmissionState(t *testing.T) {
	if text := textOf(latencyFixture()); !strings.Contains(text, "\nadmission: running\n") {
		t.Errorf("stats lack the running admission line:\n%s", text)
	}
	text := textOf(admissionFixture())
	want := "\nadmission: failed; reason: metadata database failed; failed: cycbuff:default (buffer sync failed: input/output error), " +
		"metadata (database sync failed: sync metadata.sqlite-wal: input/output error)\n"
	if !strings.Contains(text, want) {
		t.Errorf("stats lack %q:\n%s", strings.TrimSpace(want), text)
	}
}

func TestPrometheusTextHasTheAdmissionGauge(t *testing.T) {
	for _, c := range []struct {
		snapshot counters.Snapshot
		at       string
		failed   []string
	}{
		{latencyFixture(), "running", nil},
		{admissionFixture(), "failed", []string{"cycbuff:default", "metadata"}},
	} {
		text := prometheusText(c.snapshot)
		if !strings.Contains(text, "# TYPE gonn_admission_state gauge\n") || !strings.Contains(text, "# TYPE gonn_store_failed gauge\n") {
			t.Errorf("metrics lack the type lines:\n%s", text)
		}
		for _, state := range admissionstate.States {
			value := 0
			if state.String() == c.at {
				value = 1
			}
			if want := fmt.Sprintf("gonn_admission_state{state=%q} %d\n", state, value); !strings.Contains(text, want) {
				t.Errorf("metrics lack %q", strings.TrimSpace(want))
			}
		}
		if n := strings.Count(text, "gonn_store_failed{"); n != len(c.failed) {
			t.Errorf("%d gonn_store_failed series, want %d", n, len(c.failed))
		}
		for _, store := range c.failed {
			if want := fmt.Sprintf("gonn_store_failed{store=%q} 1\n", store); !strings.Contains(text, want) {
				t.Errorf("metrics lack %q", strings.TrimSpace(want))
			}
		}
	}
}

// textOf is the text of gonn stats for the counters c.
func textOf(c counters.Snapshot) string {
	return countersOf(c, time.Now()).Text()
}

// Free space that cannot be read is not known, and not 0.
func TestFreeSpaceThatCannotBeRead(t *testing.T) {
	c := latencyFixture()
	c.StorageFreeErr = errors.New("disk\ngone")
	stats := countersOf(c, time.Now())
	if stats.StorageFree != nil || stats.StorageFreeError == "" || !strings.Contains(stats.Text(), "storage free bytes: unknown (disk gone)\n") {
		t.Errorf("stats have %v in\n%s", stats.StorageFree, stats.Text())
	}
	if text := prometheusText(c); strings.Contains(text, "\ngonn_storage_free_bytes") {
		t.Error("the metrics have a number")
	}
}

// Without the database, the number of proposals is not known, and not 0.
func TestProposalsThatCannotBeCounted(t *testing.T) {
	c := latencyFixture()
	c.ProposalsErr = errors.New("disk\ngone")
	c.ControlsWaitingErr = c.ProposalsErr
	stats := countersOf(c, time.Now())
	if stats.ControlsWaiting != nil || !strings.Contains(stats.Text(), "control messages waiting: unknown (disk gone)\n") {
		t.Errorf("control messages that wait: %v in\n%s", stats.ControlsWaiting, stats.Text())
	}
	if stats.Proposals != nil || !strings.Contains(stats.Text(), "group proposals: unknown (disk gone)\n") {
		t.Errorf("stats have %v in\n%s", stats.Proposals, stats.Text())
	}
	if text := prometheusText(c); strings.Contains(text, "\ngonn_group_proposals") {
		t.Error("the metrics have a number")
	}
}

// What the spam filter found is in the metrics, by check, peer and rule. A rule or
// a peer that is gone has no series.
func TestSpamMetrics(t *testing.T) {
	filter, stats := spamfilter.New(spamfilter.DefaultSettings()), spamstats.New()
	parsed, err := spamrules.Parse([]byte("rules:\n- {name: casino, field: subject, pattern: casino, action: drop}\n"))
	if err != nil {
		t.Fatal(err)
	}
	filter.PublishRules(parsed)
	source, err := peers.ParseLegacySource("192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	registry, err := peers.NewRegistry([]peers.Peer{
		{Name: "up", Legacy: &peers.Legacy{From: []peers.LegacySource{source}}},
		{Name: "down"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{"up", "removed"} {
		stats.Add(spamhits.Article{Source: spamhits.Source{Peer: peer}}, spamfilter.Verdict{Drop: true, Hits: []spamfilter.Hit{
			{Check: spamfilter.Body, Key: "k", Count: 6, Limit: 5, Action: spamfilter.Report},
			{Check: spamfilter.ByRule, Rule: "casino", Action: spamfilter.Drop},
			{Check: spamfilter.ByRule, Rule: "removed", Action: spamfilter.Drop},
		}})
	}
	var snapshot counters.Snapshot
	(&Service{spam: filter, spamStats: stats}).countSpam(&snapshot, registry)
	if rules := snapshot.SpamCounts.Rules; len(rules) != 1 || !rules[0].Kept {
		t.Errorf("the history does not have the rule: %+v", rules)
	}
	var got []string
	for _, line := range strings.Split(prometheusText(snapshot), "\n") {
		if strings.HasPrefix(line, "gonn_spam_") && !strings.HasPrefix(line, "gonn_spam_check_seconds") && !strings.HasSuffix(line, " 0") {
			got = append(got, line)
		}
	}
	want := []string{
		`gonn_spam_hits_total{check="body",action="report"} 2`,
		`gonn_spam_hits_total{check="rule",action="drop"} 2`,
		`gonn_spam_peer_hits_total{peer="up",action="report"} 1`,
		`gonn_spam_peer_hits_total{peer="up",action="drop"} 1`,
		`gonn_spam_rule_hits_total{rule="casino"} 2`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	all := prometheusText(latencyFixture()) + prometheusText(snapshot)
	for _, want := range []string{
		`gonn_spam_hits_total{check="host",action="drop"} 0`, `gonn_spam_keys{check="sender"} 0`,
		`gonn_spam_keys{check="body"} 1234`, `gonn_spam_keys_dropped_total{check="body"} 6`, "gonn_spam_check_seconds_count 2",
	} {
		if !strings.Contains(all, want+"\n") {
			t.Errorf("the metrics lack %s", want)
		}
	}
	if strings.Contains(all, "removed") || strings.Contains(all, `gonn_spam_peer_hits_total{peer="down"`) {
		t.Error("a peer or a rule has a series that it must not have")
	}
}
