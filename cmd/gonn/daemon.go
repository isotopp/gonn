package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/attention"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/faults"
	"github.com/isotopp/gonn/internal/handbooks"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/junklist"
	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/legacyaddr"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamdesk"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/spamstats"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/syncround"
	"github.com/isotopp/gonn/internal/unknowngroups"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/webserver"
	"github.com/isotopp/gonn/web"
)

// daemon is a running site. It builds the subsystems, holds the active
// configuration (the site settings, the peer registry and the reader
// accounts), hands each subsystem its part of it, and runs reload as
// prepare, publish, commit (reload.go). The control socket's handlers call
// it (control.go).
//
// # The daemon's mutex
//
// mu guards what the daemon owns: cfg, file, peers, readers, motd,
// moderators, controlKeys, junkList, spamRules, controlChecks and mail, and the order of
// the steps that change them. It is held by reload, config set, the motd,
// moderators, control key, peer, peer user, subscription, reader account and spam
// rule commands, by group junk add and remove and group unknown junk, which change
// the junk list (group junk enable and disable take it for config set), the management
// callbacks (managementLocked) and the certificate refresh, by stats while it
// reads the listener addresses, and by mail check while it reads mail. Every
// listener call (Prepare, Commit, Discard and Address of the NNTP and
// management services) runs under it once the daemon serves, since those must not run concurrently;
// startup makes the same calls before any other goroutine runs, without it.
// The subsystems own and lock the rest themselves, so the storage
// commands, the other group and control message commands, expiry, peer status
// and purge, and the counters run without mu; a group change takes mu
// only to publish the settings of the sessions and of the reader core
// afterwards. The journal of changes (journal.go) is written and read without mu.
//
// # Lock order
//
// This is the order of all daemon locks; each package's documentation
// describes its own part.
//
//  1. storage's expiry exclusion (Manager.BeginExpiry), held by a whole
//     expiry run or wrap sweep pass;
//  2. the turns of the web newsreader's interface (readerapi): that of an
//     article being posted, held while it is checked, filed or mailed, or
//     that of an account's marks; then reader's post lock
//     (Service.HoldPosts), held by the control actions that change what a
//     reader post is authorized under;
//  3. that of a refresh of the control keys (refreshingKeys), held while gonn
//     fetches them from the network, and then the daemon's mutex;
//  4. admission's groups lock, held by a reload from PrepareGroupsReload
//     to its commit;
//  5. a cycbuff's gate, shut by buffer drain and retire before they take
//     storage's Manager lock, then that lock, held by a reload from
//     PrepareReload to its commit, then the turn locks, and a cycbuff's sync
//     lock and then its writer lock (spool.Buffer.Close takes both). A filing
//     waits for a gate with none of these held;
//  6. outbound's Service lock, then the peer flow's lock;
//  7. locks under which none of the above is taken: admission's settings
//     and reservation locks, nntp's Access lock and that of who is
//     connected, reader's settings lock, outbound's queue locks (the map of open queues, then one slot),
//     management's request tracker, the login failure counter's lock
//     (loginguard.Counter), the post counter's lock (postlimit.Counter), the
//     lock of the web readers' databases (userdb.Set), readerapi's counts
//     of running requests, the lock of their sessions' counter
//     (counters.WebReader), the locks of the admin interface's sessions and
//     jobs (adminapi), the lock of the table of unknown groups
//     (unknowngroups.Table), those of the spam filter's tables
//     (spamfilter.Filter), that of the list of its hits (spamhits.List) and that of their
//     counts (spamstats.Stats), which admission takes one after the other, the
//     lock of the legacy peers' addresses
//     (legacyaddr.Book), and the admission state's lock
//     (admissionstate.Tracker), which is taken last of all.
//
// The article store may keep a filing waiting for as long as the disk is full.
// So nobody waits for a filing with a lock that others need, and whoever must
// wait for one (to shut a gate, or in HoldPosts) gives up once the store says
// that it takes no articles. Everything else in the store returns an error then.
//
// A reload commits storage and the groups before it publishes the reader
// settings, which read the catalogue (admission.Groups).
// No package takes the daemon's mutex; management runs its callbacks
// under it through Options.Locked.
//
// The web admin interface (web_admin.go) runs the control actions as the socket
// does. Its calls hold none of these locks when they do. Those that change something
// wait for each other before that (adminapi), and commands do not wait for them.
//
// Submitting mail, for a reader's post or for mail check, holds none of
// these locks.
//
// The follower of the header file (headerfollow) runs in its own goroutine. It
// reads the article store and the buffers as a reader does, and nobody waits for
// it. Its own lock is held only for a moment.
//
// The history of metrics (metrichistory) runs in its own goroutine. Once a minute it
// takes a sample, which takes the daemon's mutex and other locks for a moment, as a
// scrape does. It writes the sample to its own file after that, without any of these
// locks, and nobody who holds one of them waits for it.
//
// What needs attention (attention.go) is looked up when a browser asks, at most every
// five seconds. Like a scrape, that takes the daemon's mutex and other locks for a
// moment. The databases and the history are read without any of them. The overview
// (management.Overview) does the same each time that a browser asks.
//
// The sync round (sync_round.go) runs in its own goroutine and takes no
// lock of its own that others wait for. It reads its groups through
// storage.Manager.Active, which takes no lock, and outbound.Service.OpenQueues,
// which takes the queue locks briefly, and then syncs each store
// under that store's own sync lock. After each round the free-space check
// (free_space.go) reads OpenQueues again and may change the admission
// state, under that state's lock.
type daemon struct {
	runtime     site.Runtime
	started     time.Time
	socket      *net.UnixListener
	site        string
	certificate atomic.Pointer[tls.Certificate]

	// flags and env are the serve flags and the variables, which beat
	// site.yaml for each setting of the table.
	flags, env site.Lookup

	mu sync.Mutex
	// file is the configuration as site.yaml holds it, which config set
	// changes and saves. cfg is the effective configuration, file with
	// the values of flags and env, which the daemon runs with and config
	// show prints. Only file is ever saved, so a value from a flag or a
	// variable never reaches site.yaml.
	file site.Config
	cfg  site.Config
	// keys are the keys of the site.yaml file came from, which tell a key
	// site.yaml sets to its default from one it omits.
	keys site.Keys
	// runtimeSources are the runtime settings in use with their sources.
	// They are fixed at start, as the runtime settings are.
	runtimeSources []site.Origin

	peers   peers.Registry
	readers reader.Accounts
	// admins has the accounts of the web admin interface, which it reads
	// without the mutex. They are changed under it.
	admins admins.Registry
	// motd is the message of the day, from motd.txt.
	motd reader.Motd
	// moderators is the moderators list, from the file moderators.
	moderators moderators.List
	// controlKeys are the keys that sign group control messages, with the
	// groups each is good for.
	controlKeys controlkeys.Set
	// keySource fetches the published copies of the keys, without the mutex, and
	// refreshingKeys is held meanwhile.
	keySource      func() keysource.Fetcher
	refreshingKeys sync.Mutex
	// junkList has the groups that the operator decided against. Admission has
	// a copy.
	junkList junklist.List
	// spamRules are the operator's rules of the spam filter. The book uses the mutex.
	spamRules *spamdesk.RuleBook
	// groupsChanged says that a genuine control message has changed the
	// catalogue. Admission never takes the mutex, so the readers' settings are
	// published in a goroutine, a moment after the peer has its answer.
	groupsChanged wakeup
	// controlChecks is what was last logged of the check of control messages.
	controlChecks string
	// mail are the settings for submitting mail, from cfg and the files it
	// names. submitter runs the submissions of mail check and of the
	// reader service, without the mutex.
	mail      submission.Settings
	submitter *submission.Submitter

	articles *articles.Store
	controls *metadata.Store
	// journal is where changes are entered, which is in controls.
	journal journal.Store
	// ownEntries writes to it what no command or admin asked for, and the logins.
	ownEntries *journal.Writer
	storage    *storage.Manager
	// storageRoom is how many bytes fit on the disk of the storage directory
	// before gonn takes no more articles.
	storageRoom func() (int64, error)
	// state is the admission state, which gonn storage check fails when
	// it finds the metadata database or the article store damaged.
	state     *admissionstate.Tracker
	admission *admission.Service
	// spam is the filter that admission asks.
	spam *spamfilter.Filter
	// spamHits is what it found lately. Admission fills it.
	spamHits *spamhits.List
	// spamStats counts it, and logs floods. Admission fills it too.
	spamStats *spamstats.Stats
	// desk answers the operator's questions about spam.
	desk *spamdesk.Desk
	// spamUnsaved says that the last saveSpamCounts failed.
	spamUnsaved atomic.Bool
	// nntp serves peers and readers on one listener pair: a session
	// starts in transit mode, and MODE READER switches it to reader mode.
	nntp       *nntp.Service
	access     *nntp.Access
	readerCore *reader.Service
	outbound   *outbound.Service
	management *management.Service
	flow       *peerflow.Flow
	rounds     *syncround.Runner
	// addresses says which legacy peer an address belongs to.
	addresses *legacyaddr.Book

	// headers keeps the header file, which searches read.
	headers *headerfollow.Follower

	// metrics keeps the history of the metrics while a web interface shows it.
	metrics *metrichistory.History

	// attention makes the list of what needs attention for the web admin interface.
	attention *attention.Watch

	// logins counts failed logins for transit, reader and management.
	logins *loginguard.Counter

	// users are the databases of the web readers.
	users *userdb.Set
}

func serveSiteWithCertificateChecks(ctx context.Context, siteDir string, flags site.Lookup, out io.Writer, certificateChecks <-chan time.Time) error {
	siteLock, err := lockControlFile(sitefile.Path(siteDir, ".serve.lock"))
	if err != nil {
		return err
	}
	defer siteLock.Close()
	env := site.Lookup(os.LookupEnv)
	if err := site.RefuseRemovedVariables(env); err != nil {
		return err
	}
	if err := migrateSite(siteDir); err != nil {
		return err
	}
	file, keys, err := site.ReadKeys(siteDir)
	if err != nil {
		return err
	}
	settings, err := site.RuntimeFrom(file, flags, env)
	if err != nil {
		return err
	}
	cfg, err := site.Effective(file, flags, env)
	if err != nil {
		return err
	}
	settings = settings.Apply()
	checkgroupsLimits := settings.CheckgroupsLimits()
	slog.Info("runtime settings", settings.LogArgs()...)
	if !disksync.Enabled {
		slog.Warn("disk syncs are off in this test build, a power loss can corrupt the stores", "tag", disksync.Tag)
	}
	warnSiteDirectory(siteDir)
	runtimeSources := site.RuntimeSources(settings, keys, flags, env)
	logSources(site.SiteSources(cfg, keys, flags, env), runtimeSources)
	certificate, err := cfg.LoadCertificate(siteDir)
	if err != nil {
		return err
	}
	if err := cfg.CheckTokenFile(siteDir); err != nil {
		return err
	}
	mail, err := cfg.LoadMail(siteDir)
	if err != nil {
		return err
	}
	catalogue, err := admission.ReadGroups(siteDir)
	if err != nil {
		return err
	}
	registry, err := management.LoadPeerRegistry(sitefile.Path(siteDir, cfg.Paths.Peers), false)
	if err != nil {
		return err
	}
	nnrpDir := sitefile.Path(siteDir, cfg.Paths.NNRP)
	readers, err := reader.ReadAccounts(nnrpDir)
	if err != nil {
		return err
	}
	adminAccounts, err := admins.Load(siteDir)
	if err != nil {
		return err
	}
	motd, err := reader.LoadMotd(nnrpDir)
	if err != nil {
		return err
	}
	moderatorsList, err := moderators.Load(nnrpDir)
	if err != nil {
		return err
	}
	controlKeys, err := controlkeys.Load(siteDir)
	if err != nil {
		return err
	}
	junkList, err := junklist.Load(siteDir)
	if err != nil {
		return err
	}
	spamRules, err := spamrules.Load(siteDir)
	if err != nil {
		return err
	}
	hooks := faults.Open(siteDir)
	hashWithFaults(hooks)
	// What stops the start when gonn is told to stop is no failure, unless
	// damage was found before.
	unlessStopped := func(err error) error {
		if ctx.Err() == nil || errors.Is(err, metadata.ErrDamaged) || errors.Is(err, articles.ErrDamaged) {
			return err
		}
		slog.Info("stopped before the article store was open", "error", err)
		return nil
	}
	controls, err := openControlStore(ctx, siteDir, cfg, metadataWithFaults(hooks))
	if err != nil {
		return unlessStopped(explainOldMetadata(err))
	}
	defer controls.Close()
	// Both checks come before anything below changes a store.
	articleOptions := articlesWithFaults(hooks, settings.ArticleOptions())
	if settings.CheckMetadataAtStart {
		if err := checkMetadataAtStart(ctx, controls); err != nil {
			return unlessStopped(err)
		}
		if err := checkArticlesAtStart(ctx, articleStorePath(siteDir, cfg), articleOptions); err != nil {
			return unlessStopped(err)
		}
	}
	// Every carried group has a creation time: one without, in a new metadata
	// database or from a file edited while stopped, gets this start.
	// The group file is the catalogue, so a failure does not stop the
	// start; with metadata.check-at-start off, a damaged database is found
	// by the next write or check, and the next start times the groups.
	if err := admission.TimeCarriedGroups(ctx, controls, catalogue, time.Now()); err != nil {
		slog.Warn("record group creation times", "error", err)
	}
	history, err := openArticleStore(ctx, siteDir, cfg, articleOptions)
	if err != nil {
		return unlessStopped(err)
	}
	defer closeArticleStore(history)
	// A filing that waits for space keeps its session open, and reader posts
	// also hold off commands that wait for them. So when gonn begins to stop,
	// they give up, and everything below can end.
	defer context.AfterFunc(ctx, history.StopWaiting)()
	var round siteRound
	storageDir := sitefile.Path(siteDir, cfg.Paths.Storage)
	storageManager, err := storage.Open(siteDir, storageDir, round.spoolOptions(spoolWithFaults(hooks, storageDir, settings.Spool)), history)
	if err != nil {
		return err
	}
	defer storageManager.Close()
	socketPath, err := filepath.Abs(sitefile.Path(siteDir, cfg.Paths.Control))
	if err != nil {
		return err
	}
	socketDir := filepath.Dir(socketPath)
	if cfg.Paths.Control == site.DefaultControlPath {
		if err := os.Mkdir(socketDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	if err := checkSocketDir(socketDir); err != nil {
		return err
	}
	socketLock, err := lockControlFile(socketPath + ".lock")
	if err != nil {
		return err
	}
	defer socketLock.Close()

	socket, err := listenControl(socketPath)
	if err != nil {
		return err
	}
	defer socket.Close()
	addressFile := sitefile.Path(siteDir, control.AddressFile)
	if err := sitefile.ReplaceFile(addressFile, []byte(socketPath+"\n")); err != nil {
		return err
	}
	defer os.Remove(addressFile)

	// The admission state: filing, posting and expiry consult it. It follows
	// the article store, and the sync round and the queues report permanent
	// failures to it.
	state := admissionstate.New(nil)
	state.FollowArticles(func() error {
		_, err := history.State()
		return err
	})
	server := &daemon{groupsChanged: newWakeup(), socket: socket, site: siteDir, flags: flags, env: env, file: file, cfg: cfg, keys: keys, runtimeSources: runtimeSources, peers: registry, flow: peerflow.New(registry), readers: readers, motd: motd, moderators: moderatorsList, controlKeys: controlKeys, keySource: keySourceWithFaults(hooks), junkList: junkList, mail: mail, submitter: submission.New(), articles: history, controls: controls, journal: reportingJournal{controls, state}, storage: storageManager, state: state, runtime: settings, started: time.Now()}
	server.admins.Publish(adminAccounts)
	server.storageRoom = func() (int64, error) { return roomFor(hooks, storageDir, settings.MinFree) }
	// What gonn does by itself, and what peers change, waits in it for the store.
	ownEntries := journal.New(reportingJournal{controls, state}, server.accountsOf)
	server.ownEntries = ownEntries
	storageManager.OnRemoval(func(buffer string) {
		ownEntries.Enter(metadata.JournalEntry{Kind: metadata.OwnEntry, By: control.ByGonn, Action: "storage.buffer.remove", About: []string{buffer}, AboutCount: 1})
	})
	server.outbound = outbound.New(outbound.Options{
		Site: siteDir, QueueRoot: filepath.Join(storageDir, outbound.QueueDir), QueueOptions: queueWithFaults(hooks),
		StreamWindow: settings.StreamWindow(), Flow: server.flow, History: history, Storage: storageManager,
		Settings:       server.outboundSettings(),
		OnQueueFailure: func(peer string, err error) { state.StoreFailed(admissionstate.QueueStore(peer), err) },
	})
	defer server.outbound.Close()
	server.outbound.FindQueues()
	// The final round runs once the services and workers that write have
	// stopped, and before the stores close: the deferred calls run in
	// reverse order. So every filing has ended before the article store
	// closes, and closing it cuts none off.
	checkSpace := state.Update
	if settings.MinFree > 0 {
		freeSpace := newFreeSpaceCheck(settings.MinFree, hooks, storageDir, server.outbound, state)
		checkSpace = func() { freeSpace.run(); state.Update() }
	}
	server.rounds = round.start(settings.Spool.SyncInterval, storageManager, history, controls, server.outbound, state, checkSpace)
	defer round.stop()
	defer ownEntries.Start()() // It ends after all that uses it.
	unknown, err := unknowngroups.Open(ctx, controls, time.Now)
	if err != nil {
		if ctx.Err() != nil {
			return unlessStopped(err)
		}
		// As with the creation times, that does not stop the start.
		slog.Warn("read the counts of unknown groups, new ones are not saved until a restart", "error", err)
	}
	if server.spam, err = spamfilter.Open(ctx, cfg.Spam, controls, time.Now()); err != nil {
		if ctx.Err() != nil {
			return unlessStopped(err)
		}
		slog.Warn("read the counts of the spam filter, new ones are not saved until a restart", "error", err)
	}
	if server.spamHits, err = spamhits.Open(ctx, controls, time.Now()); err != nil {
		if ctx.Err() != nil {
			return unlessStopped(err)
		}
		slog.Warn("read the list of spam hits, new ones are not saved until a restart", "error", err)
	}
	if server.spamStats, err = spamstats.Open(ctx, controls, time.Now()); err != nil {
		if ctx.Err() != nil {
			return unlessStopped(err)
		}
		slog.Warn("read the spam hits of the last week, new ones are not saved until a restart", "error", err)
	}
	server.spamRules = spamdesk.NewRuleBook(siteDir, server.spam, &server.mu)
	server.spamRules.Use(spamRules)
	ruleHits, err := restoreSpamRuleHits(ctx, server.spam, controls, state)
	if err != nil {
		if ctx.Err() != nil {
			return unlessStopped(err)
		}
		// The rules work without them.
		slog.Warn("read the hits of the spam rules, new ones are not saved until a restart", "error", err)
	}
	server.admission = admission.New(admission.Options{
		Site: siteDir, History: history, Controls: controls, Storage: storageManager, Delivery: server.outbound,
		Articles: cfg.Articles, Groups: catalogue, MaxPendingControls: settings.PendingControlLimit(), State: state,
		Checkgroups: checkgroupsLimits, MaxPendingCheckgroupsBytes: settings.PendingCheckgroupsLimit(),
		GroupsChanged: server.groupsChanged.signal,
		Unknown:       unknown, Spam: server.spam, SpamHits: server.spamHits, SpamStats: server.spamStats, Journal: ownEntries,
	})
	server.desk = spamdesk.New(spamdesk.Options{
		Articles: history, Storage: storageManager, Admission: server.admission, Rules: server.spamRules, Hits: server.spamHits,
		PathIdentity: func() string { return server.config().PathIdentity },
	})
	server.useJunkList(junkList)
	// The last time is after the sessions have ended, and before the final
	// sync round.
	saveCounts := func() {
		server.admission.SaveUnknownGroups(context.WithoutCancel(ctx))
		server.spamStats.Tick(time.Now())
		server.saveSpamCounts(context.WithoutCancel(ctx))
		ruleHits.save(context.WithoutCancel(ctx))
	}
	defer saveCounts()
	defer every(ctx, countSaveInterval, saveCounts)()
	server.warnJunkOff()
	server.warnNoSpamCopies()
	server.renewControlChecks()
	server.certificate.Store(&certificate)
	server.access = nntp.NewAccess(server.sessionSettings())
	server.users = userdb.Open(filepath.Join(storageDir, usersDir))
	defer server.users.Close()
	server.removeUnknownUserDatabases()
	server.forgetUnknownReaders(ctx)
	// It begins before anything is filed, and ends before the stores close.
	server.headers = headerfollow.Start(ctx, headerfollow.Options{
		Dir: filepath.Join(storageDir, headerfollow.Dirname), Enabled: cfg.Search.Enabled,
		Articles: history, Read: storageManager.ReadArticle, Paused: func() string { return lacksSpace(state) },
		Count: storageManager.CountedArticles, Room: server.storageRoom,
	})
	defer server.headers.Stop()
	server.readerCore = reader.New(reader.Options{
		Admission: server.admission, Articles: history, Storage: storageManager,
		SyncNow: postSync(server.rounds), Submitter: server.submitter, Headers: server.headers,
	}, server.readerSettings())
	defer server.groupsChanged.each(ctx, server.publishSessionSettings)()
	server.logins = loginguard.New(settings.Login, time.Now, func(event loginguard.Event) {
		loginguard.LogEvent(event)
		ownEntries.LockedOut(event)
	})
	server.logins.OnFailure(ownEntries.FailedLogin)
	defer every(ctx, loginSweepInterval, server.logins.Sweep)()
	server.addresses = legacyaddr.Start(ctx, registry, net.DefaultResolver)
	defer server.addresses.Stop()
	server.nntp = server.newNNTPService(ctx)
	defer server.nntp.Close()
	// The actions and jobs of the web admin interface outlast their requests, so they
	// get this context.
	webActions, stopWebActions := context.WithCancel(ctx)
	defer stopWebActions()
	server.management = management.New(management.Options{
		Site: siteDir, Certificate: server.currentCertificate, Locked: server.managementLocked, Started: server.started,
		Admission: server.admission, History: history, Controls: controls, Storage: storageManager, Outbound: server.outbound,
		FreeSpace: func() (uint64, error) { return freeSpaceOf(hooks, storageDir) },
		MinFree:   settings.MinFree, CertificateEnds: func() time.Time { return firstEnd(server.certificate.Load()) },
		NNTP: server.nntp.Connections, BrokenOff: server.nntp.BrokenOff,
		SyncRounds: server.rounds, Spam: server.spam, SpamStats: server.spamStats, Search: server.headers, LoginFailures: server.logins, Journal: ownEntries, Readers: server.readerCore, Users: server.users,
		Admins: &server.admins, AdminContext: webActions, AdminAct: server.respondToWeb, AdminSite: server.webSite, AdminConnected: server.webConnected,
		AdminAttention: func(ctx context.Context) (attention.List, error) { return server.attention.List(ctx) },
		// server.metrics is there before the listeners are, and so before a request.
		Metrics: func(ctx context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
			return server.metrics.Read(ctx, q)
		},
		PeersApp: web.Peers, ReadersApp: web.Readers, AdminApp: web.Admin, Handbooks: handbooks.Published,
		Version:        releaseName(),
		MaxConnections: webserver.MaxConnections(openFileLimit(), settings.SessionLimit()),
	})
	server.management.SetLoginWait(cfg.Web.LoginWait)
	// It ends before all that it takes its samples of.
	server.metrics = metrichistory.Start(ctx, server.metricsHistoryOptions(hooks, storageDir, cfg.Web))
	defer server.metrics.Stop()
	// Only requests ask it, and management.Close waits for them.
	server.attention = attention.NewWatch(attention.Sources{
		Context: webActions, Look: server.lookForAttention, Read: server.metrics.Read,
	})
	listeners, err := server.prepareListeners(cfg)
	if err != nil {
		return err
	}
	listeners.commit()
	defer func() {
		stopWebActions() // Close waits for them.
		server.management.Close()
	}()
	server.warnExposedMetrics()
	server.warnShortMetricsToken()
	warnLegacyPeers(registry)
	stopOutbound := server.outbound.Start(ctx)
	defer stopOutbound()
	stopCertificateChecks := server.watchCertificate(ctx, certificateChecks)
	defer stopCertificateChecks()
	stopExpiry := server.admission.WatchExpiry(ctx)
	defer stopExpiry()
	stopWrapSweep := server.storage.WatchWrapped(ctx)
	defer stopWrapSweep()
	stopStorageCounts := server.storage.WatchReferences(ctx, settings.StorageMetricsPeriod())
	defer stopStorageCounts()
	fmt.Fprintln(out, "gonn ready")
	defer history.StopWaiting() // If serve has ended by itself.
	return server.serve(ctx)
}

// openFileLimit is how many files the process may open.
func openFileLimit() uint64 {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		return 1024 // The usual limit of a session on Linux.
	}
	return limit.Cur
}

// lacksSpace returns why gonn takes no articles, if that is for lack of space.
func lacksSpace(state *admissionstate.Tracker) string {
	snapshot := state.Snapshot()
	if snapshot.State == admissionstate.DiskFull || snapshot.State == admissionstate.LowSpace {
		return snapshot.Reason
	}
	return ""
}

// openArticleStore opens storage/articles.pebble, which holds the history and
// group numbers of the articles, their owners, the storage references, and
// the metabuf state. A site without one gets an empty one. The daemon owns the
// store, and each subsystem uses the part of it that it names as its
// ArticleStore. On a full disk, or if too many files are open, it waits until ctx
// ends, and logs that it does. Damage in the store's log or manifest stops the start also without
// the check.
func openArticleStore(ctx context.Context, siteDir string, cfg site.Config, options articles.Options) (*articles.Store, error) {
	path := articleStorePath(siteDir, cfg)
	var files bool
	options.Waiting = func(why error) {
		switch {
		case why == nil && files:
			slog.Info("start goes on, the article store can open files again", "path", path)
		case why == nil:
			slog.Info("start goes on, the article store has space again", "path", path)
		case admissionstate.LacksFiles(why):
			files = true
			slog.Warn("start waits to open the article store", "path", path, "error", why)
		default:
			slog.Warn("start waits for space to open the article store", "path", path)
		}
	}
	return articles.Open(ctx, path, options)
}

func articleStorePath(siteDir string, cfg site.Config) string {
	return filepath.Join(sitefile.Path(siteDir, cfg.Paths.Storage), articles.Dirname)
}

// articleCloseLimit is how long the article store may take to close. It has
// nothing to wait for then but a last sync, so only a disk that does not
// answer takes longer, and the files are then as after a kill. It is half of
// what the systemd unit in docs/examples gives gonn to stop.
const articleCloseLimit = 30 * time.Second

func closeArticleStore(store *articles.Store) {
	ctx, cancel := context.WithTimeout(context.Background(), articleCloseLimit)
	defer cancel()
	if err := store.Close(ctx); err != nil {
		slog.Error("close article store", "error", err)
	}
}

// openControlStore opens metadata.sqlite, which holds the pending control
// messages, the group creations, the applied checkgroups, the unknown groups, the
// counts and hits of the spam filter and its rules, and the journal of changes. The
// daemon owns it and passes it to the subsystems that use it.
func openControlStore(ctx context.Context, siteDir string, cfg site.Config, options metadata.Options) (*metadata.Store, error) {
	return metadata.OpenWithOptions(ctx, filepath.Join(sitefile.Path(siteDir, cfg.Paths.Storage), metadata.Filename), options)
}

// warnLegacyPeers names each peer whose feeds run without TLS and login. It is
// logged at each start, so that nobody forgets one.
func warnLegacyPeers(registry peers.Registry) {
	for _, peer := range management.LegacyPeers(registry) {
		slog.Warn("legacy peer: its feeds run without TLS and login", "peer", peer.Name,
			"inbound-from", strings.Join(peer.From, ","), "outbound", peer.Outbound)
	}
}

// newNNTPService requires the daemon's mutex, or runs before the daemon
// serves. Reader mode starts as reader.enabled says, and publishSettings
// changes it.
func (s *daemon) newNNTPService(ctx context.Context) *nntp.Service {
	return nntp.New(ctx, nntp.Options{
		ReaderMode: s.cfg.Reader.Enabled, Certificate: s.currentCertificate, Access: s.access, Readers: s.readerCore, Admission: s.admission,
		Flow: s.flow, LegacyPeer: s.addresses.Peer, History: s.articles, Controls: s.controls, Storage: s.storage,
		SessionLimit: s.runtime.SessionLimit(), LoginSessionsPerAddress: s.runtime.LoginSessionsPerAddress(),
		IngestLimit:   s.runtime.IngestLimit(),
		LoginFailures: s.logins,
	})
}

// loginSweepInterval is how often the daemon sweeps its login failure
// counter, so the end of a lockout is logged even if its address does not come
// back, and expired counts are freed.
const loginSweepInterval = time.Minute

// countSaveInterval is how often the counts of unknown groups, of the spam filter
// and of its rules are written, and the list of its hits, and how often gonn
// looks for floods of spam that have ended. A crash loses what was counted since.
const countSaveInterval = time.Minute

// every calls do at each interval until ctx ends or the returned function is
// called, which waits for a call that runs.
func every(ctx context.Context, interval time.Duration, do func()) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				do()
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// wakeup wakes one goroutine. Signals that come while it works wake it once.
type wakeup chan struct{}

func newWakeup() wakeup { return make(wakeup, 1) }

func (w wakeup) signal() {
	select {
	case w <- struct{}{}:
	default:
	}
}

// each runs do after each signal, until ctx ends or stop is called, which waits
// for it.
func (w wakeup) each(ctx context.Context, do func()) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-w:
				do()
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// config returns a copy of the active configuration.
func (s *daemon) config() site.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// managementLocked calls fn under the daemon's mutex with the state the
// management handlers read and change. A subscription update checks,
// writes and publishes the registry inside one call, so it stays one step
// against every other change of the registry.
func (s *daemon) managementLocked(fn func(management.Daemon)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(management.Daemon{
		Registry: s.peers, Web: s.cfg.Web,
		PeerRoot: s.peerRoot(), PublishRegistry: s.publishPeerRegistry,
	})
}

// peerRoot requires the daemon's mutex. It is the directory of the peer
// directories.
func (s *daemon) peerRoot() string {
	return sitefile.Path(s.site, s.cfg.Paths.Peers)
}

// nnrpDir requires the daemon's mutex. It is the directory of the reader
// accounts, the message of the day and the moderators list.
func (s *daemon) nnrpDir() string {
	return sitefile.Path(s.site, s.cfg.Paths.NNRP)
}

// replaceNNRPFile requires the daemon's mutex. It writes a file in the nnrp
// directory, which it creates when it is missing.
func (s *daemon) replaceNNRPFile(name, text string) error {
	dir := s.nnrpDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return sitefile.ReplaceFile(filepath.Join(dir, name), []byte(text))
}

func (s *daemon) currentCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	certificate := s.certificate.Load()
	if certificate == nil {
		return nil, errors.New("no active TLS certificate")
	}
	return certificate, nil
}
