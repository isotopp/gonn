package admission

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/junklist"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamstats"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// Delivery is what admission needs from outbound delivery:
// *outbound.Service implements it.
type Delivery interface {
	// Enqueue queues an accepted article, whose body is at token, for the
	// peers that want it.
	Enqueue(source string, parsed article.Parsed, token spool.Token, at time.Time)
	// ExpireQueues prunes every peer's queue, for the daily expiry run.
	ExpireQueues(now time.Time) (int, error)
}

// ArticleStore is what admission needs from the article store.
type ArticleStore interface {
	// Record files an article or a history-only entry. The store runs apply
	// in the same commit, for the withdrawals the article carries and its
	// ownership.
	Record(ctx context.Context, article articles.Article, apply func(articles.Filing) error) error
	// Remember adds a history entry without a body.
	Remember(ctx context.Context, entry articles.History) error
	KnownForOffer(ctx context.Context, id string, now time.Time) (bool, error)
	Token(ctx context.Context, messageID string) (spool.Token, error)
	IndexedArticle(ctx context.Context, messageID string) (articles.IndexedArticle, error)
	OwnedPostKey(ctx context.Context, id, accountID string, now time.Time) ([32]byte, bool, error)
	// PruneHistory forgets the weeks of history that are older than cutoff,
	// and returns how many.
	PruneHistory(ctx context.Context, cutoff time.Time) (weeks int, err error)
	PruneOwnedPosts(ctx context.Context, now time.Time) (int64, error)
	// State says whether the store takes articles, and why not.
	State() (articles.State, error)
}

// Options are what New needs to build a Service.
type Options struct {
	// Site is the site directory; the group file is relative to it.
	Site    string
	History ArticleStore
	// Controls keeps the pending control messages, the group creations and
	// the applied checkgroups.
	Controls *metadata.Store
	Storage  *storage.Manager
	Delivery Delivery
	// Articles and Groups are the first published settings and the
	// carried catalogue, as read from the site.
	Articles site.ArticleSettings
	Groups   groups.Catalogue
	// MaxPendingControls is the number of group control messages pending
	// review beyond which new ones are not listed. Zero selects
	// site.DefaultMaxPendingControls.
	MaxPendingControls int
	// Checkgroups bounds the body of a checkgroups that is listed; a zero
	// field selects its default.
	Checkgroups checkgroups.Limits
	// MaxPendingCheckgroupsBytes bounds the stored group lists of all
	// pending checkgroups together. Zero selects
	// metadata.DefaultMaxPendingCheckgroupsBytes.
	MaxPendingCheckgroupsBytes int64
	// Now, if set, replaces the service's clock, so tests can set it. It
	// orders pending control messages and spaces the warnings of a full
	// list.
	Now func() time.Time
	// State is the site's admission state, which offers, posts and
	// expiry consult and filing commits update. New makes one when it is
	// nil.
	State *admissionstate.Tracker
	// GroupsChanged, if set, is called after a genuine control message has
	// changed the catalogue. Whoever keeps a copy then reads it again. It runs
	// under the groups lock, so it must neither wait nor call the Service. The
	// commands do not call it: their callers know of the change.
	GroupsChanged func()
	// Unknown counts the articles that name no carried group. Nil counts
	// nothing.
	Unknown *unknowngroups.Table
	// Spam checks the articles of peers. Nil checks nothing.
	Spam SpamFilter
	// SpamHits gets what Spam found. Nil keeps nothing.
	SpamHits *spamhits.List
	// SpamStats counts what Spam found. Nil counts nothing.
	SpamStats *spamstats.Stats
	// Journal gets what the Service changes by itself. Nil enters nothing.
	Journal *journal.Writer
}

// Service files articles: it checks offers against history, stores
// accepted articles and records them, queues them for delivery, remembers
// group control messages for review, and runs the daily expiry.
type Service struct {
	site     string
	history  ArticleStore
	controls *metadata.Store
	storage  *storage.Manager
	delivery Delivery
	inbound  counters.Inbound
	state    *admissionstate.Tracker

	mu      sync.Mutex
	pending map[string]struct{}
	// unapprovedLogged is when an unapproved article from each peer was
	// last logged at INFO; mu guards it.
	unapprovedLogged map[string]time.Time

	// These bound the warnings that strangers can cause: an article that the
	// junk buffer did not take, a full list of pending controls, and its full size
	// cap for checkgroups.
	junkWarned, fullWarned, sizeWarned everyMinute
	// spamWarned does the same for a spam filter that fails, and copyWarned for a
	// dropped article of which no copy is kept.
	spamWarned, copyWarned everyMinute
	// spam is Options.Spam, spamHits Options.SpamHits and spamStats
	// Options.SpamStats. The last two have a lock of their own.
	spam      SpamFilter
	spamHits  *spamhits.List
	spamStats *spamstats.Stats

	// unknown is Options.Unknown, which has a lock of its own. unknownFailed
	// says that the last SaveUnknownGroups failed.
	unknown       *unknowngroups.Table
	unknownFailed atomic.Bool

	journal *journal.Writer

	// groupsChanged is Options.GroupsChanged.
	groupsChanged func()

	// groupsMu guards the catalogue, and is held while the group file or a
	// pending control message is written and through a groups reload.
	groupsMu sync.Mutex
	groups   groups.Catalogue
	// carried is a copy of groups for what must not wait for groupsMu: the statistics
	// and the pages of the web admin interface.
	carried atomic.Pointer[groups.Catalogue]
	// yieldRules are those for groups, and new with each change of them. yieldsRenewed is
	// whether the review list has the order that they give.
	yieldRules    *yieldRules
	yieldsRenewed bool
	// renewMu is held while the review list gets that order. Whoever needs groupsMu
	// too takes renewMu first.
	renewMu sync.Mutex
	// maxPending limits the pending control messages, checkgroupsLimits
	// the body of a checkgroups listed, and maxCheckgroupsBytes the group
	// lists of all pending checkgroups.
	maxPending          int
	checkgroupsLimits   checkgroups.Limits
	maxCheckgroupsBytes int64

	// settingsMu guards the settings that the daemon publishes.
	settingsMu sync.Mutex
	articles   site.ArticleSettings
	// junkList is what PublishJunkList got, also guarded by settingsMu.
	junkList junklist.List
	// controlChecks is how group control messages are checked, also guarded by
	// settingsMu.
	controlChecks ControlChecks
	// expiryChanged wakes the expiry scheduler when PublishArticles
	// changes the time of the daily run.
	expiryChanged chan struct{}

	now func() time.Time
}

// Now is the service's clock, the one arrival times are taken from.
func (a *Service) Now() time.Time {
	return a.now()
}

// New builds a Service that files articles into the article store and the
// storage the daemon has opened. The daemon closes them.
func New(options Options) *Service {
	state := options.State
	if state == nil {
		state = admissionstate.New(nil)
		state.FollowArticles(func() error {
			_, err := options.History.State()
			return err
		})
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	maxPending := options.MaxPendingControls
	if maxPending <= 0 {
		maxPending = site.DefaultMaxPendingControls
	}
	maxCheckgroupsBytes := options.MaxPendingCheckgroupsBytes
	if maxCheckgroupsBytes <= 0 {
		maxCheckgroupsBytes = metadata.DefaultMaxPendingCheckgroupsBytes
	}
	if options.Unknown != nil {
		// The group file may have been changed while the daemon was stopped.
		options.Unknown.Remove(groupNames(options.Groups)...)
	}
	service := &Service{
		site: options.Site, history: options.History, controls: options.Controls, storage: options.Storage, delivery: options.Delivery, state: state,
		pending: make(map[string]struct{}), groupsChanged: options.GroupsChanged, journal: options.Journal,
		unknown:  options.Unknown,
		spam:     options.Spam,
		spamHits: options.SpamHits, spamStats: options.SpamStats,
		articles: options.Articles, maxPending: maxPending,
		checkgroupsLimits: options.Checkgroups, maxCheckgroupsBytes: maxCheckgroupsBytes,
		controlChecks: ControlChecks{Err: errNoControlChecker},
		expiryChanged: make(chan struct{}, 1),
		now:           now,
	}
	service.useGroups(options.Groups)
	return service
}

// PublishArticles replaces the article settings admission files under
// and expires by. The daemon calls it whenever its configuration changes.
func (a *Service) PublishArticles(settings site.ArticleSettings) {
	a.settingsMu.Lock()
	expiryChanged := a.articles.ExpireAt != settings.ExpireAt
	a.articles = settings
	a.settingsMu.Unlock()
	if expiryChanged {
		select {
		case a.expiryChanged <- struct{}{}:
		default:
		}
	}
}

// Counters returns the inbound transfer counters, the admission state, and
// whether group control messages can be checked.
func (a *Service) Counters() counters.Snapshot {
	snapshot := a.inbound.Snapshot()
	snapshot.Admission = a.state.Snapshot()
	a.currentControlChecks().describe(&snapshot.ControlChecks)
	return snapshot
}

// RecordReply times a transit reply from the end of its command, article
// included, to the reply being written.
func (a *Service) RecordReply(command counters.Command, since time.Time) {
	a.inbound.Reply(command, time.Since(since))
}

// RecordPost times a reader post's reply from the end of its article to
// the reply being written.
func (a *Service) RecordPost(since time.Time) {
	a.inbound.Post(time.Since(since))
}

// RecordMail records how long the mail server took for a post to a moderator, also if it
// failed.
func (a *Service) RecordMail(took time.Duration) {
	a.inbound.Mail(took)
}

// RecordPostOverLimit counts a reader post refused because its account
// reached the limit kind.
func (a *Service) RecordPostOverLimit(kind postlimit.Kind) {
	a.inbound.PostOverLimit(kind)
}

// RecordForwarded counts a reader post mailed to a moderator, and enters what the
// spam filter found in it into the list of hits.
func (a *Service) RecordForwarded(post CheckedPost) {
	a.inbound.Forwarded()
	a.recordHits(post.Proto.Parsed.MessageID, a.now(), spamhits.Source{Account: post.request.Account}, post.spam, spamhits.Forwarded)
}

// RecordForwardFailed counts a reader post that could not be mailed to the
// moderator, by the step that failed. It leaves no hits.
func (a *Service) RecordForwardFailed(step submission.Step) {
	a.inbound.ForwardFailed(step)
}

// unapprovedLogInterval is how often a peer's unapproved articles in
// moderated groups are logged at INFO.
const unapprovedLogInterval = time.Minute

// unapprovedLevel is the level at which the rejection of an unapproved
// article from peer is logged: INFO at most once per unapprovedLogInterval,
// so a peer that sends many does not fill the log, and DEBUG otherwise.
func (a *Service) unapprovedLevel(peer string, at time.Time) slog.Level {
	a.mu.Lock()
	defer a.mu.Unlock()
	if last, logged := a.unapprovedLogged[peer]; logged && at.Sub(last) < unapprovedLogInterval {
		return slog.LevelDebug
	}
	if a.unapprovedLogged == nil {
		a.unapprovedLogged = make(map[string]time.Time)
	}
	a.unapprovedLogged[peer] = at
	return slog.LevelInfo
}

// Offer is a peer's offer of an article. It checks history and prevents
// simultaneous transfers from filing the same ID, and counts a refusal or a
// deferral. The caller owns the reservation until it has finished the transfer.
func (a *Service) Offer(ctx context.Context, id string, reserve bool) (counters.TransferDisposition, func()) {
	disposition, release, _ := a.OfferTransfer(ctx, id, reserve)
	return disposition, release
}

// OfferTransfer is Offer that also reports whether a deferral is due to
// another transfer of the same ID being in progress, rather than an error.
// An ID that no article may have (RFC 5536 section 3.1.3) is refused. While
// the admission state stops admission, every other offer is deferred.
func (a *Service) OfferTransfer(ctx context.Context, id string, reserve bool) (counters.TransferDisposition, func(), bool) {
	disposition, release, reason := a.offer(ctx, id, reserve)
	switch disposition {
	case counters.TransferRefused:
		a.inbound.Record(counters.TransferRefused, 0)
	case counters.TransferDeferred:
		a.inbound.OfferDeferred(reason)
		return disposition, release, reason == counters.OfferInTransfer
	}
	return disposition, release, false
}

// offer is OfferTransfer without the counting, for the callers that count
// otherwise. The reason is that of a deferral, and has no meaning without one.
func (a *Service) offer(ctx context.Context, id string, reserve bool) (counters.TransferDisposition, func(), counters.OfferDeferral) {
	if !article.ValidMessageID(id) {
		return counters.TransferRefused, nil, 0
	}
	if !a.state.Admits() {
		return counters.TransferDeferred, nil, counters.OfferAdmissionStopped
	}
	a.mu.Lock()
	_, pending := a.pending[id]
	if reserve && !pending {
		a.pending[id] = struct{}{}
	}
	a.mu.Unlock()
	if pending {
		return counters.TransferDeferred, nil, counters.OfferInTransfer
	}

	var release func()
	if reserve {
		release = func() {
			a.mu.Lock()
			delete(a.pending, id)
			a.mu.Unlock()
		}
	}
	known, err := a.history.KnownForOffer(ctx, id, a.now())
	if err != nil || known {
		if release != nil {
			release()
		}
		if err != nil {
			return counters.TransferDeferred, nil, counters.OfferStoreError
		}
		return counters.TransferRefused, nil, 0
	}
	return counters.TransferWanted, release, 0
}

// State is what an article is filed under: the article settings, the
// carried catalogue, the junk list and the active storage.
type State struct {
	Articles site.ArticleSettings
	Groups   groups.Catalogue
	JunkList junklist.List
	Storage  storage.Snapshot
}

// State returns the published settings and catalogue, and the active
// storage. A reader post reads them under the reader core's post lock,
// together with the core's settings, so a change the daemon makes while it
// holds the post lock is seen whole.
func (a *Service) State() State {
	a.groupsMu.Lock()
	a.settingsMu.Lock()
	state := State{Articles: a.articles, Groups: a.groups, JunkList: a.junkList}
	a.settingsMu.Unlock()
	a.groupsMu.Unlock()
	state.Storage = a.storage.Active()
	return state
}

// Transfer is where a transferred article comes from: the peer's name and
// the Path identities it is expected to use, with the site's own Path
// identity, as the session reads them from the settings it files under.
type Transfer struct {
	Peer string
	// Identities are the peer's Path identities (peers.Peer.Identities);
	// there is at least one.
	Identities []string
	// PathIdentity is the site's own.
	PathIdentity string
	// SpamReportOnly has the spam filter only report the article (peers.Peer).
	SpamReportOnly bool
}

// errPathNamesSite refuses an article that has passed through this site.
var errPathNamesSite = errors.New("Path already names this site")

// maxDateAhead is how far after its arrival a transferred article may be
// dated (RFC 5537 section 3.6 step 2).
const maxDateAhead = 24 * time.Hour

// errDateInFuture rejects an article dated later than maxDateAhead allows.
var errDateInFuture = errors.New("article date is more than 24 hours in the future")

// File files an article a peer transferred, and counts the outcome. It
// refuses an article whose Path already names the site, rejects one dated
// more than maxDateAhead after its arrival or without approval for a
// moderated group (RFC 5537 section 3.7 step 5), drops what the spam filter
// says, and stores an accepted one with the site's identity and a Path diagnostic added (RFC 5537
// section 3.2.1).
//
// A final rejection enters history before File returns, so the caller must
// hold the Message-ID's reservation until then.
func (a *Service) File(ctx context.Context, transfer Transfer, id string, raw []byte) (counters.TransferDisposition, error) {
	arrived := a.now()
	decided := a.fileArticle(ctx, transfer, id, raw, arrived)
	a.remember(ctx, decided, id, arrived)
	a.inbound.Record(decided.disposition, len(raw))
	return decided.disposition, decided.err
}

// RejectTransfer is File for an article that nntpwire.ReadArticle refused
// with err, so that there is nothing to file. The caller holds the
// Message-ID's reservation, and answers with a rejection, which is counted.
func (a *Service) RejectTransfer(ctx context.Context, id string, err error) {
	decided := rejectedCopy(err)
	if large, ok := errors.AsType[*nntpwire.TooLargeError](err); ok {
		decided = oversized(id, large)
	}
	a.remember(ctx, decided, id, a.now())
	a.inbound.Record(decided.disposition, 0)
}

// RejectUnoffered is RejectTransfer for an article that came together with
// its offer, as with TAKETHIS, so that the caller holds no reservation. The
// article is rejected and counted as that alone, whatever the offer would
// have got. But only the holder of the Message-ID may decide on it, so
// history learns of the rejection only if the article was wanted.
func (a *Service) RejectUnoffered(ctx context.Context, id string, err error) {
	disposition, release, _ := a.offer(ctx, id, true)
	if disposition != counters.TransferWanted {
		a.inbound.Record(counters.TransferRejected, 0)
		return
	}
	defer release()
	a.RejectTransfer(ctx, id, err)
}

// decision is what admission decided about a transferred article. The
// functions below make every decision but a filing's own result. That is
// never final: the article is in history already, or may come again.
type decision struct {
	disposition counters.TransferDisposition
	err         error
	// final decisions against an article enter history, so that no peer
	// transfers it again.
	final bool
}

// refused is a final decision against an article that has been here before.
func refused(err error) decision {
	return decision{disposition: counters.TransferRefused, err: err, final: true}
}

// rejected is a final decision against an article, whoever sends it.
func rejected(err error) decision {
	return decision{disposition: counters.TransferRejected, err: err, final: true}
}

// rejectedCopy turns down what the peer sent without deciding on the
// article it offered, of which another copy or a later transfer may be good.
func rejectedCopy(err error) decision {
	return decision{disposition: counters.TransferRejected, err: err}
}

// deferred leaves the article for a later transfer.
func deferred(err error) decision {
	return decision{disposition: counters.TransferDeferred, err: err}
}

// unparsed decides on an article offered as id that article.Parse refused.
// Only an article with the offered Message-ID and a good Path has been
// decided on: each peer's copy has its own Path.
func unparsed(id string, err error) decision {
	var parse *article.ParseError
	if errors.As(err, &parse) && parse.Fault == article.FaultField && parse.MessageID == id {
		return rejected(err)
	}
	return rejectedCopy(err)
}

// oversized decides on an article offered as id that is over the size limit. As
// with unparsed, its header must show that it is the article offered: the size of
// another one says nothing about that.
func oversized(id string, err *nntpwire.TooLargeError) decision {
	parsed, parseErr := article.Parse(err.Header)
	switch {
	case parseErr != nil && !unparsed(id, parseErr).final, parseErr == nil && parsed.MessageID != id:
		return rejectedCopy(err)
	default:
		return rejected(err)
	}
}

// remember enters the Message-ID of an article finally decided against into
// history, without a body. The arrival is also the entry's posting time, by
// which expiry prunes: the article's own date may be missing or far off. A
// failed write does not change the decision.
func (a *Service) remember(ctx context.Context, decided decision, id string, arrived time.Time) {
	if !decided.final {
		return
	}
	err := a.history.Remember(ctx, articles.History{MessageID: id, PostedAt: arrived, ArrivedAt: arrived})
	if err != nil && !errors.Is(err, articles.ErrKnown) {
		slog.Warn("rejected article not entered in history", "message-id", id, "error", err)
	}
}

func (a *Service) fileArticle(ctx context.Context, transfer Transfer, id string, raw []byte, arrived time.Time) decision {
	parsed, err := article.Parse(raw)
	if err != nil {
		return unparsed(id, err)
	}
	if parsed.MessageID != id {
		return rejectedCopy(errors.New("article Message-ID differs from offer"))
	}
	if parsed.PathNames([]string{transfer.PathIdentity}) {
		slog.Debug("article refused: Path names this site", "message-id", id, "peer", transfer.Peer)
		return refused(errPathNamesSite)
	}
	active := a.State()
	if err := validateArticle(active.Articles, len(raw), parsed.PostedAt, arrived); err != nil {
		return rejected(err)
	}
	// PostedAt is Injection-Date, or Date without it. Reader posts have
	// their own check at injection.
	if parsed.PostedAt.After(arrived.Add(maxDateAhead)) {
		slog.Debug("article rejected: date too far in the future", "message-id", id, "peer", transfer.Peer)
		return rejected(errDateInFuture)
	}

	carried, moderated, unmoderated := active.carried(parsed)
	// Control messages need approval too (RFC 5537 section 5).
	if moderated != "" && !parsed.Approved() {
		slog.Log(ctx, a.unapprovedLevel(transfer.Peer, arrived), "article rejected: no Approved header for moderated group",
			"group", moderated, "message-id", id, "peer", transfer.Peer)
		return rejected(fmt.Errorf("no Approved header for moderated group %s", moderated))
	}
	var found uncarried
	var unlisted []string // The unknown groups that count, if no group is carried.
	if len(carried) == 0 {
		found = a.checkUncarried(transfer, parsed, raw, active.Storage)
		if found.genuine == nil {
			if unlisted = a.unlisted(parsed, active); len(unlisted) == 0 {
				return rejected(errNoCarriedGroup)
			}
		}
	}

	spam := a.checkSpam(spamfilter.Article{
		Parsed: parsed, Raw: raw, Arrived: arrived,
		Moderated: moderated != "" && !unmoderated, ReportOnly: transfer.SpamReportOnly,
	})
	checked := found.genuine
	if spam.Drop {
		if len(carried) > 0 {
			checked = a.keepControl(parsed, raw)
		}
		if checked == nil {
			a.recordHits(id, arrived, spamhits.Source{Peer: transfer.Peer}, spam, spamhits.Dropped)
			return a.drop(ctx, transfer, parsed, raw, active)
		}
		spam = spam.Spared()
	}
	var decided decision
	if len(carried) == 0 && checked == nil {
		decided = a.fileUnknown(ctx, transfer, parsed, raw, active, unlisted, found.newgroup)
	} else {
		decided = a.fileCarried(ctx, transfer, parsed, raw, active, arrived, carried, checked)
	}
	a.spamSettled(id, spam, decided)
	if decided.settled() {
		result := spamhits.Rejected
		switch decided.disposition {
		case counters.TransferAccepted:
			result = spamhits.Accepted
		case counters.TransferJunked:
			result = spamhits.Junk
		}
		a.recordHits(id, arrived, spamhits.Source{Peer: transfer.Peer}, spam, result)
	}
	return decided
}

// carried returns the carried groups that an article names, the first moderated one
// of them, and whether one is not moderated.
func (s State) carried(parsed article.Parsed) (carried []string, moderated string, unmoderated bool) {
	for _, name := range parsed.Newsgroups {
		if group, found := s.Groups.Lookup(name); found {
			carried = append(carried, name)
			if !group.Moderated {
				unmoderated = true
			} else if moderated == "" {
				moderated = name
			}
		}
	}
	return carried, moderated, unmoderated
}

// fileCarried files an article that passed all checks in the carried groups that
// it names, or in the control group of its command. checked is the control message
// in it, if that was checked already.
func (a *Service) fileCarried(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte, active State, arrived time.Time,
	carried []string, checked *checkedControl) decision {
	filed, destination, found := place(active.Storage.Rules, parsed, carried)
	if !found {
		return deferred(errors.New("article storage has no matching rule"))
	}
	raw, parsed, err := article.RelayPath(raw, parsed, transfer.PathIdentity, transfer.Identities)
	if err != nil {
		return deferred(err)
	}

	incoming := Article{Source: transfer.Peer, Parsed: parsed, Raw: raw, Arrived: arrived, Filed: filed, Destination: destination,
		checked: checked}
	committed, err := a.Commit(ctx, active, incoming)
	a.Finish(ctx, incoming, committed)
	if errors.Is(err, spool.ErrRecordDoesNotFit) {
		if a.State().Storage.Fits(destination, len(raw)) {
			return rejectedCopy(err) // It may come again on a larger buffer's turn.
		}
		// Too large as well, for every peer's copy.
		return rejected(err)
	}
	// The only other rejection is ErrKnown: history has the ID already.
	return decision{disposition: committed.Result, err: err}
}

func validateArticle(cfg site.ArticleSettings, size int, posted, arrived time.Time) error {
	if size > cfg.MaxBytes {
		return nntpwire.ErrArticleTooLarge
	}
	if posted.Before(arrived.Add(-cfg.HistoryWindow)) {
		return errors.New("article is older than the posting cutoff")
	}
	return nil
}

// Article is an article admission files: the transfer's source peer, the
// article, when it arrived, the groups it is filed in, and its storage
// destination. A reader post also carries its ownership and the
// withdrawal it requests.
type Article struct {
	Source      string
	Parsed      article.Parsed
	Raw         []byte
	Arrived     time.Time
	Filed       []string
	Destination string
	ownership   *articles.PostOwnership
	withdrawal  *readerWithdrawal
	// checked is the control message in the article, if it was checked before
	// the article was filed.
	checked *checkedControl
	// own is the own group that the article is filed in (fileOwn), or empty.
	own string
}

// Committed is the outcome of Commit: the disposition, and the article's body,
// if it was retained.
type Committed struct {
	Result counters.TransferDisposition
	body   *articles.BodyMetadata
	// unstored is set if the buffer did not take the article.
	unstored bool
}

// Commit writes the spool body and metadata. The buffer gate is released
// before Finish queues the article for delivery and remembers a group
// control message.
func (a *Service) Commit(ctx context.Context, active State, incoming Article) (Committed, error) {
	parsed := incoming.Parsed
	id := parsed.MessageID
	entry := articles.Article{History: articles.History{MessageID: id, ArrivedAt: incoming.Arrived, PostedAt: parsed.PostedAt}}
	if incoming.Destination != "trash" {
		store := a.storage.Store
		if incoming.own == groups.Spam {
			store = a.storage.TryStore // The peer does not wait for a copy.
		}
		var protected spool.Token
		if incoming.withdrawal != nil && parsed.Headers.Get("Supersedes") != "" {
			var err error
			protected, err = a.history.Token(ctx, incoming.withdrawal.target)
			if err != nil && !errors.Is(err, spool.ErrUnavailable) {
				return Committed{Result: counters.TransferDeferred}, err
			}
		}
		token, release, err := store(ctx, active.Storage, incoming.Destination, incoming.Raw, protected)
		for errors.Is(err, storage.ErrStaleStorage) || errors.Is(err, storage.ErrMemberRetired) {
			// A sync made a member current after this filing took its
			// snapshot, or the member it chose was retired before it could
			// append. Either change is published by now, so file into the
			// published configuration instead.
			active.Storage = a.State().Storage
			token, release, err = store(ctx, active.Storage, incoming.Destination, incoming.Raw, protected)
		}
		if errors.Is(err, spool.ErrRecordDoesNotFit) {
			return Committed{Result: counters.TransferRejected, unstored: true}, err
		}
		if err != nil {
			return Committed{Result: counters.TransferDeferred, unstored: true}, err
		}
		defer release()
		entry.Body = &articles.BodyMetadata{Token: token, Newsgroups: parsed.Newsgroups, FiledGroups: incoming.Filed}
	}

	recorded := a.history.Record(ctx, entry, func(filing articles.Filing) error {
		if request := incoming.withdrawal; request != nil {
			// A target ID can be reused once its ownership expires. Check
			// the key again in the commit that makes the withdrawal.
			key, owned, err := filing.OwnedPostKey(request.target, incoming.ownership.AccountID, a.now())
			if err != nil {
				return err
			}
			if !owned || key != request.key {
				return errReaderWithdrawalNotOwned
			}
		}
		if incoming.ownership != nil {
			if err := filing.RecordOwner(entry.History, *incoming.ownership); err != nil {
				return err
			}
		}
		return applyWithdrawal(filing, active, parsed, incoming.own)
	})
	result, err := filingResult(recorded)
	return Committed{Result: result, body: entry.Body}, err
}

// Finish queues an accepted, retained article for delivery and remembers
// it when it is a group control message. That can take as long as a check of
// its signature, which peers that get the article do not wait for.
func (a *Service) Finish(ctx context.Context, incoming Article, committed Committed) {
	if committed.Result != counters.TransferAccepted {
		return
	}
	if committed.body != nil {
		// A withdrawal can commit at any time after this article, before or
		// after it is queued. Delivery rechecks availability before each
		// offer and each body, so a withdrawn article is dropped there.
		a.delivery.Enqueue(incoming.Source, incoming.Parsed, committed.body.Token, incoming.Arrived)
	}
	a.rememberGroupControl(ctx, incoming)
}

func filingResult(err error) (counters.TransferDisposition, error) {
	if errors.Is(err, articles.ErrKnown) || errors.Is(err, errReaderWithdrawalNotOwned) {
		return counters.TransferRejected, err
	}
	if err != nil {
		return counters.TransferDeferred, err
	}
	return counters.TransferAccepted, nil
}
