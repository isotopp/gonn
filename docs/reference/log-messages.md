# Log messages reference

Every message that gonn writes to its log, with its level and its fields, and what to do about it. [Chapter 11](../handbook/11-monitoring.md#logs) says how to read the log and which messages to watch. To find a line from the journal here, search this page for the words after the level.

## A line

```text
2026/12/14 15:06:33 WARN login failed service=reader user=mallory addr=127.0.0.1:563
```

A line has the time, the level, the message, and then the fields as `name=value`. A value with a blank or a quote is in quotes. What comes from an article, such as the scope of a `checkgroups`, is cut to 200 bytes and then ends with `…`; only a Message-ID, of at most 250 bytes, is always whole. In the tables, `…` stands for a part that differs from line to line. A line has a field only where it applies; the tables name all that a message can have.

| Level | Meaning |
|---|---|
| `INFO` | Normal, or good news |
| `WARN` | Something did not work. gonn goes on, and often tries again |
| `ERROR` | Something stays broken until you act, or until a restart |
| `DEBUG` | Not shown. gonn has no setting for the level. See [Messages that are not shown](#messages-that-are-not-shown) |

These fields mean the same in every message:

| Name | Holds |
|---|---|
| `error`, `reason`, `why` | The cause, in most cases with the file or the address it is about |
| `message-id` | The Message-ID of the article |
| `peer` | The name of the peer, as in `gonn peer list` |
| `group` | The newsgroup |
| `account` | The `account-id` of a reader account. [Chapter 11](../handbook/11-monitoring.md#logs) says how to find the name |
| `file`, `path`, `directory`, `dir` | A file or directory |
| `took` | How long it took |

## Start and stop

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `runtime settings` | `INFO` | `…`, one for each runtime setting | The [runtime settings](environment.md) in use, at each start. Nothing to do. |
| `settings sources` | `INFO` | `…`, one for each setting | Where each setting comes from: `site.yaml`, a variable, a flag or the default. At each start and `reload`. Nothing to do. |
| `site.yaml migrated` | `INFO` | `from`, `to`, `change` | gonn brought an older `site.yaml` to the [current version](site-yaml.md#version). One line for each change. Nothing to do. |
| `site.yaml migrated; the original is kept` | `INFO` | `copy` | Follows it, with the name of the copy. Delete the copy when you will not go back to the older gonn. |
| `site.yaml migrated; an older copy was there and was kept as it was, so this original is not kept` | `WARN` | `copy` | A copy from an earlier migration has the name already. The file from just before this migration is lost; it is in your backup. |
| `metadata database checked` | `INFO` | `took` | `metadata.sqlite` was [checked at the start](environment.md#checking-the-stores-at-start) and is sound. Nothing to do. |
| `article store checked` | `INFO` | `took` | The same for `articles.pebble`. Nothing to do. |
| `start waits for space to open the article store` | `WARN` | `path` | The disk is full. Free some megabytes, and the start goes on by itself ([chapter 17](../handbook/17-troubleshooting.md#admission-paused-or-stopped)). |
| `start goes on, the article store has space again` | `INFO` | `path` | The end of that wait. Nothing to do. |
| `start waits to open the article store` | `WARN` | `path`, `error` | Too many files are open. Raise the limit of open files for gonn (`LimitNOFILE`) or of the whole system. The start goes on by itself. |
| `start goes on, the article store can open files again` | `INFO` | `path` | The end of that wait. Nothing to do. |
| `stopped before the article store was open` | `INFO` | `error` | gonn was told to stop during the start, and did. Nothing to do. |
| `disk syncs are off in this test build, a power loss can corrupt the stores` | `WARN` | `tag` | This gonn was built for tests. Never run a site with it: install a release, or build with `make build`. |
| `others can write to the site directory` | `WARN` | `directory`, `mode` | The group or everybody can replace `site.yaml` and other files of gonn there. At each start. `chmod 0700` the directory ([ownership and modes](site-directory.md#ownership-and-modes)). |
| `sync rounds stopped` | `INFO` | `rounds` | A clean stop: the last [sync round](../handbook/06-storage.md#the-sync-round) wrote everything to disk. Nothing to do. |
| `final sync round failed` | `ERROR` | `rounds`, `error` | At the stop, a store could not be written to disk. What was filed last may be lost if the machine goes down now. Check the disk before the next start. |
| `close article store` | `ERROR` | `error` | At the stop, the article store could not be closed, or not within 30 seconds. The next start recovers it, as after a crash. With `no space left on device`, free some space first; else check the disk. |

## Settings, certificate and listeners

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `reload kept restart-only settings until the next start` | `WARN` | `settings` | `site.yaml` has new values for these settings, which only a start applies ([chapter 5](../handbook/05-configuration.md#what-needs-a-restart)). Restart gonn when it suits you. |
| `TLS certificate refresh failed` | `WARN` | `error` | gonn reads the certificate files every 12 hours, and could not load them. The certificate in use stays, until it expires. Correct the files and run `gonn reload` ([chapter 17](../handbook/17-troubleshooting.md#the-certificate-is-not-renewed)). |
| `plain metrics listener is not on loopback; it serves peer names and traffic without authentication` | `WARN` | `address` | Everybody who reaches this address can read the [metrics](metrics.md#what-the-plain-listener-reveals). Set `metrics.address` to loopback, or make sure that only your Prometheus reaches it. |
| `metrics token has fewer than 32 characters; it could be guessed` | `WARN` | | The token in the file of `metrics.token-file` is short. gonn takes it all the same. At start, on `reload` and on `config set`. Make a new one with `openssl rand -hex 32`, as in [chapter 11](../handbook/11-monitoring.md#the-authenticated-https-endpoint), and give it to Prometheus too. |
| `metrics token refused` | `WARN` | `count`, `addr` | Somebody asked for `/metrics` over HTTPS with a wrong token, `count` times since the last such line, the last time from `addr`. The first is logged at once, the others at most once a minute. Often a Prometheus that still has the old token: give it the new one. If you do not know the address, keep it out with the firewall. gonn locks nobody out for it. |
| `metrics token unavailable` | `WARN` | `count`, `error` | Somebody asked for `/metrics` over HTTPS with a token, `count` times since the last such line, and the token file is missing, is empty, or can be read by group or others. At most one line in a minute. Correct the [file](metrics.md#endpoints); it needs no reload. |
| `management listener stopped` | `WARN` | `address`, `error` | The HTTPS listener or the plain metrics listener failed and takes no more requests. Restart gonn: `reload` does not open it again. |
| `control socket cannot take a connection` | `WARN` | `error` | A `gonn` command could not reach gonn, mostly because too many files are open. gonn goes on, and commands work again when files are free. If it comes back, raise the limit of open files (`LimitNOFILE`). At most one line in a minute. |
| `peer changed its subscription` | `INFO` | `peer`, `username`, `old`, `new` | A peer asked for other groups, with this login. `old` and `new` are what it asked for before and what it asks for now; of a long list, what was removed and added. [`gonn admin log`](cli.md#the-journal-of-changes) has it too, but at most 20 of a peer in a day. Nothing to do: it gets no group that you do not allow. |
| `entries of the journal are lost, too many came at once` | `WARN` | `count` | gonn itself did so much at once that the journal of changes could not keep up, and lacks `count` entries. The log has each of these changes. If it comes again, look whether the disk is slow. |
| `manage peer subscription` | `WARN` | `peer`, `error` | A peer's change of its subscription, or its question for it or for its statistics, failed at this site, and the peer got an error. Correct what the error names, often the owner or mode of a [peer file](peer-files.md), an edit of one that is not loaded, or a full disk. |

## Changes of the site

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `site changed` | `INFO` | `by`, `action`, `about`, `result` | Somebody changed the site, or tried to. `by` is `command` for a `gonn` command, with [who ran it](cli.md#the-journal-of-changes) if that is known, as in `command (alice)`, `about` the thing, and `result` is `done`, the error, or `stopped by` with the name of who stopped it. [`gonn admin log`](cli.md#gonn-admin) lists the same changes with more details. Nothing to do if you know of it. |
| `site checked` | `INFO` | `by`, `action`, `result` | Somebody ran `gonn storage check` or `gonn mail check`, or the same in the web admin interface. `result` is `done`, the error if it found something or could not be finished, or `stopped by` with the name of who stopped it. |
| `groups removed` | `INFO` | `groups`, `count`, `of` | `gonn group apply`, or a `checkgroups` applied in the browser, removed these groups. `groups` has their names, `count` their number, and `of` the number of all that the change removed: many come in several lines. The line `site changed` after them says who did it. If that was wrong, add them again soon ([chapter 7](../handbook/07-groups.md#what-removing-a-group-does)). |
| `write the failed logins to the journal` | `WARN` | `error` | `gonn admin log` lacks the failed logins of the last minute. gonn tries again each minute. Look at the disk. The log has each as `login failed`. |
| `delete the logins of a removed reader from the journal` | `WARN` | `error` | A reader was removed, but the journal still has the logins. gonn tries again each minute, and at the next start. Look at the disk. |
| `look in the journal for logins of removed readers` | `WARN` | `error` | At the start, gonn could not look whether the journal has logins of readers whose account is gone. If there are any, they stay until the next start that can, and their addresses for 30 days. Look at the disk. |
| `write the journal of changes` | `WARN` | `action`, `error` | The change was made, or failed, as the line before says, but `gonn admin log` will not show it. Look at the disk. If it failed, `admission state changed` comes with this line, and gonn takes no articles until a restart. |

## Stores, syncs and free space

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `admission state changed` | `INFO`, `WARN`, `ERROR` | `state`, `reason`, `from`, `store`, `error` | gonn stopped taking articles, or takes them again. `INFO`: it takes them again. `WARN`: the disk is too full (`disk_full`, `low_space`), or, if the reason says so, too many files are open. Then raise the limit (`LimitNOFILE`). `ERROR`: a store failed (`failed`), and only a restart ends that. See [chapter 17](../handbook/17-troubleshooting.md#admission-paused-or-stopped). |
| `free space unknown` | `WARN` | `store`, `path`, `error` | The free space of this store's filesystem cannot be read, so a full disk does not pause gonn in time. Logged once until it works again ([chapter 17](../handbook/17-troubleshooting.md#admission-paused-or-stopped)). |
| `sync failed` | `ERROR` | `store`, `error` | This store could not be written to disk, and takes nothing more until a restart. Check the disk and the kernel log, then restart gonn ([chapter 17](../handbook/17-troubleshooting.md#admission-paused-or-stopped)). Logged once for each store. |
| `sync waits for space` | `WARN` | `store`, `error` | The disk is full. Nothing is lost, but reader posts are refused meanwhile. Free some space; each round tries again. |
| `sync waits, too many files are open` | `WARN` | `store`, `error` | The same, but for want of open files. Raise `LimitNOFILE` or the limit of the system. |
| `sync succeeded again` | `INFO` | `store` | The end of either wait. Nothing to do. |
| `sync takes long` | `WARN` | `store` | The sync of this store has run for 10 seconds and has not ended. No store is synced meanwhile, and a crash would lose what gonn took since. Look at the disk ([chapter 17](../handbook/17-troubleshooting.md#slow-filing-or-syncs)). Logged once for each such sync. |
| `article store: …` | `ERROR` | | An error in the article store, in the words of its database, Pebble. If `admission state changed` follows, go by that. If not, the store goes on; check the disk if it comes again. |

## The history of metrics

These are about [the file with the past of the metrics](site-directory.md#the-history-of-metrics), which only the charts of the web interfaces need. The feed and the readers do not notice.

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `the history of metrics cannot be written, gonn tries again` | `WARN` | `file`, `error` | The charts have a gap from here on. gonn tries every minute, and logs this once an hour at most. Correct what the error names, often a full disk. |
| `the history of metrics goes on` | `INFO` | | The end of that. Nothing to do. |
| `the history of metrics is damaged and is set aside, a new one begins` | `WARN` | `file`, `error` | The charts begin anew. `file` is the damaged file, which you can delete. If the error names a version, the file is from another gonn. Otherwise check the disk if it happens again. |
| `read the history of metrics for a peer` | `WARN` | `error` | A peer asked for its [statistics](management-api.md#get-peersapiv1peerstatistics), and gonn could not read the past. The peer got the present numbers without charts. Correct what the error names; often it is the disk. |

## Buffers and expiry

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `scheduled expiry finished` | `INFO` | `result` | The daily [expiry](../handbook/12-maintenance.md#expiry) ran, and removed what `result` says. Nothing to do. If the line is missing for a day, look why. |
| `scheduled expiry incomplete` | `WARN` | `error`, `progress` | The daily expiry stopped early, after what `progress` says. Correct the cause and run `gonn storage expire`, or leave the rest to the next day. |
| `schedule article expiry` | `WARN` | `error` | There will be no daily expiry until a restart, since gonn cannot use the time in `articles.expire-at`. gonn checks the key before it takes it, so this should not happen. Set the key again and restart gonn. |
| `sweep overwritten articles` | `WARN` | `cleared`, `error` | gonn could not take overwritten articles off the index. It tries again after 10 seconds. If the line keeps coming, check the disk. |
| `cleared references to damaged buffer records` | `WARN` | `buffer`, `references`, `first-message-id` | Expiry found damaged articles in the buffer. They are lost, and readers do not see them any more. Check the disk. |
| `count buffer references` | `WARN` | `error` | The article counts of the buffers in `gonn stats` are not up to date. gonn counts again after `storage.metrics-interval`. If the line keeps coming, check the disk. |
| `metabuf switched member` | `INFO` | `metabuf`, `from`, `to`, `turn-end` | The buffer `from` is full, and articles go to `to` now, over its oldest. Normal. |
| `metabuf state is invalid; starting a new turn` | `WARN` | `metabuf`, `member`, `turn-end`, `new-member` | What gonn had noted on the metabuf's current buffer does not fit the buffers there are, for example after a restore, or a crash while a buffer was retired. It writes to `new-member` now. Nothing to do. |
| `added metabuf member could not become current` | `WARN` | `metabuf`, `member`, `error` | A new buffer is in the metabuf, but not first in turn. It gets its turn later. Look at the error; it is about the article store. |
| `removed buffer marked for automatic removal` | `INFO` | `buffer` | A retired buffer had no article left and was deleted, as you asked ([chapter 6](../handbook/06-storage.md#removing-retired-members)). Nothing to do. |
| `remove buffer marked for automatic removal` | `WARN` | `buffer`, `error` | That failed. gonn tries again by itself. If the line keeps coming, correct what the error names. If `storage.yaml` has changes that are not loaded, the line comes once, and the buffer waits for your `gonn reload`. |
| `a file from an earlier removal lies beside the buffer in use` | `WARN` | `buffer`, `path` | Somebody put a file there under the name that gonn gives a buffer while it deletes it. gonn uses the buffer and leaves `path` alone. If you do not need the file, delete it; until then the buffer cannot be removed. |
| `remove published storage draft` | `WARN` | `error` | `gonn storage sync` has done its work, but could not delete `storage-proposed.yaml`. Delete the file by hand. |
| `remove published buffer staging link` | `WARN` | `path`, `error` | A new buffer is in use, but its temporary second name could not be deleted. It takes no space of its own. Delete `path` by hand. |

## Incoming articles

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `article transfer deferred` | `WARN` | `message-id`, `error` | An article that came with `IHAVE` could not be filed, for the reason given. The peer sends it again. Correct the cause ([chapter 17](../handbook/17-troubleshooting.md#articles-arrive-but-are-not-accepted)). |
| `streaming article transfer deferred` | `WARN` | `message-id`, `error` | The same with `TAKETHIS`. gonn also closes the connection. With `the offer was put off`, gonn did not look at the article: see the `admission:` line and `offers deferred` in `gonn stats`. |
| `streaming article transfer failed` | `WARN` | `message-id`, `error` | A `TAKETHIS` ended without a decision. This should not happen; report it. |
| `article rejected: no Approved header for moderated group` | `INFO`, `DEBUG` | `group`, `message-id`, `peer` | A peer sent an unapproved article for a moderated group. At most one line for each peer in a minute. If one peer sends many, tell its administrator ([chapter 17](../handbook/17-troubleshooting.md#articles-arrive-but-are-not-accepted)). |
| `rejected article not entered in history` | `WARN` | `message-id`, `error` | gonn rejected the article but could not note that, so peers will send it again. Look at the `admission:` line of `gonn stats`, and at the disk. |
| `read withdrawal target` | `WARN` | `message-id`, `error` | A cancel or `Supersedes` has no effect, since the article that it names cannot be read from its buffer. Check the disk. |
| `parse withdrawal target` | `WARN` | `message-id`, `error` | The same, since the stored article is malformed. Nothing to do. |

## Posts and mail to moderators

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `local post deferred` | `WARN` | `account`, `error` | A reader's post could not be filed, and the reader was told to try again. Often admission is stopped or a buffer has failed ([chapter 17](../handbook/17-troubleshooting.md#admission-paused-or-stopped)). |
| `local post not synced` | `WARN` | `message-id`, `error` | The post is filed, but not safely on disk, so the reader was told to try again. A `sync failed` or `sync waits` line has the cause. |
| `look up local post` | `WARN` | `message-id`, `error` | The web interface could not find out whether an earlier attempt to post had worked. The reader can try again. Look at the article store and the disk. |
| `post limit reached` | `WARN` | `account`, `limit`, `per-hour`, `next` | The account has reached its [post limit](site-yaml.md#post-limits), `posts` or `moderated`, and can post again at `next`. At most one line for each account in a minute. Look whether somebody abuses it; else raise the limit or do nothing. |
| `post sent to the moderator` | `INFO` | `account`, `group`, `message-id` | The mail server took the post. Nothing to do. |
| `post not sent to the moderator` | `WARN` | `account`, `group`, `message-id`, `step`, `error` | The post could not be mailed, and the reader was told so. [Chapter 17](../handbook/17-troubleshooting.md#posts-to-moderated-groups-fail) goes through the steps. |

## Outbound feeds

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `outbound connection failed` | `WARN` | `peer`, `address`, `step`, `error` | gonn cannot connect to the peer, verify its certificate or log in. Articles wait in the queue. The same failure is logged once an hour ([chapter 17](../handbook/17-troubleshooting.md#a-downstream-does-not-receive-articles)). |
| `outbound session failed` | `WARN` | `peer`, `address`, `step`, `error` | The peer took the login, and then hung or closed the connection while it had offers or articles without an answer. `step` is `timeout` if it hung, `session` if it broke off, both [as in the metrics](metrics.md#failed-connections-to-a-peer). gonn tries again every two seconds and logs the same failure once an hour, also when the peer answered other offers in between. Ask the operator of the peer what its log says ([chapter 8](../handbook/08-peers.md#log-messages)). |
| `outbound connection restored` | `INFO` | `peer`, `address` | The peer answers offers again, and no session with it has failed for half a minute. Nothing to do. |
| `additional outbound connection failed` | `WARN` | `peer`, `address`, `open`, `step`, `error` | A further connection failed while `open` others work. Delivery goes on. If the peer refuses it, set `--connections` to what the peer allows ([chapter 8](../handbook/08-peers.md#choosing-the-number-of-connections)). |
| `append outbound queue after article acceptance` | `WARN` | `peer`, `message-id`, `error` | gonn has the article, but could not queue it for the peer, who will not get it from here ([chapter 17](../handbook/17-troubleshooting.md#a-queue-does-not-take-articles)). |
| `outbound queue appends resumed` | `INFO` | `peer` | The queue takes articles again after a full disk. Those from meanwhile are not in it; `not queued` in `gonn stats` has their number. |
| `outbound queue failed, queuing stopped until a restart` | `ERROR` | `peer`, `error` | An I/O error in the queue. Check the disk, then restart gonn ([chapter 17](../handbook/17-troubleshooting.md#a-queue-does-not-take-articles)). |
| `outbound queue cannot read a file, its articles wait there until a restart` | `ERROR` | `file`, `error` | The rest of the queue goes on. [Chapter 17](../handbook/17-troubleshooting.md#a-queue-does-not-take-articles) says how to get these articles going, or how to drop them. |
| `outbound queue has lines that cannot be read, they are skipped` | `WARN` | `file`, `offset` | A part of the file is damaged; `offset` is the place of the first bad line. The peer does not get those articles from here. Check the disk. |
| `open outbound queue` | `WARN` | `peer`, `error` | At the start, the queue could not be opened. gonn tries again when it needs it. Correct what the error names, often an owner or a mode. |
| `look for outbound queues` | `WARN` | `error` | At the start, the directory of the queues could not be read. Correct its owner and mode ([site directory](site-directory.md#ownership-and-modes)), and restart gonn. |
| `outbound queue without a peer, it is kept` | `WARN` | `peer`, `directory` | There is a queue but no peer of that name, for example after an incomplete restore. To keep the articles, put the files of the peer back into `peers/<peer>/` from the backup, and run `gonn reload`. **Setting the peer up with a command deletes the queue.** If you do not need it, delete the directory while gonn is stopped ([the queue](peer-files.md#the-queue)). |
| `deleted the queue left by an earlier peer` | `INFO` | `peer`, `directory` | You added a peer under a name that an earlier one had, so its old queue went. Nothing to do. |
| `cannot forward retained article` | `WARN` | `message-id`, `error` | The stored article has a malformed header, so gonn does not send it. Nothing to do. |

## Legacy peers

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `legacy peer: its feeds run without TLS and login` | `WARN` | `peer`, `inbound-from`, `outbound` | A reminder at each start, for each [legacy peer](../handbook/08-peers.md#legacy-peers). Nothing to do if you made it one. |
| `lookup of a legacy peer's host failed, its last addresses hold for a day` | `WARN` | `peer`, `host`, `addresses`, `error` | The DNS did not answer for this host, or not fully. After a day without an answer, the peer cannot feed you. If `addresses` is empty, it cannot now. Look the name up by hand, and ask the peer. |
| `lookup of a legacy peer's host works again` | `INFO` | `peer`, `host` | The end of that. Nothing to do. |
| `a legacy peer's host has new addresses` | `INFO` | `peer`, `host`, `addresses` | These addresses may feed you as that peer from now on. Also comes after you entered the host. If the change surprises you, ask the peer. |
| `a legacy peer's host has no address any more` | `WARN` | `peer`, `host` | The peer cannot feed you. Ask it for its new host, or enter addresses ([chapter 8](../handbook/08-peers.md#host-names-addresses-and-networks)). |
| `ignored addresses that a legacy peer cannot have` | `WARN` | `peer`, `host`, `addresses` | The DNS gave addresses such as loopback for this host. gonn does not let them in. Tell the peer. |
| `legacy peers share an address, it lets none of them in` | `WARN` | `address`, `peers` | gonn cannot tell these peers apart at this address. Enter it for one of them, or give each its own ([chapter 8](../handbook/08-peers.md#host-names-addresses-and-networks)). |
| `legacy peers share an address, it lets in only the one it is set for` | `WARN` | `address`, `peers`, `peer` | The hosts of several peers have this address, and it is entered itself for `peer`, who gets it. Right if the others do not feed you from there. |
| `legacy peers no longer share an address` | `INFO` | `address`, `peers` | The end of either. Nothing to do. |

## Control messages

[Chapter 7](../handbook/07-groups.md#control-messages) explains what gonn does with them. The fields `group` and `scope` exclude each other: a `checkgroups` has a `scope`, the other commands a `group`.

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `signatures of control messages are checked` | `INFO` | | At the start, and when that changes. Nothing to do. |
| `signatures of control messages are not checked` | `WARN`, `INFO` | `reason` | No message can take effect by itself. `INFO` if you set `controls.check-signatures` to `false`. Else no key is on: see [chapter 7](../handbook/07-groups.md#the-keys). |
| `genuine group control message applied` | `INFO` | `command`, `group`, `scope`, `changes`, `added`, `changed`, `removed`, `no-longer-pending`, `message-id`, `key` | A signed message changed your groups as listed, or nothing (`changes=none`). Nothing to do. |
| `genuine group control message applied, it removed many groups` | `WARN` | `command`, `group`, `scope`, `changes`, `added`, `changed`, `removed`, `no-longer-pending`, `message-id`, `key` | Look whether that is right. If not, add the groups again soon ([chapter 7](../handbook/07-groups.md#signed-messages-take-effect-at-once)). |
| `genuine group control message not applied, a newer one was` | `INFO` | `message-id`, `command`, `group`, `scope`, `signed`, `key` | An old message came again. Nothing to do. |
| `genuine group control message not applied, left for review` | `WARN` | `message-id`, `command`, `group`, `scope`, `key`, `reason` | It is on the [review list](../handbook/07-groups.md#the-review-list). Read the reason, then decide. **If it names `groups.yaml`, run `gonn reload` first:** approving a message writes the file, and your edits would be lost. |
| `group control message signed with a key past its expiry date, which is used all the same` | `WARN` | `message-id`, `command`, `group`, `scope`, `key` | The signature counts as good. Look for a new [key](../handbook/07-groups.md#the-keys) of the hierarchy. |
| `group control message with a bad signature, not listed` | `WARN` | `message-id`, `command`, `group`, `scope`, `reason` | Forged or damaged. Nothing to do, unless the reason is `the key is revoked`: then the hierarchy has a new key, and you have to [import it](../handbook/07-groups.md#the-keys). |
| `group control message not listed, one with a better signature waits` | `INFO`, `DEBUG` | `message-id`, `command`, `group`, `scope`, `signature` | A message for the same group is on the review list already, and is more to be trusted. Nothing to do. |
| `pending control list full, control messages are not listed` | `WARN` | `limit`, `message-id`, `command`, `group`, `scope` | The review list has `limit` messages. Decide on some, or ignore them all ([chapter 7](../handbook/07-groups.md#the-review-list)). At most one line in a minute, together with the next message. |
| `pending control list full, one that anybody can have made up went for a control message` | `WARN` | `limit`, `message-id`, `command`, `group`, `scope` | The list is full, and the message in the line took the place of a less important one. As above. |
| `pending checkgroups exceed their size cap, checkgroups are not listed` | `WARN` | `cap-bytes`, `message-id`, `scope` | The `checkgroups` that wait take too much room together. Apply or ignore some; the [limit](environment.md#control-messages) can be raised. At most one line in a minute. |
| `pending checkgroups exceed their size cap, one that anybody can have made up went for another` | `WARN` | `cap-bytes`, `message-id`, `scope` | The same, but the `checkgroups` in the line took the place of a less important one, or of several. At most one line in a minute, together with the message before. |
| `renew the order of the pending control messages` | `WARN` | `error` | The groups changed, and gonn could not work out again which waiting messages go first when the list is full. It tries again with the next message. Correct what the error names, mostly a full disk. |
| `save pending group control after article acceptance` | `WARN` | `message-id`, `error` | The article is filed, but the message is not on the review list. Look at the disk. If you want the change, make it by hand. |
| `remember an applied group control message` | `WARN` | `message-id`, `error` | The message took effect, but gonn could not note its date, so an older one could take effect after it. Look at the disk, and later at the groups. |
| `record a checkgroups as applied, after its changes were made` | `ERROR` | `message-id`, `changes`, `error` | Your groups are changed, but the message is still on the review list. Look at the disk, then apply it again in the admin interface: only what you left out is still open, and gonn records the message. |
| `look for overtaken pending control messages` | `WARN` | `message-id`, `error` | The message took effect. Older ones that it replaces may still be on the review list: ignore them. Look at the disk. |
| `the article of a pending control message cannot be read` | `WARN` | `message-id`, `error` | Somebody looked at the message, and saw all but its text. Look at the disk. |
| `checkgroups older than the applied one, not listed` | `INFO` | `message-id`, `scope`, `serial`, `applied-serial` | An old `checkgroups` came again. Nothing to do, unless the [applied serial](checkgroups.md#applied-serials) is wrong. |
| `a checkgroups may be older than the applied one` | `WARN` | `message-id`, `error` | gonn could not read the applied serial, so it lists the message in any case. Compare the serials before you apply it, and look at the disk. |
| `checkgroups not read, not listed` | `INFO` | `message-id`, `reason` | The message is malformed, or its scope has more than 1,000 hierarchies. Nothing to do. |
| `checkgroups descriptions not used` | `INFO` | `message-id`, `scope`, `count`, `reason` | `count` descriptions break the [rules](cli.md#group-descriptions). The rest of the message counts. Nothing to do. |
| `newgroup description not used` | `INFO` | `message-id`, `group`, `reason` | The `newgroup` counts, without its description. You can [set one](cli.md#group-descriptions) yourself. |
| `newgroup MIME body not read` | `INFO` | `message-id`, `group`, `error` | The body is malformed. The `newgroup` counts, with a description only if its text has the usual line. Nothing to do. |
| `record group creation times` | `WARN` | `error` | `metadata.sqlite` did not take the creation times of groups. The groups themselves are as they should be. The next start gives each group without one the time of that start, for `NEWGROUPS` and `LIST ACTIVE.TIMES`. Look at the disk. |

## Unknown groups

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `articles for unknown groups are rejected although articles.junk is true` | `WARN` | `reason` | The group `junk` is on but cannot work. [Chapter 17](../handbook/17-troubleshooting.md#unknown-groups) has the reasons. |
| `the site carries a group called junk, so it cannot have the group junk for unknown groups; remove it to use articles.junk` | `INFO` | | You carry an ordinary group `junk`. Nothing to do, unless you want [the special one](../handbook/07-groups.md#the-group-junk). |
| `article for unknown groups rejected, the junk buffer did not take it` | `WARN` | `message-id`, `error` | For example, the article is larger than the buffer, or the buffer has failed. At most one line in a minute. Look at the error. |
| `read the counts of unknown groups, new ones are not saved until a restart` | `WARN` | `error` | At the start, `metadata.sqlite` did not give the [list of unknown groups](cli.md#unknown-groups). gonn counts from zero and forgets it at the stop. Look at the disk, then restart gonn. |
| `write the counts of unknown groups` | `WARN` | `error` | The list is not saved. gonn keeps it in memory and tries again every minute. Look at the disk. If `admission state changed` with `failed` comes too, gonn tries no more, and you have to restart it. Logged once until it works again. |
| `the counts of unknown groups are written again` | `INFO` | | The end of that. Nothing to do. |
| `remove the pending newgroups of groups that were created` | `WARN` | `error` | You created groups from the list, and their `newgroup` messages may still be on the review list. Ignore those messages. Look at the disk. |
| `remove the pending newgroups of groups that are carried now` | `WARN` | `error` | The same for groups added in another way. |
| `dismiss the pending newgroups for groups on the junk list` | `WARN` | `error` | The [junk list](cli.md#the-junk-list) works, but `newgroup` messages for its groups may still be on the review list. Ignore those messages. Look at the disk. |

## Spam filter

A flood is logged when it begins and when it ends, and not for each article. For `body`, `sender` and `host`, it is the articles that count together, such as those with the same text. It begins when their count passes the limit of the check, and ends when no more came for 2 hours (`body`), 30 minutes (`sender`) or 1 hour (`host`). `crosspost`, `binary` and your rules (`check=rule`) count no articles. There, more than 20 hits on the articles of one peer or user within an hour are a flood, which ends after an hour without any. One flood can have a line for each check that hits it.

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `a spam flood begins` | `WARN` | `check`, `peer`, `user`, `count`, `limit`, `message-id` | `peer` or `user` sent the article that passed the limit; others may send the same. Look at it with [`gonn spam show`](cli.md#gonn-spam). If the check reports, the articles get through: once you trust it, set it to `drop`. A flood that goes on after a restart begins again. |
| `a spam flood ended` | `INFO` | `check`, `peer`, `user`, `articles`, `took` | `articles` is how many the check hit, and `took` the time from the first to the last. The line comes up to a minute after the quiet time. Nothing to do. |
| `more spam floods began or ended than the log shows` | `WARN` | `begun`, `ended` | gonn logs at most 10 floods that begin and 10 that end in a minute, and follows at most 1,000 at a time. So many lines were left out. [`gonn spam list`](cli.md#the-list-of-hits) and the [metrics](metrics.md#hits-of-the-spam-filter) have the hits. |
| `read the spam hits of the last week, new ones are not saved until a restart` | `WARN` | `error` | At the start, `metadata.sqlite` did not give the numbers that [`gonn spam status`](cli.md#gonn-spam) shows. They count from zero, and are forgotten at the stop. The filter works. Look at the disk, then restart gonn. |
| `the spam filter failed, the article goes past it` | `ERROR` | `message-id`, `error` | An error in gonn. The article is treated as if the filter had found nothing. At most one line in a minute; [`gonn_spam_errors_total`](metrics.md) counts all. Report it. |
| `the spam filter drops articles without keeping copies in the group spam` | `WARN` | `reason`, `command` | At the start and at each `reload`: a check or a rule is set to `drop`, but [the group `spam`](cli.md#the-group-spam) has no place for the copies. This happens after an edit of `site.yaml` or `spam-rules.yaml` by hand. Run `command`, which makes the buffer. |
| `no rule can be suggested for an article` | `WARN` | `message-id`, `error` | The [page of an article](../handbook/20-admin-interface.md) that the filter has found shows it without the way to a rule. An error in gonn. Report it. |
| `no copy of a dropped article is kept in the group spam` | `WARN` | `message-id`, `error` | The article is dropped all the same. For example, it is larger than the buffer, or [the group `spam`](cli.md#the-group-spam) has no buffer. At most one line in a minute. Look at the error. If there is no buffer, `gonn spam mode <check> drop` makes one. |
| `read the counts of the spam filter, new ones are not saved until a restart` | `WARN` | `error` | At the start, `metadata.sqlite` did not give what the [checks that count](nntp-responses.md#the-spam-filter) had counted. They count from zero, and forget it at the stop. Look at the disk, then restart gonn. |
| `read the list of spam hits, new ones are not saved until a restart` | `WARN` | `error` | At the start, `metadata.sqlite` did not give [the list of hits](cli.md#the-list-of-hits). It begins empty, and is forgotten at the stop. The filter works. Look at the disk, then restart gonn. |
| `write the counts of the spam filter` | `WARN` | `error` | The counts, [the list of hits](cli.md#the-list-of-hits) or the hits of the last week are not saved. gonn keeps them in memory and tries again every minute. Look at the disk. If `admission state changed` with `failed` comes too, gonn tries no more, and you have to restart it. Logged once until it works again. |
| `the counts of the spam filter are written again` | `INFO` | | The end of that. Nothing to do. |
| `read the hits of the spam rules, new ones are not saved until a restart` | `WARN` | `error` | At the start, `metadata.sqlite` did not give the hits that [`gonn spam rule list`](cli.md#spam-rules) shows. The rules work. gonn counts from zero and forgets it at the stop. Look at the disk, then restart gonn. |
| `write the hits of the spam rules` | `WARN` | `error` | The hits are not saved. gonn keeps them in memory and tries again every minute. Look at the disk. Logged once until it works again. |
| `the hits of the spam rules are written again` | `INFO` | | The end of that. Nothing to do. |

## Logins and connections

Of the logins that succeed, gonn logs only those of admins. The [journal](cli.md#logins-in-the-journal) has those of readers and peers on the web too. [Chapter 15](../handbook/15-security.md#the-log-lines) explains these lines, and how fail2ban uses them.

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `login failed` | `WARN` | `service`, `user`, `addr` | A wrong name or password. `addr` has the address of the client and the port of gonn that it used. With `service=transit` and a reader's name, the password may be right: the newsreader did not send [`MODE READER`](../handbook/10-readers.md#newsreaders-must-send-mode-reader). A few are normal. With many, see [chapter 17](../handbook/17-troubleshooting.md#logins-are-refused-or-slow). |
| `login succeeded` | `INFO` | `service`, `user`, `access`, `addr` | An admin logged in to the [admin interface](../handbook/20-admin-interface.md), with `access` `full` or `read-only`. `service` is always `admin`. If the owner of the account does not know of it, [somebody else has the password](../handbook/20-admin-interface.md#after-a-break-in). |
| `login lockout started` | `WARN` | `addr`, `until` | Too many failed logins from this address. All its logins are refused until then, also right ones. If it is one of your users, find the program with the wrong password. |
| `login lockout refused attempts` | `WARN` | `addr`, `count` | So many logins from a locked-out address were refused since the last such line. At most one line for each address in a minute, and one at the end of the lockout. With high numbers, somebody goes on guessing: block the address in the firewall. |
| `login lockout ended` | `INFO` | `addr` | The end of that. Nothing to do. |
| `logins find no free place` | `WARN` | `service`, `count`, `addr` | So many logins since the last such line were refused, since all places for password checks were taken for as long as a login waits. `addr` is the address of the latest, and `service` is named as in [the metrics](metrics.md#logins). At most one line for each service in a minute. Look for many `login failed` lines: somebody may be guessing. |
| `connection refused` | `INFO` | `service`, `addr`, `reason` | gonn refused a connection or a login, since too many are open or have not logged in. The other side usually got the reason too. `Closed before login to make room for another network` is a connection that had not logged in when gonn needed its place. At most one line for each address and service in a minute. If it happens to peers or readers you know, see [the limits](environment.md#concurrency). |
| `web connections refused` | `WARN` | `service`, `count`, `over-total`, `over-address`, `addr` | gonn closed `count` new connections to the web listener (`service=management`) or to the plain metrics listener (`service=metrics`), since too many were open: `over-total` in all, `over-address` from one address. `addr` is the address of the latest. At most one line for each service in a minute. If `addr` is your reverse proxy, name it in `web.trusted-proxies`. If many readers share it, raise `web.max-connections-per-address`. See [the limits](management-api.md#limits-for-connections). |
| `cannot accept connections` | `WARN` | `service`, `address`, `error` | The system does not hand over new connections to this listener (`service=nntp`, `management` or `metrics`). gonn tries again ten times a second, and logs only the first failure. With `too many open files`, see [the handbook](../handbook/17-troubleshooting.md#connections-are-refused). |
| `connections are accepted again` | `INFO` | `service`, `address` | The end of that. Nothing to do. |

## The web interface for readers

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `user database failed` | `ERROR` | `account`, `file`, `error` | This reader's database gave an error; other readers are not affected. At most one line for each account in a minute. Read the error first: if the disk is full, free some space, and the data is whole. Only if the file is damaged, [repair it](../handbook/13-backup-and-recovery.md#a-damaged-user-database). |
| `reader request failed` | `ERROR` | `call`, `error` | A [call](reader-api.md#calls) failed for another reason, and the reader saw an error. Look at the error; often it is the disk. |
| `removed the user database of a missing account` | `INFO` | `account` | At the start, gonn deleted the database of an account that is not in `nnrp/readers.yaml`. If you did not remove the account, restore both files. |
| `remove the user databases of missing accounts` | `WARN` | `error` | That failed for the files in the error. The next start tries again. Correct their owner or mode. |
| `remove the user database of a missing account` | `WARN` | `account`, `error` | The same, after a `reload` that dropped the account. |
| `check the reader accounts file` | `WARN` | `error` | gonn cannot see whether `nnrp/readers.yaml` is there, so it deletes no database, and no logins from the journal. Correct the owner or mode of the directory. |

## The admin interface

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `admin request failed` | `ERROR` | `call`, `error` | Something that an admin did in the [web interface](management-api.md#the-admin-interface) failed on the server, and the browser only said so. Look at the error; often it is the disk. What gonn refuses with a reason is not logged here, since the browser shows the reason. If the error had a password in it, the line says only that. |
| `the state of a peer cannot be read` | `WARN` | `peer`, `error` | The page of the peer in the [web interface](management-api.md#the-admin-interface) shows its settings, but not its queue and connections. One line each time that a browser asks, about every 10 seconds while the page is open. Look at the error; often it is a file of the queue ([chapter 17](../handbook/17-troubleshooting.md#a-queue-does-not-take-articles)). |
| `cannot tell all that needs attention` | `WARN` | `item`, `peer`, `error` | The [list of what needs attention](management-api.md#the-admin-interface) lacks something, because gonn could not read it: the history of the metrics, the free space, a peer's queue, the state of the searches, the review list or the unknown groups. `item` is the name that the list has for it. One line until it works again. Look at the error; often it is the disk. |

## Searches

These are about the header file, which gonn can make again from the articles at any time. No line here means that an article is lost, only that searches may not find it. `gonn search status` shows the present state, and [chapter 17](../handbook/17-troubleshooting.md#searches-fail-or-find-too-little) explains it.

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `the header file is complete` | `INFO` | `rows`, `added`, `took` | It has all articles: at each start, and when gonn has made it for the first time. Nothing to do. |
| `the header file is made again, as asked` | `INFO` | | `gonn search rebuild` has begun. Nothing to do. |
| `the header file is being made again already` | `INFO` | | `gonn search rebuild` found that this is under way, and that goes on. Nothing to do. |
| `the new header file is complete and replaces the old one` | `INFO` | `rows`, `before`, `took` | The end of a rebuild; `before` is the number of rows in the old file. Nothing to do. |
| `the new header file is given up, the old one stays in use` | `WARN` | `why` | A rebuild stopped, usually for lack of space. Free some. After you asked for it, ask again; else gonn tries again after an hour. |
| `the header file cannot be made again now, the old one stays in use` | `WARN` | `error` | A rebuild did not begin, usually for lack of space. As above. |
| `most of the header file is about articles that are gone, so it is made again to give the space back` | `INFO` | `rows`, `articles` | Housekeeping. Nothing to do. |
| `most of the header file is about articles that are gone, so it is made again to give the space back, and deleted first for lack of room` | `INFO` | `rows`, `articles` | The same, but until the new file is complete, searches on the web cover one group at a time. |
| `the header file is switched off and deleted` | `INFO` | | You ran `gonn search disable`, or set `search.enabled` to `false`. Nothing to do. |
| `the header file is from another version of gonn and is made again` | `INFO` | `why` | Normal after an upgrade or a downgrade. |
| `the header file is newer than the article store and is made again` | `WARN` | `file`, `store` | Normal after a power loss or a restore. Both fields are numbers of articles. Nothing to do. |
| `the header file cannot be compared with the article store` | `WARN` | `error` | At the start, the article store did not say what its newest article is. After a restore, run `gonn search rebuild`. Look at the disk. |
| `the header file waits for space` | `WARN` | `why` | The disk is too full, or too many files are open. Searches do not find the newest articles. gonn goes on by itself when you have freed enough. |
| `an unfinished header file is deleted for lack of room` | `WARN` | `why`, `rows`, `missing` | gonn needs the space for articles. Free some; gonn begins again after an hour, or at once with `gonn search rebuild`. |
| `the header file cannot be written, gonn tries again` | `WARN` | `error` | It could not be read or written. gonn tries every minute. Correct what the error names. |
| `the header file goes on` | `INFO` | | The end of such a wait. Nothing to do. |
| `the header file is damaged and is made again` | `WARN` | `why` | gonn repairs it by itself. If it happens again, check the disk. |
| `the header file is damaged again, and is not made again before a day has passed, unless asked for` | `WARN` | `why`, `repaired` | The last repair, at `repaired`, was less than a day ago. Check the disk, then run `gonn search rebuild`. |
| `a segment of the header file is damaged; searches skip the damaged blocks` | `WARN` | `file`, `block`, `error` | One line for each file, with its first bad block. gonn makes the header file again by itself. Check the disk. |
| `segments of the header file are missing; searches find nothing in them` | `WARN` | `dir`, `segments` | Files in the middle are gone. gonn makes the header file again by itself. Look who deleted them. |
| `the newest segment of the header file is damaged, its rows are made again from there` | `WARN` | `file`, `block`, `blocks`, `error` | Normal after a power loss. Nothing to do. |
| `the header file waits for an article that cannot be read` | `WARN` | `message-id`, `error` | The disk failed to read the article. gonn tries for a minute. Check the disk. |
| `the header file leaves out articles that cannot be read` | `WARN` | `articles`, `message-id`, `error` | After that minute. Check the disk; when it works again, run `gonn search rebuild`. |
| `an article is left out of the header file` | `ERROR` | `message-id`, `panic` | An error in gonn, set off by this article. Everything else goes on. Report it, with the article. |
| `the header file is not tidied up, gonn tries again` | `WARN` | `error` | Old parts could not be deleted or synced, and take space. Logged once until it works again. Correct what the error names. |
| `close the header file` | `WARN` | `error` | At the stop. The next start makes the missing rows again. Check the disk if it comes again. |
| `a search failed` | `ERROR` | `command`, `group`, `message-id`, `error` | An error in gonn during `XPAT`, set off by an article. The reader got an error, and everything else goes on. Report it. |
| `a search or a thread leaves out an article that cannot be read; others are not logged for an hour` | `WARN` | `error` | The reader got the other articles. Check the disk. |

## Messages that are not shown

These have only the level `DEBUG`, so no log has them. They are here because the source has them. The counters tell the same: [decisions](metrics.md#decisions), [control messages](metrics.md#control-messages) and [outbound results](metrics.md#outbound-results).

| Message | Level | Fields | Meaning, and what to do |
|---|---|---|---|
| `article refused: Path names this site` | `DEBUG` | `message-id`, `peer` | The article has [been here before](nntp-responses.md#path). |
| `article rejected: date too far in the future` | `DEBUG` | `message-id`, `peer` | It is dated [more than 24 hours ahead](nntp-responses.md#dates). |
| `group control message with a bad signature for a group that is not carried, not listed` | `DEBUG` | `message-id`, `peer`, `reason` | Forged or damaged. |
| `newgroup for a group on the junk list, not listed` | `DEBUG` | `message-id`, `command`, `group`, `scope` | You decided against the group already. |
| `outbound delivery attempt deferred` | `DEBUG` | `peer`, `error` | The last connection to the peer ended. gonn connects again. |
| `outbound connection ended, others go on` | `DEBUG` | `peer`, `open`, `error` | One of several connections ended. |
| `read article for a peer` | `DEBUG` | `message-id`, `error` | The article cannot be read from its buffer now. It waits in the queue. |

Two messages above have the level `DEBUG` in a part of the cases: a second unapproved article of a peer in the same minute, and a control message for a group that you do not carry.

## Other lines

Some lines in the journal do not come from these messages:

| Line | Meaning |
|---|---|
| `gonn ready` | Without time and level: the start is complete, and gonn takes connections. |
| `gonn: …` | Without time and level: why `gonn serve` ended. [Chapter 17](../handbook/17-troubleshooting.md#administrative-commands-fail) has the usual reasons. |
| `http: TLS handshake error from …` | With a time but no level, from Go's web server: a client spoke plain HTTP or bad TLS to the web listener. Usually a scanner. Other lines that begin with `http:` or `http2:` come from there too. |
| `panic: …`, `fatal error: …` and many lines after it | gonn has crashed. systemd starts it again. Report it with all these lines. |

## See also

- [Monitoring](../handbook/11-monitoring.md#logs)
- [Troubleshooting](../handbook/17-troubleshooting.md)
- [Metrics reference](metrics.md)
