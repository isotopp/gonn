package management

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"gonn/internal/counters"
	"gonn/internal/latency"
	"gonn/internal/postlimit"
	"gonn/internal/submission"
)

// Counters is the counters section of gonn stats. The daemon sends it as
// JSON in the control reply; the client prints it as JSON or as the text
// of Text, so both forms come from the same values. Durations are in
// seconds, times are RFC 3339, and a value that could not be read is null
// with the error in the field named after it with an _error suffix.
type Counters struct {
	Started       time.Time          `json:"started"`
	UptimeSeconds int64              `json:"uptime_seconds"`
	Admission     Admission          `json:"admission"`
	Articles      ArticleCounts      `json:"articles"`
	Transit       CommandLatencies   `json:"transit_replies"`
	ReaderPosts   Latency            `json:"reader_posts"`
	OverLimit     PostsOverLimit     `json:"posts_over_limit"`
	Forwarded     int64              `json:"posts_forwarded"`
	ForwardFailed map[string]int64   `json:"posts_forward_failed"`
	Filing        Filing             `json:"filing"`
	Spools        []SpoolSyncs       `json:"spools"`
	SyncRounds    int64              `json:"sync_rounds"`
	SyncWaiting   int                `json:"sync_round_waiting"`
	SyncRound     Latency            `json:"sync_round"`
	Databases     []DatabaseSyncs    `json:"databases"`
	ArticleStore  ArticleStoreStats  `json:"article_store"`
	Outbound      []OutboundCounters `json:"outbound"`
}

// Admission is the admission state, why the site is in it, and the stores
// that failed since the start.
type Admission struct {
	State  string        `json:"state"`
	Reason string        `json:"reason"`
	Failed []FailedStore `json:"failed"`
}

// FailedStore is a store that failed permanently, with its first error.
type FailedStore struct {
	Store string `json:"store"`
	Error string `json:"error"`
}

// ArticleCounts counts the articles offered or posted by decision.
type ArticleCounts struct {
	Accepted      int64 `json:"accepted"`
	AcceptedBytes int64 `json:"accepted_bytes"`
	Refused       int64 `json:"refused"`
	Rejected      int64 `json:"rejected"`
	Deferred      int64 `json:"deferred"`
}

// Latency is a latency histogram's count and percentiles in seconds; a
// percentile is null while nothing was observed.
type Latency struct {
	Count int64    `json:"count"`
	P50   *float64 `json:"p50_seconds"`
	P99   *float64 `json:"p99_seconds"`
}

// PostsOverLimit counts the reader posts refused by each hourly limit of
// their account.
type PostsOverLimit struct {
	Posts     int64 `json:"posts"`
	Moderated int64 `json:"moderated"`
}

// CommandLatencies holds one latency per transit command, in the order
// of counters.Commands.
type CommandLatencies struct {
	IHAVE    Latency `json:"ihave"`
	CHECK    Latency `json:"check"`
	TAKETHIS Latency `json:"takethis"`
}

// Filing is the batched filing writer's work.
type Filing struct {
	Batches     int64   `json:"batches"`
	Items       int64   `json:"items"`
	BusySeconds float64 `json:"busy_seconds"`
	Batch       Latency `json:"batch"`
}

// SpoolSyncs is one buffer's data syncs.
type SpoolSyncs struct {
	Name        string  `json:"name"`
	Syncs       int64   `json:"syncs"`
	SyncSeconds float64 `json:"sync_seconds"`
	Sync        Latency `json:"sync"`
}

// DatabaseSyncs is one database's syncs: Database is "articles", "metadata"
// or "queue", and Peer names a queue's peer.
type DatabaseSyncs struct {
	Database string  `json:"database"`
	Peer     string  `json:"peer,omitempty"`
	Syncs    int64   `json:"syncs"`
	Sync     Latency `json:"sync"`
}

// OutboundCounters is one downstream's replies, waiting deliveries, open
// connections and round trips.
type OutboundCounters struct {
	Name         string           `json:"name"`
	Accepted     int64            `json:"accepted"`
	Refused      int64            `json:"refused"`
	Deferred     int64            `json:"deferred"`
	NotQueued    int64            `json:"not_queued"`
	Waiting      *int64           `json:"waiting"`
	WaitingError string           `json:"waiting_error,omitempty"`
	Connections  int              `json:"open_connections"`
	RoundTrips   CommandLatencies `json:"round_trips"`
}

// StatsCounters reads the counters for gonn stats.
func (s *Service) StatsCounters(ctx context.Context) Counters {
	return countersOf(s.counters(ctx), time.Now())
}

func countersOf(c counters.Snapshot, now time.Time) Counters {
	out := Counters{
		Started:       c.Started,
		UptimeSeconds: int64(now.Sub(c.Started).Round(time.Second) / time.Second),
		Admission:     Admission{State: c.Admission.State.String(), Reason: c.Admission.Reason, Failed: []FailedStore{}},
		Articles: ArticleCounts{
			Accepted: c.Accepted, AcceptedBytes: c.AcceptedBytes,
			Refused: c.Refused, Rejected: c.Rejected, Deferred: c.Deferred,
		},
		Transit:     commandLatencies(c.Replies),
		ReaderPosts: latencyOf(c.ReaderPosts),
		OverLimit:   PostsOverLimit{Posts: c.PostsOverLimit[postlimit.Posts], Moderated: c.PostsOverLimit[postlimit.Moderated]},
		Forwarded:   c.Forwarded, ForwardFailed: map[string]int64{},
		Filing: Filing{
			Batches: c.Filings.Batches, Items: c.Filings.Items,
			BusySeconds: c.Filings.Busy.Seconds(), Batch: latencyOf(c.Filings.Durations),
		},
		Spools:       []SpoolSyncs{},
		SyncRounds:   c.SyncRounds,
		SyncWaiting:  c.SyncRoundWaiting,
		SyncRound:    latencyOf(c.SyncRoundDurations),
		Databases:    []DatabaseSyncs{},
		ArticleStore: articleStoreStats(c.ArticleStore),
		Outbound:     []OutboundCounters{},
	}
	for i, step := range submission.Steps {
		out.ForwardFailed[string(step)] = c.ForwardFailed[i]
	}
	for _, failed := range c.Admission.Failed {
		out.Admission.Failed = append(out.Admission.Failed, FailedStore{Store: failed.Store, Error: failed.Err.Error()})
	}
	for _, spool := range c.Spools {
		out.Spools = append(out.Spools, SpoolSyncs{
			Name: spool.Name, Syncs: spool.Syncs.Syncs,
			SyncSeconds: spool.Syncs.Time.Seconds(), Sync: latencyOf(spool.Syncs.Durations),
		})
	}
	for _, database := range c.Databases {
		out.Databases = append(out.Databases, DatabaseSyncs{
			Database: database.Database, Peer: database.Peer,
			Syncs: database.Syncs, Sync: latencyOf(database.Durations),
		})
	}
	for _, peer := range c.Peers {
		outbound := OutboundCounters{
			Name: peer.Name, Accepted: peer.Accepted, Refused: peer.Refused, Deferred: peer.Deferred,
			NotQueued:   peer.NotQueued,
			Connections: peer.Connections,
			RoundTrips:  commandLatencies(peer.RoundTrips),
		}
		if peer.WaitingErr != nil {
			outbound.WaitingError = peer.WaitingErr.Error()
		} else {
			outbound.Waiting = &peer.Waiting
		}
		out.Outbound = append(out.Outbound, outbound)
	}
	return out
}

func latencyOf(d latency.Snapshot) Latency {
	quantile := func(q float64) *float64 {
		v, ok := d.Quantile(q)
		if !ok {
			return nil
		}
		s := v.Seconds()
		return &s
	}
	return Latency{Count: d.Count, P50: quantile(0.5), P99: quantile(0.99)}
}

func commandLatencies(by [len(counters.Commands)]latency.Snapshot) CommandLatencies {
	return CommandLatencies{
		IHAVE:    latencyOf(by[counters.CommandIHAVE]),
		CHECK:    latencyOf(by[counters.CommandCHECK]),
		TAKETHIS: latencyOf(by[counters.CommandTAKETHIS]),
	}
}

// each lists the latencies with the command names, in the order of
// counters.Commands.
func (l CommandLatencies) each() []struct {
	command string
	latency Latency
} {
	return []struct {
		command string
		latency Latency
	}{{"ihave", l.IHAVE}, {"check", l.CHECK}, {"takethis", l.TAKETHIS}}
}

// Text reports the counters as stable "name: value" lines.
func (c Counters) Text() string {
	var out strings.Builder
	percentiles := func(name string, l Latency) {
		for _, q := range []struct {
			label string
			value *float64
		}{{"p50", l.P50}, {"p99", l.P99}} {
			if q.value == nil {
				fmt.Fprintf(&out, "%s %s: none\n", name, q.label)
				continue
			}
			fmt.Fprintf(&out, "%s %s: %s\n", name, q.label, significant(duration(*q.value)))
		}
	}
	fmt.Fprintf(&out, "uptime: %s\n", time.Duration(c.UptimeSeconds)*time.Second)
	fmt.Fprintf(&out, "admission: %s\n", c.Admission.text())
	fmt.Fprintf(&out, "articles accepted: %d\narticles accepted bytes: %d\narticles refused: %d\narticles rejected: %d\narticles deferred: %d\n",
		c.Articles.Accepted, c.Articles.AcceptedBytes, c.Articles.Refused, c.Articles.Rejected, c.Articles.Deferred)
	for _, command := range c.Transit.each() {
		percentiles("transit "+command.command+" reply", command.latency)
	}
	percentiles("reader post", c.ReaderPosts)
	fmt.Fprintf(&out, "reader posts over limit: %d\nreader moderated posts over limit: %d\n", c.OverLimit.Posts, c.OverLimit.Moderated)
	fmt.Fprintf(&out, "reader posts forwarded: %d\n", c.Forwarded)
	for _, step := range submission.Steps {
		fmt.Fprintf(&out, "reader posts forward failed %s: %d\n", step, c.ForwardFailed[string(step)])
	}
	fmt.Fprintf(&out, "filing batches: %d\nfiling batch items: %d\nfiling busy: %s\n",
		c.Filing.Batches, c.Filing.Items, duration(c.Filing.BusySeconds).Round(time.Millisecond))
	percentiles("filing batch", c.Filing.Batch)
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "spool %s syncs: %d\nspool %s sync time: %s\n", spool.Name, spool.Syncs, spool.Name, duration(spool.SyncSeconds).Round(time.Millisecond))
		percentiles("spool "+spool.Name+" sync", spool.Sync)
	}
	fmt.Fprintf(&out, "sync rounds: %d\nsync round waiting: %d\n", c.SyncRounds, c.SyncWaiting)
	percentiles("sync round", c.SyncRound)
	for _, database := range c.Databases {
		name := "database " + database.Database
		if database.Peer != "" {
			name += " " + database.Peer
		}
		fmt.Fprintf(&out, "%s syncs: %d\n", name, database.Syncs)
		percentiles(name+" sync", database.Sync)
	}
	out.WriteString(c.ArticleStore.text())
	for _, peer := range c.Outbound {
		fmt.Fprintf(&out, "outbound %s accepted: %d\noutbound %s refused: %d\noutbound %s deferred: %d\n",
			peer.Name, peer.Accepted, peer.Name, peer.Refused, peer.Name, peer.Deferred)
		fmt.Fprintf(&out, "outbound %s not queued: %d\n", peer.Name, peer.NotQueued)
		if peer.Waiting == nil {
			fmt.Fprintf(&out, "outbound %s waiting: unknown (%s)\n", peer.Name, peer.WaitingError)
		} else {
			fmt.Fprintf(&out, "outbound %s waiting: %d\n", peer.Name, *peer.Waiting)
		}
		fmt.Fprintf(&out, "outbound %s open connections: %d\n", peer.Name, peer.Connections)
		for _, command := range peer.RoundTrips.each() {
			percentiles("outbound "+peer.Name+" "+command.command+" round trip", command.latency)
		}
	}
	return out.String()
}

// text is the admission line: the state, the reason, and each failed
// store with its first error.
func (a Admission) text() string {
	line := a.State
	if a.Reason != "" {
		line += "; reason: " + oneLine(a.Reason)
	}
	if len(a.Failed) > 0 {
		stores := make([]string, 0, len(a.Failed))
		for _, failed := range a.Failed {
			stores = append(stores, failed.Store+" ("+oneLine(failed.Error)+")")
		}
		line += "; failed: " + strings.Join(stores, ", ")
	}
	return line
}

// duration turns seconds from the JSON form back into a duration, exact
// to the nanosecond for any duration gonn measures.
func duration(seconds float64) time.Duration {
	return time.Duration(math.Round(seconds * float64(time.Second)))
}
