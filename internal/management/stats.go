package management

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/submission"
)

// Counters is the counters section of gonn stats. The daemon sends it as
// JSON in the control reply; the client prints it as JSON or as the text
// of Text, so both forms come from the same values. Durations are in
// seconds, times are RFC 3339, and a value that could not be read is null
// with the error in the field named after it with an _error suffix.
type Counters struct {
	Started       time.Time `json:"started"`
	UptimeSeconds int64     `json:"uptime_seconds"`
	Admission     Admission `json:"admission"`
	// StorageFree is how many bytes may still be written on the filesystem of the
	// storage directory.
	StorageFree      *uint64 `json:"storage_free_bytes"`
	StorageFreeError string  `json:"storage_free_bytes_error,omitempty"`
	StorageMinFree   int64   `json:"storage_min_free_bytes"`
	// CertificateEnds is when the first certificate of the chain in use ends.
	CertificateEnds *time.Time       `json:"certificate_ends"`
	Expiries        ExpiryRuns       `json:"expiry_runs"`
	Articles        ArticleCounts    `json:"articles"`
	SpamFilter      SpamFilter       `json:"spam_filter"`
	Offers          OffersDeferred   `json:"offers_deferred"`
	Transit         CommandLatencies `json:"transit_replies"`
	ReaderPosts     Latency          `json:"reader_posts"`
	OverLimit       PostsOverLimit   `json:"posts_over_limit"`
	Forwarded       int64            `json:"posts_forwarded"`
	ForwardFailed   map[string]int64 `json:"posts_forward_failed"`
	ControlChecks   ControlChecks    `json:"control_checks"`
	// Proposals is the number of unknown groups that gonn proposes.
	Proposals      *int   `json:"group_proposals"`
	ProposalsError string `json:"group_proposals_error,omitempty"`
	// ControlsWaiting is the number of control messages that wait for a decision.
	ControlsWaiting      *int               `json:"control_messages_waiting"`
	ControlsWaitingError string             `json:"control_messages_waiting_error,omitempty"`
	Mail                 Latency            `json:"moderator_mail"`
	ReaderCommands       []ReaderCommand    `json:"reader_commands"`
	WebApps              []WebAppRequests   `json:"web_apps"`
	Inbound              []InboundCounters  `json:"inbound"`
	NNTP                 NNTPConnections    `json:"nntp_connections"`
	Web                  []WebConnections   `json:"web_connections"`
	Logins               []Login            `json:"logins"`
	LoginsLocked         int                `json:"login_addresses_locked"`
	WebReader            WebReader          `json:"web_reader"`
	Filing               Filing             `json:"filing"`
	Spools               []SpoolSyncs       `json:"spools"`
	Metabufs             []MetabufBytes     `json:"metabufs"`
	SyncRounds           int64              `json:"sync_rounds"`
	SyncWaiting          int                `json:"sync_round_waiting"`
	SyncOverdue          int64              `json:"sync_round_overdue_seconds"`
	SyncRound            Latency            `json:"sync_round"`
	Databases            []DatabaseSyncs    `json:"databases"`
	ArticleStore         ArticleStoreStats  `json:"article_store"`
	LegacyPeers          []LegacyPeer       `json:"legacy_peers"`
	Outbound             []OutboundCounters `json:"outbound"`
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

// ExpiryRuns counts the daily expiry runs, not those that somebody asked for.
// Failing is whether one failed and no run, of either kind, has ended well since.
type ExpiryRuns struct {
	OK      int64 `json:"ok"`
	Failed  int64 `json:"failed"`
	Failing bool  `json:"failing"`
}

// ArticleCounts counts the articles offered or posted by decision.
type ArticleCounts struct {
	Accepted      int64 `json:"accepted"`
	AcceptedBytes int64 `json:"accepted_bytes"`
	Refused       int64 `json:"refused"`
	Rejected      int64 `json:"rejected"`
	Deferred      int64 `json:"deferred"`
	// Junk counts the articles for unknown groups in the group junk.
	Junk int64 `json:"junk"`
	// Spam counts the articles that the spam filter dropped.
	Spam int64 `json:"spam"`
	// SpamReported counts the articles that it hit and did not drop.
	SpamReported int64 `json:"spam_reported"`
	// SpamFilterFailures counts the articles that went past the spam filter
	// because it failed.
	SpamFilterFailures int64 `json:"spam_filter_failures"`
}

// SpamFilter is the time that the spam filter took for each article, and how full its
// tables are.
type SpamFilter struct {
	Check Latency    `json:"check"`
	Keys  []SpamKeys `json:"keys"`
}

// SpamKeys is the number of keys in the table of a check, and how many lost their
// place in it.
type SpamKeys struct {
	Check   string `json:"check"`
	Keys    int64  `json:"keys"`
	Dropped int64  `json:"dropped"`
}

// OffersDeferred counts the offers of peers that were put off, by reason.
// They are not in ArticleCounts.
type OffersDeferred struct {
	InTransfer       int64 `json:"in_transfer"`
	AdmissionStopped int64 `json:"admission_stopped"`
	StoreError       int64 `json:"store_error"`
}

// Latency is a latency histogram's count and percentiles in seconds; a
// percentile is null while nothing was observed.
type Latency struct {
	Count int64    `json:"count"`
	P50   *float64 `json:"p50_seconds"`
	P99   *float64 `json:"p99_seconds"`
}

// text is the p50 and p99 lines of name.
func (l Latency) text(name string) string {
	var out strings.Builder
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
	return out.String()
}

// PostsOverLimit counts the reader posts refused by each hourly limit of
// their account.
type PostsOverLimit struct {
	Posts     int64 `json:"posts"`
	Moderated int64 `json:"moderated"`
}

// ControlChecks says whether the signatures of group control messages can be
// checked, or why not, and counts the messages checked by what
// was found, under the labels of controlkeys.States.
type ControlChecks struct {
	Ready    bool             `json:"ready"`
	Reason   string           `json:"reason"`
	Messages map[string]int64 `json:"messages"`
	// Applied counts the genuine messages that took effect, and Older those
	// that came after a newer one.
	Applied int64 `json:"applied"`
	Older   int64 `json:"older"`
}

// CommandLatencies holds one latency per transit command, in the order
// of counters.Commands.
type CommandLatencies struct {
	IHAVE    Latency `json:"ihave"`
	CHECK    Latency `json:"check"`
	TAKETHIS Latency `json:"takethis"`
}

// NNTPConnections are the open NNTP sessions by state, how many there may be in all, and
// the connections turned away by reason, under the labels of counters.SessionStates and
// counters.Refusals.
type NNTPConnections struct {
	Sessions map[string]int   `json:"sessions"`
	Limit    int              `json:"sessions_limit"`
	Refused  map[string]int64 `json:"refused"`
}

// WebConnections are the open connections of a web listener, how many there may be in
// all, or 0 without a limit, and those closed at once.
type WebConnections struct {
	Service string     `json:"service"`
	Open    int        `json:"open"`
	Limit   int        `json:"limit"`
	Refused WebRefused `json:"refused"`
}

// WebRefused counts the connections closed at once, by reason.
type WebRefused struct {
	Full         int64 `json:"full"`
	Address      int64 `json:"address"`
	AcceptFailed int64 `json:"accept_failed"`
}

// ReaderCommand counts one group of the commands of newsreaders, by result. Time is of
// those answered, and is missing for groups that are not timed.
type ReaderCommand struct {
	Command string   `json:"command"`
	OK      int64    `json:"ok"`
	Busy    int64    `json:"busy"`
	Failed  int64    `json:"failed"`
	Aborted int64    `json:"aborted"`
	Time    *Latency `json:"time,omitempty"`
}

// WebAppRequests counts the requests of one app by result.
type WebAppRequests struct {
	App string `json:"app"`
	WebRequests
}

// InboundCounters is about a peer that feeds this site.
type InboundCounters struct {
	Name    string `json:"name"`
	Aborted int64  `json:"aborted"`
}

// Login counts the logins of a service since the start, by result.
type Login struct {
	Service   string `json:"service"`
	OK        int64  `json:"ok"`
	Failed    int64  `json:"failed"`
	LockedOut int64  `json:"locked_out"`
	Busy      int64  `json:"busy"`
}

// WebReader is the work of the web newsreader's interface. Menu is the time
// for a menu.
type WebReader struct {
	Requests  WebRequests `json:"requests"`
	Running   int64       `json:"running"`
	OverLimit WebLimits   `json:"over_limit"`
	Menu      Latency     `json:"menu"`
	Sessions  int         `json:"sessions_active"`
	Databases int         `json:"databases_open"`
	Calls     []WebCall   `json:"calls"`
}

// WebRequests counts requests by their result.
type WebRequests struct {
	OK      int64 `json:"ok"`
	Refused int64 `json:"refused"`
	Failed  int64 `json:"failed"`
	Aborted int64 `json:"aborted"`
}

// WebLimits counts the requests refused by the limits on requests at once.
type WebLimits struct {
	User int64 `json:"user"`
	Site int64 `json:"site"`
}

// WebCall is one call's requests and the time of those answered.
type WebCall struct {
	Call     string      `json:"call"`
	Requests WebRequests `json:"requests"`
	Duration Latency     `json:"duration"`
}

// Filing is the batched filing writer's work.
type Filing struct {
	Batches     int64   `json:"batches"`
	Items       int64   `json:"items"`
	BusySeconds float64 `json:"busy_seconds"`
	Batch       Latency `json:"batch"`
}

// MetabufBytes is what the articles in a metabuf can fill, and what those took that
// were stored since the start.
type MetabufBytes struct {
	Name         string `json:"name"`
	SizeBytes    int64  `json:"size_bytes"`
	WrittenBytes int64  `json:"written_bytes"`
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

// LegacyPeer is a peer whose feeds run without TLS and login: where it
// connects from, and the address it is fed at. A direction without a feed is
// empty.
type LegacyPeer struct {
	Name     string   `json:"name"`
	From     []string `json:"from"`
	Outbound string   `json:"outbound"`
}

// OutboundCounters is one downstream's replies, waiting deliveries, open
// connections and round trips.
type OutboundCounters struct {
	Name         string           `json:"name"`
	Accepted     int64            `json:"accepted"`
	Refused      int64            `json:"refused"`
	Deferred     int64            `json:"deferred"`
	NotQueued    int64            `json:"not_queued"`
	Aborted      int64            `json:"aborted"`
	Failures     map[string]int64 `json:"failures"`
	Dropped      map[string]int64 `json:"dropped"`
	Waiting      *int64           `json:"waiting"`
	WaitingError string           `json:"waiting_error,omitempty"`
	Connections  int              `json:"open_connections"`
	RoundTrips   CommandLatencies `json:"round_trips"`
}

// StatsCounters reads the counters for gonn stats.
func (s *Service) StatsCounters() Counters {
	return countersOf(s.counters(), time.Now())
}

func countersOf(c counters.Snapshot, now time.Time) Counters {
	out := Counters{
		Started:       c.Started,
		UptimeSeconds: int64(now.Sub(c.Started).Round(time.Second) / time.Second),
		Admission:     Admission{State: c.Admission.State.String(), Reason: c.Admission.Reason, Failed: []FailedStore{}},
		Expiries:      ExpiryRuns{OK: c.Expiries.OK, Failed: c.Expiries.Failed, Failing: !c.Expiries.LastFailed.IsZero()},
		Articles: ArticleCounts{
			Accepted: c.Accepted, AcceptedBytes: c.AcceptedBytes,
			Refused: c.Refused, Rejected: c.Rejected, Deferred: c.Deferred, Junk: c.Junked, Spam: c.Spam,
			SpamReported: c.SpamCounts.Reported, SpamFilterFailures: c.SpamErrors,
		},
		SpamFilter: SpamFilter{Check: latencyOf(c.SpamChecks), Keys: []SpamKeys{}},
		Offers: OffersDeferred{
			InTransfer:       c.OffersDeferred[counters.OfferInTransfer],
			AdmissionStopped: c.OffersDeferred[counters.OfferAdmissionStopped],
			StoreError:       c.OffersDeferred[counters.OfferStoreError],
		},
		Transit:     commandLatencies(c.Replies),
		ReaderPosts: latencyOf(c.ReaderPosts), Mail: latencyOf(c.Mails), Inbound: []InboundCounters{},
		OverLimit: PostsOverLimit{Posts: c.PostsOverLimit[postlimit.Posts], Moderated: c.PostsOverLimit[postlimit.Moderated]},
		Forwarded: c.Forwarded, ForwardFailed: map[string]int64{},
		ControlChecks: ControlChecks{Ready: c.ControlChecks.Ready,
			Reason: c.ControlChecks.Reason, Messages: map[string]int64{},
			Applied: c.ControlChecks.Applied, Older: c.ControlChecks.Older},
		NNTP:         NNTPConnections{Sessions: map[string]int{}, Limit: c.NNTP.Limit, Refused: map[string]int64{counters.AcceptFailed: c.NNTP.AcceptFailed}},
		Web:          []WebConnections{},
		LoginsLocked: c.Logins.Locked,
		WebReader:    webReaderOf(c.WebReader),
		Filing: Filing{
			Batches: c.Filings.Batches, Items: c.Filings.Items,
			BusySeconds: c.Filings.Busy.Seconds(), Batch: latencyOf(c.Filings.Durations),
		},
		Spools:       []SpoolSyncs{},
		Metabufs:     []MetabufBytes{},
		SyncRounds:   c.SyncRounds,
		SyncOverdue:  int64(c.SyncRoundOverdue / time.Second),
		SyncWaiting:  c.SyncRoundWaiting,
		SyncRound:    latencyOf(c.SyncRoundDurations),
		Databases:    []DatabaseSyncs{},
		ArticleStore: articleStoreStats(c.ArticleStore),
		LegacyPeers:  []LegacyPeer{},
		Outbound:     []OutboundCounters{},
	}
	if c.StorageFreeErr != nil {
		out.StorageFreeError = c.StorageFreeErr.Error()
	} else {
		out.StorageFree = &c.StorageFree
	}
	out.StorageMinFree = c.MinFree
	if !c.CertificateEnds.IsZero() {
		ends := c.CertificateEnds.UTC()
		out.CertificateEnds = &ends
	}
	if c.ControlsWaitingErr != nil {
		out.ControlsWaitingError = c.ControlsWaitingErr.Error()
	} else {
		out.ControlsWaiting = &c.ControlsWaiting
	}
	for _, command := range counters.ReaderCommands {
		read := c.NNTP.Commands[command]
		entry := ReaderCommand{Command: command.String(), OK: read.Results[counters.ReaderOK], Busy: read.Results[counters.ReaderBusy],
			Failed: read.Results[counters.ReaderFailed], Aborted: read.Results[counters.ReaderAborted]}
		if command.Timed() {
			took := latencyOf(read.Duration)
			entry.Time = &took
		}
		out.ReaderCommands = append(out.ReaderCommands, entry)
	}
	for _, app := range counters.WebApps {
		requests := c.WebApps[app]
		out.WebApps = append(out.WebApps, WebAppRequests{app.String(), WebRequests{
			OK: requests[counters.WebOK], Refused: requests[counters.WebRefused], Failed: requests[counters.WebFailed], Aborted: requests[counters.WebAborted]}})
	}
	for _, peer := range c.Inbound {
		out.Inbound = append(out.Inbound, InboundCounters(peer))
	}
	if c.ProposalsErr != nil {
		out.ProposalsError = c.ProposalsErr.Error()
	} else {
		out.Proposals = &c.Proposals
	}
	for _, state := range counters.SessionStates {
		out.NNTP.Sessions[state.String()] = c.NNTP.Sessions[state]
	}
	for _, reason := range counters.Refusals {
		out.NNTP.Refused[reason.String()] = c.NNTP.Refused[reason]
	}
	for _, service := range loginguard.Services {
		n := c.Logins.Logins[service]
		out.Logins = append(out.Logins, Login{Service: service.String(), OK: n[loginguard.OK], Failed: n[loginguard.Failed], LockedOut: n[loginguard.LockedOut], Busy: n[loginguard.Busy]})
	}
	for _, web := range c.Web {
		out.Web = append(out.Web, WebConnections{Service: web.Service, Open: web.Open, Limit: web.Limit,
			Refused: WebRefused{Full: web.OverTotal, Address: web.OverAddress, AcceptFailed: web.AcceptFailed}})
	}
	for _, table := range c.SpamKeys {
		out.SpamFilter.Keys = append(out.SpamFilter.Keys, SpamKeys(table))
	}
	for i, step := range submission.Steps {
		out.ForwardFailed[string(step)] = c.ForwardFailed[i]
	}
	for i, state := range controlkeys.States {
		out.ControlChecks.Messages[state.Label()] = c.ControlChecks.States[i]
	}
	for _, failed := range c.Admission.Failed {
		out.Admission.Failed = append(out.Admission.Failed, FailedStore{Store: failed.Store, Error: failed.Err.Error()})
	}
	for _, metabuf := range c.Metabufs {
		out.Metabufs = append(out.Metabufs, MetabufBytes{Name: metabuf.Name, SizeBytes: metabuf.Size, WrittenBytes: metabuf.Written})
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
	for _, peer := range c.LegacyPeers {
		out.LegacyPeers = append(out.LegacyPeers, LegacyPeer{Name: peer.Name, From: append([]string{}, peer.From...), Outbound: peer.Outbound})
	}
	for _, peer := range c.Peers {
		outbound := OutboundCounters{
			Name: peer.Name, Accepted: peer.Accepted, Refused: peer.Refused, Deferred: peer.Deferred,
			NotQueued: peer.NotQueued, Aborted: peer.Aborted,
			Failures: map[string]int64{}, Dropped: map[string]int64{},
			Connections: peer.Connections,
			RoundTrips:  commandLatencies(peer.RoundTrips),
		}
		for _, step := range counters.DeliverySteps {
			outbound.Failures[step.String()] = peer.Failures[step]
		}
		for _, reason := range counters.DropReasons {
			outbound.Dropped[reason.String()] = peer.Dropped[reason]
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

func webReaderOf(c counters.WebReaderSnapshot) WebReader {
	out := WebReader{
		Running: c.Running, OverLimit: WebLimits{User: c.OverUser, Site: c.OverSite},
		Sessions: c.Sessions, Databases: c.Databases, Calls: []WebCall{},
	}
	for _, call := range c.Calls {
		requests := WebRequests{
			OK: call.Requests[counters.WebOK], Refused: call.Requests[counters.WebRefused],
			Failed: call.Requests[counters.WebFailed], Aborted: call.Requests[counters.WebAborted],
		}
		out.Requests.OK += requests.OK
		out.Requests.Refused += requests.Refused
		out.Requests.Failed += requests.Failed
		out.Requests.Aborted += requests.Aborted
		out.Calls = append(out.Calls, WebCall{Call: call.Name, Requests: requests, Duration: latencyOf(call.Duration)})
		if call.Name == readerapi.MenuCall {
			out.Menu = latencyOf(call.Duration)
		}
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
	percentiles := func(name string, l Latency) { out.WriteString(l.text(name)) }
	fmt.Fprintf(&out, "uptime: %s\n", time.Duration(c.UptimeSeconds)*time.Second)
	fmt.Fprintf(&out, "admission: %s\n", c.Admission.text())
	if c.StorageFree != nil {
		fmt.Fprintf(&out, "storage free bytes: %d\n", *c.StorageFree)
	} else {
		fmt.Fprintf(&out, "storage free bytes: unknown (%s)\n", oneLine(c.StorageFreeError))
	}
	fmt.Fprintf(&out, "storage minimum free bytes: %d\n", c.StorageMinFree)
	ends := "unknown"
	if c.CertificateEnds != nil {
		ends = c.CertificateEnds.Format(time.RFC3339)
	}
	fmt.Fprintf(&out, "certificate ends: %s\n", ends)
	failing := "no"
	if c.Expiries.Failing {
		failing = "yes"
	}
	fmt.Fprintf(&out, "expiry runs ok: %d\nexpiry runs failed: %d\nexpiry failing: %s\n", c.Expiries.OK, c.Expiries.Failed, failing)
	fmt.Fprintf(&out, "articles accepted: %d\narticles accepted bytes: %d\narticles refused: %d\narticles rejected: %d\narticles deferred: %d\narticles junk: %d\narticles spam: %d\narticles spam reported: %d\nspam filter failures: %d\n",
		c.Articles.Accepted, c.Articles.AcceptedBytes, c.Articles.Refused, c.Articles.Rejected, c.Articles.Deferred, c.Articles.Junk, c.Articles.Spam, c.Articles.SpamReported, c.Articles.SpamFilterFailures)
	percentiles("spam filter", c.SpamFilter.Check)
	for _, table := range c.SpamFilter.Keys {
		fmt.Fprintf(&out, "spam filter keys %s: %d\nspam filter keys dropped %s: %d\n", table.Check, table.Keys, table.Check, table.Dropped)
	}
	fmt.Fprintf(&out, "offers deferred in transfer: %d\noffers deferred admission stopped: %d\noffers deferred store error: %d\n",
		c.Offers.InTransfer, c.Offers.AdmissionStopped, c.Offers.StoreError)
	for _, command := range c.Transit.each() {
		percentiles("transit "+command.command+" reply", command.latency)
	}
	percentiles("reader post", c.ReaderPosts)
	fmt.Fprintf(&out, "reader posts over limit: %d\nreader moderated posts over limit: %d\n", c.OverLimit.Posts, c.OverLimit.Moderated)
	fmt.Fprintf(&out, "reader posts forwarded: %d\n", c.Forwarded)
	for _, step := range submission.Steps {
		fmt.Fprintf(&out, "reader posts forward failed %s: %d\n", step, c.ForwardFailed[string(step)])
	}
	percentiles("moderator mail", c.Mail)
	if c.ControlChecks.Ready {
		out.WriteString("control message check: ready\n")
	} else {
		fmt.Fprintf(&out, "control message check: not ready; reason: %s\n", oneLine(c.ControlChecks.Reason))
	}
	for _, state := range controlkeys.States {
		fmt.Fprintf(&out, "control messages %s: %d\n", state, c.ControlChecks.Messages[state.Label()])
	}
	fmt.Fprintf(&out, "genuine control messages applied: %d\ngenuine control messages older than the last one applied: %d\n",
		c.ControlChecks.Applied, c.ControlChecks.Older)
	if c.Proposals != nil {
		fmt.Fprintf(&out, "group proposals: %d\n", *c.Proposals)
	} else {
		fmt.Fprintf(&out, "group proposals: unknown (%s)\n", oneLine(c.ProposalsError))
	}
	if c.ControlsWaiting != nil {
		fmt.Fprintf(&out, "control messages waiting: %d\n", *c.ControlsWaiting)
	} else {
		fmt.Fprintf(&out, "control messages waiting: unknown (%s)\n", oneLine(c.ControlsWaitingError))
	}
	var commands ReaderCommand // All groups together. The JSON form has each.
	for _, command := range c.ReaderCommands {
		commands.OK, commands.Busy = commands.OK+command.OK, commands.Busy+command.Busy
		commands.Failed, commands.Aborted = commands.Failed+command.Failed, commands.Aborted+command.Aborted
	}
	fmt.Fprintf(&out, "reader commands ok: %d\nreader commands busy: %d\nreader commands failed: %d\nreader commands aborted: %d\n",
		commands.OK, commands.Busy, commands.Failed, commands.Aborted)
	for _, command := range c.ReaderCommands {
		if command.Time != nil {
			percentiles("reader command "+command.Command, *command.Time)
		}
	}
	for _, state := range counters.SessionStates {
		fmt.Fprintf(&out, "nntp sessions %s: %d\n", state, c.NNTP.Sessions[state.String()])
	}
	fmt.Fprintf(&out, "nntp sessions limit: %d\n", c.NNTP.Limit)
	refused := func(name, reason string, count int64) {
		fmt.Fprintf(&out, "%s connections refused %s: %d\n", name, strings.ReplaceAll(reason, "_", " "), count)
	}
	for _, reason := range counters.Refusals {
		refused("nntp", reason.String(), c.NNTP.Refused[reason.String()])
	}
	refused("nntp", counters.AcceptFailed, c.NNTP.Refused[counters.AcceptFailed])
	for _, web := range c.Web {
		fmt.Fprintf(&out, "web %s connections: %d\n", web.Service, web.Open)
		if web.Limit > 0 {
			fmt.Fprintf(&out, "web %s connections limit: %d\n", web.Service, web.Limit)
		}
		refused("web "+web.Service, "full", web.Refused.Full)
		refused("web "+web.Service, "address", web.Refused.Address)
		refused("web "+web.Service, counters.AcceptFailed, web.Refused.AcceptFailed)
	}
	for _, login := range c.Logins {
		name := strings.ReplaceAll(login.Service, "_", " ")
		fmt.Fprintf(&out, "logins %[1]s ok: %[2]d\nlogins %[1]s failed: %[3]d\nlogins %[1]s locked out: %[4]d\nlogins %[1]s busy: %[5]d\n", name, login.OK, login.Failed, login.LockedOut, login.Busy)
	}
	fmt.Fprintf(&out, "login addresses locked: %d\n", c.LoginsLocked)
	for _, app := range c.WebApps {
		fmt.Fprintf(&out, "web app %[1]s requests ok: %[2]d\nweb app %[1]s requests refused: %[3]d\nweb app %[1]s requests failed: %[4]d\nweb app %[1]s requests aborted: %[5]d\n",
			app.App, app.OK, app.Refused, app.Failed, app.Aborted)
	}
	web := c.WebReader
	fmt.Fprintf(&out, "web reader requests ok: %d\nweb reader requests refused: %d\nweb reader requests failed: %d\nweb reader requests aborted: %d\n",
		web.Requests.OK, web.Requests.Refused, web.Requests.Failed, web.Requests.Aborted)
	fmt.Fprintf(&out, "web reader requests running: %d\nweb reader requests over user limit: %d\nweb reader requests over site limit: %d\n",
		web.Running, web.OverLimit.User, web.OverLimit.Site)
	percentiles("web reader menu", web.Menu)
	fmt.Fprintf(&out, "web reader sessions active: %d\nweb reader databases open: %d\n", web.Sessions, web.Databases)
	fmt.Fprintf(&out, "filing batches: %d\nfiling batch items: %d\nfiling busy: %s\n",
		c.Filing.Batches, c.Filing.Items, duration(c.Filing.BusySeconds).Round(time.Millisecond))
	percentiles("filing batch", c.Filing.Batch)
	for _, spool := range c.Spools {
		fmt.Fprintf(&out, "spool %s syncs: %d\nspool %s sync time: %s\n", spool.Name, spool.Syncs, spool.Name, duration(spool.SyncSeconds).Round(time.Millisecond))
		percentiles("spool "+spool.Name+" sync", spool.Sync)
	}
	for _, metabuf := range c.Metabufs {
		fmt.Fprintf(&out, "metabuf %s size bytes: %d\nmetabuf %s written bytes: %d\n", metabuf.Name, metabuf.SizeBytes, metabuf.Name, metabuf.WrittenBytes)
	}
	fmt.Fprintf(&out, "sync rounds: %d\nsync round waiting: %d\nsync round overdue seconds: %d\n", c.SyncRounds, c.SyncWaiting, c.SyncOverdue)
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
	for _, peer := range c.LegacyPeers {
		if len(peer.From) > 0 {
			fmt.Fprintf(&out, "legacy peer %s inbound: from %s\n", peer.Name, strings.Join(peer.From, ", "))
		}
		if peer.Outbound != "" {
			fmt.Fprintf(&out, "legacy peer %s outbound: %s\n", peer.Name, peer.Outbound)
		}
	}
	for _, peer := range c.Inbound {
		fmt.Fprintf(&out, "inbound %s aborted: %d\n", peer.Name, peer.Aborted)
	}
	for _, peer := range c.Outbound {
		fmt.Fprintf(&out, "outbound %s accepted: %d\noutbound %s refused: %d\noutbound %s deferred: %d\n",
			peer.Name, peer.Accepted, peer.Name, peer.Refused, peer.Name, peer.Deferred)
		fmt.Fprintf(&out, "outbound %s not queued: %d\noutbound %s aborted: %d\n", peer.Name, peer.NotQueued, peer.Name, peer.Aborted)
		for _, step := range counters.DeliverySteps {
			fmt.Fprintf(&out, "outbound %s failures %s: %d\n", peer.Name, step, peer.Failures[step.String()])
		}
		for _, reason := range counters.DropReasons {
			fmt.Fprintf(&out, "outbound %s dropped %s: %d\n", peer.Name, reason, peer.Dropped[reason.String()])
		}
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
