package attention

import (
	"fmt"
	"math"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/metrichistory"
)

// pastMinutes is how many minutes of the history the longest rule looks at.
const pastMinutes = int((compactionFor + compactionGrowth + time.Minute) / time.Minute)

// The series that the rules look at, as metrichistory has them. The names of peers
// and buffers have no character that needs an escape.
const (
	admissionSeries  = `gonn_admission_state{state="running"}`
	busySeries       = "gonn_filing_busy_seconds_total"
	debtSeries       = "gonn_article_store_compaction_debt_bytes"
	mailSeries       = "gonn_posts_forward_failed_total"
	webReaderSeries  = `gonn_web_reader_requests_total{result="failed"}`
	lagSeries        = "gonn_search_lag_seconds"
	spamErrorsSeries = "gonn_spam_errors_total"
	sessionsSeries   = "gonn_nntp_sessions"
	nntpAcceptSeries = `gonn_nntp_connections_refused_total{reason="accept_failed"}`
	webAcceptSeries  = `gonn_web_connections_refused_total{reason="accept_failed"}`

	failedLoginsSeries = `gonn_logins_total{result="failed"}`
	busyLoginsSeries   = `gonn_logins_total{result="busy"}`
)

func articles(decision string) string {
	return fmt.Sprintf("gonn_articles_total{decision=%q}", decision)
}
func spoolSyncs(buffer string) string {
	return fmt.Sprintf("gonn_spool_syncs_total{buffer=%q}", buffer)
}
func spoolSeconds(buffer string) string {
	return fmt.Sprintf("gonn_spool_sync_seconds_total{buffer=%q}", buffer)
}
func databaseSyncs(database string) string {
	return fmt.Sprintf("gonn_database_sync_duration_seconds_count{database=%q}", database)
}
func databaseSeconds(database string) string {
	return fmt.Sprintf("gonn_database_sync_duration_seconds_sum{database=%q}", database)
}
func queued(peer string) string { return fmt.Sprintf("gonn_outbound_waiting{peer=%q}", peer) }
func replies(peer, result string) string {
	return fmt.Sprintf("gonn_outbound_replies_total{peer=%q,result=%q}", peer, result)
}
func notQueued(peer string) string {
	return fmt.Sprintf("gonn_outbound_not_queued_total{peer=%q}", peer)
}

// lossesOf are the articles that left the queue for a peer and should have reached it.
func lossesOf(peer string) (names []string) {
	for _, reason := range counters.DropReasons {
		if reason.Lost() {
			names = append(names, fmt.Sprintf("gonn_outbound_dropped_total{peer=%q,reason=%q}", peer, reason.String()))
		}
	}
	return names
}

// Query returns what Find needs of the history: all series that a rule looks at.
func Query(state State) metrichistory.Query {
	names := []string{
		articles("accepted"), articles("rejected"), articles("deferred"),
		admissionSeries, busySeries, debtSeries, mailSeries, webReaderSeries, lagSeries, spamErrorsSeries,
		sessionsSeries, nntpAcceptSeries, webAcceptSeries, failedLoginsSeries, busyLoginsSeries,
	}
	for _, spool := range state.Counters.Spools {
		names = append(names, spoolSyncs(spool.Name), spoolSeconds(spool.Name))
	}
	for _, database := range databases {
		names = append(names, databaseSyncs(database.name), databaseSeconds(database.name))
	}
	for _, peer := range state.Counters.Peers {
		names = append(names, queued(peer.Name), replies(peer.Name, "accepted"), replies(peer.Name, "refused"), notQueued(peer.Name))
		names = append(names, lossesOf(peer.Name)...)
	}
	return metrichistory.Query{
		Series: names, Step: time.Minute,
		From: newestMinute(state.Now).Add(-time.Duration(pastMinutes-1) * time.Minute), To: state.Now,
	}
}

// newestMinute is the last full one. A sample is taken in the middle of a minute, so
// the present one may have none yet.
func newestMinute(now time.Time) time.Time { return now.Truncate(time.Minute).Add(-time.Minute) }

// values are those of a series, one for each minute, the newest first. One that is
// not known is NaN.
type values []float64

// past has the values by the names of their series.
type past map[string]values

func pastOf(now time.Time, answer metrichistory.Answer) past {
	newest, out := newestMinute(now), past{}
	for _, line := range answer.Lines {
		values := unknown()
		for _, point := range line.Points {
			if ago := int(newest.Sub(point.Time) / time.Minute); !point.Time.After(newest) && ago < pastMinutes {
				values[ago] = point.Value
			}
		}
		out[line.Name] = values
	}
	return out
}

func unknown() values {
	values := make(values, pastMinutes)
	for i := range values {
		values[i] = math.NaN()
	}
	return values
}

func (p past) of(name string) values {
	if values, found := p[name]; found {
		return values
	}
	return unknown()
}

// gained reports whether a counter rose in the time before now. It needs no more
// past than the minute in which it did.
func (p past) gained(window time.Duration, counter values) bool {
	return span{0, minutes(window)}.highest(counter) > 0
}

// span is a time in the past: that many minutes, which end first minutes ago.
type span struct{ first, minutes int }

func (s span) in(v values) values { return v[s.first : s.first+s.minutes] }

// newest is the value at the end of the time.
func (s span) newest(v values) float64 { return v[s.first] }

// mean is that of the known values, and NaN without any. NaN is neither more nor
// less than any number, so no rule holds with it.
func (s span) mean(v values) float64 {
	sum, n := 0.0, 0
	for _, value := range s.in(v) {
		if !math.IsNaN(value) {
			sum += value
			n++
		}
	}
	return sum / float64(n)
}

// highest is the highest known value, and NaN without any.
func (s span) highest(v values) float64 {
	highest := math.NaN()
	for _, value := range s.in(v) {
		if !(value <= highest) && !math.IsNaN(value) {
			highest = value
		}
	}
	return highest
}

// growth is the newest known value less the oldest one.
func (s span) growth(v values) float64 {
	newest, oldest := math.NaN(), math.NaN()
	for _, value := range s.in(v) {
		if math.IsNaN(value) {
			continue
		}
		if math.IsNaN(newest) {
			newest = value
		}
		oldest = value
	}
	return newest - oldest
}

// How much of the time that a rule looks at must be known. A restart costs a minute
// or two.
const (
	mostly = 0.9
	half   = 0.5
)

// held reports whether a rule was true all the time for so long, as the for of an
// alert in Prometheus. At each minute, rule gets the window that ends there. Minutes
// at which nothing is known of a series do not count, but it is false if less than
// the share of all these minutes is known of some series: then there is not enough
// past yet.
func held(window, long time.Duration, share float64, rule func(span) bool, series ...values) bool {
	whole := span{0, minutes(window) + minutes(long)}
	for _, v := range series {
		known := 0
		for _, value := range whole.in(v) {
			if !math.IsNaN(value) {
				known++
			}
		}
		if float64(known) < share*float64(whole.minutes) {
			return false
		}
	}
	for first := range minutes(long) + 1 {
		at := span{first, minutes(window)}
		blind := false
		for _, v := range series {
			blind = blind || math.IsNaN(at.mean(v))
		}
		if !blind && !rule(at) {
			return false
		}
	}
	return true
}

func minutes(d time.Duration) int { return int(d / time.Minute) }
