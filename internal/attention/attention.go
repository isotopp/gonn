// Package attention says what the operator of a site should look at, for the first
// page of the web admin interface.
//
// Find makes the list. It is a pure function of the State of the site and of what the
// history of metrics has for Query. Watch asks for both, at most once in a while for
// everybody together.
//
// The rules are those of docs/examples/prometheus/alerts.yml, with the same limits
// and the same times, as far as gonn can know them itself. A test compares the two.
// What needs more past than there is waits until there is enough.
//
// Everybody with an admin account may see the list, also a read-only one. So it has
// numbers, and the names of peers, buffers and databases, as the statistics do. It has no names
// of groups, readers or rules of the spam filter, nothing that strangers wrote, no paths, and no text of an error. The log
// has the errors.
package attention

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamstats"
)

// Severity is how bad an item is.
type Severity string

const (
	// Urgent is for a site that does not do its work. In alerts.yml it is page.
	Urgent Severity = "urgent"
	// Warning is for what goes wrong, or soon will. In alerts.yml it is ticket.
	Warning Severity = "warning"
	// Notice is for what waits for a decision. Nothing breaks meanwhile.
	Notice Severity = "notice"
)

// severities has the worst first.
var severities = []Severity{Urgent, Warning, Notice}

// List is what needs attention, the worst first. Items is never nil.
type List struct {
	Items []Item `json:"items"`
}

// Item is one thing that needs attention.
type Item struct {
	// Name is one of the constants below. It does not change.
	Name     string   `json:"name"`
	Severity Severity `json:"severity"`
	// About is nil for an item about the whole site. A name comes at most once for
	// each About.
	About *About `json:"about,omitempty"`
	// Text says what is wrong and what that means, for people.
	Text string `json:"text"`
	// Page is the page of the app that shows more: feed, peers, storage, readers or
	// searches, spam, or one of fullPages. It is empty if there is none.
	Page string `json:"page,omitempty"`
	// Chapter is the address of the part of the handbook that helps, on this server.
	Chapter string `json:"chapter"`
}

// About is the thing that an item is about.
type About struct {
	Kind string `json:"kind"` // peer, buffer or database
	Name string `json:"name"`
}

// The names of the items.
const (
	AdmissionStopped    = "admission-stopped"
	SyncStalled         = "sync-stalled"
	BufferFailed        = "buffer-failed"
	CertificateEnds     = "certificate-ends"
	NoArticles          = "no-articles"
	FreeSpaceLow        = "free-space-low"
	QueueFailed         = "queue-failed"
	ExpiryFailed        = "expiry-failed"
	SessionsFull        = "sessions-full"
	AcceptFails         = "accept-fails"
	ManyFailedLogins    = "many-failed-logins"
	LoginsFindNoPlace   = "logins-find-no-place"
	ArticlesNotQueued   = "articles-not-queued"
	ArticlesLost        = "articles-lost"
	ArticlesDeferred    = "articles-deferred"
	MostlyRejected      = "mostly-rejected"
	PeerTakesNothing    = "peer-takes-nothing"
	LongQueue           = "long-queue"
	PeerRefusesAll      = "peer-refuses-all"
	SlowSyncs           = "slow-syncs"
	WriterBusy          = "writer-busy"
	CompactionBehind    = "compaction-behind"
	ModeratorMailFails  = "moderator-mail-fails"
	ControlChecksOff    = "control-checks-off"
	WebReaderFails      = "web-reader-fails"
	SearchBehind        = "search-behind"
	SearchDamaged       = "search-damaged"
	HistoryUnreadable   = "history-unreadable"
	FreeSpaceUnreadable = "free-space-unreadable"
	QueueUnreadable     = "queue-unreadable"
	SpamFilterFails     = "spam-filter-fails"
	SearchUnreadable    = "search-unreadable"
	ControlsUnreadable  = "control-messages-unreadable"
	UnknownUnreadable   = "unknown-groups-unreadable"
	ControlsWait        = "control-messages-wait"
	UnknownGroupsWait   = "unknown-groups-wait"
	SpamFlood           = "spam-flood"
	SpamRulesOver       = "spam-rules-over"
	SpamWithoutCopies   = "spam-without-copies"
)

// handbook is where the handbook for operators is on the web port.
const handbook = "/handbooks/operator/"

// kinds has all items, in the order in which those of one severity are listed.
var kinds = []struct {
	name          string
	severity      Severity
	page, chapter string
}{
	{AdmissionStopped, Urgent, "storage", "handbook/17-troubleshooting#admission-paused-or-stopped"},
	{SyncStalled, Urgent, "storage", "handbook/17-troubleshooting#slow-filing-or-syncs"},
	{BufferFailed, Urgent, "storage", "handbook/17-troubleshooting#admission-paused-or-stopped"},
	// Urgent once it has ended.
	{CertificateEnds, Warning, "", "handbook/17-troubleshooting#the-certificate-is-not-renewed"},
	{NoArticles, Urgent, "feed", "handbook/17-troubleshooting#the-incoming-feed-stops"},
	{FreeSpaceLow, Warning, "storage", "handbook/06-storage#disk-space"},
	{QueueFailed, Warning, "peers", "handbook/17-troubleshooting#a-queue-does-not-take-articles"},
	{ExpiryFailed, Warning, "storage", "handbook/12-maintenance#expiry"},
	{SessionsFull, Warning, "", "handbook/17-troubleshooting#connections-are-refused"},
	{AcceptFails, Warning, "", "handbook/17-troubleshooting#connections-are-refused"},
	{LoginsFindNoPlace, Warning, "", "handbook/17-troubleshooting#logins-are-refused-or-slow"},
	{ManyFailedLogins, Warning, "", "handbook/17-troubleshooting#logins-are-refused-or-slow"},
	{ArticlesNotQueued, Warning, "peers", "handbook/17-troubleshooting#a-queue-does-not-take-articles"},
	{ArticlesLost, Warning, "peers", "handbook/17-troubleshooting#a-downstream-does-not-receive-articles"},
	{ArticlesDeferred, Warning, "feed", "handbook/17-troubleshooting#articles-arrive-but-are-not-accepted"},
	{MostlyRejected, Warning, "feed", "handbook/17-troubleshooting#articles-arrive-but-are-not-accepted"},
	{PeerTakesNothing, Warning, "peers", "handbook/17-troubleshooting#a-downstream-does-not-receive-articles"},
	{LongQueue, Warning, "peers", "handbook/17-troubleshooting#a-downstream-does-not-receive-articles"},
	{PeerRefusesAll, Warning, "peers", "handbook/17-troubleshooting#a-downstream-does-not-receive-articles"},
	{SlowSyncs, Warning, "storage", "handbook/17-troubleshooting#slow-filing-or-syncs"},
	{WriterBusy, Warning, "storage", "handbook/17-troubleshooting#slow-filing-or-syncs"},
	{CompactionBehind, Warning, "storage", "handbook/11-monitoring#the-article-store"},
	{ModeratorMailFails, Warning, "readers", "handbook/17-troubleshooting#posts-to-moderated-groups-fail"},
	{ControlChecksOff, Warning, "", "handbook/17-troubleshooting#control-messages-do-not-do-what-you-expect"},
	{WebReaderFails, Warning, "readers", "handbook/17-troubleshooting#the-web-interface-for-readers"},
	{SearchBehind, Warning, "searches", "handbook/17-troubleshooting#searches-fail-or-find-too-little"},
	{SearchDamaged, Warning, "searches", "handbook/17-troubleshooting#searches-fail-or-find-too-little"},
	{SpamFilterFails, Warning, "spam", "handbook/19-spam-filter#memory-restarts-and-failures"},
	{SpamWithoutCopies, Warning, "spam/checks", "handbook/19-spam-filter#the-copies-in-spam"},
	{HistoryUnreadable, Warning, "", "handbook/11-monitoring#logs"},
	{FreeSpaceUnreadable, Warning, "", "handbook/11-monitoring#logs"},
	{QueueUnreadable, Warning, "peers", "handbook/17-troubleshooting#a-queue-does-not-take-articles"},
	{SearchUnreadable, Warning, "", "handbook/11-monitoring#logs"},
	{ControlsUnreadable, Warning, "", "handbook/11-monitoring#logs"},
	{UnknownUnreadable, Warning, "", "handbook/11-monitoring#logs"},
	{ControlsWait, Notice, "control-messages", "handbook/07-groups#the-review-list"},
	{UnknownGroupsWait, Notice, "unknown", "handbook/07-groups#from-the-list-to-the-decision"},
	{SpamFlood, Notice, "spam", "handbook/19-spam-filter#floods"},
	{SpamRulesOver, Notice, "spam/rules", "handbook/19-spam-filter#keep-something-out"},
}

// fullPages are the pages that only an account with full access can open, each with the
// one that others get in its place, or nothing.
var fullPages = map[string]string{"control-messages": "", "unknown": "", "spam/rules": "spam", "spam/checks": "spam"}

// ForReadOnly returns the list for an account that cannot open fullPages. The list
// itself stays as it is, since others get it too.
func (l List) ForReadOnly() List {
	items := slices.Clone(l.Items)
	for i := range items {
		if other, full := fullPages[items[i].Page]; full {
			items[i].Page = other
		}
	}
	return List{Items: items}
}

// The limits that alerts.yml has too. A name with For is how long a state must have
// lasted, and one with Window the time over which a rate is taken.
const (
	noArticlesWindow, noArticlesFor = 30 * time.Minute, 30 * time.Minute
	// A stop of two minutes is too short for it, and one that comes and goes is not.
	runningShare              = 0.75 // of the time
	runningWindow, runningFor = 10 * time.Minute, 5 * time.Minute
	syncStalled               = 5 * time.Minute

	sessionsShare = 0.9 // of the limit
	sessionsFor   = 10 * time.Minute
	acceptWindow  = 15 * time.Minute

	failedLoginsWindow = time.Hour
	manyFailedLogins   = 200 // in the window
	busyLoginsWindow   = 5 * time.Minute
	busyLoginsFor      = 10 * time.Minute

	rejectedShare                       = 0.5 // of the accepted ones
	rejectedRate                        = 0.1 // in a second
	rejectedWindow, rejectedFor         = time.Hour, 2 * time.Hour
	deferredRate                        = 1.0 // in a second
	deferredWindow, deferredFor         = 15 * time.Minute, 15 * time.Minute
	busyShare                           = 0.8 // of the time
	busyWindow, busyFor                 = 10 * time.Minute, 30 * time.Minute
	slowSync                            = 0.5 // seconds
	slowSyncWindow, slowSyncFor         = 10 * time.Minute, 15 * time.Minute
	compactionDebt                      = 1e9 // bytes
	compactionPeak, compactionGrowth    = 15 * time.Minute, 3 * time.Hour
	compactionFor                       = time.Hour
	longQueue                           = 10_000 // articles
	longQueueFor                        = 30 * time.Minute
	takesNothingWindow, takesNothingFor = 30 * time.Minute, 30 * time.Minute
	notQueuedWindow                     = 15 * time.Minute
	lostWindow                          = 15 * time.Minute
	refusesAllWindow, refusesAllFor     = time.Hour, 2 * time.Hour
	mailWindow                          = time.Hour
	webReaderWindow                     = time.Hour
	spamErrorsWindow                    = time.Hour
	searchLag                           = 600 // seconds
	searchLagFor                        = 15 * time.Minute
	certificateDays                     = 14
)

// leastMinimum is the free space in bytes at which the article store stops by itself,
// whatever disk.min-free is.
const leastMinimum = 10 << 20

// State is what Find needs to know of the site as it is now.
type State struct {
	Now      time.Time
	Counters counters.Snapshot
	// CertificateEnds is when the first certificate of the chain in use ends.
	CertificateEnds time.Time
	// MinFree is disk.min-free in bytes, or 0 if it is off.
	MinFree int64
	// ControlChecksOff says that the operator wants no check of signatures.
	ControlChecksOff bool
	// Fed says that some peer has an agreement to send articles to this site.
	Fed bool
	// Paused has the peers whose outbound feed the operator has paused.
	Paused map[string]bool
	// Controls is the number of control messages on the review list.
	Controls    int
	ControlsErr error
	// Search is about the header file. SearchErr is why its lag is not known.
	Search    headerfollow.Stats
	SearchErr error
	// Floods are the floods of spam that run, the largest first.
	Floods []spamstats.Flood
	// SpamRulesOver is how many rules of the spam filter are past their last day.
	SpamRulesOver int
	// DropsWithoutCopies says that the filter drops articles and has no place for the
	// copies.
	DropsWithoutCopies bool
}

// Failure is a source that could not be read, so that some items may be missing.
type Failure struct {
	// Name is that of the item for it.
	Name string
	// Peer is whose queue it is, or empty.
	Peer string
	Err  error
}

// failures returns the sources that could not be read, for their items and the log.
func (s State) failures(historyErr error) []Failure {
	var out []Failure
	add := func(name, peer string, err error) {
		if err != nil {
			out = append(out, Failure{name, peer, err})
		}
	}
	add(HistoryUnreadable, "", historyErr)
	add(FreeSpaceUnreadable, "", s.Counters.StorageFreeErr)
	for _, peer := range s.Counters.Peers {
		add(QueueUnreadable, peer.Name, peer.WaitingErr)
	}
	add(SearchUnreadable, "", s.SearchErr)
	add(ControlsUnreadable, "", s.ControlsErr)
	add(UnknownUnreadable, "", s.Counters.ProposalsErr)
	return out
}

var failureTexts = map[string]string{
	HistoryUnreadable:   "The history of the metrics cannot be read. So this list may lack what shows only over time, such as a feed that has stopped or a long queue. The log has the reason.",
	FreeSpaceUnreadable: "The free space of the storage directory cannot be read, so nothing here warns you of a full disk. The log has the reason.",
	QueueUnreadable:     "The queue for %s cannot be read, so it is not known how many articles wait. The log has the reason.",
	SearchUnreadable:    "It is not known whether searches find the latest articles. The log has the reason.",
	ControlsUnreadable:  "The review list cannot be read, so it is not known whether control messages wait. The log has the reason.",
	UnknownUnreadable:   "The unknown groups cannot be counted, so it is not known whether some wait for a decision. The log has the reason.",
}

// finder collects the items.
type finder struct {
	State
	past past
	list List
}

// add adds an item, and returns it until the next one is added.
func (f *finder) add(name string, about *About, format string, args ...any) *Item {
	kind := kinds[orderOf(name)]
	f.list.Items = append(f.list.Items, Item{
		Name: name, Severity: kind.severity, About: about, Text: fmt.Sprintf(format, args...),
		Page: kind.page, Chapter: handbook + kind.chapter,
	})
	return &f.list.Items[len(f.list.Items)-1]
}

func orderOf(name string) int {
	for i, kind := range kinds {
		if kind.name == name {
			return i
		}
	}
	panic("no item has the name " + name)
}

// Find returns what needs attention. history is the answer to Query(state), unless
// historyErr says why there is none.
func Find(state State, history metrichistory.Answer, historyErr error) List {
	f := finder{State: state, past: pastOf(state.Now, history), list: List{Items: []Item{}}}
	f.site()
	f.feed()
	f.storage()
	f.readers()
	f.spam()
	for _, peer := range state.Counters.Peers {
		f.peer(peer)
	}
	f.reviews()
	for _, failure := range state.failures(historyErr) {
		if failure.Peer != "" {
			f.add(failure.Name, &About{"peer", failure.Peer}, failureTexts[failure.Name], failure.Peer)
			continue
		}
		f.add(failure.Name, nil, "%s", failureTexts[failure.Name])
	}
	slices.SortStableFunc(f.list.Items, func(a, b Item) int {
		return cmp.Or(
			cmp.Compare(slices.Index(severities, a.Severity), slices.Index(severities, b.Severity)),
			cmp.Compare(orderOf(a.Name), orderOf(b.Name)),
			strings.Compare(a.About.name(), b.About.name()))
	})
	return f.list
}

func (a *About) name() string {
	if a == nil {
		return ""
	}
	return a.Name
}

// site has what is so at this moment, and needs no past.
func (f *finder) site() {
	// The reason in the counters has paths, which a read-only account does not get.
	if state := f.Counters.Admission.State; state != admissionstate.Running {
		why := "gonn cannot take articles."
		switch state {
		case admissionstate.DiskFull:
			why = "The disk is full, or too many files are open. gonn goes on by itself when that is over."
		case admissionstate.LowSpace:
			// Admission goes on only with more than the minimum that stopped it.
			why = fmt.Sprintf("There is too little free space on the disk: %s. gonn goes on by itself at %s, which is a little more than disk.min-free.",
				size(f.Counters.Admission.Free), size(f.Counters.Admission.Enough))
		case admissionstate.Failed:
			why = "A database failed or is damaged. Look at the disk first. Only a restart ends this state."
		}
		f.add(AdmissionStopped, nil, "gonn takes no articles and no posts. %s", why)
	} else if running := f.past.of(admissionSeries); held(runningWindow, runningFor, mostly, func(at span) bool { return at.mean(running) < runningShare }, running) {
		f.add(AdmissionStopped, nil, "gonn takes articles now, but it did not for a good part of the last quarter of an hour. The disk may be nearly full. The log has each stop with its reason.")
	}
	// Not from the history: if its disk hangs too, it has nothing of that time.
	if since := f.Counters.SyncRoundOverdue; since >= syncStalled {
		f.add(SyncStalled, nil, "For %d minutes, gonn could not finish writing to disk what it has taken. A disk hangs, or is far too slow. A crash now would lose those articles. The log says which sync takes long.", int(since.Minutes()))
	}
	for _, failed := range f.Counters.Admission.Failed {
		// The others stop admission.
		switch kind, name := admissionstate.ParseStore(failed.Store); kind {
		case admissionstate.StoreCycbuff:
			f.add(BufferFailed, &About{"buffer", name}, "The buffer %s has failed, and takes no articles until gonn is started again. Peers send its articles again for a while, and then they are lost. Look at the disk first.", name)
		case admissionstate.StoreQueue:
			f.add(QueueFailed, &About{"peer", name}, "The queue for %s has failed, and takes no articles until gonn is started again. So %s does not get new ones from here. Look at the disk first.", name, name)
		}
	}
	// Not from the history, which has the minutes of a few hours for this list. So a
	// restart forgets it.
	if failed := f.Counters.Expiries.LastFailed; !failed.IsZero() {
		f.add(ExpiryFailed, nil, "The daily expiry stopped early on %s, and no run has ended well since. The history of articles and the queues keep what is too old, and need more and more space. The log has the reason. Correct that, and then run it again.", failed.UTC().Format("2006-01-02 15:04 UTC"))
	}
	if left := f.CertificateEnds.Sub(f.Now); left < certificateDays*24*time.Hour {
		date := f.CertificateEnds.UTC().Format("2006-01-02 15:04 UTC")
		if left > 0 {
			f.add(CertificateEnds, nil, "The TLS certificate, or one in its chain, ends on %s. After that, peers and readers refuse to connect.", date)
		} else {
			f.add(CertificateEnds, nil, "The TLS certificate, or one in its chain, ended on %s. Peers and readers refuse to connect.", date).Severity = Urgent
		}
	}
	minimum := uint64(max(f.MinFree, leastMinimum))
	if free := f.Counters.StorageFree; f.Counters.StorageFreeErr == nil && free < 2*minimum {
		f.add(FreeSpaceLow, nil, "The storage directory has %s left. Below %s, gonn takes no more articles.", size(free), size(minimum))
	}
	sessions, limit := f.past.of(sessionsSeries), float64(f.Counters.NNTP.Limit)
	if held(time.Minute, sessionsFor, mostly, func(at span) bool { return at.mean(sessions) > sessionsShare*limit }, sessions) {
		f.add(SessionsFull, nil, "For %d minutes, more than %.0f %% of the NNTP sessions that gonn allows have been open. When all are, it refuses peers and readers. The metrics say who has them.", int(sessionsFor.Minutes()), sessionsShare*100)
	}
	if f.past.gained(acceptWindow, f.past.of(nntpAcceptSeries)) || f.past.gained(acceptWindow, f.past.of(webAcceptSeries)) {
		f.add(AcceptFails, nil, "In the last quarter of an hour, gonn could not accept connections. Too many files may be open. Peers, readers and browsers then wait in vain. The log has the reason.")
	}
	busyLogins, failedLogins := f.past.of(busyLoginsSeries), f.past.of(failedLoginsSeries)
	if held(busyLoginsWindow, busyLoginsFor, mostly, func(at span) bool { return at.highest(busyLogins) > 0 }, busyLogins) {
		f.add(LoginsFindNoPlace, nil, "For %d minutes, logins with the right password too have been refused, since gonn was busy with the passwords of others. Either very many log in at once, or somebody guesses passwords.", int(busyLoginsFor.Minutes()))
	}
	if held(failedLoginsWindow, 0, half, func(at span) bool { return at.mean(failedLogins)*failedLoginsWindow.Seconds() > manyFailedLogins }, failedLogins) {
		f.add(ManyFailedLogins, nil, "More than %d logins failed in an hour. Somebody may be guessing passwords, or several devices have an old one. The log has names and addresses.", manyFailedLogins)
	}
	if !f.Counters.ControlChecks.Ready && !f.ControlChecksOff {
		f.add(ControlChecksOff, nil, "gonn cannot check the signatures of control messages. So signed messages that create or remove groups have no effect.")
	}
}

func (f *finder) feed() {
	accepted, rejected := f.past.of(articles("accepted")), f.past.of(articles("rejected"))
	// Without a peer that sends, there is no feed that could stop.
	if f.Fed && held(noArticlesWindow, noArticlesFor, mostly, func(at span) bool { return at.mean(accepted) == 0 }, accepted) {
		f.add(NoArticles, nil, "gonn has accepted no article for an hour. Look at the peers that send to this site.")
	}
	if held(rejectedWindow, rejectedFor, mostly, func(at span) bool {
		return at.mean(rejected) > rejectedShare*at.mean(accepted) && at.mean(rejected) > rejectedRate
	}, accepted, rejected) {
		f.add(MostlyRejected, nil, "gonn has rejected many of the articles that peers sent in the last hours. They may be for groups that the site does not carry, too old or too large.")
	}
	deferred := f.past.of(articles("deferred"))
	if held(deferredWindow, deferredFor, mostly, func(at span) bool { return at.mean(deferred) > deferredRate }, deferred) {
		f.add(ArticlesDeferred, nil, "Articles arrive but cannot be filed. The peers send them again later. A buffer may have failed.")
	}
}

func (f *finder) storage() {
	busy := f.past.of(busySeries)
	if held(busyWindow, busyFor, mostly, func(at span) bool { return at.mean(busy) > busyShare }, busy) {
		f.add(WriterBusy, nil, "For half an hour, gonn has been filing articles more than %.0f %% of the time. The disk is too slow for the feed.", busyShare*100)
	}
	debt := f.past.of(debtSeries)
	// The value is missing while the store is busy, so half of them must do.
	if held(compactionGrowth+time.Minute, compactionFor, half, func(at span) bool {
		peak := at
		peak.minutes = minutes(compactionPeak)
		return !(peak.highest(debt) <= compactionDebt) && at.growth(debt) > 0 // True if the peak is not known.
	}, debt) {
		f.add(CompactionBehind, nil, "The article store has more than %.0f GB still to rewrite, and it grows. The disk is too slow for the feed, or nearly full.", compactionDebt/1e9)
	}
	for _, spool := range f.Counters.Spools {
		f.syncs(&About{"buffer", spool.Name}, "the buffer "+spool.Name, spoolSyncs(spool.Name), spoolSeconds(spool.Name))
	}
	for _, database := range databases {
		f.syncs(&About{"database", database.name}, database.text, databaseSyncs(database.name), databaseSeconds(database.name))
	}
}

// databases are those whose syncs a rule looks at. The sync of a queue is left out: it
// is that of several files, and there is one for each peer.
var databases = []struct{ name, text string }{
	{admissionstate.ArticlesStore, "the article store"},
	{admissionstate.MetadataStore, "the metadata database"},
}

// syncs looks at how long each sync of a store takes, by the series for their number
// and their time.
func (f *finder) syncs(about *About, text, count, sum string) {
	syncs, seconds := f.past.of(count), f.past.of(sum)
	if held(slowSyncWindow, slowSyncFor, mostly, func(at span) bool {
		return at.mean(seconds) > slowSync*at.mean(syncs)
	}, syncs, seconds) {
		f.add(SlowSyncs, about, "Writing %s to disk takes more than %g s each time. The disk is slow, or it fails.", text, slowSync)
	}
}

func (f *finder) readers() {
	if f.past.gained(mailWindow, f.past.of(mailSeries)) {
		f.add(ModeratorMailFails, nil, "In the last hour, posts to moderated groups could not be mailed to the moderator. Their authors got an error.")
	}
	if f.past.gained(webReaderWindow, f.past.of(webReaderSeries)) {
		f.add(WebReaderFails, nil, "In the last hour, the newsreader in the browser got errors from gonn. The log has the reason.")
	}
	lag := f.past.of(lagSeries)
	if f.Search.Enabled && f.SearchErr == nil && f.Search.State != headerfollow.Rebuilding && f.Search.Lag.Seconds() > searchLag &&
		held(time.Minute, searchLagFor, mostly, func(at span) bool { return at.mean(lag) > searchLag }, lag) {
		f.add(SearchBehind, nil, "Searches miss the articles of the last %.0f minutes.", f.Search.Lag.Minutes())
	}
	if f.Search.Enabled && f.Search.File.DamagedBlocks > 0 {
		f.add(SearchDamaged, nil, "Parts of the header file are damaged, and searches find nothing in them. gonn makes it again by itself, but at most once a day. If this stays or comes back, check the disk.")
	}
}

func (f *finder) spam() {
	if f.past.gained(spamErrorsWindow, f.past.of(spamErrorsSeries)) {
		f.add(SpamFilterFails, nil, "In the last hour, the spam filter failed on some articles, and let them through. That is an error in gonn. The log has the reason.")
	}
	if f.DropsWithoutCopies {
		f.add(SpamWithoutCopies, nil, "The spam filter drops articles, and gonn keeps no copies of them. So nobody can look for mistakes. The buffer for the copies is missing.")
	}
	if n := len(f.Floods); n > 0 {
		open := 0
		for _, flood := range f.Floods {
			if !flood.DropsNow {
				open++
			}
		}
		runs, all := "A flood of spam runs. It", "its"
		if n > 1 {
			runs, all = fmt.Sprintf("%d floods of spam run. The largest", n), "their"
		}
		end := fmt.Sprintf("The articles of %d of them get into the groups, and gonn drops the others.", open)
		switch open {
		case 0:
			end = "gonn drops " + all + " articles. Look whether they are spam, since nobody else learns of it."
		case n:
			end = strings.ToUpper(all[:1]) + all[1:] + " articles get into the groups."
		}
		f.add(SpamFlood, nil, "%s has %s so far, found by %s. %s", runs,
			number(int64(f.Floods[0].Articles), "article", "articles"), foundBy(f.Floods[0].Check), end)
	}
	if f.SpamRulesOver > 0 {
		f.add(SpamRulesOver, nil, "%s. Remove what you no longer need.", number(int64(f.SpamRulesOver),
			"rule of the spam filter has passed its last day and no longer works", "rules of the spam filter have passed their last day and no longer work"))
	}
}

// foundBy names no rule, since its name can be one of a person or a group.
func foundBy(check spamfilter.Check) string {
	if check == spamfilter.ByRule {
		return "a rule"
	}
	return "the check " + string(check)
}

func (f *finder) peer(peer counters.Peer) {
	about := &About{"peer", peer.Name}
	waiting := f.past.of(queued(peer.Name))
	accepted, refused := f.past.of(replies(peer.Name, "accepted")), f.past.of(replies(peer.Name, "refused"))
	why := "The peer is down, refuses the connection, or is too slow."
	if f.Paused[peer.Name] {
		why = "You have paused this feed."
	}
	if peer.WaitingErr == nil && peer.Waiting > 0 && held(takesNothingWindow, takesNothingFor, mostly, func(at span) bool {
		return !(at.newest(waiting) <= 0) && at.mean(accepted) == 0 && at.mean(refused) == 0 // True if the number is not known.
	}, waiting, accepted, refused) {
		f.add(PeerTakesNothing, about, "Nothing could be delivered to %s for an hour, and %s. %s", peer.Name,
			number(peer.Waiting, "article waits", "articles wait"), why)
	}
	if peer.WaitingErr == nil && peer.Waiting > longQueue &&
		held(time.Minute, longQueueFor, mostly, func(at span) bool { return at.mean(waiting) > longQueue }, waiting) {
		f.add(LongQueue, about, "%s for %s. %s", number(peer.Waiting, "article waits", "articles wait"), peer.Name, why)
	}
	if held(refusesAllWindow, refusesAllFor, mostly, func(at span) bool {
		return at.mean(refused) > 0 && at.mean(accepted) == 0
	}, accepted, refused) {
		f.add(PeerRefusesAll, about, "%s has refused every article for hours. It gets them all from others, or its subscription and yours do not match.", peer.Name)
	}
	if slices.ContainsFunc(lossesOf(peer.Name), func(name string) bool { return f.past.gained(lostWindow, f.past.of(name)) }) {
		f.add(ArticlesLost, about, "In the last quarter of an hour, articles left the queue for %s before it could get them. They were too old, their text was overwritten, or they cannot be forwarded. The metrics say which.", peer.Name)
	}
	if f.past.gained(notQueuedWindow, f.past.of(notQueued(peer.Name))) {
		f.add(ArticlesNotQueued, about, "Some articles of the last quarter of an hour were not put in the queue for %s, so it will not get them from here.", peer.Name)
	}
}

func (f *finder) reviews() {
	if f.ControlsErr == nil && f.Controls > 0 {
		f.add(ControlsWait, nil, "%s for your review.", number(int64(f.Controls), "control message waits", "control messages wait"))
	}
	if f.Counters.ProposalsErr == nil && f.Counters.Proposals > 0 {
		f.add(UnknownGroupsWait, nil, "%s for your decision.", number(int64(f.Counters.Proposals), "group that the site does not carry waits", "groups that the site does not carry wait"))
	}
}

func number(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// size writes a number of bytes in GiB or MiB.
func size(bytes uint64) string {
	value, unit := float64(bytes)/(1<<30), "GiB"
	if bytes < 1<<30 {
		value, unit = float64(bytes)/(1<<20), "MiB"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + " " + unit
}
