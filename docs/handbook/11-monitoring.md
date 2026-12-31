# 11. Monitoring

A news site fails quietly. A peer stops feeding you, a downstream stops accepting, a certificate expires, and nobody notices until readers complain. This chapter covers what gonn reports, how to collect it, and which alerts to set.

| Way | Good for |
|---|---|
| [`gonn stats`](#gonn-stats) | A quick look on the server, and scripts |
| [The admin interface](#the-admin-interface) | A look in the browser: what needs attention now, and charts of the last 90 days |
| [Prometheus](#prometheus) with [alerts](#alerts) | Being told, also at night. **Only this one calls you.** |
| [Checks from outside](#external-checks) | Whether others can reach the site at all |
| [The log](#logs) | The reason for what the others show |

## `gonn stats`

`gonn stats` is the quickest check. It lists the listeners, then counters since the daemon started:

```console
$ gonn stats --site /var/lib/gonn
gonn is running
NNTP implicit TLS: [::]:563
NNTP STARTTLS: [::]:119
management HTTPS: [::]:8443
metrics HTTP: 127.0.0.1:9564
uptime: 26h3m12s
admission: running
storage free bytes: 412316860416
storage minimum free bytes: 1073741824
certificate ends: 2027-03-01T10:00:00Z
articles accepted: 1180411
articles accepted bytes: 4410983317
articles refused: 2290118
articles rejected: 1203
articles deferred: 0
articles junk: 0
articles spam: 0
articles spam reported: 0
spam filter failures: 0
...
offers deferred in transfer: 5210
offers deferred admission stopped: 0
offers deferred store error: 0
transit ihave reply p50: 1.62ms
transit ihave reply p99: 9.1ms
transit check reply p50: 61.2µs
transit check reply p99: 1.9ms
transit takethis reply p50: 1.21ms
transit takethis reply p99: 8.7ms
reader post p50: none
reader post p99: none
...
filing batches: 204811
filing batch items: 1180411
filing busy: 31m2.114s
filing batch p50: 1.37ms
filing batch p99: 19.2ms
spool main syncs: 93720
spool main sync time: 6m14.903s
spool main sync p50: 3.4ms
spool main sync p99: 9.8ms
...
outbound downstream.example.com accepted: 1102877
outbound downstream.example.com refused: 51302
outbound downstream.example.com deferred: 0
outbound downstream.example.com not queued: 0
...
outbound downstream.example.com waiting: 12
outbound downstream.example.com open connections: 1
outbound downstream.example.com ihave round trip p50: none
outbound downstream.example.com ihave round trip p99: none
outbound downstream.example.com check round trip p50: 24.1ms
outbound downstream.example.com check round trip p99: 48.7ms
outbound downstream.example.com takethis round trip p50: 26ms
outbound downstream.example.com takethis round trip p99: 91ms
...
```

The dots stand for lines left out here: the sessions and logins ([below](#sessions-and-logins)), the [spam filter](#the-spam-filter), the reader posts ([below](#posts-to-moderators)), the [web interface for readers](#the-web-interface-for-readers), the sync rounds and the databases ([chapter 6](06-storage.md#the-sync-round)), the article store ([below](#the-article-store)), and the storage section ([chapter 6](06-storage.md#storage-in-gonn-stats)).

Read it from the top:

- **Listeners.** An empty address means that listener is off. Peers and readers share the two NNTP listeners.
- **Admission.** `running` is normal. Anything else means that gonn defers articles and posts; the [metrics reference](../reference/metrics.md#admission-state) explains each state, and [chapter 17](17-troubleshooting.md#admission-paused-or-stopped) says what to do.
- **Free space.** `storage free bytes` is what gonn can still write on the filesystem of the storage directory. Below `storage minimum free bytes`, which is [`disk.min-free`](../reference/environment.md#free-space), it takes no more articles.
- **Certificate.** `certificate ends` is the first end in the chain that gonn uses. If you have renewed it and the date is still the old one, gonn has not loaded the new files ([chapter 17](17-troubleshooting.md#the-certificate-is-not-renewed)).
- **Articles.** `accepted` should rise steadily. `refused` (already known) is often larger than `accepted` with several upstreams; that is normal. `rejected` should be small. `junk` counts articles that name only [unknown groups](07-groups.md#unknown-groups); they are not in `accepted`, and neither is `spam`, what the [spam filter](#the-spam-filter) dropped. `deferred` should be zero. It counts articles that were sent and could not be filed.
- **Deferred offers.** `in transfer` counts offers of an article that another peer was sending just then; that is normal with several upstreams. `admission stopped` rises while `admission:` is not `running`. `store error` should be zero: the article store could not be read.
- **Filing.** `filing busy` against `uptime` shows how hard the writer works. Here 31 minutes in 26 hours is about 2 %. Near 100 % the writer is the bottleneck (chapter 14).
- **Latency.** The `p50` and `p99` lines are the median and the slowest percent since start, estimated from histogram buckets. `transit ... reply` is how long upstream peers wait for an answer once they have sent an article (or a `CHECK`); it grows when the writer or the disk falls behind. A `takethis` p99 far above its p50 points at slow syncs or a busy writer: compare `filing batch` and `spool ... sync`.
- **Spool.** Sync time divided by syncs is the cost of one flush. Here about 4 ms; the p99 shows how slow the slow ones are.
- **Outbound.** For each downstream, `waiting` should stay small. A growing `waiting` with a still `accepted` means the peer is not taking articles. The round trips are the network distance plus the downstream's own reply time; here about 24 ms. A streaming peer shows `none` for `ihave`, an `IHAVE` peer for `check` and `takethis`. `open connections` is the number open now; the other lines are sums over all connections to the peer.
- **Reader posts.** The lines that start with `reader` count posts over a [post limit](10-readers.md#post-limits) and posts mailed to moderators ([below](#posts-to-moderators)).
- **Control messages.** `control message check` should be `ready` ([chapter 5](05-configuration.md#signed-control-messages)). The lines after it count [what gonn found](../reference/metrics.md#control-messages).
- **Unknown groups.** `group proposals` is the number of groups that wait for [your decision](07-groups.md#from-the-list-to-the-decision). Look at them once a week.
- **Web interface.** The lines that start with `web reader` count its requests ([below](#the-web-interface-for-readers)).

Reader posts are not included in the `articles` lines, except that one with a known Message-ID counts as `refused`; they are counted in `filing batch items`. See the [metrics reference](../reference/metrics.md) for every line.

### Sessions and logins

```console
$ gonn stats --site /var/lib/gonn | grep -E '^(nntp (sessions|connections)|logins web|login addr)'
nntp sessions login: 1
nntp sessions reader: 14
nntp sessions peer: 9
nntp sessions limit: 256
nntp connections refused full: 0
nntp connections refused login full: 0
nntp connections refused address: 3
nntp connections refused peer: 0
nntp connections refused account: 0
nntp connections refused readers: 0
nntp connections refused displaced: 0
nntp connections refused accept failed: 0
logins web reader ok: 21
logins web reader failed: 7
logins web reader locked out: 0
logins web reader busy: 0
login addresses locked: 0
```

- **`nntp sessions`** are open now: `login` has not logged in yet, `reader` and `peer` have. All together can be as many as `limit`.
- **`refused`** counts connections that were turned away, some of them only at the login, by [reason](../reference/metrics.md#refused-connections). `accept failed` should stay zero. The others are limits that hold.
- **`logins`** have such four lines for each service: `transit`, `reader`, `web reader`, `admin` and `peer`. A few `failed` are normal. `busy` should stay zero: these logins were refused although the password may have been right.
- `login addresses locked` are those that are [locked out](15-security.md#failed-logins-and-the-lockout) just now.

### The spam filter

```console
$ gonn stats --site /var/lib/gonn | grep -E '^(articles spam|spam filter)'
articles spam: 3
articles spam reported: 8
spam filter failures: 0
spam filter p50: 11.3µs
spam filter p99: 46.9µs
spam filter keys body: 7
spam filter keys dropped body: 0
spam filter keys sender: 22
spam filter keys dropped sender: 0
spam filter keys host: 8
spam filter keys dropped host: 0
```

- **`articles spam`** were dropped, and **`articles spam reported`** had a hit but were not dropped. Both count articles of peers since the start. `gonn spam status` has the hits of the last day and week for each check, posts of readers included ([chapter 19](19-spam-filter.md#read-the-reports)). The page [**Spam filter**](20-admin-interface.md#spam-filter-what-does-it-find) in the browser has them with their past.
- **`failures` should stay zero.** Each is an article that went past the filter because of an error in gonn. The log has it.
- **`p50` and `p99`** are the time for one article. They come from buckets that begin at 10 µs, so on a busy site the p50 is only an estimate.
- **`keys`** are the texts, senders and hosts that gonn counts just now, at most 100,000 for each check. Those of `sender` and `host` stay for a day, so these two may be full without a loss.
- **`keys dropped`** counts keys that had to go while their count still held. If it grows, more is going on than gonn can follow, and a flood can get past the check.

### Posts to moderators

On a site with [moderated groups](07-groups.md#moderated-groups), look at these lines too:

```console
$ gonn stats --site /var/lib/gonn | grep '^reader.*posts'
reader posts over limit: 2
reader moderated posts over limit: 5
reader posts forwarded: 5
reader posts forward failed prepare: 3
reader posts forward failed wait: 0
reader posts forward failed connect: 1
reader posts forward failed tls: 1
reader posts forward failed login: 3
reader posts forward failed sender: 1
reader posts forward failed recipient: 1
reader posts forward failed message: 4
```

- `forwarded` counts the posts the mail server took. It does not show that the moderator got them: an address that does not work shows up as an error mail in the mailbox of `mail.from`.
- Each `forward failed` is a reader who got a `441`. The last word is the step that failed. `prepare` means that mail is off or the group has no moderator address. `connect`, `tls`, `login` and `sender` point at the mail server or your settings, so they hit every group; `recipient` usually concerns one address. [Chapter 17](17-troubleshooting.md#posts-to-moderated-groups-fail) says what to do.
- Posts over a limit now and then are harmless. Many in a short time mean a stolen account, a broken program, or a limit too low for a busy moderator.

### The web interface for readers

If you offer the [web interface](10-readers.md#the-web-interface-for-readers), look at these lines. They are zero while it is off:

```console
$ gonn stats --site /var/lib/gonn | grep '^web reader'
web reader requests ok: 214
web reader requests refused: 3
web reader requests failed: 0
web reader requests aborted: 1
web reader requests running: 0
web reader requests over user limit: 0
web reader requests over site limit: 0
web reader menu p50: 14.2ms
web reader menu p99: 48ms
web reader sessions active: 2
web reader databases open: 1
```

- **`failed` should stay zero.** Each is an error of gonn, a damaged database, or a post that could not be filed or mailed. The log has the cause: look for `user database failed`, `reader request failed`, `local post` and `post not sent to the moderator`.
- `refused` is normal: wrong passwords, sessions that have ended, articles that are gone.
- `over user limit` points at an app that sends too much at once, `over site limit` at more readers than gonn answers at a time.
- `menu` is the time to make a group's menu, normally well below a second. It grows with the number of unread articles, and is longer when the articles are not in the system's file cache.
- `sessions active` counts the devices with a request in the last ten minutes, not all that are logged in.
- `databases open` is at most 64. With more readers than that at the same time, gonn closes and opens databases all the time, and may keep a request waiting for a place.

The text has sums over all calls. The JSON form and Prometheus have each call by itself, without naming a user or a group.

### The article store

```console
$ gonn stats --site /var/lib/gonn | grep -E 'article store|database articles'
database articles syncs: 17
database articles sync p50: 4.55ms
database articles sync p99: 9.88ms
article store size bytes: 246836346
article store log written bytes: 295768575
article store flush written bytes: 112694539
article store compaction written bytes: 135545412
article store compaction debt bytes: 0
```

- **`size bytes`** is what `articles.pebble` has on disk. It grows until the history window is full, and rises for a while during each compaction.
- **`written bytes`** count what gonn wrote since it started: first each change to the log, then the same entries to tables (`flush`), then tables merged into larger ones (`compaction`). The three together, divided by `filing batch items`, are the bytes written for each article. Look at it over a day or more, because flushes and compactions come in bursts.
- **`compaction debt bytes`** estimates what compaction still has to rewrite. It rises with each flush and falls with each compaction. **If it grows for hours, the disk is too slow for the feed.** The article store then gets larger and slower, and may make filing wait. `unknown` means that the store did not answer within half a second, because the disk is slow, full or failing.
- **`database articles sync`** is the time to sync the store's log. New articles wait that long, about once a second.

The [metrics reference](../reference/metrics.md#article-store) has the details.

### Searches

`gonn stats` has nothing about searches. `gonn search status` shows the [header file](12-maintenance.md#the-header-file-for-searches) and what it was asked:

```console
$ gonn search status --site /var/lib/gonn | grep -E '^(state|lag|damaged|searches|search p)'
state: following
lag: 0s
damaged blocks: 0
searches ok: 2
searches failed: 0
searches aborted: 0
search p50: 500µs
search p99: 4.94ms
```

- **`lag`** is how far the file is behind the feed, normally about a second. Until it catches up, searches miss the articles that arrived since. When peers send at full speed, filing comes first, and the lag grows for a while.
- **`failed`** should stay zero. Each is a search that could not read the file.
- `aborted` is normal: the reader left, or typed another search.
- The searches of `XPAT` are not counted. They do not use the file.

## The admin interface

The [admin interface](20-admin-interface.md) shows these numbers in the browser, once you have [switched it on](20-admin-interface.md#switch-it-on). It adds two things that `gonn stats` cannot do:

- **It says what needs attention,** by the rules of the [alerts](#alerts) below and with the same limits, and what to do about it.
- **It has a past.** gonn keeps [a value for each minute of 48 hours, and for each hour of 90 days](../reference/metrics.md#the-history-of-metrics), so you can compare today with last week.

It does not replace Prometheus. It tells you nothing unless you look, it is away when gonn is, and it keeps only a choice of the metrics. A site without Prometheus should at least have a [check from outside](#external-checks), and somebody who opens the overview each day. For that person, a [read-only account](20-admin-interface.md#who-gets-in) is enough.

## Prometheus

The same counters are available in Prometheus format, from two places. Use either or both.

### The plain listener

For a Prometheus on the same host or a private network:

```sh
gonn config set --site /var/lib/gonn metrics.address 127.0.0.1:9564
gonn config set --site /var/lib/gonn metrics.enabled true
```

It serves `GET /metrics` over plain HTTP **without authentication**. Anyone who can reach it can read your peer names and traffic ([what it reveals](../reference/metrics.md#what-the-plain-listener-reveals)). Keep it on loopback, a private address, or behind a firewall. On any address but loopback, gonn logs `WARN plain metrics listener is not on loopback` at start, on `reload` and on `config set`.

### The authenticated HTTPS endpoint

For a Prometheus elsewhere, use `/metrics` on the management listener with a bearer token:

```sh
umask 077
openssl rand -hex 32 > /var/lib/gonn/metrics.token
gonn config set --site /var/lib/gonn metrics.token-file metrics.token
gonn config set --site /var/lib/gonn web.enabled true
```

The file is read on every request; replace it to rotate the token, no reload needed. Give Prometheus a copy. Peer management logins cannot read metrics.

Use a long random token, as above: gonn warns of one with fewer than 32 characters, since it could be guessed. It logs wrong tokens as `metrics token refused`, at most once a minute with their number, and locks no address out for them. After a change of the token, that line means that Prometheus still has the old one.

### Scrape configuration

[`examples/prometheus/scrape.yml`](../examples/prometheus/scrape.yml) has a job for each endpoint, and a blackbox probe of the NNTP listeners. Scrape every 15 to 60 seconds.

The counters reset when gonn restarts. Prometheus's `rate()` and `increase()` handle that.

## What to watch

You have six questions. Each table has the numbers that answer one of them, the [alert](#alerts) that tells you, and what the list on the [overview](20-admin-interface.md#overview-do-i-have-to-do-something) of the admin interface then says. A dash means that there is none. [Chapter 17](17-troubleshooting.md#an-alert-fired) says for each alert what to do.

### Is it up?

| Watch | Series | Alert | The overview says |
|---|---|---|---|
| gonn answers | `up{job="gonn"}` | `GonnDown` | – It cannot say that gonn is down. |
| Others can reach it | `probe_success{job="gonn-nntp"}`, from the [probe](#external-checks) | `GonnListenerDown` | – |
| It stays up | `gonn_start_time_seconds` | `GonnRestarted` | – |
| There is room for more connections | `gonn_nntp_sessions`, `gonn_nntp_sessions_limit` | `GonnSessionsFull` | More than 90 % of the sessions are open |
| gonn can accept connections | `gonn_nntp_connections_refused_total` and `gonn_web_connections_refused_total`, with the reason `accept_failed` | `GonnAcceptFailing` | gonn could not accept connections |

### Does news come in?

| Watch | Series | Alert | The overview says |
|---|---|---|---|
| Articles arrive | `gonn_articles_total{decision="accepted"}` | `GonnFeedStopped` | No article for an hour |
| gonn takes them | `gonn_admission_state{state="running"}` | `GonnAdmissionStopped` | gonn takes no articles and no posts |
| All buffers work | `gonn_store_failed{store=~"cycbuff:.*"}` | `GonnStoreFailed`, as a page | The buffer has failed |
| Articles can be filed | `gonn_articles_total{decision="deferred"}` | `GonnDeferring` | Articles arrive but cannot be filed |
| They get to the disk | `gonn_sync_round_overdue_seconds` | `GonnSyncStalled` | gonn could not finish writing to disk |
| Peers send what you carry | `gonn_articles_total{decision="rejected"}` | `GonnMostlyRejected` | gonn has rejected many articles |
| The spam filter works | `gonn_spam_errors_total` | `GonnSpamFilterFailing` | The spam filter failed on some articles |
| Signed control messages take effect | `gonn_control_check_ready` | `GonnControlChecksOff` | gonn cannot check the signatures |

### Does news go out?

| Watch | Series | Alert | The overview says |
|---|---|---|---|
| Each peer takes what waits for it | `gonn_outbound_waiting`, `gonn_outbound_replies_total` | `GonnOutboundStuck`, `GonnOutboundBacklog` | Nothing could be delivered; many articles wait |
| Each peer wants what you send | `gonn_outbound_replies_total{result="refused"}` | `GonnPeerRefusesEverything` | The peer has refused every article |
| The queues work | `gonn_store_failed{store=~"queue:.*"}` | `GonnStoreFailed`, as a ticket | The queue has failed |
| Each article gets into the queue | `gonn_outbound_not_queued_total` | `GonnArticlesNotQueued` | Articles were not put in the queue |
| None leaves it undelivered | `gonn_outbound_dropped_total` | `GonnArticlesLost` | Articles left the queue |

**`GonnOutboundStuck` matters most:** it fires for every reason a peer gets nothing. `gonn_outbound_failures_total` and `gonn peer status` say [at which step](../reference/metrics.md#failed-connections-to-a-peer) the connection fails.

**An article can miss a peer in two ways.** `not_queued` counts those that never got into its queue, because your disk or the queue has a fault. `dropped` counts those that were in the queue and went, mostly because the peer was away for too long.

### Can people read, post and log in?

| Watch | Series | Alert | The overview says |
|---|---|---|---|
| The web newsreader works | `gonn_web_reader_requests_total{result="failed"}` | `GonnWebReaderFailing` | The newsreader in the browser got errors |
| Newsreaders get answers | `gonn_reader_commands_total`, with the results `busy` and `failed` | – | – |
| Posts reach the moderators | `gonn_posts_forward_failed_total` | `GonnModeratorMailFailing` | Posts could not be mailed |
| Searches find the newest articles | `gonn_search_lag_seconds` | `GonnSearchBehind` | Searches miss the last minutes |
| Searches find all | `gonn_search_damaged_blocks` | `GonnSearchDamaged` | Parts of the header file are damaged |
| The right password gets in | `gonn_logins_total{result="busy"}` | `GonnLoginsBusy` | Logins with the right password are refused |
| Nobody guesses passwords | `gonn_logins_total{result="failed"}` | `GonnManyFailedLogins` | More than 200 logins failed in an hour |

### Is there room, and does the disk keep up?

| Watch | Series | Alert | The overview says |
|---|---|---|---|
| Free space | `gonn_storage_free_bytes`, `gonn_storage_min_free_bytes` | `GonnFreeSpaceLow` | How much is left |
| How full the disk is | `node_filesystem_avail_bytes`, from the node exporter | `GonnDiskFilling` | – |
| What is too old goes | `gonn_expiry_failing` | `GonnExpiryFailed` | The daily expiry stopped early |
| Each sync is quick | `gonn_spool_sync_seconds_total`, `gonn_database_sync_duration_seconds` | `GonnSlowSync` | Writing takes more than 0.5 s each time |
| The writer has time left | `gonn_filing_busy_seconds_total` | `GonnWriterSaturated` | gonn files more than 80 % of the time |
| The [article store](#the-article-store) keeps up | `gonn_article_store_compaction_debt_bytes` | `GonnCompactionBehind` | The article store has much to rewrite |
| Files that gonn may still open | `process_open_fds`, `process_max_fds` | – `GonnAcceptFailing` fires when none is left. | – |

### What ends soon?

| Watch | Series | Alert | The overview says |
|---|---|---|---|
| The certificate that gonn uses | `gonn_certificate_expiry_timestamp_seconds` | `GonnCertificateEnding` | When it ends, 14 days before |
| The certificate that others see | `probe_ssl_earliest_cert_expiry`, from the [probe](#external-checks) | `GonnCertificateExpiring` | – |
| [Rules of the spam filter](19-spam-filter.md#keep-something-out) with a last day | – | – | How many are past it |

### More queries

These have no alert. They show what is usual on your site, and why something is slow. The [metrics reference](../reference/metrics.md) explains every series.

| Signal | Query | Healthy |
|---|---|---|
| Incoming feed | `rate(gonn_articles_total{decision="accepted"}[5m])` | Steady, follows the daily pattern |
| Duplicates offered | `rate(gonn_articles_total{decision="refused"}[5m])` | Any level; grows with the number of upstreams |
| Articles for unknown groups | `rate(gonn_articles_total{decision="junk"}[1h])` | Small next to accepted; otherwise the upstream sends groups you do not carry ([chapter 9](09-subscriptions.md#tell-the-upstream-what-you-do-not-want)) |
| Spam found | `sum by (check, action) (rate(gonn_spam_hits_total[1h]))` | Follows the feed; a sudden rise is a flood, or a check that is wrong about something new ([chapter 19](19-spam-filter.md#floods)) |
| Spam dropped | `rate(gonn_articles_total{decision="spam"}[1h])` | Zero while all checks report; then small next to accepted |
| Spam by peer | `sum by (peer) (rate(gonn_spam_peer_hits_total[1h]))` | No peer stands out for long; otherwise tell its operator |
| Floods that can get past the counters | `sum by (check) (increase(gonn_spam_keys_dropped_total[1h]))` | Zero |
| Proposed groups | `gonn_group_proposals` | A few; a sudden rise means that somebody invents groups |
| Offers put off | `rate(gonn_offers_deferred_total{reason!="in_transfer"}[5m])` | Zero; `admission_stopped` goes with `gonn_admission_state`, `store_error` means the article store cannot be read |
| Volume | `rate(gonn_accepted_bytes_total[1d]) * 86400` | Bytes per day, for buffer sizing (chapter 6) |
| Batching | `rate(gonn_filing_items_total[5m]) / rate(gonn_filing_batches_total[5m])` | Rises with load; 1 when idle |
| Slow flushes | `histogram_quantile(0.99, rate(gonn_spool_sync_duration_seconds_bucket[5m]))` | Tens of milliseconds at most on SSD |
| Article store syncs | `histogram_quantile(0.99, sum by (le) (rate(gonn_database_sync_duration_seconds_bucket{database="articles"}[5m])))` | Tens of milliseconds at most on SSD; filing waits for them |
| Slow batches | `histogram_quantile(0.99, rate(gonn_filing_batch_duration_seconds_bucket[5m]))` | Well below the sync interval |
| Size of the article store | `gonn_article_store_size_bytes` | Levels off once the history window is full |
| Bytes written for each article | `sum without (source) (increase(gonn_article_store_written_bytes_total[1d])) / increase(gonn_filing_items_total[1d])` | About 1,000 with ten million articles in history, less with a smaller one; it does not grow from week to week |
| Memory and processor time of gonn | `process_resident_memory_bytes`, `rate(process_cpu_seconds_total[5m])` | Steady from week to week ([chapter 14](14-performance.md)) |
| Reply time to upstreams | `histogram_quantile(0.99, sum by (command, le) (rate(gonn_transit_reply_duration_seconds_bucket[5m])))` | Milliseconds; steady under load |
| Articles that a peer broke off | `sum by (peer) (increase(gonn_inbound_aborted_total[1h]))` | A few |
| Delivery per peer | `rate(gonn_outbound_replies_total{result="accepted"}[5m])` | Follows the incoming feed and the peer's subscription |
| Connections per peer | `gonn_outbound_connections` | 0 or 1 for a small feed; more while there is a backlog ([chapter 8](08-peers.md#choosing-the-number-of-connections)) |
| Failed connections to a peer | `sum by (peer, step) (increase(gonn_outbound_failures_total[1h]))` | A few; [the step](../reference/metrics.md#failed-connections-to-a-peer) says why a peer gets nothing |
| Downstream round trip | `histogram_quantile(0.5, sum by (peer, command, le) (rate(gonn_outbound_round_trip_seconds_bucket[5m])))` | Near the network round trip to the peer |
| Posts over a limit | `sum by (limit) (increase(gonn_posts_over_limit_total[1h]))` | Zero or a few |
| Time for a mail to a moderator | `histogram_quantile(0.9, rate(gonn_mail_duration_seconds_bucket[1h]))` | A second or two. The reader waits as long |
| Newsreaders without an answer | `sum by (command, result) (increase(gonn_reader_commands_total{result!="ok",result!="aborted"}[1h]))` | Zero; `busy` now and then with large groups |
| Time to load the articles of a group | `histogram_quantile(0.99, rate(gonn_reader_command_duration_seconds_bucket{command="overview"}[1h]))` | Below a second or two |
| Web interface over a limit | `sum by (limit) (increase(gonn_web_reader_over_limit_total[1h]))` | Zero or a few |
| Time for a menu | `histogram_quantile(0.99, rate(gonn_web_reader_request_duration_seconds_bucket{call="GET /groups/{group}/menu"}[1h]))` | Well below a second |
| Errors of the other web apps | `sum by (app) (increase(gonn_web_requests_total{result="failed"}[1h]))` | Zero |


## Alerts

[`examples/prometheus/alerts.yml`](../examples/prometheus/alerts.yml) has the rules below. The label `severity` is `page` for what cannot wait until the morning, and `ticket` for what can. The text of each alert names the part of this handbook that helps, and [chapter 17](17-troubleshooting.md#an-alert-fired) has them all in one table.

| Alert | Fires when |
|---|---|
| `GonnDown` | No successful scrape for 5 minutes |
| `GonnRestarted` | More than two restarts in an hour |
| `GonnFeedStopped` | No accepted article for an hour |
| `GonnMostlyRejected` | More than half as many articles rejected as accepted, for two hours |
| `GonnAdmissionStopped` | The admission state was `running` for less than three quarters of ten minutes, and that for 5 minutes: about 8 minutes after gonn stops taking articles, or if it stops again and again |
| `GonnStoreFailed` | A buffer or the queue for a peer has failed. A buffer pages, a queue makes a ticket. Either takes nothing until a restart |
| `GonnSyncStalled` | A [sync round](06-storage.md#the-sync-round) has been running or due for 5 minutes |
| `GonnExpiryFailed` | A daily expiry failed, and no run has ended well since, also none by hand |
| `GonnSessionsFull` | More than 90 % of the places for NNTP sessions have been taken for 10 minutes |
| `GonnAcceptFailing` | gonn could not accept a connection in the last 15 minutes |
| `GonnLoginsBusy` | Logins found no free place for their password check, for 10 minutes |
| `GonnManyFailedLogins` | More than 200 logins failed in an hour |
| `GonnDeferring` | More than one deferral per second for 15 minutes |
| `GonnWriterSaturated` | The filing writer busy for more than 80 % of the time, for 30 minutes |
| `GonnSlowSync` | Over 0.5 s for each sync of a buffer, the article store or `metadata.sqlite`, for 15 minutes |
| `GonnCompactionBehind` | The article store's compaction debt is over 1 GB, and higher than three hours ago, for an hour |
| `GonnFreeSpaceLow` | The filesystem of the storage directory has less than twice [`disk.min-free`](../reference/environment.md#free-space) left, for 5 minutes. Needs no other exporter |
| `GonnDiskFilling` | The filesystem is more than 80 % full for 30 minutes. Needs the node exporter; set `mountpoint` to your own |
| `GonnOutboundBacklog` | More than 10,000 articles waiting for a peer, for 30 minutes |
| `GonnOutboundStuck` | Articles waiting for a peer that has answered no offer for half an hour, and that for 30 minutes |
| `GonnArticlesNotQueued` | Accepted articles were not queued for a peer in the last 15 minutes |
| `GonnArticlesLost` | Articles left the queue for a peer in the last 15 minutes before it could get them |
| `GonnPeerRefusesEverything` | A peer refuses every offer for two hours |
| `GonnModeratorMailFailing` | A post could not be mailed to a moderator in the last hour |
| `GonnControlChecksOff` | gonn cannot check signatures of control messages for an hour. Remove the rule if you set `controls.check-signatures` to `false`. |
| `GonnWebReaderFailing` | The web interface answered a reader with an error of the server in the last hour |
| `GonnSpamFilterFailing` | The [spam filter](#the-spam-filter) failed on an article in the last hour, and let it through |
| `GonnSearchDamaged` | The header file has had damaged blocks for two hours. gonn repairs it by itself, but at most once a day |
| `GonnSearchBehind` | The header file has been more than 10 minutes behind the feed for 15 minutes, and is not being made for the first time |
| `GonnCertificateEnding` | The certificate that gonn uses, or one in its chain, ends within 14 days. Needs no probe |
| `GonnCertificateExpiring` | The certificate that the probe sees ends within 14 days. Needs the [probe](#external-checks) |
| `GonnListenerDown` | The [probe](#external-checks) fails for 5 minutes |

`GonnDown` looks for the scrape job `gonn`, the plain listener. If you scrape only the HTTPS endpoint, change the job in that rule to `gonn-https`, or it never fires. With both jobs, the alerts on the other gonn metrics fire once for each.

The thresholds are starting points. A small site with a quiet feed needs longer windows for `GonnFeedStopped`; a large one may want a lower backlog limit.

[`alerts_test.yml`](../examples/prometheus/alerts_test.yml) tests every rule with synthetic series, including a healthy site that must fire nothing. After changing a rule or threshold, run both checks:

```sh
promtool check rules alerts.yml
promtool test rules alerts_test.yml
```

**There is no alert for proposed groups,** since nothing breaks while they wait. Look at `gonn_group_proposals` in your weekly review instead. An upstream that sends mostly groups you do not carry does not fire `GonnMostlyRejected` if `junk` is on: watch `decision="junk"` for that.

**There is no alert for a flood of spam** either, or for spam that was dropped. The log has a line for each [flood](19-spam-filter.md#floods), and the overview of the [admin interface](20-admin-interface.md) shows those that run now. What was dropped by mistake no metric can show: go through the list once a week ([chapter 12](12-maintenance.md#the-spam-filter)).

## External checks

Check each public listener from outside, the way peers and readers see it. The [blackbox exporter](https://github.com/prometheus/blackbox_exporter) module in [`examples/prometheus/blackbox.yml`](../examples/prometheus/blackbox.yml) opens a TLS connection, verifies the certificate, and expects gonn's `201` greeting. Probe the NNTP implicit-TLS port, which peers and readers share. It also yields `probe_ssl_earliest_cert_expiry` for the certificate alert.

By hand:

```sh
openssl s_client -connect news.example.net:563 -servername news.example.net -verify_return_error -quiet </dev/null
openssl s_client -connect news.example.net:119 -starttls nntp -verify_return_error </dev/null
```

The first prints `201 gonn ready` after the certificate check.

## Logs

gonn writes logs to standard error, one line each, with a timestamp and level. Under systemd they go to the journal:

```sh
journalctl -u gonn --since today
```

At startup gonn logs its runtime settings, where each setting comes from ([chapter 5](05-configuration.md#changing-settings-on-a-running-site)), the check of the [metadata database](13-backup-and-recovery.md#a-damaged-metadata-database) and the [article store](13-backup-and-recovery.md#a-damaged-article-store), and `gonn ready`:

```text
2026/12/14 15:12:09 INFO runtime settings threads=18 ingest-workers=144 max-sessions=256 max-login-sessions-per-address=8 write-batch=256 outbound-window=256 sync-interval=1s sync-bytes=67108864 spool-reserve=67108864 storage-metrics-interval=1m0s min-free=1073741824 metadata-check-at-start=true article-cache=301989888 login-window=10m0s login-delay-after=5 login-max-delay=30s login-lockout-after=20 login-lockout=15m0s max-pending-controls=10000 checkgroups-max-bytes=1048576 checkgroups-max-lines=20000 max-pending-checkgroups-bytes=67108864
2026/12/14 15:12:09 INFO settings sources path-identity=site.yaml mail-complaints-to=default ...
2026/12/14 15:12:11 INFO metadata database checked took=0s
2026/12/14 15:12:11 INFO article store checked took=65ms
gonn ready
```

After that, most lines are warnings or errors about something that went wrong. The `INFO` lines report changes of state, the daily expiry run, refused connections, changes of the site, unapproved articles, control messages that took effect or were not listed, and each post mailed to a moderator. The [log messages reference](../reference/log-messages.md) has every message, with its fields and what to do. These are worth an alert or a look:

| Message | Meaning |
|---|---|
| `TLS certificate refresh failed` | The certificate files could not be loaded; the old pair stays in use (chapter 4). |
| `scheduled expiry finished` | The daily expiry run ended well, with what it removed (chapter 12). If this line is missing for a day, the run did not happen. |
| `scheduled expiry incomplete` | Daily expiry stopped early; run `gonn storage expire` (chapter 12). |
| `article transfer deferred`, `streaming article transfer deferred` | An incoming article could not be filed; the sender will retry. |
| `rejected article not entered in history` | The Message-ID of a rejected article could not be written to the article store, so the article will be transferred again. The `admission:` line of `gonn stats` shows whether the store has failed. |
| `local post deferred` | A reader post could not be filed. |
| `admission state changed` | gonn stopped taking articles, or takes them again, with the state and the reason ([chapter 17](17-troubleshooting.md#admission-paused-or-stopped)). |
| `start waits for space to open the article store` | The disk is full, and gonn cannot start before there is space (chapter 17). |
| `sync failed`, `sync waits for space` | A store could not be synced, for good or until there is space, with the store and the error (chapter 17). |
| `sync takes long` | The sync of a store has run for 10 seconds and has not ended. The disk hangs, or is far too slow ([chapter 17](17-troubleshooting.md#slow-filing-or-syncs)). |
| `post not sent to the moderator` | A reader's post to a moderated group could not be mailed, with the account, the group, the Message-ID, the step and the error. The reader got a `441` ([chapter 17](17-troubleshooting.md#posts-to-moderated-groups-fail)). |
| `post limit reached` | An account is over its post limit, with the limit and the time of its next post. At most one line per account per minute. |
| `outbound connection failed`, `outbound session failed`, `outbound connection restored` | gonn could not connect to a peer, verify its TLS certificate or log in, or the peer hung or broke off later, with the peer, the address, the step and the error; and when it answered offers again. The same failure is logged once an hour (chapter 8). |
| `legacy peer: its feeds run without TLS and login` | One line at each start for every [legacy peer](08-peers.md#legacy-peers), as a reminder. If you did not make it one, somebody else did. |
| `lookup of a legacy peer's host failed`, `a legacy peer's host has no address any more`, `legacy peers share an address`, `ignored addresses that a legacy peer cannot have` | The DNS gives no usable address for a legacy peer, so it cannot feed you, or soon will not ([chapter 8](08-peers.md#host-names-addresses-and-networks)). |
| `a legacy peer's host has new addresses` | From now on these addresses may feed you as that peer. The line also comes after you have entered the name. |
| `additional outbound connection failed` | gonn could not open a further connection to a peer beside the open ones, with their number and the error. Delivery goes on. The same failure is logged once an hour. If the peer refused it, `--connections` with the number the peer allows stops it (chapter 8). |
| `user database failed` | The database of a web reader cannot be used, with the account, the file and the error. At most one line per account per minute. That reader gets errors, the others do not ([chapter 13](13-backup-and-recovery.md#a-damaged-user-database)). |
| `reader request failed` | A call of the web interface failed for another reason, with the call and the error. |
| `removed the user database of a missing account` | At the start, gonn deleted the database of an account that is not in `nnrp/readers.yaml`. If you did not remove that account, you have lost it: restore both files. |
| `article rejected: no Approved header for moderated group` | A peer sent an unapproved article for a moderated group you carry, with the group, the Message-ID and the peer. At most one line per peer per minute; the `rejected` count has them all (chapter 17). |
| `append outbound queue after article acceptance` | An accepted article could not be queued for a peer; that peer will not get it. On a full disk this is logged once, and `outbound queue appends resumed` follows when there is space. Every such article counts in `gonn_outbound_not_queued_total`, also while the warning is not repeated ([chapter 17](17-troubleshooting.md#a-queue-does-not-take-articles)). |
| `outbound queue failed, queuing stopped until a restart` | An I/O error in a peer's queue, with the peer and the error (chapter 17). |
| `outbound queue has lines that cannot be read, they are skipped` | Damage in a file of a queue, with the file and the place of the first such line. The articles in those lines are not sent; the rest are. Logged once for each file. |
| `outbound queue cannot read a file, its articles wait there until a restart` | A file of a queue cannot be read, with its name and the error. The rest of the queue goes on ([chapter 17](17-troubleshooting.md#a-queue-does-not-take-articles)). |
| `open outbound queue` | A peer's queue could not be opened, with the peer and the error. gonn tries again when it next needs the queue. |
| `outbound queue without a peer, it is kept` | There is a queue, but no peer of that name ([reference](../reference/peer-files.md#the-queue)). |
| `cannot forward retained article` | A stored article could not be prepared for delivery and was skipped. |
| `sweep overwritten articles` | Clearing wrapped articles from the index failed; it is retried. |
| `the header file is damaged and is made again` | Searches had met damage, or gonn could not use the file. It repairs this by itself; if it happens again, check the disk. |
| `the header file is damaged again, and is not made again before a day has passed, unless asked for` | gonn repaired the file less than 24 hours ago. Check the disk, then run `gonn search rebuild` (chapter 17). |
| `the header file is from another version of gonn and is made again` | Normal after an upgrade or a downgrade. |
| `the header file waits for an article that cannot be read`, `the header file leaves out articles that cannot be read` | The disk failed to read articles from a buffer. gonn tries for a minute, then goes on without them. Check the disk (chapter 17). |
| `the header file is not tidied up, gonn tries again` | Old parts of the file could not be deleted or synced. Searches are not affected, but the space is not free. Logged once until it works again. |
| `the header file waits for space`, `the header file cannot be written, gonn tries again` | New articles are not in searches until it goes on, with the reason. `the header file goes on` follows. |
| `the new header file is given up, the old one stays in use`, `the header file cannot be made again now, the old one stays in use` | A rebuild stopped or did not begin, usually for lack of space, with the reason (chapter 17). |
| `metrics token refused` | Somebody asked for `/metrics` with a wrong token: how often since the last such line, and the latest address. |
| `metrics token unavailable` | The token file is missing or empty, or group or others can read it. |
| `metrics token has fewer than 32 characters` | The token could be guessed; make a longer one. Logged at start, on `reload` and on `config set`. |
| `login failed` | A failed login, with the service, the name and the client's address. Feed these to fail2ban (chapter 15). |
| `logins find no free place` | All places for password checks were taken, so logins were refused, with the service, their number and the latest address ([chapter 17](17-troubleshooting.md#logins-are-refused-or-slow)). |
| `login lockout started`, `login lockout refused attempts`, `login lockout ended` | An address was locked out after repeated failed logins, how many logins from it were refused in the last minute, and when that ended (chapter 15). |
| `site changed` | Somebody changed the site, or tried to: who, what, on which thing, and whether it worked. `gonn admin log` [lists the same](20-admin-interface.md#the-journal). Look for changes that nobody of you made. |
| `write the journal of changes` | A change is not in the journal, because it could not be written. The line `site changed` before it has it. Look at the disk. If it failed, gonn takes no articles until a restart. |
| `admin request failed` | A page of the admin interface got an error of gonn, with the call and the error. |
| `connection refused` | A connection got a `400` greeting because the service was full (`Too many connections`), too many sessions had not logged in, or a legacy peer had too many, with the service, the address and the reason. At most one line per address per minute and service. |
| `cannot accept connections`, `connections are accepted again` | The system hands over no new connections, usually because too many files are open; and the end of that ([chapter 17](17-troubleshooting.md#connections-are-refused)). |
| `plain metrics listener is not on loopback` | `metrics.address` exposes the unauthenticated metrics listener; logged at start, on `reload` and on `config set`. |
| `signatures of control messages are not checked` | gonn cannot find any control message genuine, for the reason given. Logged at the start and when it changes ([reference](../reference/metrics.md#control-messages)). |
| `genuine group control message applied` | A signed message changed your catalogue; the line lists the groups. As a warning, with `it removed many groups`: look whether that is right ([chapter 7](07-groups.md#signed-messages-take-effect-at-once)). |
| `genuine group control message not applied, left for review` | It waits for you, for the reason given ([chapter 7](07-groups.md#the-review-list)). |
| `genuine group control message not applied, a newer one was` | An old message came again. Nothing to do. |
| `group control message signed with a key past its expiry date` | It took effect all the same. Look for a new key ([chapter 7](07-groups.md#the-keys)). |
| `group control message with a bad signature, not listed` | A forged or damaged control message. Nothing to do. |
| `a spam flood begins`, `a spam flood ended` | One line each for a flood, with the check, the peer or the account, and the number. If the check only reports, the flood gets through ([chapter 19](19-spam-filter.md#floods)). |
| `more spam floods began or ended than the log shows` | More than 10 floods began or ended within a minute. `gonn spam list` has the hits. |
| `the spam filter failed, the article goes past it` | An error in gonn, at most one line in a minute. The article was accepted. Report it. |
| `no copy of a dropped article is kept in the group spam` | An article was dropped without a copy, for the reason given. Without a buffer, `gonn spam mode <check> drop` makes one. |
| `pending control list full`, `pending checkgroups exceed their size cap` | New control messages are not being listed for review, at most once a minute (chapter 7). |
| `management listener stopped` | The HTTPS listener failed. |
| `http: TLS handshake error from ...` | A client spoke plain HTTP or bad TLS to the management listener. Usually harmless. |

A post that was mailed logs `INFO post sent to the moderator`. These lines name the account by its `account-id`. To find the username:

```sh
grep -B1 'account-id: f6f2859421fa0b73e7ce6e4432b2e1af' /var/lib/gonn/nnrp/readers.yaml
```

The log level and format are fixed. gonn has no debug logging you can turn on. It does not log the requests of the web interface: monitor the counters instead. Of the logins that succeed, it logs only those of [admins](15-security.md#the-log-lines). The [journal](20-admin-interface.md#logins) has all logins on the web.

## Dashboards

gonn ships no Grafana dashboard. A useful layout, one row each:

1. **Feed**: accepted, refused, rejected, spam, and deferred rates stacked; accepted bytes per second; p50 and p99 reply time per transit command.
2. **Peers**: per-peer accepted delivery rate; `gonn_outbound_waiting` and `gonn_outbound_connections` per peer; p50 round trip per peer.
3. **Storage**: writer busy ratio; p50 and p99 sync time per buffer and of the article store; p99 filing batch time; filing items per batch; size and compaction debt of the article store.
4. **Web interface**, if you offer it: requests by result, p99 menu time, active sessions.
5. **Logins and connections**: `gonn_logins_total` by service and result; `gonn_nntp_sessions` by state, with its limit.
6. **Health**: `up`, uptime from `time() - gonn_start_time_seconds`, days until the certificate ends, free space, open files, memory, probe results.

## Checklist

- [ ] Prometheus scrapes gonn, through the plain listener on a private address or the token endpoint
- [ ] Alert rules loaded and routed to someone
- [ ] Blackbox probes on each public NNTP port
- [ ] Journal kept long enough to look back a week

## See also

- [Metrics reference](../reference/metrics.md)
- [Maintenance jobs](12-maintenance.md)
- [Performance tuning](14-performance.md)
- [Troubleshooting](17-troubleshooting.md)
