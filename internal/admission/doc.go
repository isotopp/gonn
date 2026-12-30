// Package admission files articles. It refuses a peer's offer of a
// Message-ID no article may have (RFC 5536 section 3.1.3), checks it
// against history and reserves the Message-ID while the transfer runs,
// refuses an article whose Path already names the site, rejects one dated
// too far in the future, checks the article against the site's article
// settings and the carried catalogue, adds the site and a Path diagnostic
// to Path (RFC 5537 section 3.2.1), stores it and records it in history
// (applying a cancel or supersedes it carries), queues it for delivery,
// applies genuine newgroup, rmgroup and checkgroups control messages, and
// keeps the others for the operator's review. Once the reader session has checked the reader, it
// checks a reader's post (CheckPost) and files it (FilePost), or leaves it
// to the session to mail it to a moderator. It also runs the daily expiry,
// on demand (Expire) and on the schedule of the article settings
// (WatchExpiry).
//
// # Rejected articles
//
// History has every Message-ID the site does not want again. A final
// decision against a transferred article (decision) therefore records its
// Message-ID without a body, before the reservation ends, and later offers
// are refused. A rejection is not final if the offered article did not
// arrive, or if another peer's copy may be good because only Path is at
// fault. Deferrals and reader posts that are refused or mailed record
// nothing.
//
// # Admission state
//
// The Service consults the site's admission state (admissionstate.Tracker)
// for every offer. The Tracker asks the article store for its state each time,
// which takes a few atomic loads, and no lock while the store takes articles.
// While the state stops admission, every offer
// and post is deferred, but not a post for a moderator, for which nothing
// is filed. The state follows the article store by itself: disk_full while the
// store is out of space, and failed once it has failed, whether a filing,
// expiry or a sync met the error. The writes of control messages
// and creation times go to the metadata database, and report only that it
// fails, which also sets failed. After that, expiry and the control messages
// skip their writes to both stores.
//
// # Settings and groups
//
// Admission reads the article settings, which the daemon owns and hands
// over with PublishArticles whenever its configuration changes; a change
// of the expiry time reschedules the daily run. The Service owns the
// carried catalogue, with the group file it is saved in, and the pending
// control messages, which the metadata store keeps. Accepting a control
// message takes no part of the daemon: a genuine one changes the catalogue and
// writes the group file, and any other becomes pending with one write to the
// store. The daemon changes the catalogue through SetGroup, DescribeGroup,
// RemoveGroup, ApplyGroups, ReviewControl and a groups reload. Each change
// checks and saves under the groups lock in one step. So admission never takes
// the daemon's mutex.
//
// # Creation times
//
// The metadata store keeps when each carried group was added and by
// whom. Each change of the catalogue records it after the group file is
// saved: the creator operator for a command, a group apply and a groups
// reload, and the Sender, else the From, of an approved newgroup and of a
// genuine control message. A
// reload keeps the times of the groups that stay. The group file stays
// the catalogue: a failed write is logged, and TimeCarriedGroups at the
// next start times a group without a row with the creator gonn.
//
// # Control groups
//
// A cancel, newgroup, rmgroup or checkgroups is filed in the control group of
// its command (groups.ControlGroup) and not in the groups it names. Those
// still decide whether it is accepted and which peers get it. The catalogue
// need not name the control groups, and no command or control message changes
// them.
//
// # Articles for unknown groups
//
// If State.JunkOff has no objection, an article that names no carried group is
// filed in groups.Junk (fileUnknown, fileOwn), in a metabuf of its own, after all other
// checks. For the rest of the site it counts as rejected: it is not relayed, and
// its Control or Supersedes has an effect only on articles in junk.
//
// With junk or without it, the groups of such an article are counted
// (unknowngroups.Table), so that the operator can see which are missing. That
// changes only a table in memory, with a lock of its own that is held for a
// moment. SaveUnknownGroups writes it.
//
// The junk list (junklist.List) has the groups that the operator decided against.
// An article that names only such groups is rejected and does not count. A
// newgroup for a listed group is not listed for review unless it is genuine. The
// daemon hands the list over with PublishJunkList, and then has DismissJunked take
// the newgroups off the review list that wait already.
//
// # The spam filter
//
// An article of a peer that no other check turns down goes to the spam filter
// (SpamFilter) before it is stored, and before fileUnknown. If the filter drops it
// (drop), its Message-ID goes into history, and a copy into groups.Spam, in a
// metabuf of its own (fileOwn). Nothing else happens: the article is not relayed,
// applied or counted for unknown groups. If there is no copy, for whatever reason,
// it is dropped all the same. No lock is held while the filter works, and the reservation of the Message-ID keeps other copies away.
//
// A genuine group control message is never dropped. The signature of one that
// names a carried group is usually checked after the filing. If the filter would
// drop it, keepControl checks it before.
//
// A reader's post goes to the filter too (checkPostSpam), after everything else that
// can refuse it: one to file in FilePost, and one for a moderator in CheckPost. The
// reader is told if the filter refuses it, and nothing is kept, so that a corrected
// post can have the same Message-ID.
//
// The filter has counted the article when it answers. spamSettled takes it out of
// the counts again if it was deferred, and postSpamSettled does the same for a post
// that was not filed. A panic in the filter counts and is logged,
// and the article goes past it (guardSpam).
//
// recordHits enters the hits into the operator's list (package spamhits), with the
// peer or the account, once it is known what became of the article, and counts them
// (package spamstats), which also logs floods. An article that may come again leaves
// none. A post for a moderator has its hits entered once the mail server took the
// mail (RecordForwarded), and none if that failed.
//
// # Genuine control messages
//
// A message that is genuine by the keys (controlkeys.Verdict.Genuine) takes
// effect at once (applyGenuine), with the code of an approval by hand or of
// group apply. The keys are asked again under the groups lock, which
// PublishControlChecks takes too, so a key that was switched off has no effect
// once the command has its answer.
//
// The metadata store remembers when the last message applied for each group,
// and for each scope, was signed. A message is applied only if it was signed
// later than the last one that decided about its groups, so the order of
// arrival does not matter, and a replay changes nothing; genuineChange has the
// rules. An approval by hand sets the same memory if the message had a good
// signature. Other commands do not: they are no message of the hierarchy.
//
// The group file is written first, and then the memory. If the first fails,
// nothing has changed, and the message becomes pending. If the second fails,
// that is logged, history alone holds back a replay, and the older pending
// messages stay.
//
// Where in doubt, a genuine message becomes pending, with the reason: if the
// serial of the last checkgroups cannot be read, or if the body says something
// else without the MIME headers that the signature leaves out
// (readCoveredControl). The real messages do not sign those, so anyone on the
// way could have written them.
//
// # Messages for groups that nobody carries
//
// A newgroup usually names only the group that it creates. So an article that
// names no carried group, but is a signed group control message, is checked
// before it is decided on (checkUncarried). If it is genuine it is filed as any
// other, and Finish applies it without a second check. If not, it is treated as
// every article without a carried group is (fileUnknown), but a newgroup for a
// group that is not carried also becomes pending, unless its signature is bad.
//
// # Proposals
//
// ListUnknownGroups lists the groups that gonn proposes to create or to junk:
// those with a pending newgroup, and those that enough articles named. What to do
// with each, and why, says proposals.Site.Propose. A group that comes to be
// carried leaves the counts and the pending newgroups with the change of the
// catalogue (dropCarried). The list and CountProposals look again whether a group
// is carried or on the junk list, as an article on its way can bring one back.
//
// CreateUnknownGroups and CreateGroupsLike choose without the groups lock, since
// they look at all groups and every article takes that lock. Under it they look
// again at the chosen ones only (checkChosen).
//
// # Checking signatures
//
// The signature of a message is checked in the filing path before the reply, so that the message has taken effect, is on the
// list, or has been logged as forged, once the peer has its answer. A check
// takes a few milliseconds, and at most the time limit of the program. What
// needs no program is found first, with no place in the queue
// (ControlChecker.Look): no signature, a malformed one, or a key that the site
// does not have. Two checks run
// at a time for the whole site and eight wait (checkQueue), as strangers can
// send as many messages as they like. Whoever checks or waits holds no lock of
// the Service, but keeps the reservation of the Message-ID. A streaming session
// has one message there at a time and gives back its ingest worker meanwhile
// (Transfer.Apart). What waits is therefore the reply to the message, the replies
// after it in the same session, and that session's other control messages.
//
// A message that finds the queue full is deferred if it names no carried group,
// and is still wanted. One that names a carried group is filed already: it
// becomes pending as one that cannot be checked. The same happens when the daemon
// stops (Options.Stop), to those that wait then or come later, so that a program
// that hangs does not hold up the stop.
//
// If the program cannot run, a message for no carried group is deferred for five
// minutes. If it does not get to its end, the message may be the reason, and is
// deferred once (checkUncarried).
//
// # Pending control messages
//
// The state of the signature is stored with the entry (controlkeys.State).
//
// One newgroup and one rmgroup are pending per group: a newer one replaces
// the older, unless the older has a better signature (controlkeys.State.Rank). One checkgroups is pending per scope; its script records its
// serial once applied, and a later one for the scope that is older is not
// listed. A newgroup keeps the description its body gives, if valid
// (newgroupDescription), and approving it sets that description. Beyond
// the limit (GONN_MAX_PENDING_CONTROLS) a control for a
// new group is not listed, unless an entry is there that goes for it (yields), and
// a warning is logged at most once a minute;
// the article is filed and relayed all the same. A write error is logged
// and leaves the article accepted. It changes the admission state only if it
// is permanent: then the metadata database has failed. An older group file
// lists pending messages itself: MovePendingControls moves them to the store
// at start, and a groups reload moves any it finds again.
//
// # Locks
//
// The groups lock guards the catalogue. It is held while the group file
// is written, while a control message is made pending or reviewed, so
// that it is judged against the catalogue it would change (but not while its
// signature is checked, so it is judged before and after), and from
// PrepareGroupsReload to the reload's Commit or Discard, so that a control
// message accepted during a reload is judged against the reloaded
// catalogue, as the daemon's mutex ensured before the package split. The
// settings lock guards the article settings, the junk list and the checker of
// control messages. State reads the catalogue
// and the settings under both, as one snapshot. CountProposals takes the catalogue
// from an atomic copy, as the statistics must not wait for the groups lock. No other lock is taken
// while the settings lock is held. The reservation lock guards the
// Message-IDs being transferred, and is never held with another lock.
//
// Lock order: the daemon's mutex (when a caller holds it: PublishArticles,
// PublishControlChecks and the groups reload), the groups lock, then storage's lock (a reload
// prepares the groups before storage, and publishes the article settings
// while it holds both). The settings lock comes after all of these;
// PublishControlChecks takes it under the groups lock.
// Storage, the article store and the metadata store are otherwise called with
// no lock of the Service held, apart from the pending control messages and the
// groups' creation times, which are written and read in the metadata store
// under the groups lock. The group and
// control message commands run without the daemon's mutex. Nothing in this package takes the daemon's mutex.
//
// A reload commits storage before the groups. State reads them the other way
// round, so a filing that sees the new groups also sees the new storage rules.
package admission
