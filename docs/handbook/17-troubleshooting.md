# 17. Troubleshooting

Each entry starts from what you see, says how to confirm the cause, and how to fix it. Start with `gonn stats`, `gonn peer status <peer>`, and the journal (`journalctl -u gonn`). For a line in the journal that is not here, see the [log messages reference](../reference/log-messages.md).

## An alert fired

These are the alerts of [`alerts.yml`](../examples/prometheus/alerts.yml). [Chapter 11](11-monitoring.md#alerts) says when each fires. The overview of the [admin interface](20-admin-interface.md#overview-do-i-have-to-do-something) shows most of them too.

| Alert | First | Then |
|---|---|---|
| `GonnDown` | `systemctl status gonn`: does it run? | [gonn is down, or restarts](#gonn-is-down-or-restarts) |
| `GonnListenerDown` | `gonn stats`: does it run, and is the listener on? | [The same](#gonn-is-down-or-restarts) |
| `GonnRestarted` | Read the last lines in the journal before each start | [The same](#gonn-is-down-or-restarts) |
| `GonnFeedStopped` | Read the `admission:` line of `gonn stats`. If it says `running`, look at the peers that send to you. | [The incoming feed stops](#the-incoming-feed-stops) |
| `GonnAdmissionStopped` | Read the `admission:` line of `gonn stats`. If it says `running` again, the log has each stop with its reason, as `admission state changed`. | [Admission paused or stopped](#admission-paused-or-stopped) |
| `GonnStoreFailed` for `cycbuff:…` | Look at the disk and the kernel log. Articles for this buffer are lost once the peers give up. | [Admission paused or stopped](#admission-paused-or-stopped), at the end |
| `GonnStoreFailed` for `queue:…` | Look at the disk and the kernel log | [A queue does not take articles](#a-queue-does-not-take-articles) |
| `GonnSyncStalled` | Look at the disk and the kernel log now. A crash would lose articles. | [Slow filing or syncs](#slow-filing-or-syncs) |
| `GonnDeferring` | Look for a failed buffer in the `admission:` line of `gonn stats` | [Articles arrive but are not accepted](#articles-arrive-but-are-not-accepted) |
| `GonnMostlyRejected` | Find the reason and the peer: usually one sends groups that you do not carry | [Articles arrive but are not accepted](#articles-arrive-but-are-not-accepted) |
| `GonnSessionsFull`, `GonnAcceptFailing` | `gonn stats`: who has the sessions? | [Connections are refused](#connections-are-refused) |
| `GonnLoginsBusy`, `GonnManyFailedLogins` | Look for `login failed` in the log: which names, from which addresses? | [Logins are refused or slow](#logins-are-refused-or-slow) |
| `GonnFreeSpaceLow`, `GonnDiskFilling` | Free some space before gonn stops taking articles | [What to free](#admission-paused-or-stopped), under `low_space`; [how much must stay free](06-storage.md#disk-space) |
| `GonnExpiryFailed` | Look for `scheduled expiry incomplete` in the log, and correct what the error names. Then run `gonn storage expire`. | [Expiry](12-maintenance.md#expiry). The alert ends as soon as that run has ended well. |
| `GonnSlowSync`, `GonnWriterSaturated`, `GonnCompactionBehind` | Look how busy the disk is, and what else uses it | [Slow filing or syncs](#slow-filing-or-syncs) |
| `GonnOutboundStuck`, `GonnOutboundBacklog` | `gonn peer status <peer>`: is the feed paused, and what failed last? | [A downstream does not receive articles](#a-downstream-does-not-receive-articles) |
| `GonnPeerRefusesEverything` | Ask its operator: do the articles come faster from another feed, or does the peer not carry these groups? The first is no fault. | [A downstream does not receive articles](#a-downstream-does-not-receive-articles) |
| `GonnArticlesLost` | `gonn stats`: which `dropped` line rises? | [A downstream does not receive articles](#a-downstream-does-not-receive-articles) |
| `GonnArticlesNotQueued` | Look at the disk: full, or failing? | [A queue does not take articles](#a-queue-does-not-take-articles) |
| `GonnModeratorMailFailing` | `gonn mail check` | [Posts to moderated groups fail](#posts-to-moderated-groups-fail) |
| `GonnControlChecksOff` | The line `control message check` of `gonn stats` has the reason | [Control messages do not do what you expect](#control-messages-do-not-do-what-you-expect) |
| `GonnWebReaderFailing` | Look for `user database failed` and `reader request failed` in the log | [The web interface for readers](#the-web-interface-for-readers) |
| `GonnSpamFilterFailing` | Report it, with the line from the log. Articles go on, but past the filter. | [Memory, restarts and failures](19-spam-filter.md#memory-restarts-and-failures) |
| `GonnSearchBehind`, `GonnSearchDamaged` | `gonn search status` | [Searches fail or find too little](#searches-fail-or-find-too-little) |
| `GonnCertificateEnding`, `GonnCertificateExpiring` | Was the certificate renewed? | [The certificate is not renewed](#the-certificate-is-not-renewed) |

## gonn is down, or restarts

`GonnDown`, `GonnListenerDown` or `GonnRestarted` fires.

```sh
systemctl status gonn
journalctl -u gonn -n 50
```

**gonn does not run.** The last line that begins with `gonn: ` says why it ended or did not start. [The next section](#administrative-commands-fail) has the usual reasons.

**gonn runs, and `GonnDown` fires.** Prometheus does not reach the metrics. `gonn stats` shows the address after `metrics HTTP`; if it is empty, set `metrics.enabled` to `true`. Then look at the firewall, and at the address in the scrape job.

**gonn runs, and `GonnListenerDown` fires.** Try the listener [from outside](11-monitoring.md#external-checks):

- No connection: `gonn stats` shows whether the listener is on. If it is, look at the firewall and the router.
- An error of the certificate: see [below](#the-certificate-is-not-renewed).
- `400` in place of `201`: too many connections are open, in all or from the address of the probe. See [Connections are refused](#connections-are-refused).

**gonn starts again and again.** Look at what comes before each start:

- `gonn: …` with an error: the start fails, and systemd tries again after five seconds.
- `panic: …` or `fatal error: …` with many lines after it: gonn has crashed. [Report it](#getting-help) with all these lines.
- Nothing from gonn, and `status=9/KILL` in `systemctl status`: something killed gonn, usually Linux for want of memory. `journalctl -k | grep -i 'out of memory'` shows it.

## Administrative commands fail

**`gonn: find the running site in /var/lib/gonn (from GONN_SITE): open /var/lib/gonn/.control-address: no such file or directory`**
The daemon is not running, or the site directory is wrong. The message names the directory and where it came from: `--site`, `GONN_SITE`, or the default, the current directory. gonn removes this file on a clean stop. Check `systemctl status gonn`.

**`... open /var/lib/gonn/.control-address: permission denied`**
You are not the daemon user. Run the command as `gonn`: `runuser -u gonn -- gonn ...` (chapter 3).

**`... belongs to user 1001, which is neither you nor root, so nothing was sent`**, or `whoever listens at ... is user 1001 ...`
The site directory is not that of your gonn, or you are not the daemon user. gonn did not send the command, since it can have a password. Look at the directory that the message names, and give the right one with `--site` or `GONN_SITE`. Run the command as `gonn`: `runuser -u gonn -- gonn ...` (chapter 3). For root the message says `neither root nor the owner of site.yaml`: then `site.yaml` has the wrong owner, or the directory is not gonn's.

**`gonn: connect to the running site in /var/lib/gonn (from --site): dial unix ...: connect: connection refused`**
The daemon crashed or was killed and left its address file behind. Start it; it cleans up.

**`gonn serve` fails with `lock /var/lib/gonn/.serve.lock: resource temporarily unavailable`**
Another `gonn serve` is running on this site. Only one may.

**`gonn serve` fails with `open buffer file ".../storage/default.cycbuff": ...: no such file or directory`** or `... invalid cycbuff file: invalid header`
A buffer file is missing or damaged. If you restored only the configuration, see chapter 13, [Restoring](13-backup-and-recovery.md#restoring).

**`gonn serve` fails with `metadata database ".../storage/metadata.sqlite": database disk image is malformed: ...`**
The metadata database is damaged, usually by a failing disk. See chapter 13, [A damaged metadata database](13-backup-and-recovery.md#a-damaged-metadata-database).

**`gonn serve` fails with `check article store ".../storage/articles.pebble": damaged: ...`**, `object size mismatch` or `file does not exist`
The article store is damaged, usually by a failing disk. gonn changed nothing. See chapter 13, [A damaged article store](13-backup-and-recovery.md#a-damaged-article-store).

**`gonn serve` fails with `... articles.pebble": in use by another process: ...`**
Another program holds the article store, usually a second gonn on a site directory with the same `paths.storage`. Find it with `fuser -v /var/lib/gonn/storage/articles.pebble/LOCK`, and stop it.

**`gonn serve` fails with `metadata database ".../storage/metadata.sqlite" is from an older gonn`**
This gonn cannot use the stored articles of the older one. It lists the files to delete, for a start with an empty history. Read [what is lost](../reference/site-directory.md#a-metadata-database-from-an-older-gonn) first.

**`gonn serve` fails with `open metadata database ...`** and `unable to open database file (14)` or `disk I/O error (4618)`, or it logs `start waits for space to open the article store`
The disk is full. Free some megabytes ([below](#admission-paused-or-stopped)).

**`gonn serve` fails with `unsupported metadata schema version`**
The database was made or upgraded by a newer gonn. Run the newer binary, or restore the stores from before the upgrade (chapter 16).

**`gonn serve` fails with `the file of mail.password-file is not there`**, or `the file of mail.password-file must be a private regular file`
The password file for the mail server is missing, or group or others can read it. The error does not have its path, since the setting may have the password itself by mistake. `site.yaml` has it. Write it again ([chapter 10](10-readers.md#set-up-moderated-groups)), or `chmod 0600` it. To start without mail, remove `server:` under `mail:` in `site.yaml`.

**`sqlite3` on a reader's database says `malformed database schema (subscriptions) - near "STRICT": syntax error`**
The database is sound; your `sqlite3` is older than 3.37. Use a newer one, from a container if the system has none ([chapter 13](13-backup-and-recovery.md#the-readers-databases-while-running)).

**`sqlite3` in a container says `unable to open database file (14)` for a database of gonn**
The directory is mounted read-only. The databases run in WAL mode, and a reader writes the `-shm` file beside them, so mount it read-write and use `sqlite3 -readonly`. If you mounted it with `:Z`, restart gonn's container too, or it can no longer open the files ([chapter 13](13-backup-and-recovery.md#the-readers-databases-while-running)).

**`gonn serve` fails with `control socket directory ... must be private and owned by the daemon user`**
The `run/` directory, or the directory of `paths.control-socket`, has the wrong owner or mode. Fix with `chown gonn:gonn` and `chmod 0700`.

## `gonn reload` fails

`reload` checks everything before applying anything. On failure it prints the reason and the running site keeps its old settings (chapter 5):

| Message contains | Cause |
|---|---|
| `changes to site data paths require a daemon restart` | You changed `paths.*`. Restart instead. |
| `buffer changes require storage commands`, `metabuf changes require storage sync` | You edited buffers or metabuf members in `storage.yaml`. Undo, and use `gonn storage` (chapter 6). |
| `storage rule "..." names buffer "..."; rules name a metabuf or trash` | A rule's `to:` names a buffer. Name its metabuf instead. |
| `invalid group pattern`, `has invalid group patterns` | A pattern in `nnrp/readers.yaml`, a peer's `allowed.yaml` or `requested.yaml`, or a storage rule. The message names the file or the rule. Valid forms: chapter 7. |
| `private key does not match public key`, `failed to find any PEM data` | The certificate or key file is wrong or half-written (chapter 4). |
| `bind ... listener: ... address already in use` | A new listener address is taken by another program, or by another listener of gonn. The error names the settings if it is gonn. |
| `must be a private regular file` | A peer's `identity.yaml`, `nnrp/readers.yaml`, the TLS key, the metrics token file or the mail password file is readable by group or others. `chmod 0600` it, owned by the daemon user. |

## The incoming feed stops

`articles accepted` stops rising; `GonnFeedStopped` fires.

1. **Is the peer connecting?** gonn does not log connections. Ask the peer, or check with `ss -tn state established '( sport = :563 )'` (Linux).
2. **Is its inbound direction active?** `gonn peer status <peer>` shows `inbound: paused` or `disabled`. A paused peer gets `400 Inbound feed temporarily unavailable` after logging in. Resume it.
3. **Does its login work?** A legacy peer has none; go on with step 4. A wrong password gets `481 Authentication rejected`; the peer's logs show it. Reset it with `gonn peer inbound set` and send the new one.
4. **TLS.** A peer connecting in plain text to the STARTTLS port without sending `STARTTLS` gets `483 Encryption required`. So does a [legacy peer](08-peers.md#when-a-legacy-feed-does-not-work) whose address gonn does not know. A peer using implicit TLS on the STARTTLS port, or the reverse, fails the handshake. Confirm which port expects which (`gonn stats`).
5. **Session limit.** The peer gets `400 Too many connections` when `GONN_MAX_SESSIONS` transit sessions are open, and `400 Too many sessions waiting for login` or `... from your address` when too many connections have not logged in yet. It gets `400 Too many connections of this peer` when it has a quarter of `GONN_MAX_SESSIONS` open itself. The connection is closed after the reply, and gonn logs `connection refused` with the address and reason, at most once per address per minute. See [Logins are refused or slow](#logins-are-refused-or-slow).
6. **Lockout.** If the peer's address failed too many logins, every login from it gets `481` for `GONN_LOGIN_LOCKOUT`, even with the right password. The journal shows `login lockout started addr=<address>`.

## Articles arrive but are not accepted

Compare `articles accepted`, `refused`, `rejected`, and `deferred`.

**Mostly `refused`.** gonn already has these articles from another feed, or has rejected them before. Normal with several upstreams.

**Mostly `rejected`.** A peer that uses `IHAVE` sees `437 Article rejected: <reason>`; a streaming peer sees only `439`. Each such article costs one transfer. After that gonn [remembers its Message-ID](../reference/nntp-responses.md#rejected-articles), except for a bad `Path`, Message-ID or framing, and for some that are [too large](../reference/nntp-responses.md#rejected-articles), and counts further offers as `refused`. So a fix from the table helps new articles only: those rejected before stay refused until one history window after they arrived.

| Reason | Fix |
|---|---|
| `article has no carried newsgroup` | [`junk`](07-groups.md#the-group-junk) is off, or the junk list has the groups. Add the groups to the catalogue (chapter 7), or ask the upstream to send only what you carry (chapter 9). A new site carries nothing. For control messages, see [below](#control-messages-do-not-do-what-you-expect). |
| `no Approved header for moderated group <name>` | You carry the group as moderated, and the article has no approval. If one peer sends many, tell its administrator that the site lets unapproved articles through. If the group is not moderated any more, run `gonn group moderate <name> false`. gonn logs one of these per peer per minute, with the group and the Message-ID. |
| `article is older than the posting cutoff` | The article is older than `articles.history-window`. Usually a backlog; nothing to do. |
| `article date is more than 24 hours in the future` | Its `Injection-Date`, or `Date` without it, is more than a day ahead of your clock. If many articles are rejected, check your server's clock at once: what a wrong clock rejects stays refused after you correct it. Otherwise the clock where the article was posted is wrong; nothing to do. |
| `article exceeds the size limit` | Larger than `articles.max-bytes`. Raise it if you want large articles. |
| `invalid article framing`, `invalid article framing, and its end is unclear` | The peer sent broken line ends. After the second, gonn also [closes the connection](../reference/nntp-responses.md#an-unclear-end-of-an-article). Tell its administrator. |
| `invalid Path tail` | The last entry of `Path` has a dot or another character that is not allowed there, usually from old posting software ([chapter 8](08-peers.md#what-the-two-do-differently)). Nothing to do. |
| `invalid ... header`, `malformed article headers`, `malformed article header name`, `article Message-ID differs from offer` | Malformed article from the peer, for example a control byte in a header, or a blank before a field's colon (`Path : x`) ([malformed headers](../reference/nntp-responses.md#malformed-headers)). Tell its administrator. |

**`deferred`.** gonn could not file the article and told the peer to retry. First look at the `admission:` line of `gonn stats`: anything but `running` defers offers (these count as `offers deferred admission stopped`, so `articles deferred` can stay at 0), and [Admission paused or stopped](#admission-paused-or-stopped) says what to do. Otherwise the journal shows `article transfer deferred` with the error. The usual cause is a failed buffer (`failed: cycbuff:<name>` in the `admission:` line). If `offers deferred store error` rises, gonn cannot read its article store: check the disk.

## Control messages do not do what you expect

First see whether gonn can check signatures, and what it did:

```sh
gonn stats --site /var/lib/gonn | grep 'control message'
gonn group control key list --site /var/lib/gonn
gonn group control list --site /var/lib/gonn
journalctl -u gonn --since '1 week ago' | grep 'group control message'
```

**An expected group did not come.**

1. `control message check: not ready` gives its reason: [switch the check on](05-configuration.md#signed-control-messages), or a [key](07-groups.md#the-keys).
2. The message is on the review list: it [waits](07-groups.md#the-review-list), for the reason in the third field.
3. The log says `a newer one was`: a newer message for the group or its hierarchy had taken effect before, and says otherwise.
4. There is no trace of it. Then it did not arrive, its signature was bad, the review list was full, or your [junk list](07-groups.md#the-junk-list) has the group. An `rmgroup` or `checkgroups` that is not genuine and names no carried group is not listed either. Look whether you have a key for the hierarchy, whether it is on, and whether its pattern selects the group. If so, ask your upstream whether [it sends you](09-subscriptions.md#asking-an-upstream-to-change-your-feed) control messages for groups you do not carry yet.

A rejected message does not come again after you have fixed the cause. Add the group with `gonn group add`, or wait for the next `checkgroups`.

**A group is gone, or came back.** The log line `genuine group control message applied` names the message and the groups. Add the group again, and its articles are back, if you do it [soon enough](07-groups.md#what-removing-a-group-does). To prevent it next time, [change the pattern of the key](07-groups.md#carry-only-a-part-of-a-hierarchy).

**A signed message waits as `cannot be checked`.** The reason follows. If the check was off, or no key was on for a new group, switch it on. gonn does not check the message again, so approve it yourself or ignore it. An algorithm that gonn does not know, such as RIPEMD-160, stays that way: compare the message with what the hierarchy publishes.

**A message waits because `the signature leaves out` a header.** The message says something else with that header than without it, and anyone on the way can have written it. The list shows the reading with the header. Compare it with the article, and approve the message only if both say what you want.

**`not applied, left for review` because of `groups.yaml`.** Run `gonn reload`, which loads your edits or says what is wrong with them. Then approve the message, or run its script.

**A counter in `gonn stats` rises:**

| Counter | Meaning |
|---|---|
| `good signature` | Normal. `genuine control messages applied` counts those that took effect. |
| `unsigned` | Normal |
| `unknown key` | A hierarchy you have no key for, [a new key](07-groups.md#the-keys), or a forger |
| `key switched off`, `wrong hierarchy` | What you set for the key |
| `bad signature` | Forged or damaged messages, or a revoked key. If all from one hierarchy fail, look at its key: `gonn group control key list` ends its line with `revoked` if it is. |
| `cannot be checked` | The check is off, or a hierarchy signs in a way that gonn cannot check. The review list has the reason. |

## Unknown groups

**Articles are missing from a new group.** They came before you created it. They stay in `junk`, or were rejected, and do not come again ([chapter 7](07-groups.md#from-the-list-to-the-decision)).

**`gonn group unknown list` does not show a group that peers send.** See whether it is there with `--all`: a group needs 3 articles of 2 authors, or a `newgroup`. Otherwise you carry it already, or `gonn group junk list` has it. Only articles that name no carried group at all count.

**`WARN articles for unknown groups are rejected although articles.junk is true`.** The log line has the reason:

| Reason | Fix |
|---|---|
| `article storage has no metabuf junk with an active buffer` | `gonn group junk enable` makes the buffer, for example after a [restore](13-backup-and-recovery.md#configuration-only-onto-a-fresh-site) without `storage.yaml` |
| `storage rule "…" uses the metabuf junk, …` | Send that rule to another metabuf |
| `the site carries a group called junk` | Take the group out: `gonn group remove junk` |

**`articles junk` rises fast.** An upstream sends much that you do not carry. Decide on the groups, and [send it your exclusions](09-subscriptions.md#tell-the-upstream-what-you-do-not-want).

## The spam filter

**An article is missing.** A reader does not find it, or a peer asks where it went, although it got `235` or `239`. Ask gonn:

```sh
gonn spam show --site /var/lib/gonn '<message-id>'
```

In the browser, enter the Message-ID on the page **Spam hits**, under **What became of an article?**. The answer is the same.

| It says | Meaning |
|---|---|
| `dropped, with a copy in the group spam` | The filter dropped it. The lines below say which check or rule. [Chapter 19](19-spam-filter.md#when-a-good-article-was-dropped) says what to do. |
| `dropped; there is no copy, or not any more` | The same. The buffer of `spam` has wrapped, or there is none. |
| `accepted, and is in …` | It is here. If a reader does not see it, look at the pattern of the account. |
| `gonn knows the Message-ID, but has no article …` | It was dropped, rejected or withdrawn, or has expired. A drop can end up here once its hits have left the list and the copy is overwritten. |
| `gonn does not know this Message-ID` | It never came. |

**The article does not come again after you have corrected the filter.** gonn remembers its Message-ID and refuses it from every peer. The author has to post it anew.

**`articles spam reported` rises, and the spam is in the groups all the same.** The checks only report until you [set them to `drop`](19-spam-filter.md#switch-a-check-to-drop). If a check says `drop` and the article was still accepted, it came from a peer with `spam filter: report` in `gonn peer status`.

**A flood gets through although `body`, `sender` and `host` are set to `drop`.** The first articles always do. If it goes on, the text, the subject or the author changes each time. Write [a rule](19-spam-filter.md#keep-something-out) for what stays the same. If all its groups are moderated, the filter [does not look at it](19-spam-filter.md#moderated-groups).

**`gonn config set spam.<check> drop` is refused: `article storage has no metabuf spam with an active buffer`.** Use `gonn spam mode <check> drop`, which makes the buffer, or the page **Checks and limits** in the browser.

**`WARN no copy of a dropped article is kept in the group spam`,** or `WARN the spam filter drops articles without keeping copies in the group spam` at the start or at `gonn reload`. Somebody wrote `drop` into a file by hand, or removed the buffer. Run `gonn spam mode <check> drop`, or `gonn spam rule set <name> --action drop`, or press **Make the buffer…** on the page **Checks and limits**. If the error names a storage rule that uses the metabuf `spam`, send that rule to another metabuf.

**`gonn spam list` shows `(gone)`.** The article is no longer in its buffer, or it was a post that gonn refused. Of these it keeps no copy. `(unreadable)` is something else: the article is here, but the disk does not give it. `gonn spam test '<message-id>'` shows the error.

**`gonn spam test <file>` says `expected one Path header`.** The file has to hold a complete article, with `Path`. A post that has not been sent has none: add a line such as `Path: not-for-mail`.

**The rules cannot be changed, or `gonn reload` names `spam-rules.yaml`.** Somebody edited the file. The message names the rule and the error. Correct the file and run `gonn reload`. Until then the old rules are in force, but gonn does not start with such a file. The browser refuses changes too, and says so.

## A downstream does not receive articles

`gonn peer status <peer>` and the `outbound <peer>` lines of `gonn stats`:

| What you see | Cause and fix |
|---|---|
| `outbound: paused` | Resume with `gonn peer resume <peer> outbound`. |
| `outbound: disabled` | No outbound agreement. Create one (chapter 8). |
| `waiting` grows, `accepted` and `refused` do not move | gonn cannot connect, log in, or verify TLS. Look for `outbound connection failed` in the log, which gives the reason; it is repeated once an hour. Test by hand with `openssl s_client` (chapter 8), check the address, TLS mode, `--tls-name`, `--tls-ca`, and the password, and ask the peer what its logs show. |
| The same with a [legacy peer](08-peers.md#when-a-legacy-feed-does-not-work) | The log has the reason too: the peer wants a login (`480`) or TLS (`483`), or does not know your address (`502`). The articles wait until that is corrected. |
| `outbound last failure` in `gonn peer status` has the step `timeout` or `session` | The peer takes the login and then does not answer, or closes the connection. Look for `outbound session failed` in the log. Its operator has to look: often its disk hangs, or a firewall or proxy between you cuts connections. |
| `dropped expired` or `overwritten` rises (`GonnArticlesLost`) | Articles left the queue before the peer could get them, and it gets them only from its other feeds. It was away for longer than its [queue window](08-peers.md), or takes less than comes in. `overwritten`: the buffer is too small for the time that the articles wait ([chapter 6](06-storage.md)). |
| `dropped malformed` rises | An article cannot be forwarded as it is. `cannot forward retained article` in the log has its Message-ID and why. The others go on. |
| `waiting` stays 0, nothing sent | Nothing matches the subscription. `gonn peer subscription show <peer>`: both limit and request must select the groups. A new peer selects nothing. |
| `refused` rises, `accepted` does not | The peer already has the articles, or does not carry the groups. |
| `deferred` rises | The peer asks to retry later; usually its storage. |
| The peer gets articles back that it sent | The peer is not named after its Path identity, and `--path-identity` does not give it (chapter 8). `gonn peer status` shows the identities gonn looks for. |

Once the cause is fixed, gonn connects within about two seconds and sends the most recent part of the queue first.

## Readers see no groups, or empty groups

| What the reader sees | Check |
|---|---|
| No groups at all | `gonn reader list`: the account has no group patterns. Set them with `gonn reader groups`. |
| A group is missing | Is it carried (`gonn group list`)? Do the account's patterns select it (chapter 7)? |
| `411 No such newsgroup` | Same as above: hidden or not carried. |
| The group is listed but empty | Articles have not arrived since the group was added, or the buffer has wrapped past them. Check retention (chapter 12). |
| `430` for an article listed earlier | It has been overwritten or cancelled since. |
| `481 Authentication rejected` | Wrong password, account disabled, or the reader's address is locked out after repeated failures ([Logins are refused or slow](#logins-are-refused-or-slow)). If the journal logs the failure with `service=transit`, the newsreader did not send `MODE READER` first ([chapter 10](10-readers.md#newsreaders-must-send-mode-reader)). |
| `502 Transit service only` after `MODE READER` | `reader.enabled` is off. |
| `480 Authentication required` in the middle of a session | The account was disabled, rotated, or removed. |
| Connection refused | The NNTP listeners are off or on another address: `gonn stats` lists their addresses. |

## Posts are rejected

The reader sees `441 Posting failed: <reason>`:

| Reason | Cause |
|---|---|
| `posting is prohibited in one or more destinations` | A group is not carried or not allowed for the account |
| `posts per hour are limited to <n>; ...`, `posts to moderated groups per hour are limited to <n>; ...` | The account reached a [post limit](10-readers.md#post-limits). The reader can post again at the time given, which is in UTC. If the account needs more, use `gonn reader limit <name>`. If the reader did not post that much, change the password: somebody else has it. |
| `you do not moderate <group>` | The post has an `Approved` header, and the account does not moderate that group. For a moderator, add the group with `gonn reader moderates <name> <patterns>`, which replaces the old patterns. Anyone else must remove the header. |
| `Approved is only allowed in a post to a moderated group` | None of the groups is moderated here. Remove the header, or mark the group with `gonn group moderate <group> true`. |
| `invalid Approved header`, `duplicate Approved header` | The header must appear once and hold a mail address, such as `Approved: mona@example.net`. |
| A text about the mail server, mail, or a moderator address | The post could not be mailed to the moderator: see [below](#posts-to-moderated-groups-fail). |
| `post exceeds the crosspost limit` | More groups than `articles.crosspost-limit` |
| `the post quotes more than 8 levels deep; remove old quotations` | A line begins with more than eight `>`. The reader must take out the oldest quotations. The limit cannot be changed. |
| `set path-identity to a fully qualified site name ...` | `path-identity` is still the placeholder `gonn` (chapter 5) |
| `post has no retaining storage destination` | The storage rules send these groups to `trash` |
| `article exceeds the size limit` | Larger than `articles.max-bytes` |
| `article does not fit in buffer` | Larger than a buffer its storage rule writes to; use larger buffers ([chapter 6](06-storage.md)) |
| `invalid article framing`, `invalid article framing, and its end is unclear`, `missing header and body separator` | The newsreader sent broken line ends, or no empty line after the header |
| `Message-ID exceeds 250 octets with the configured path-identity` | `path-identity` is too long for gonn to generate a Message-ID |
| `article is older than the posting cutoff`, `post date is too far in the future` | The first: the post came with a `Message-ID` and a `Date` older than `articles.history-window`, usually because a moderator approved a very old post. gonn takes other posts with an old `Date`. The second: `Date` is more than a day ahead, so the reader's clock is wrong. |
| `the same text was posted too often`, `binaries are not accepted in one or more of the groups`, `this site does not accept the post` | The [spam filter](19-spam-filter.md#posts-of-your-own-readers) refused the post: `spam.body`, `spam.binary`, or one of your rules is set to `drop`. `gonn spam list --account <name>` says which. For a bot that posts the same text again and again, add a [rule](19-spam-filter.md#let-something-through) with the action `accept`. |
| `Message-ID is already known` | The article is here already, usually because the first attempt worked or another moderator approved the post. Nothing to do. Or a peer sent an article with this Message-ID and gonn rejected it, for example an unapproved copy; then post it under a new Message-ID. |
| `target has no active ownership for this account` | A cancel or supersede from another account, or after the ownership window. In a moderated group, the article belongs to the account that [posted it approved](10-readers.md#accounts-that-moderate). |
| `expected a cancel or supersede targeting another Message-ID`, `reader post cannot combine Control and Supersedes`, `unsupported reader Also-Control header` | The post has a `Control` header other than a valid cancel, or a combination that gonn does not take |
| `expected one ... header`, `expected at most one Path header`, `duplicate ... header`, `invalid ... header` | The named header is missing, repeated or wrong; often a `From` without a mail address |
| `reader credentials are no longer valid` | The account was disabled, rotated or removed during the post |
| `malformed article headers`, `malformed article header name` | The newsreader sent a control byte, an 8-bit byte or a blank in a field name, or a blank before a colon (`Subject : x`) ([malformed headers](../reference/nntp-responses.md#malformed-headers)) |
| `post contains an existing injection trace` | The client sent `Injection-Info`, `Xref`, or a `.POSTED` path; usually a re-posted article |
| `Posting temporarily unavailable` | Admission is paused or stopped (the `admission:` line of `gonn stats`), a storage error (`local post deferred` in the journal), or the sync round that the post waited for failed to sync a buffer, the article store or `metadata.sqlite` (`local post not synced`). In the last case the post was filed but not confirmed, and a retry gets `441 Posting failed: Message-ID is already known`. |

## Posts to moderated groups fail

The reader sees one of these reasons after `441 Posting failed:`. The journal has a line for each, with the step and the mail server's reply:

```sh
journalctl -u gonn | grep 'post not sent to the moderator'
```

| The reader sees | What to do |
|---|---|
| `this site does not send mail to moderators` | Mail is off. [Set it up](10-readers.md#set-up-moderated-groups), or tell readers that they cannot post to moderated groups here. |
| `this site has no moderator address for <group>` | `gonn moderators address <group>` says why. Add a line for the group with `gonn moderators set`. |
| `the mail server cannot be reached; try again later` | Run `gonn mail check`. The mail server is down, `mail.server` has the wrong host or port, or a firewall blocks the connection. |
| `the mail server cannot be used; try again later` | Run `gonn mail check`. At the step `tls`, the server does not offer `STARTTLS`, or its certificate is wrong or expired. At `login`, the username or password is wrong, or the server does not offer `AUTH PLAIN`. After replacing the password file, run `gonn reload`. |
| `the mail server did not take the post` | The log has the server's reply. At the step `sender`, the account may not send as `mail.from`: use one of its own addresses. At `recipient`, the server refuses the moderator's address: correct the list. At `message`, it refused the mail itself, often as spam. |
| `the mail server does not take 8-bit text, and the post has some` | Only with plain mail. Switch the group to [wrapped](07-groups.md#wrapped-or-plain-mail), or use a mail server that offers `8BITMIME`. |
| `the mail server did not answer in time; try again later` | The server took longer than `mail.timeout`. Run `gonn mail check`. A mail server on port 465 gives this too: use port 587. At the step `wait`, four other mails held all places. |
| `the mail server did not confirm the post; the moderator may have got it` | See the next entry. |
| `the post cannot be sent by mail` | The log names the reason. |

**A moderator gets the same post twice.** The connection to the mail server broke, or the time ran out, after gonn had sent the whole mail. gonn cannot know whether the server took it, so it tells the reader, who posts again. If the reader's program leaves the `Message-ID` to gonn, the second mail has another one. The moderator should approve only one of the two. If it happens often, look at the mail server, and raise `mail.timeout` if the log says `out of time`.

**The reader got `240`, but the article never appears.** The mail server took the mail. What happened then, gonn does not know:

1. The moderator has not decided yet, or declined the post. Ask them.
2. The address is wrong or its mailbox is full. Look for an error mail in the mailbox of `mail.from`.
3. The mail was taken for spam. Send a test to an address you read with `gonn mail check --to <address>` and look at the result. Check with your mail provider that SPF and DKIM are set up for the domain of `mail.from`: both forms of the mail come from it.
4. The moderator cannot read wrapped mail. Send them the [handout](../handouts/moderators/approving.md), or [switch the group to plain mail](07-groups.md#wrapped-or-plain-mail).
5. The moderator posted it at another site, and the article has not reached you. Check that a peer sends you the group.

**Newsreaders show a moderated group as closed (status `n`), although mail is set up.** Status `m` needs both `mail.server` and an address for the group:

```sh
gonn config show --site /var/lib/gonn | grep -A 6 '^mail:'
gonn moderators address --site /var/lib/gonn comp.lang.c.moderated
```

If both are there, the newsreader shows an old list: fetch the group list again. Status `m` does not show that the mail server works; `gonn mail check` does.

## The management API or web app

This table is for peers who manage their subscription. [The next section](#the-web-interface-for-readers) is for readers, and [chapter 20](20-admin-interface.md#when-something-does-not-work) has a table for the admin interface; the first four rows hold for all.

| Status | Cause |
|---|---|
| Connection refused | `web.enabled` is off, or the address is not reachable. `gonn stats` shows `management HTTPS`. |
| The connection is closed at once, without a status | Too many connections are open, in all or from that address. The journal has `web connections refused`, and [chapter 15](15-security.md#web-connections) the limits. |
| `404` | The address is wrong: the subscription app is at `/peers/`, and `/` links to all that is there. Or the app is off; see `web.peers`, `web.readers` and `web.admin`. |
| `400 HTTPS required` or "Client sent an HTTP request to an HTTPS server" | The client used `http://`. |
| `401` | Wrong login, the login was removed, or a reader login was used. |
| `429` | The client's address is locked out after repeated failed logins; `Retry-After` gives the lockout time in seconds. |
| `503` | Four password checks were busy for 20 seconds (`web.login-wait`), or the service is stopping. Retry. |
| `403` | The login belongs to another peer. |
| `412` | Read the subscription again before saving. |

See the [management API reference](../reference/management-api.md) for all codes.

## The web interface for readers

An error has a `code` beside its status; the [reader API reference](../reference/reader-api.md#errors) has all of them.

| What you see | Cause and fix |
|---|---|
| "No connection to the server" in the newsreader | The browser does not reach gonn. The reader can go on with what is loaded, and the app sends the marks when the connection is back. If it stays for one reader, look at his network; if for all, at gonn and the proxy. |
| The keys do nothing in the newsreader | The reader turned them off: **Settings**, "Use letters, digits and signs as keys". Space, Enter and the arrows always work. |
| A group has unread articles in the list, but its menu is empty | The articles were cancelled or have expired. The app corrects the count when it has loaded the empty menu. Look at the list again. |
| `404` for `/readers/` and every call | `web.readers` is off. |
| `401` `login_failed` with the right password | The account is disabled, or the password was changed. `gonn reader list` shows it. The peers' logins do not work here. |
| `401` `no_session` for a reader who was logged in | The session ended: 30 days without use, a new password, or the account was disabled meanwhile. The reader logs in again. If it happens at once after each login, the client or the proxy drops the cookie: it goes only over HTTPS, and only to paths below `/readers/`. |
| `429` `locked_out` for one reader | Too many wrong passwords from that address, maybe in a newsreader, since [all logins count together](#logins-are-refused-or-slow). |
| `429` `locked_out` for many readers at once | They are behind a reverse proxy that `web.trusted-proxies` does not name. The log has the proxy's address in every `login failed` line. [Name it](05-configuration.md#behind-a-reverse-proxy). |
| `403` `other_site` for every change, while reading works | The reverse proxy does not pass on `Host` as the browser sent it. |
| Some articles are not found by their Message-ID, all others are | The reverse proxy changes `%2F` in paths. An answer in HTML and not in JSON comes from the proxy. |
| `413` in HTML for a long post | The proxy's limit for bodies is too low. |
| Any error page from `500` to `504` in HTML, not in JSON | It comes from the proxy, which cannot reach gonn, does not accept its certificate, or gives up too early. The error log of the proxy says which. |
| `429` `too_many_requests` | More than 8 requests of one reader at once, over all devices. The app or program should wait and ask again. |
| `503` `busy` | Too many requests of all readers at once: 64, or 32 for a reader who has one running already. Now and then it does no harm. If it stays, look at the time for a menu and at the disk. |
| `500` `internal` for one reader | Usually a damaged database. The log has `user database failed` with the file: [repair it](13-backup-and-recovery.md#a-damaged-user-database). |
| `500` `internal` for all readers | The disk is full or failing, or the daemon user may not write to `storage/users/`. The log has the error. |
| `403` `post_refused`, `group_refused`, `429` `post_limit`, `503` `mail_failed` | As over NNTP; the text has the reason ([Posts are rejected](#posts-are-rejected), [Posts to moderated groups fail](#posts-to-moderated-groups-fail)). |
| `403` `no_post_identity` | The reader has not set a name and address for posts yet. |
| New articles look read, or old ones unread | The article store (`storage/articles.pebble`) or the reader's database was replaced by a copy or began empty. gonn knows read articles by their numbers. |
| A group shows unread articles, but its menu is empty | The unread articles are gone, or [rules](../reference/reader-api.md#hidden-articles) hide them. Marking the group read ends it. |

## Searches fail or find too little

Readers search by subject and author only; a word from the text of an article is never found ([chapter 10](10-readers.md#searching)). If something else is wrong, start with:

```sh
gonn search status --site /var/lib/gonn
```

| What you see | Cause and fix |
|---|---|
| `403 Too many searches at once; try again later` in a newsreader, `503` `busy` for a search on the web | The search waited 10 seconds for others. An account has one at a time, and the site four in the web newsreader and four with `XPAT`. Try again. If it stays, an account may be sending `XPAT` all the time, or its program takes the results very slowly: that blocks only the other searches of the same account. |
| `403 Too many large requests at once; try again later` in a newsreader | It asked for the headers or the numbers of more than 1,000 articles, and waited 10 seconds for [its turn](../reference/nntp-responses.md#long-ranges). Several accounts load large groups, or the same account searches with `XPAT`. Try again. |
| The web newsreader says "The server can search only one group at a time now", or a program gets `409` `group_needed` | There is no complete header file: `complete: no`. Search is off, or gonn is making the file. The reader can name one group meanwhile. |
| `state: rebuilding` | gonn is making the file, and there is no other. A reason says why the last one was deleted, for instance that it was from another version of gonn, which is no damage. Wait; `behind articles` goes down. |
| `state: paused; reason: low free space: ...` | The disk is too full. With `complete: yes`, searches still work, but miss the newest articles. [Free space](#admission-paused-or-stopped); gonn goes on by itself. |
| `state: paused; reason: there is no room for the header file: ...` | gonn has no complete file, and what is missing would take space that it needs for articles. It goes on taking them. Free as much as the reason says, and gonn begins by itself. |
| `state: paused; reason: there was no room for the header file, and gonn tries again at ...` | The disk filled up while gonn made the file, so gonn deleted what there was of it. When you have freed space, wait, or run `gonn search rebuild` to begin at once. |
| `state: failed; reason: ...` | The file could not be read or written. gonn tries again every minute. Correct what the reason names, often an owner, a mode or a failing disk. If that does not help, run `gonn search rebuild`: it makes a new file, whatever is wrong with the old one. |
| `damaged blocks` or `missing segments` above 0, or `GonnSearchDamaged` fires | Searches skip these parts and find the rest. gonn makes the file again by itself, at most once in 24 hours, and tries again after an hour if there was no room. If it happens twice, check the disk. To repair it at once, run `gonn search rebuild`. |
| `unreadable articles` above 0 | The disk failed to read these articles from the buffers for a minute, so searches do not find them. Check the disk. When it works again, run `gonn search rebuild`. |
| `lag` of minutes in the state `following` | Peers send faster than gonn follows. It catches up by itself. |
| An old article is missing, although the file is complete | Its body has been overwritten, or it was cancelled. |

**`gonn search rebuild` fails for lack of room:**

```text
gonn: there is no room for a second header file: it needs 173 MiB, and gonn can write 100 MiB before it takes no more articles; gonn search disable deletes the old file, and gonn search enable then makes a new one
```

The old file stays in use while the new one is made, so there must be room for both. Free some space, or do what the message says. Then searches on the web cover one group at a time until the new file is complete.

**The log says `the new header file is given up, the old one stays in use`.** The space ran short during a rebuild, the new file could not be written, or it lacks more articles that cannot be read than the old one; the line has the reason. A rebuild that you asked for is not tried again. Free space and run the command once more.

## Logins are refused or slow

Peers or readers report `481` with the right password, logins that take seconds, or `400` greetings. Look in the journal:

```sh
journalctl -u gonn --since '1 hour ago' | grep -E 'logins? (failed|lockout|find)'
```

| What you see | Cause and fix |
|---|---|
| `login lockout started addr=<address>` | The address failed `GONN_LOGIN_LOCKOUT_AFTER` logins within `GONN_LOGIN_WINDOW`. Every login from it, on every service, gets `481` (management `429`) until `login lockout ended`, after `GONN_LOGIN_LOCKOUT`. gonn has no command to lift it early; a restart clears all counts. At most 5 failures of one name count, so look in the `login failed` lines before it for several names: clients with old passwords behind a shared NAT, or somebody guessing. |
| Many `login failed` lines for one `user=` from many addresses | Someone is guessing that name. Its logins wait up to `GONN_LOGIN_MAX_DELAY`, but are never refused. The real owner's next success clears the count. |
| Logins answered after a few seconds | The address or the name has more than `GONN_LOGIN_DELAY_AFTER` recent failures. Then several logins for one name from one address also wait for each other. |
| `400 Authentication temporarily unavailable` | All four password checks were busy until the session's login deadline. Many logins at once, or a guessing attack. Or the name failed often from this address, and a later login for it took the place of this one in the line: look for `login failed` lines and a device with an old password. After the first login that succeeds, the others get in at once. |
| `GonnLoginsBusy` fires, or `logins find no free place` in the log | All places for password checks are taken, again and again for more than 10 minutes. Users with the right password are refused. If there are many `login failed` lines too, somebody is guessing: keep their addresses out with the firewall or [fail2ban](15-security.md#fail2ban). |
| `GonnManyFailedLogins` fires | More than 200 logins failed in an hour. `gonn stats` shows on which service (`logins … failed`), and the `login failed` lines who. Many names, or many addresses for one name: somebody is guessing. The same few names from the same addresses: devices with an old password, whose owners you can tell. |
| `400 Too many connections of this account` in a newsreader | The account has 16 sessions (`reader.max-sessions-per-account`): one newsreader with many connections, or several programs. Set fewer connections in the newsreader, or raise the limit; it takes effect at once. Sessions of a program that was cut off count for up to three minutes. |
| `400 Too many connections of readers` | All readers together have three quarters of `GONN_MAX_SESSIONS`. Raise it. |
| `400 Too many sessions waiting for login from your address` | `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` connections from that address (IPv6: its /64) have not logged in. Many clients behind one address may need a higher value. |

[Chapter 15](15-security.md#logins) explains the limits. The settings are in the [environment reference](../reference/environment.md#login-failures).

## Connections are refused

`GonnSessionsFull` or `GonnAcceptFailing` fires, or peers and readers cannot connect.

**Nearly all sessions are taken.** `gonn stats` shows who has them:

```sh
gonn stats --site /var/lib/gonn | grep -E '^nntp (sessions|connections)'
```

- Many in `nntp sessions reader` or `peer`: the site has grown. Raise [`GONN_MAX_SESSIONS`](../reference/environment.md#concurrency) and restart gonn.
- Many in `nntp sessions login`: connections that never log in, by a scanner or a client that is set up wrong. They get at most half of the sessions, and gonn closes each after 20 seconds ([`login.deadline`](../reference/site-yaml.md)). The `connection refused` lines in the log have addresses.

`nntp connections refused` counts [each reason](../reference/metrics.md#refused-connections).

**gonn cannot accept connections.** The log has `cannot accept connections` with the error. If it is `too many open files`, compare `process_open_fds` with `process_max_fds` in the metrics. The [service unit](../examples/systemd/gonn.service) sets the limit with `LimitNOFILE`; raise it there and restart gonn. If gonn has far more files open than it has sessions, web connections and stores, please report it.

## Slow filing or syncs

`GonnWriterSaturated`, `GonnSlowSync` or `GonnCompactionBehind` fires, peers see slow replies, or reader posts take long.

1. Check the disk: `iostat -x 5` on Linux. High utilisation or latency on the site's disk is the cause.
2. Writer busy near 100 %: the article store is the bottleneck. Faster disk; raise `GONN_WRITE_BATCH` (chapter 14).
3. Slow syncs only (`spool <name> sync p99`, `database articles sync p99`, `sync round p99`): the disk is slow, or another program competes for it. A reader post waits for one sync round, so slow rounds make slow posts; replies to peers do not wait for the round, only for the sync of the article store, which holds up new articles. `sync round waiting` (`gonn_sync_round_waiting`) that stays above zero shows posts held up this way; it falls to zero once rounds finish again.
4. `article store compaction debt bytes` that grows for hours (`GonnCompactionBehind`): the disk cannot keep up with the article store ([chapter 11](11-monitoring.md#the-article-store)).
5. On macOS, syncs are much slower than on Linux by design (chapter 14).

**`GonnSyncStalled` fires, and `sync round overdue seconds` in `gonn stats` grows.** A sync hangs, and no other store is synced meanwhile. `WARN sync takes long store=<store>` in the log names it. gonn goes on taking articles for a while, up to about `GONN_SPOOL_RESERVE` (64 MiB) for each buffer. Until the round ends, a crash of the system or a power loss can cost them, although the peers believe them delivered. Reader posts wait.

1. Look at the disk, its controller, and the kernel log (`dmesg`, `journalctl -k`). For a network or virtual disk, look at the server behind it.
2. Once the disk works again, the round ends by itself, and gonn needs no restart. If the sync ends with an error, that store has failed ([below](#admission-paused-or-stopped)).
3. If you cannot repair the disk soon, stop the feed first, with `gonn peer pause <peer> inbound` for each peer that sends.

## The certificate is not renewed

`GonnCertificateEnding` or `GonnCertificateExpiring` fires, or clients report an expired certificate.

1. `certificate ends` in `gonn stats` is the first end in the chain that gonn uses, and `openssl s_client ... | openssl x509 -noout -enddate` shows what clients see. They differ if a proxy or stunnel is in between.
2. Check the files at `tls.certificate` and `tls.key`: are they the renewed ones?
3. The journal shows `TLS certificate refresh failed` if gonn could not load them. Fix the files, then `gonn reload`.
4. Check that the renewal hook ran (chapter 4).

## Admission paused or stopped

`GonnAdmissionStopped` fires, offers are deferred (`436`, `431`) and posts get `441 Posting temporarily unavailable`, although the peers and readers did nothing wrong. The `admission:` line of `gonn stats`, and `gonn_admission_state` in Prometheus, say why:

```sh
gonn stats --site /var/lib/gonn | grep '^admission'
```

The [metrics reference](../reference/metrics.md#admission-state) explains the states, and what goes on in each. Here is what to do.

**`admission: low_space; reason: low free space: <dir> has <n> free, below <min>`.** A filesystem holding the article store, `metadata.sqlite` or a peer queue has less than `GONN_MIN_FREE` free. Nothing is lost; gonn paused before the disk filled.

1. `df -h <dir>` shows what gonn sees.
2. Free space: `gonn storage buffer cleanup` deletes retired buffers that have emptied, and `drain` empties one at once (chapter 6); clear long queues of peers that will not return (`gonn peer purge`); `gonn storage expire` clears old history and queue entries. Expiry keeps running while paused.
3. Admission resumes by itself within one sync round of the space returning. It needs a little more than the minimum, 1.1 GiB if that is 1 GiB. Until then the reason says `gonn goes on at <size>`, and gonn stays paused [as long as that takes](../reference/environment.md#free-space). It logs `admission state changed state=running reason="enough free space: …"`.
4. On ZFS or Btrfs, the buffers can be what fills the filesystem ([Copy-on-write filesystems](06-storage.md#copy-on-write-filesystems-zfs-and-btrfs)). Give the storage a reservation or a filesystem of its own.

**`admission: disk_full; reason: out of space: article store: no space left on device`.** The filesystem of the article store has less than 10 MB free, or the store found no space for a write. This happens when the disk filled faster than the free-space check could see, or when that check is off (`GONN_MIN_FREE=0`). No acknowledged article is lost. An article that was being filed waits, so its peer may get no reply, or `400` and a closed connection; it offers the article again later. Reading goes on.

1. Free at least 20 MB, better much more. Delete files that do not belong to gonn first, such as old logs and backups. Then do what `low_space` says above. **Never delete anything in `articles.pebble`**, however old a file looks.
2. `gonn storage expire` works, but may free little: the buffers never shrink, and history goes by whole weeks. `gonn storage buffer cleanup` frees whole buffers.
3. The state ends by itself about a second after the space is back, without a restart. If less than `GONN_MIN_FREE` is free, it becomes `low_space`.
4. `storage buffer drain`, `storage buffer retire`, `reload` and the commands that change groups, readers or moderators may give up while an article waits for space. They then change nothing, and say that an article or a post being filed cannot be finished. Free some space and repeat the command.
5. Queued articles still go to the peers, and `gonn peer purge` works and frees space. An article that gonn has accepted but cannot queue is missing for that peer ([below](#a-queue-does-not-take-articles)). If you restart gonn while the disk is full, it may offer delivered articles once more, and the peer refuses them.
6. You may stop gonn in this state. But **a start needs a little free space**. Without any, gonn logs `start waits for space to open the article store` and goes on when there is some, or it fails with `open metadata database … unable to open database file (14)` or `disk I/O error (4618)`. Free some megabytes and start it again.

To avoid this, keep the filesystem below 80 % full ([chapter 6](06-storage.md#disk-space)).

**`admission: disk_full; reason: article store: too many open files`.** The disk has space, but gonn cannot open more files. It takes no new articles until it can, and needs no restart. Raise the limit of open files (`LimitNOFILE` in the systemd unit) or lower the number of sessions. `too many open files in system` means the limit of the whole machine. While no file is free, `gonn` commands fail too, and the journal has `WARN control socket cannot take a connection`. They work again as soon as files are free.

**`admission: failed; reason: article store failed; failed: articles (<error>)`**, or `metadata database failed; failed: metadata (<error>)`. gonn could not sync that store, a write to it failed with an I/O error or on a read-only filesystem, or gonn read damaged data from it. It may have lost data it believed written, so admission stops and expiry skips its writes (`gonn storage expire` reports it). The journal has `ERROR admission state changed state=failed` with the store and the error.

1. Check the disk and the kernel log (`dmesg`, `journalctl -k`) for I/O errors or a filesystem remounted read-only.
2. If the error is `article store is damaged: …` or `database disk image is malformed`, the file itself is damaged, and a restart alone does not help: see chapter 13, [A damaged article store](13-backup-and-recovery.md#a-damaged-article-store) or [A damaged metadata database](13-backup-and-recovery.md#a-damaged-metadata-database).
3. Fix the cause, then restart gonn. Only a restart ends `failed`. gonn recovers as after a power loss (chapter 13).

**`failed: cycbuff:<name> (<error>)` with `admission: running`.** `GonnStoreFailed` fires. A sync of that buffer failed, or a write to it failed with an I/O error or on a read-only filesystem. The buffer takes no more writes until a restart, and filings to it are deferred. Its articles stay readable. The journal has `ERROR sync failed store=cycbuff:<name>`; for a failed write the error starts `buffer write failed`. Check the disk as above, then restart. A buffer write that fails for lack of space (`ENOSPC`) only defers that filing and does not fail the buffer.

**`failed: queue:<peer> (<error>)` with `admission: running`.** `GonnStoreFailed` fires. gonn cannot write or sync one peer's queue: see the [next section](#a-queue-does-not-take-articles).

**`WARN free space unknown store=… path=…`.** gonn could not read the free space of a store's filesystem. It leaves that store out of the check until the reading succeeds again, so the pause cannot protect it meanwhile. If the filesystem had too little space when gonn last read it, gonn stays paused, and the reason says `had <n> free and cannot be read now`. Correct the error in the log line; gonn goes on by itself.

## A queue does not take articles

`GonnArticlesNotQueued` fires: `outbound <peer> not queued` in `gonn stats` rises. gonn has accepted these articles, but this peer gets them only from its other feeds. Other peers, readers and filing go on, and so does the delivery of what is already queued.

```sh
gonn stats --site /var/lib/gonn | grep -E '^admission|not queued|waiting'
journalctl -u gonn | grep -i 'outbound queue'
```

| What you see | Cause | What to do |
|---|---|---|
| `WARN append outbound queue after article acceptance … no space left on device`, once | The disk is full | Free some space, as for `disk_full` above. Queuing resumes by itself, with `INFO outbound queue appends resumed` |
| `ERROR outbound queue failed, queuing stopped until a restart`, and `failed: queue:<peer> (<error>)` in the `admission:` line | A write or a sync failed with an I/O error, or the filesystem is read-only | Check the disk and the kernel log, then restart gonn. Only a restart ends it |
| `WARN append outbound queue after article acceptance` for every article, and `waiting: unknown (<error>)` | The queue's directory cannot be read, or its newest file not written, for example because they belong to another user | The error names the file. Correct its owner and mode ([reference](../reference/site-directory.md)). gonn tries again with each article and needs no restart |

**`WARN outbound queue has lines that cannot be read, they are skipped`.** A part of the named file is damaged. gonn skips it and delivers the rest, and you need to do nothing for the queue. But a disk that damages one file may damage others: check it.

**`ERROR outbound queue cannot read a file, its articles wait there until a restart`.** gonn cannot read the named file at all, for example after an I/O error or because it belongs to another user. The rest of the queue goes on, and new articles go into another file. Those in the named file do not count as waiting. Check the disk and the kernel log, or correct the owner and mode, then restart gonn: it tries to read the file again. If you can do without these articles, leave the file: expiry deletes it when it is past the queue window, and `gonn peer purge`, which also drops the other waiting articles, at once.

To see what waits for a peer, read the files with `less`; the [reference](../reference/peer-files.md#the-queue) explains the lines. Do not change them while gonn runs.

## Getting help

When you ask for help, include:

- the output of `gonn version`;
- `gonn stats`;
- `gonn peer status` for the peers involved;
- the journal around the time of the problem;
- your `site.yaml` with secrets removed.

## See also

- [Monitoring](11-monitoring.md)
- [NNTP responses reference](../reference/nntp-responses.md)
- [Configuration](05-configuration.md)
