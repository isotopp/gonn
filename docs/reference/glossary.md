# Glossary

Terms used in the operators handbook and in gonn's commands and messages.

## Site and participants

**Site.** One gonn installation, with its own carried groups, history, and Path identity.

**Site directory.** The directory that holds a site's settings, and by default also its data, in the storage directory. Every command takes it as `--site`, else from `GONN_SITE`, else the current directory.

**Storage directory.** The directory that holds all data of a site: buffers, article store, header file, databases, and the queues of the peers. It is `storage` in the site directory, or where `gonn init --storage` put it (`paths.storage`).

**Daemon user.** The unprivileged operating-system user that runs `gonn serve` and owns the site directory. Administrative commands run as this user.

**Operator.** A person who administers the site, its peers, and its accounts through the control socket.

**Control socket.** The Unix socket, `run/control.sock` by default, through which administrative commands reach the running daemon.

**Peer.** Another news site with an inbound feed agreement, an outbound feed agreement, or both. An *upstream* sends articles to this site; a *downstream* receives them from it.

**Legacy peer.** A peer whose feeds run without TLS and without a login, and which gonn knows by its address. For sites that can do neither ([chapter 8](../handbook/08-peers.md#legacy-peers)).

**Peer login**, also *inbound login*. The username and password for a peer's inbound feed. It authenticates the peer's transit sessions and can manage that peer's subscription.

**Management login**, also *peer-management account*. A dedicated login tied to one peer that can only view and change that peer's subscription, through the API or web app.

**Reader account.** A login for reader mode, with group patterns that decide which groups it can see and post to.

**Admin account.** A login for the web admin interface, with full access or for the statistics only. It is no reader account and no peer login ([`gonn admin`](cli.md#admin-accounts)).

**Lockout.** A time, `GONN_LOGIN_LOCKOUT`, during which every login from an address that failed too often is refused ([chapter 15](../handbook/15-security.md#failed-logins-and-the-lockout)). Names are never locked out.

## Services

**NNTP service.** The one NNTP service of a site, with one listener for implicit TLS (`nntp.implicit-tls`) and one for STARTTLS (`nntp.starttls`). Peers and newsreaders use the same ports. Each session is in one of two modes.

**Transit, transit mode.** The server-to-server service: receiving articles from upstream peers and sending them to downstream peers over NNTP. Every NNTP session starts in transit mode, and a login in it is checked against the peer logins. A legacy peer has no login.

**Reader mode (NNRP).** The mode newsreaders use to list groups, browse overview, fetch articles, and post. `MODE READER` switches a session to it, while `reader.enabled` is on, and nothing switches it back. A login in it is checked against the reader accounts.

**Management listener.** The HTTPS service for the peers' app and API, the newsreader, the admin interface, the handbooks, and authenticated `/metrics`. Its settings are `web.*`.

**Implicit TLS.** A listener that starts TLS as soon as the connection opens, conventionally port 563 for NNTP.

**STARTTLS.** A listener that starts in plain text and requires the client to upgrade with the `STARTTLS` command before anything else, conventionally port 119. Only a legacy peer may feed on it without.

## Articles

**Article.** One Netnews message, with headers and a body, identified by its Message-ID.

**Message-ID.** The globally unique, case-sensitive identifier of an article.

**Newsgroup.** A named forum. A **carried group** is one in this site's catalogue.

**Catalogue.** The list of carried groups, in `groups.yaml`. Articles for no carried group are rejected or go to [`junk`](nntp-responses.md#articles-for-unknown-groups), except [genuine control messages](nntp-responses.md#control-messages-for-groups-not-carried).

**Unknown group.** A newsgroup that an article or a `newgroup` names and the site does not carry. gonn counts its articles and [proposes](cli.md#unknown-groups) what to do.

**`junk`.** The group for articles that name only unknown groups, with a buffer of its own. Readers do not see it unless their pattern names it.

**`spam`.** The group for copies of the articles that [the spam filter](nntp-responses.md#the-spam-filter) dropped, with a buffer of its own. Readers do not see it unless their pattern names it.

**Spam filter.** Five checks and your own rules, which [report or drop](nntp-responses.md#the-spam-filter) unwanted articles. See [chapter 19](../handbook/19-spam-filter.md).

**Hit.** What a check or a rule of the spam filter found in one article. gonn keeps a [list](cli.md#the-list-of-hits) of them.

**Flood.** Many hits of the same kind in a short time, for example articles with the same text.

**Junk list.** The unknown groups that the operator decided against, in `junk-groups.txt`.

**Moderated group.** A group whose posts must be approved by a moderator. gonn mails a reader's post to the moderator, and files an approved one from an account that moderates the group.

**Crosspost.** An article addressed to more than one group.

**Article number.** An increasing number for an article within one group on this site. Expiry and wraparound leave gaps.

**Overview.** The per-group summary of articles (subject, author, date, and so on) that newsreaders use to list a group.

**Path identity.** A site's name in the `Path` header. Yours is set by `path-identity`; a peer's is its name in gonn, or what you give with `--path-identity`. Sites use `Path` to avoid sending an article back where it came from.

**Xref.** The header that records an article's local group numbers. It is site-specific and not passed on.

**Injection.** Accepting a reader's post as a new article. The injecting site adds `Injection-Info` and, if needed, a Message-ID.

**Control article.** An article that asks sites to act, such as `newgroup`, `rmgroup`, or `cancel`.

**Control group.** One of `control.cancel`, `control.checkgroups`, `control.newgroup` and `control.rmgroup`, in which gonn files the control articles of that name instead of in the groups they name. Every site has them.

**Control key.** A public PGP key in the site directory whose signature makes group control messages genuine, for the groups its pattern selects.

**Pending control.** A `newgroup`, `rmgroup` or `checkgroups` control article from a feed, waiting in `metadata.sqlite` for the operator's review: it has no good signature, or could not be applied. At most one is pending per command and group, or per scope for `checkgroups`; a newer one replaces it.

**Genuine message.** A `newgroup`, `rmgroup` or `checkgroups` with a good signature by a key of the site that is on and good for its groups. It takes effect without a review.

**Checkgroups script.** The shell script that `gonn group control checkgroups` prints for a pending `checkgroups`. Run as edited, it brings the carried groups inside the message's scope in line with the message ([chapter 7](../handbook/07-groups.md#the-checkgroups-script)).

**Cancel and supersede.** Requests to withdraw an article, or to withdraw it and replace it with a new one.

**Cancel-Lock.** A header that proves the right to cancel or supersede an article. gonn adds one to every local post.

## Feeds and subscriptions

**Feed agreement.** The configuration for one direction of exchange with one peer: inbound or outbound.

**Offer.** A proposal to send an article, by Message-ID, with `IHAVE` or `CHECK`. The receiver accepts, refuses, or defers it.

**Refused, rejected, deferred.** In the counters, *refused* articles were declined at the offer, nearly always because the site knows them. *Rejected* articles were transferred, and the site does not want them. *Deferred* articles were transferred and could not be filed; the sender should try again. Offers that the site put off are counted [on their own](metrics.md#deferred-offers). The [metrics reference](metrics.md#decisions) has the exceptions.

**Filing.** Storing an accepted article: its body in a buffer, and its history entry, article numbers and storage reference in the article store.

**Streaming.** The `CHECK`/`TAKETHIS` mode of transit, in which many offers are in flight at once. gonn uses it when the other side supports it and falls back to `IHAVE`.

**Requested subscription.** The group patterns a downstream peer asks to receive.

**Admin subscription limits.** The group patterns the operator allows a downstream peer to receive.

**Effective subscription.** What a downstream peer actually receives: groups matching both its request and its limits.

**Outbound queue.** The list of Message-IDs waiting to be sent to one downstream peer, kept for that peer's queue window (seven days by default).

**Segment.** One of the files that a longer list is split into, so that its oldest part can be deleted. There are two kinds. A segment of an *outbound queue* has a line for each article queued in up to an hour; gonn sends the newest segment first, and deletes a segment when every article in it is done. A segment of the *header file*, which searches read, has a row for each of about 500,000 articles in up to 64 MiB; gonn deletes it when all of its articles are gone.

**Group pattern.** A comma-separated list of exact names (`comp.lang.go`), hierarchies (`comp.*`), and the catch-all `*`. A leading `!` excludes. The most specific match wins; on a tie, exclusion wins.

## Storage and expiry

**Buffer.** A fixed-size circular file holding article bodies, stored as the file `<name>.cycbuff` in the storage directory. Each buffer is a member of one metabuf. INN calls it a cycbuff; gonn keeps that word for the file, its on-disk format, and the name of a failed store (`cycbuff:<name>`). The counters and `GONN_SPOOL_RESERVE` call the buffers *spools*.

**Metabuf.** An ordered group of buffers, its members, written in turn as one ring: each new article goes to the current member, and the oldest articles are overwritten first. Storage rules name metabufs.

**Current member.** The member of a metabuf that the next article goes to. Recorded in the article store.

**Ring horizon.** For each metabuf, the newest article, in filing order, that its members have overwritten. Articles in retired members filed before it become unavailable.

**Storage rule.** A group pattern that sends whole articles to one metabuf or to trash. The first matching rule wins, and the last rule must match everything.

**Trash.** A storage destination that records an article in history but discards its body.

**Retired buffer.** A buffer closed to new writes and out of its metabuf's rotation. Its articles stay readable until the ring horizon passes them, they reach their posting cutoff, or it is drained.

**Drain.** Expiring every article in a buffer at once and clearing their references.

**Ready for removal.** A retired buffer that no article refers to any more. `storage buffer remove`, `remove --automatic`, and `cleanup` delete only such buffers.

**Article store.** The directory `storage/articles.pebble`: history, article numbers, post ownership, where each article is stored, and the current member of each metabuf.

**Header file.** The directory `storage/headers/`: subject, author, date and groups of each stored article, which the searches of the web newsreader read. gonn makes it from the articles, and can make it again at any time.

**Metadata database.** `storage/metadata.sqlite`: pending controls, the last applied control messages, the creation times of groups, the counts of unknown groups and of the spam filter, with the list of its hits, and the journal of changes.

**Journal of changes.** Who changed what on the site, when, and whether it worked: the last 10,000 changes, and logins for 90 days, in `metadata.sqlite`. Not to be confused with the journal of systemd, which has gonn's log ([chapter 20](../handbook/20-admin-interface.md#the-journal)).

**History of metrics.** The file `storage/metrics-history.sqlite`: chosen metrics of the last 90 days, for the charts in the web interfaces. It has nothing to do with the history of articles ([metrics reference](metrics.md#the-history-of-metrics)).

**History.** The record of Message-IDs the site does not want again: of the articles it accepted, and of those it [rejected](nntp-responses.md#rejected-articles). An entry can outlive the article's body; that of a rejected article never has one.

**History window.** How long history remembers a Message-ID at least, 90 days by default. History is forgotten by the week of arrival, so an entry stays for up to eight days longer. The window is also how old an article may be, by its posting date, to be accepted.

**Posting cutoff.** The time at which an article's posting date becomes older than the history window. gonn rejects an article that is past it, and an article in a retired buffer becomes unavailable then.

**Expiry.** Removing stale references: weeks of history past the window, references to overwritten articles, and old queue work. gonn runs it daily.

**Flush.** Writing buffered data to disk. gonn does it in sync rounds.

**Sync round.** One pass that writes all stores out to the disk together, about once a second, and at once for a reader post ([chapter 6](../handbook/06-storage.md#the-sync-round)).

**Admission state.** Whether the site takes new articles and posts: `running`, `low_space`, `disk_full` or `failed` ([metrics reference](metrics.md#admission-state)). Readers are served in every state.
