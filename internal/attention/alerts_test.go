package attention

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"gonn/docs"
)

// The rules of alerts.yml are the ones that the list has, with its limits: each
// expression is written here with the constants of the code. So neither can change
// without the other, and a new alert needs an item, or a reason why it has none.
func TestTheLimitsAreThoseOfTheAlerts(t *testing.T) {
	t.Parallel()
	span := func(d time.Duration) string {
		if d%time.Hour == 0 {
			return fmt.Sprintf("%dh", d/time.Hour)
		}
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	number := func(v float64) string { return strings.Replace(fmt.Sprintf("%g", v), "e+0", "e", 1) }
	rate := func(decision string, window time.Duration) string {
		return fmt.Sprintf(`sum without (decision) (rate(gonn_articles_total{decision=%q}[%s]))`, decision, span(window))
	}
	type alert struct{ item, expr, lasts string }
	// atOnce marks a state that the list shows at once, since who looks at the page
	// wants to know what is so now. An alert must not wake anybody for a moment.
	const atOnce = "at once"
	want := map[string]alert{
		"GonnFeedStopped": {NoArticles, rate("accepted", noArticlesWindow) + " == 0", span(noArticlesFor)},
		"GonnMostlyRejected": {MostlyRejected, fmt.Sprintf("%s > %s * %s and %s > %s", rate("rejected", rejectedWindow), number(rejectedShare),
			rate("accepted", rejectedWindow), rate("rejected", rejectedWindow), number(rejectedRate)), span(rejectedFor)},
		"GonnAdmissionStopped": {AdmissionStopped, fmt.Sprintf(`avg_over_time(gonn_admission_state{state="running"}[%s]) < %s`,
			span(runningWindow), number(runningShare)), span(runningFor)},
		"GonnStoreFailed page":   {BufferFailed, `gonn_store_failed{store=~"cycbuff:.*"} == 1`, ""},
		"GonnStoreFailed ticket": {QueueFailed, `gonn_store_failed{store=~"queue:.*"} == 1`, ""},
		"GonnSyncStalled": {SyncStalled, fmt.Sprintf("rate(gonn_sync_rounds_total[%s]) == 0 and on (job, instance) time() - gonn_start_time_seconds >= %.0f",
			span(syncStalled), syncStalled.Seconds()), ""},
		"GonnExpiryFailed": {ExpiryFailed, fmt.Sprintf(`increase(gonn_expiry_runs_total{result="failed"}[%s]) > 0`, span(expiryWindow)), ""},
		"GonnSessionsFull": {SessionsFull, fmt.Sprintf("sum without (state) (gonn_nntp_sessions) > %s * gonn_nntp_sessions_limit", number(sessionsShare)), span(sessionsFor)},
		"GonnAcceptFailing": {AcceptFails, fmt.Sprintf(`increase(gonn_nntp_connections_refused_total{reason="accept_failed"}[%[1]s]) > 0 or increase(gonn_web_connections_refused_total{reason="accept_failed"}[%[1]s]) > 0`,
			span(acceptWindow)), ""},
		"GonnLoginsBusy":        {LoginsFindNoPlace, fmt.Sprintf(`sum without (service, result) (increase(gonn_logins_total{result="busy"}[%s])) > 0`, span(busyLoginsWindow)), span(busyLoginsFor)},
		"GonnManyFailedLogins":  {ManyFailedLogins, fmt.Sprintf(`sum without (service, result) (increase(gonn_logins_total{result="failed"}[%s])) > %d`, span(failedLoginsWindow), manyFailedLogins), ""},
		"GonnFreeSpaceLow":      {FreeSpaceLow, fmt.Sprintf("gonn_storage_free_bytes < 2 * clamp_min(gonn_storage_min_free_bytes, %d)", leastMinimum), atOnce},
		"GonnCertificateEnding": {CertificateEnds, fmt.Sprintf("gonn_certificate_expiry_timestamp_seconds - time() < %d * 86400", certificateDays), atOnce},
		"GonnDeferring":         {ArticlesDeferred, rate("deferred", deferredWindow) + " > " + number(deferredRate), span(deferredFor)},
		"GonnWriterSaturated":   {WriterBusy, fmt.Sprintf("rate(gonn_filing_busy_seconds_total[%s]) > %s", span(busyWindow), number(busyShare)), span(busyFor)},
		"GonnSlowSync": {SlowSyncs, fmt.Sprintf("rate(gonn_spool_sync_seconds_total[%[1]s]) / rate(gonn_spool_syncs_total[%[1]s]) > %[2]s"+
			" or rate(gonn_database_sync_duration_seconds_sum{database=~%[3]q}[%[1]s]) / rate(gonn_database_sync_duration_seconds_count{database=~%[3]q}[%[1]s]) > %[2]s",
			span(slowSyncWindow), number(slowSync), databases[0].name+"|"+databases[1].name), span(slowSyncFor)},
		"GonnCompactionBehind": {CompactionBehind, fmt.Sprintf("max_over_time(gonn_article_store_compaction_debt_bytes[%s]) > %s and delta(gonn_article_store_compaction_debt_bytes[%s]) > 0",
			span(compactionPeak), number(compactionDebt), span(compactionGrowth)), span(compactionFor)},
		"GonnOutboundBacklog": {LongQueue, "gonn_outbound_waiting > " + number(longQueue), span(longQueueFor)},
		"GonnOutboundStuck": {PeerTakesNothing, fmt.Sprintf(`gonn_outbound_waiting > 0 unless on (job, instance, peer) rate(gonn_outbound_replies_total{result=~"accepted|refused"}[%s]) > 0`,
			span(takesNothingWindow)), span(takesNothingFor)},
		"GonnArticlesLost":      {ArticlesLost, fmt.Sprintf(`sum without (reason) (increase(gonn_outbound_dropped_total{reason!="withdrawn"}[%s])) > 0`, span(lostWindow)), ""},
		"GonnArticlesNotQueued": {ArticlesNotQueued, fmt.Sprintf("increase(gonn_outbound_not_queued_total[%s]) > 0", span(notQueuedWindow)), ""},
		"GonnPeerRefusesEverything": {PeerRefusesAll, fmt.Sprintf(`sum without (result) (rate(gonn_outbound_replies_total{result="refused"}[%[1]s])) > 0 unless on (job, instance, peer) rate(gonn_outbound_replies_total{result="accepted"}[%[1]s]) > 0`,
			span(refusesAllWindow)), span(refusesAllFor)},
		"GonnModeratorMailFailing": {ModeratorMailFails, fmt.Sprintf("increase(gonn_posts_forward_failed_total[%s]) > 0", span(mailWindow)), ""},
		"GonnControlChecksOff":     {ControlChecksOff, "gonn_control_check_ready == 0", atOnce},
		"GonnWebReaderFailing": {WebReaderFails, fmt.Sprintf(`sum without (call, result) (increase(gonn_web_reader_requests_total{result="failed"}[%s])) > 0`,
			span(webReaderWindow)), ""},
		"GonnSpamFilterFailing":   {SpamFilterFails, fmt.Sprintf("increase(gonn_spam_errors_total[%s]) > 0", span(spamErrorsWindow)), ""},
		"GonnSearchDamaged":       {SearchDamaged, "gonn_search_damaged_blocks > 0", atOnce},
		"GonnSearchBehind":        {SearchBehind, fmt.Sprintf(`gonn_search_lag_seconds > %d unless on (job, instance) gonn_search_state{state="rebuilding"} == 1`, searchLag), span(searchLagFor)},
		"GonnCertificateExpiring": {CertificateEnds, fmt.Sprintf(`probe_ssl_earliest_cert_expiry{job="gonn-nntp"} - time() < %d * 86400`, certificateDays), atOnce},
	}
	without := map[string]string{
		"GonnDown":         "a page of gonn cannot say that gonn is down",
		"GonnListenerDown": "only a probe from outside can tell",
		"GonnRestarted":    "gonn does not know of its earlier starts",
		"GonnDiskFilling":  "free-space-low goes by disk.min-free instead, as GonnFreeSpaceLow does",
	}

	data, err := fs.ReadFile(docs.Operator, "examples/prometheus/alerts.yml")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Groups []struct {
			Rules []struct {
				Alert, Expr, For string
				Labels           struct{ Severity string }
			}
		}
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	severity := map[string]Severity{"page": Urgent, "ticket": Warning}
	for _, group := range file.Groups {
		for _, rule := range group.Rules {
			if _, found := without[rule.Alert]; found {
				delete(without, rule.Alert)
				continue
			}
			name := rule.Alert
			if name == "GonnStoreFailed" {
				name += " " + rule.Labels.Severity // There are two.
			}
			alert, found := want[name]
			if !found {
				t.Errorf("%s has no item, and no reason for that here", rule.Alert)
				continue
			}
			delete(want, name)
			if got := strings.Join(strings.Fields(rule.Expr), " "); got != alert.expr {
				t.Errorf("%s is\n%s; the list has\n%s", rule.Alert, got, alert.expr)
			}
			if rule.For != alert.lasts && alert.lasts != atOnce {
				t.Errorf("%s is for %q, and in the list for %q", rule.Alert, rule.For, alert.lasts)
			}
			if got := kinds[orderOf(alert.item)].severity; got != severity[rule.Labels.Severity] {
				t.Errorf("%s has the severity %s, and in the list %s", rule.Alert, rule.Labels.Severity, got)
			}
		}
	}
	if len(want)+len(without) != 0 {
		t.Errorf("alerts.yml has no longer: %v %v", want, without)
	}
}
