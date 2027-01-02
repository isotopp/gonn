// Package counters counts articles, downstream replies and the requests of
// the web newsreader since the daemon started. Admission and outbound record
// into them on the per-article path, so recording there is atomic and does
// not allocate. WebReader counts sessions too, under a lock of its own.
package counters

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/process"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/submission"
)

// TransferDisposition is the decision made for an offered or posted article.
type TransferDisposition uint8

const (
	TransferWanted TransferDisposition = iota
	TransferRefused
	TransferDeferred
	TransferRejected
	TransferAccepted
	// TransferJunked is an article for unknown groups, which is kept in the group
	// junk and nowhere else. The peer gets the reply to an accepted one.
	TransferJunked
	// TransferSpam is an article that the spam filter dropped. The peer gets the
	// reply to an accepted one.
	TransferSpam
)

// DeliveryResult is a downstream's reply to an offered article.
type DeliveryResult uint8

const (
	DeliveryDeferred DeliveryResult = iota
	DeliveryAccepted
	DeliveryRefused
	DeliveryAborted
)

// Command is a transit command whose reply time is measured, inbound or
// outbound.
type Command uint8

const (
	CommandIHAVE Command = iota
	CommandCHECK
	CommandTAKETHIS
	commands
)

// Commands lists the measured commands in the order they are reported.
var Commands = [commands]Command{CommandIHAVE, CommandCHECK, CommandTAKETHIS}

// String is the command's label: ihave, check or takethis.
func (c Command) String() string {
	return [commands]string{"ihave", "check", "takethis"}[c]
}

// OfferDeferral is why an offer of a peer was put off.
type OfferDeferral uint8

const (
	// OfferInTransfer defers an offer while another transfer of the same
	// Message-ID is in progress. It is normal with several upstreams.
	OfferInTransfer OfferDeferral = iota
	// OfferAdmissionStopped defers every offer while the admission state
	// is not running.
	OfferAdmissionStopped
	// OfferStoreError defers an offer whose history lookup failed.
	OfferStoreError
	offerDeferrals
)

// OfferDeferrals lists the reasons in the order they are reported.
var OfferDeferrals = [offerDeferrals]OfferDeferral{OfferInTransfer, OfferAdmissionStopped, OfferStoreError}

// String is the reason's label: in_transfer, admission_stopped or
// store_error.
func (d OfferDeferral) String() string {
	return [offerDeferrals]string{"in_transfer", "admission_stopped", "store_error"}[d]
}

// Inbound counts articles by the decision made for them since the daemon
// started, whether they came from a feed or a reader post, and times the
// replies to transit commands and to reader posts.
type Inbound struct {
	accepted, rejected, deferred atomic.Int64
	acceptedBytes                atomic.Int64
	// junked counts the articles filed in the group junk. accepted does not
	// include them.
	junked atomic.Int64
	// spam counts the articles that the spam filter dropped, and spamErrors
	// those that it failed on, which went past it.
	spam, spamErrors atomic.Int64
	// spamChecks times the work of the spam filter on each article.
	spamChecks latency.Histogram
	// refused counts offers declined because the article is already known
	// or no article may have the Message-ID, and transfers refused because their Path already names the site.
	refused atomic.Int64
	// offersDeferred counts the offers of peers that were put off. They are
	// no decisions about an article, so deferred does not include them.
	offersDeferred [offerDeferrals]atomic.Int64
	replies        [commands]latency.Histogram
	posts          latency.Histogram
	mails          latency.Histogram
	// postsOverLimit counts reader posts refused by a post limit.
	postsOverLimit [postlimit.Kinds]atomic.Int64
	// forwarded counts reader posts mailed to a moderator, forwardFailed
	// those that could not be, by submission.Steps.
	forwarded     atomic.Int64
	forwardFailed [len(submission.Steps)]atomic.Int64
	// controlChecks counts the checked group control messages, by
	// controlkeys.States.
	controlChecks [len(controlkeys.States)]atomic.Int64
	// controlsApplied counts the genuine ones that took effect, and
	// controlsOlder those that came after a newer one.
	controlsApplied, controlsOlder atomic.Int64
	// expiries and expiriesFailed count the daily expiry runs that ended well and that did
	// not. expiryFailed is when the last one failed, in Unix seconds, or 0 if a run has
	// ended well since.
	expiries, expiriesFailed, expiryFailed atomic.Int64
}

// Expired counts a daily expiry run that ended at now, and err is what went wrong in it.
func (c *Inbound) Expired(now time.Time, err error) {
	if err == nil {
		c.expiries.Add(1)
		return
	}
	c.expiryFailed.Store(now.Unix())
	c.expiriesFailed.Add(1)
}

// ExpiryWorked is for every expiry run that ended well, also one that somebody asked for.
// It has removed what a failed one left.
func (c *Inbound) ExpiryWorked() { c.expiryFailed.Store(0) }

// ControlApplied counts a genuine group control message that took effect.
func (c *Inbound) ControlApplied() {
	c.controlsApplied.Add(1)
}

// ControlOlder counts a genuine group control message that was not applied,
// because it is not newer than the last one.
func (c *Inbound) ControlOlder() {
	c.controlsOlder.Add(1)
}

// ControlChecked counts a group control message whose signature was checked,
// by the state found.
func (c *Inbound) ControlChecked(state controlkeys.State) {
	if i := slices.Index(controlkeys.States[:], state); i >= 0 {
		c.controlChecks[i].Add(1)
	}
}

// OfferDeferred counts an offer of a peer that was put off for reason.
func (c *Inbound) OfferDeferred(reason OfferDeferral) {
	c.offersDeferred[reason].Add(1)
}

// PostOverLimit counts a reader post refused because its account reached
// the limit kind.
func (c *Inbound) PostOverLimit(kind postlimit.Kind) {
	c.postsOverLimit[kind].Add(1)
}

// Forwarded counts a reader post the mail server took for a moderator.
func (c *Inbound) Forwarded() {
	c.forwarded.Add(1)
}

// ForwardFailed counts a reader post that did not go to the moderator, by
// the step that failed.
func (c *Inbound) ForwardFailed(step submission.Step) {
	if i := slices.Index(submission.Steps[:], step); i >= 0 {
		c.forwardFailed[i].Add(1)
	}
}

// SpamError counts an article that the spam filter failed on.
func (c *Inbound) SpamError() {
	c.spamErrors.Add(1)
}

// SpamChecked records the time that the spam filter took for an article.
func (c *Inbound) SpamChecked(took time.Duration) {
	c.spamChecks.Observe(took)
}

// Reply records the time from the end of a transit command, its article
// included, to its reply being written.
func (c *Inbound) Reply(command Command, took time.Duration) {
	c.replies[command].Observe(took)
}

// Post records the time from the end of a reader post's article to its
// reply being written.
func (c *Inbound) Post(took time.Duration) {
	c.posts.Observe(took)
}

// Mail records how long the mail server took for a post to a moderator, also if it
// failed.
func (c *Inbound) Mail(took time.Duration) {
	c.mails.Observe(took)
}

// Record counts one decision. size is the article size, counted for
// accepted articles only.
func (c *Inbound) Record(disposition TransferDisposition, size int) {
	switch disposition {
	case TransferAccepted:
		c.accepted.Add(1)
		c.acceptedBytes.Add(int64(size))
	case TransferJunked:
		c.junked.Add(1)
	case TransferSpam:
		c.spam.Add(1)
	case TransferRefused:
		c.refused.Add(1)
	case TransferRejected:
		c.rejected.Add(1)
	case TransferDeferred:
		c.deferred.Add(1)
	}
}

// Metabuf is what articles in the active buffers of a metabuf can fill, and the bytes
// that were written to it since the start.
type Metabuf struct {
	Name          string
	Size, Written int64
}

// Snapshot reads the inbound counters. The caller fills in the start time,
// the filing statistics, the spools, the metabufs and the peers.
func (c *Inbound) Snapshot() Snapshot {
	s := Snapshot{
		Accepted: c.accepted.Load(), Refused: c.refused.Load(), Rejected: c.rejected.Load(),
		Deferred: c.deferred.Load(), AcceptedBytes: c.acceptedBytes.Load(), Junked: c.junked.Load(),
		Spam: c.spam.Load(), SpamErrors: c.spamErrors.Load(), SpamChecks: c.spamChecks.Snapshot(),
		ReaderPosts: c.posts.Snapshot(), Mails: c.mails.Snapshot(), Forwarded: c.forwarded.Load(),
	}
	s.Expiries.OK, s.Expiries.Failed = c.expiries.Load(), c.expiriesFailed.Load()
	if at := c.expiryFailed.Load(); at != 0 {
		s.Expiries.LastFailed = time.Unix(at, 0)
	}
	for _, command := range Commands {
		s.Replies[command] = c.replies[command].Snapshot()
	}
	for _, reason := range OfferDeferrals {
		s.OffersDeferred[reason] = c.offersDeferred[reason].Load()
	}
	for i := range s.ForwardFailed {
		s.ForwardFailed[i] = c.forwardFailed[i].Load()
	}
	s.ControlChecks.Applied, s.ControlChecks.Older = c.controlsApplied.Load(), c.controlsOlder.Load()
	for i := range s.ControlChecks.States {
		s.ControlChecks.States[i] = c.controlChecks[i].Load()
	}
	for kind := range postlimit.Kinds {
		s.PostsOverLimit[kind] = c.postsOverLimit[kind].Load()
	}
	return s
}

// Delivery counts one downstream's replies since the daemon started, and
// times its round trips.
type Delivery struct {
	accepted, refused, deferred atomic.Int64
	// notQueued counts the accepted articles the peer's subscription
	// matched that its queue did not take.
	notQueued atomic.Int64
	// aborted counts the offers that the peer accepted, and that this side ended since the
	// article had gone meanwhile.
	aborted    atomic.Int64
	roundTrips [commands]latency.Histogram
	// connections is how many connections are open now.
	connections atomic.Int64
	failures    [deliverySteps]atomic.Int64
	dropped     [dropReasons]atomic.Int64
	last        lastFailure
}

// SetConnections records the number of connections open to the downstream.
func (c *Delivery) SetConnections(n int) {
	c.connections.Store(int64(n))
}

// Connections is the number last recorded with SetConnections.
func (c *Delivery) Connections() int {
	return int(c.connections.Load())
}

// NotQueued counts one accepted article that the peer's queue did not
// take: the queue could not be opened, had failed, or the append failed.
func (c *Delivery) NotQueued() {
	c.notQueued.Add(1)
}

// RoundTrip records the time from sending a command to the downstream's
// reply to it. For IHAVE that is the whole offer, the article included.
func (c *Delivery) RoundTrip(command Command, took time.Duration) {
	c.roundTrips[command].Observe(took)
}

// Record counts one reply, or an offer that this side ended without one.
func (c *Delivery) Record(result DeliveryResult) {
	switch result {
	case DeliveryAccepted:
		c.accepted.Add(1)
	case DeliveryRefused:
		c.refused.Add(1)
	case DeliveryDeferred:
		c.deferred.Add(1)
	case DeliveryAborted:
		c.aborted.Add(1)
	}
}

// Peer reads the counters as the named peer's snapshot. The caller fills in
// the waiting deliveries.
func (c *Delivery) Peer(name string) Peer {
	p := Peer{Name: name, Accepted: c.accepted.Load(), Refused: c.refused.Load(), Deferred: c.deferred.Load(), NotQueued: c.notQueued.Load(), Aborted: c.aborted.Load(),
		Connections: c.Connections()}
	for _, command := range Commands {
		p.RoundTrips[command] = c.roundTrips[command].Snapshot()
	}
	for i := range c.failures {
		p.Failures[i] = c.failures[i].Load()
	}
	for i := range c.dropped {
		p.Dropped[i] = c.dropped[i].Load()
	}
	return p
}

// Outbound holds the delivery counters of every downstream.
type Outbound struct {
	mu    sync.Mutex
	peers map[string]*Delivery
}

// ForPeer returns the named peer's counters, creating them on first use.
func (c *Outbound) ForPeer(name string) *Delivery {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == nil {
		c.peers = make(map[string]*Delivery)
	}
	counters := c.peers[name]
	if counters == nil {
		counters = &Delivery{}
		c.peers[name] = counters
	}
	return counters
}

// Snapshot is one reading of the counters, for both renderings.
type Snapshot struct {
	Started                               time.Time
	Accepted, Refused, Rejected, Deferred int64
	AcceptedBytes                         int64
	// Junked counts the articles for unknown groups that are in the group junk.
	Junked int64
	// Spam counts the articles that the spam filter dropped, and SpamErrors
	// those that it failed on, which went past it.
	Spam, SpamErrors int64
	// SpamChecks times the work of the spam filter on each article, those of peers
	// and the posts of readers.
	SpamChecks latency.Snapshot
	SpamCounts SpamCounts
	// SpamKeys says how full the tables of the spam filter are.
	SpamKeys []SpamKeys
	// OffersDeferred counts the offers of peers that were put off, indexed
	// by OfferDeferral.
	OffersDeferred [offerDeferrals]int64
	// Replies holds the inbound reply times, indexed by Command.
	Replies [commands]latency.Snapshot
	// ReaderPosts times the replies to reader posts, from the end of the
	// article, the sync round a 240 waits for included. Posts that went to
	// the mail server are not in it.
	ReaderPosts latency.Snapshot
	// Mails times the mails to moderators, those that failed included.
	Mails latency.Snapshot
	// ControlsWaiting is how many control messages wait for the operator.
	ControlsWaiting    int
	ControlsWaitingErr error
	// Inbound are the peers that feed this site.
	Inbound []InboundPeer
	// WebApps counts the requests of the apps, by WebApp and WebResult.
	WebApps [webApps][webResults]int64
	// PostsOverLimit counts the reader posts refused by each post limit,
	// indexed by postlimit.Kind.
	PostsOverLimit [postlimit.Kinds]int64
	// Forwarded counts the reader posts mailed to a moderator, and
	// ForwardFailed those that could not be, indexed as submission.Steps.
	Forwarded     int64
	ForwardFailed [len(submission.Steps)]int64
	// ControlChecks says whether the signatures of group control messages can
	// be checked, and counts the messages checked.
	ControlChecks ControlChecks
	// Proposals is the number of unknown groups that gonn proposes, unless
	// ProposalsErr is set.
	Proposals    int
	ProposalsErr error
	// MinFree is disk.min-free in bytes, or 0 if it is off, and CertificateEnds when the
	// first certificate of the chain in use ends, if there is one.
	MinFree         int64
	CertificateEnds time.Time
	// Expiries counts the daily expiry runs.
	Expiries Expiries
	Filings  articles.FilingStats
	Spools   []Spool
	// Metabufs are in the order of the configuration.
	Metabufs []Metabuf
	Peers    []Peer
	// LegacyPeers are the peers whose feeds run without TLS and login.
	LegacyPeers []LegacyPeer
	// SyncRounds counts the finished sync rounds, and SyncRoundDurations
	// times each whole round. SyncRoundWaiting is the number of reader
	// posts waiting for a round that has not started yet. SyncRoundOverdue is
	// for how long one has been running or due, and 0 between rounds.
	SyncRounds         int64
	SyncRoundOverdue   time.Duration
	SyncRoundDurations latency.Snapshot
	SyncRoundWaiting   int
	// Databases holds the syncs of the article store, then of the metadata
	// database, then of each open peer queue by peer.
	Databases []Database
	// NNTP and Web are the open connections, and those that were turned away.
	NNTP NNTPConnections
	Web  []WebConnections
	// Logins are those of all services.
	Logins loginguard.Stats
	// Process is what gonn takes of the system.
	Process process.Stats
	// WebReader counts the requests of the web newsreader.
	WebReader WebReaderSnapshot
	// ArticleStore is the size of the article store and what it wrote.
	ArticleStore articles.DiskStats
	// StorageFree is how many bytes gonn may still write on the filesystem of the
	// storage directory, unless StorageFreeErr is set.
	StorageFree    uint64
	StorageFreeErr error
	// Admission is the admission state, with the stores that failed.
	Admission admissionstate.Snapshot
}

// Expiries counts the daily expiry runs since the start, not those that somebody asked
// for. LastFailed is when the last one failed, and zero if none did or if any run, also one
// that somebody asked for, has ended well since.
type Expiries struct {
	OK, Failed int64
	LastFailed time.Time
}

// SpamCounts counts what the spam filter found.
type SpamCounts struct {
	// Reported counts the articles of peers with a hit that were not dropped.
	Reported int64
	// Checks and Peers have the hits by check and by peer. An article counts once
	// for each check that hit it. Posts of readers are in Checks only.
	Checks, Peers []SpamHits
	Rules         []SpamRuleHits
}

// SpamHits are the hits of a check, or on the articles of a peer.
type SpamHits struct {
	Name              string
	Reported, Dropped int64
}

// SpamRuleHits are the hits of a rule of the operator.
type SpamRuleHits struct {
	Name string
	Hits int64
	// Kept says that the history of metrics has the rule, which has only the first of
	// spamfilter.Filter.TopRules.
	Kept bool
}

// SpamKeys says how many keys a check of the spam filter counts now, and how many
// lost their place in its table since the start.
type SpamKeys struct {
	Check         string
	Keys, Dropped int64
}

// ControlChecks is the state of the check of group control messages.
type ControlChecks struct {
	// Ready reports whether a message can be found genuine. If not, Reason says
	// why.
	Ready  bool
	Reason string
	// States counts the checked messages by what was found, indexed as
	// controlkeys.States.
	States [len(controlkeys.States)]int64
	// Applied counts the genuine messages that took effect, and Older those
	// that did not, because they are not newer than the last one applied.
	Applied, Older int64
}

// Database is one database's sync statistics: Database is "articles",
// "metadata" or "queue", and Peer names a queue's peer.
type Database struct {
	Database  string
	Peer      string
	Syncs     int64
	Durations latency.Snapshot
}

// Spool is one cycbuff's sync statistics.
type Spool struct {
	Name  string
	Syncs spool.SyncStats
}

// LegacyPeer is a peer known by its address. From is where it connects from,
// empty if it may not feed this site, and Outbound the address it is fed at,
// empty if it is not.
type LegacyPeer struct {
	Name     string
	From     []string
	Outbound string
}

// Peer is one downstream's reply counts, waiting deliveries and open
// connections.
type Peer struct {
	Name                        string
	Accepted, Refused, Deferred int64
	// NotQueued counts the accepted articles for the peer that its queue
	// did not take.
	NotQueued int64
	// Aborted counts the offers that the peer accepted, and that this side ended with the
	// connection, since the article had gone meanwhile.
	Aborted    int64
	Waiting    int64
	WaitingErr error
	// Connections is the number of connections open now.
	Connections int
	// RoundTrips holds the round-trip times, indexed by Command.
	RoundTrips [commands]latency.Snapshot
	// Failures counts the connections that failed, indexed by DeliveryStep, and Dropped the
	// articles that left the queue without a delivery, by DropReason.
	Failures [deliverySteps]int64
	Dropped  [dropReasons]int64
}
