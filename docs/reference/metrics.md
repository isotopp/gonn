# Metrics reference

gonn keeps counters from the moment the daemon starts. A restart resets them to zero. They are available as text from `gonn stats` and in the Prometheus text format (version 0.0.4) from `/metrics`. Chapter 11 of the handbook explains what to watch.

## Endpoints

| Where | Settings | Authentication |
|---|---|---|
| `gonn stats` | always | control socket (daemon user) |
| `http://<metrics.address>/metrics` | `metrics.enabled`, `metrics.address` (default `127.0.0.1:9564`) | none |
| `https://<web.address>/metrics` | `web.enabled` and `metrics.token-file` | `Authorization: Bearer <token>` |

The token file is relative to the site directory unless absolute. It is read on every request, so it can be replaced without a reload; surrounding white space is ignored. Without `metrics.token-file`, the HTTPS endpoint returns `404`. The file must be private, as described under [secret files](site-yaml.md#secret-files): `serve`, `reload` and `config set` refuse a token file that group or others can read. A missing or wrong token gets `401` with `WWW-Authenticate: Bearer realm="gonn metrics"`. A request with a token gets `503 Metrics unavailable` if the file is missing or empty, or has become readable by group or others. gonn logs both, as [`metrics token refused` and `metrics token unavailable`](log-messages.md#settings-certificate-and-listeners), each at most once a minute with their number. Wrong tokens lock no address out. While `web.enabled` is on and the token has fewer than 32 characters, gonn logs a warning at start, on `reload` and on `config set`, but takes the token. Peer management logins cannot read metrics.

### What the plain listener reveals

The plain listener has no authentication. Anyone who can reach it reads every series below, including:

- the name of every outbound peer and every [legacy peer](cli.md#legacy-peers), as the `peer` label, and which feeds run without TLS and login (`gonn_legacy_peer`);
- the name of every peer that sends articles, how many of them [the spam filter](nntp-responses.md#the-spam-filter) hit, and the names of [your rules](cli.md#spam-rules) (`gonn_spam_…`);
- each peer's queue depth (`gonn_outbound_waiting`) and open connections (`gonn_outbound_connections`), and so when a peer is down or slow;
- each peer's reply counts (`gonn_outbound_replies_total`) and round-trip times (`gonn_outbound_round_trip_seconds`);
- each peer queue's sync times (`gonn_database_sync_duration_seconds{database="queue"}`), and the site's own sync rounds;
- how much space is left on the filesystem of the storage directory, and at how much gonn stops;
- how many sessions and web connections are open, how many there may be, and how many were turned away;
- how many logins failed, and how many addresses are locked out, without a name or an address;
- why connections to each peer failed, and how many articles it lost (`gonn_outbound_failures_total`, `gonn_outbound_dropped_total`);
- when the certificate ends, and how much memory, processor time and files gonn uses;
- how much newsreaders, admins and the staff of peers do (`gonn_reader_commands_total`, `gonn_web_requests_total`), without a name;
- the size of the article store and what it writes, and so how much history the site keeps and how fast it files;
- the article and byte counts, the admission state and failed stores, and the buffer names;
- whether gonn can check the signatures of control messages, and how many it found unsigned, forged and so on;
- how much the web newsreader is used (`gonn_web_reader_…`), without the name of a user or a group;
- how many articles the site has, how far back they go, and how many searches there are (`gonn_search…`), without what was searched for.

Keep it on loopback, or on a network only the scraper can reach. While it is bound to anything else, gonn logs once at start, once on each `reload` and once on each `config set`:

```
WARN plain metrics listener is not on loopback; it serves peer names and traffic without authentication address=<bound address>
```

The check uses the address the listener is bound to: `localhost` that resolves to loopback gives no warning, and `0.0.0.0`, `[::]` or an empty host does. For a remote Prometheus, prefer the HTTPS endpoint with a token.

## Prometheus series

| Series | Type | Labels | Meaning |
|---|---|---|---|
| `gonn_start_time_seconds` | gauge | | Daemon start time, Unix seconds |
| `gonn_admission_state` | gauge | `state` | One series for each admission state, `running`, `disk_full`, `low_space` and `failed`; the current one is 1, the others 0. See [Admission state](#admission-state) |
| `gonn_store_failed` | gauge | `store` | 1 for each store that failed permanently since the start (`articles`, `metadata`, `cycbuff:<name>`, `queue:<peer>`); absent for the others |
| `gonn_storage_free_bytes` | gauge | | Bytes that gonn can still write on the filesystem of the storage directory (`paths.storage`), without what the filesystem reserves for root. Absent from a scrape if they cannot be read. Buffers and stores that you put on other filesystems are not in it |
| `gonn_storage_min_free_bytes` | gauge | | [`disk.min-free`](environment.md#free-space), below which gonn takes no articles. 0 if it is off. |
| `gonn_certificate_expiry_timestamp_seconds` | gauge | | When the TLS certificate that gonn uses ends, Unix seconds. With a chain, it is the first end of all in it. It changes when gonn loads a renewed one, at a reload or by itself. |
| `gonn_expiry_runs_total` | counter | `result` | Runs of the daily [expiry](../handbook/12-maintenance.md#expiry): `ok`, and `failed` for one that stopped early. `gonn storage expire` and a run that ends because gonn stops are not counted |
| `gonn_expiry_failing` | gauge | | 1 if a daily expiry failed and no run has ended well since, neither a daily one nor `gonn storage expire`. 0 otherwise, and after a restart |
| `gonn_nntp_sessions` | gauge | `state` | Open NNTP sessions: `login` has not logged in, `reader` is one of a reader, `peer` of a peer |
| `gonn_nntp_sessions_limit` | gauge | | How many there may be in all, [`GONN_MAX_SESSIONS`](environment.md#concurrency) |
| `gonn_nntp_connections_refused_total` | counter | `reason` | NNTP connections and logins turned away; see [Refused connections](#refused-connections) |
| `gonn_web_connections` | gauge | `service` | Open connections of the web listener (`management`) and of the plain metrics listener (`metrics`) |
| `gonn_web_connections_limit` | gauge | `service` | How many [each may have](management-api.md#limits-for-connections) in all |
| `gonn_web_connections_refused_total` | counter | `service`, `reason` | Those closed at once; see [Refused connections](#refused-connections) |
| `process_open_fds` | gauge | | Open files of gonn, sockets included. Absent if the system does not tell. |
| `process_max_fds` | gauge | | How many files gonn may have open. Absent if the system does not tell. |
| `gonn_logins_total` | counter | `service`, `result` | [Logins](#logins) that had their answer |
| `gonn_login_addresses_locked` | gauge | | Addresses that are [locked out](../handbook/15-security.md#failed-logins-and-the-lockout) now, an IPv6 /64 as one |
| `process_resident_memory_bytes` | gauge | | Memory of gonn that is in RAM. Absent if the system does not tell, as on macOS. |
| `process_cpu_seconds_total` | counter | | Time that gonn has used the processors, also in the system |
| `go_goroutines` | gauge | | Goroutines that exist. They follow the sessions; a number that only rises is a fault of gonn. |
| `gonn_articles_total` | counter | `decision` | Transit articles by decision: `accepted`, `refused`, `rejected`, `deferred`, `junk`, `spam` |
| `gonn_spam_errors_total` | counter | | Articles that went past the [spam filter](nntp-responses.md#the-spam-filter) because it failed. See [the log](log-messages.md) |
| `gonn_spam_hits_total` | counter | `check`, `action` | [Hits of the spam filter](#hits-of-the-spam-filter) on articles of peers and posts of readers |
| `gonn_spam_peer_hits_total` | counter | `peer`, `action` | Those on the articles of each peer that may send any |
| `gonn_spam_rule_hits_total` | counter | `rule` | Articles and posts that each [rule](cli.md#spam-rules) hit, `accept` rules included. A rule that is removed has no series any more. |
| `gonn_spam_check_seconds` | histogram | | Time the spam filter took for each article; see [Latency histograms](#latency-histograms) |
| `gonn_spam_keys` | gauge | `check` | Keys in the table of `body`, `sender` and `host`, at most 100,000 each. A key is, for example, one text. The keys of `sender` and `host` stay for a day, so these tables may be full without a loss. |
| `gonn_spam_keys_dropped_total` | counter | `check` | Keys that lost their place in a full table while their count still held. If it grows, floods can get past the check. |
| `gonn_offers_deferred_total` | counter | `reason` | Offers of peers that gonn put off: `in_transfer`, `admission_stopped`, `store_error`. See [Deferred offers](#deferred-offers) |
| `gonn_accepted_bytes_total` | counter | | Bytes of accepted transit articles |
| `gonn_transit_reply_duration_seconds` | histogram | `command` | Time to answer `ihave`, `check` and `takethis` from transit peers; see [Latency histograms](#latency-histograms) |
| `gonn_reader_post_duration_seconds` | histogram | | Time to answer reader posts, the sync round included; see [Latency histograms](#latency-histograms) |
| `gonn_posts_over_limit_total` | counter | `limit` | Reader posts refused because the account reached a [post limit](site-yaml.md#post-limits): `posts` for all posts, `moderated` for posts forwarded to moderators. A refused post counts for one of them. |
| `gonn_posts_forwarded_total` | counter | | Reader posts [mailed to the moderator](nntp-responses.md#posts-to-moderated-groups) of a moderated group |
| `gonn_posts_forward_failed_total` | counter | `step` | Reader posts that could not be mailed to the moderator, by the step that failed: `prepare` (mail is off, or no address for the group), `wait`, `connect`, `tls`, `login`, `sender`, `recipient` or `message`, as [`gonn mail check`](cli.md#gonn-mail) names them |
| `gonn_control_check_ready` | gauge | | 1 if gonn can check the signatures of group control messages, else 0; see [Control messages](#control-messages) |
| `gonn_mail_duration_seconds` | histogram | | Time that the mail server took for each post to a moderator, also if it failed; see [Latency histograms](#latency-histograms) |
| `gonn_control_messages_checked_total` | counter | `state` | Group control messages checked, by the [state](#control-messages) found |
| `gonn_control_messages_genuine_total` | counter | `result` | Those with a good signature that took effect (`applied`), and those that did not because a newer message had (`older`), without a `checkgroups` with an [older serial](checkgroups.md#applied-serials), which is not checked; see [genuine messages](cli.md#genuine-messages) |
| `gonn_group_proposals` | gauge | | [Unknown groups](cli.md#unknown-groups) that gonn proposes. Absent from a scrape if they cannot be counted |
| `gonn_control_messages_waiting` | gauge | | Control messages that wait for [your decision](../handbook/07-groups.md#the-review-list). Absent if they cannot be counted. |
| `gonn_reader_commands_total` | counter | `command`, `result` | Commands of newsreaders that have logged in, by [group and result](#commands-of-newsreaders) |
| `gonn_reader_command_duration_seconds` | histogram | `command` | Time of those with the result `ok`, for `article`, `overview`, `search` and `list`; see [Latency histograms](#latency-histograms) |
| `gonn_web_requests_total` | counter | `app`, `result` | Requests to the [admin interface and the interface for peers](#requests-to-the-other-apps), `admin` and `peers`, by result |
| `gonn_web_reader_requests_total` | counter | `call`, `result` | Requests of the [web newsreader](reader-api.md), by call and [result](#web-reader-results) |
| `gonn_web_reader_request_duration_seconds` | histogram | `call` | Time to answer those with the result `ok`; see [Latency histograms](#latency-histograms). A call has no series before its first answer. |
| `gonn_web_reader_requests_running` | gauge | | Requests that gonn works on now, at most 64. Logins, and requests whose body is still arriving or whose reply is being sent, are not in it. |
| `gonn_web_reader_over_limit_total` | counter | `limit` | Requests refused because there were [too many at once](reader-api.md#limits), for the user (`user`, `429`) or the site (`site`, `503`) |
| `gonn_web_reader_sessions_active` | gauge | | Sessions with a request in the last ten minutes. Each device of a user has its own. |
| `gonn_web_reader_databases_open` | gauge | | Users' databases that are open, at most 64. One nobody uses is closed after ten minutes, or earlier when another user needs its place. |
| `gonn_filing_batches_total` | counter | | Commits made by the filing writer |
| `gonn_filing_items_total` | counter | | Filings committed by the writer, including reader posts and the history entries of [rejected articles](nntp-responses.md#rejected-articles) |
| `gonn_filing_busy_seconds_total` | counter | | Time the filing writer spent on commits |
| `gonn_filing_batch_duration_seconds` | histogram | | Time of each of those commits |
| `gonn_spool_syncs_total` | counter | `buffer` | Data syncs of each buffer, retired ones included |
| `gonn_spool_sync_seconds_total` | counter | `buffer` | Time spent in those syncs |
| `gonn_spool_sync_duration_seconds` | histogram | `buffer` | Time of each of those syncs |
| `gonn_metabuf_size_bytes` | gauge | `metabuf` | What the articles in the active buffers of each metabuf can fill. It is a little less than the size of the files, and 0 without an active buffer |
| `gonn_metabuf_written_bytes_total` | counter | `metabuf` | Bytes that articles took in each metabuf, with a header of a few bytes for each. The size by the increase in a day is [how many days](../handbook/06-storage.md#how-buffers-and-metabufs-work) the metabuf keeps articles |
| `gonn_sync_rounds_total` | counter | | Sync rounds run; see [Sync rounds](#sync-rounds) |
| `gonn_sync_round_waiting` | gauge | | Reader posts waiting for a sync round that has not started yet |
| `gonn_sync_round_overdue_seconds` | gauge | | For how long a sync round has been running, or due by `sync.interval`. 0 between rounds |
| `gonn_sync_round_duration_seconds` | histogram | | Time of each whole round |
| `gonn_database_sync_duration_seconds` | histogram | `database`, `peer` | Time of each sync of the article store (`database="articles"`), of `metadata.sqlite` (`database="metadata"`) or of a peer queue (`database="queue"`, with `peer`) |
| `gonn_article_store_size_bytes` | gauge | | Length of all files of the article store; see [Article store](#article-store) |
| `gonn_article_store_written_bytes_total` | counter | `source` | Bytes the article store wrote to its files, by what wrote them: `log`, `flush` or `compaction` |
| `gonn_article_store_compaction_debt_bytes` | gauge | | Estimate of the bytes that compactions still have to rewrite |
| `gonn_search_state` | gauge | `state` | One series for each state of the [header file](#searches), `off`, `rebuilding`, `following`, `paused` and `failed`; the current one is 1, the others 0 |
| `gonn_search_complete` | gauge | | 1 if the header file has all articles but the latest, else 0 |
| `gonn_search_rows` | gauge | | Rows of the header file, one for each article |
| `gonn_search_size_bytes` | gauge | | Length of the header file |
| `gonn_search_segments` | gauge | | Its segments |
| `gonn_search_oldest_arrival_seconds`, `gonn_search_newest_arrival_seconds` | gauge | | Arrival of the first and the last article in it, Unix seconds; absent for an empty file |
| `gonn_search_behind_articles` | gauge | | Articles filed since the last one that the header file has, rejected ones included |
| `gonn_search_lag_seconds` | gauge | | How long ago the first of those arrived, or 0 |
| `gonn_search_damaged_blocks`, `gonn_search_missing_segments` | gauge | | Parts of the header file in which searches find nothing |
| `gonn_search_unreadable_articles` | gauge | | Articles the header file lacks because the disk failed to read them |
| `gonn_search_rebuild_running` | gauge | | 1 while a new header file is made beside the one in use, else 0. All `gonn_search_…` values above are those of the file in use |
| `gonn_search_rebuild_rows`, `gonn_search_rebuild_size_bytes` | gauge | | Rows and length of the new file; absent if there is none |
| `gonn_search_rebuild_behind_articles` | gauge | | Articles the new file has yet to look at, rejected ones included; absent if there is none |
| `gonn_searches_total` | counter | `kind`, `result` | Searches (`kind="search"`) and thread lookups (`kind="thread"`) in the header file, by [result](#searches) |
| `gonn_search_duration_seconds` | histogram | `kind` | Time of those with the result `ok`; see [Latency histograms](#latency-histograms) |
| `gonn_legacy_peer` | gauge | `peer`, `direction` | 1 for each feed that runs without TLS and login (`inbound`, `outbound`), whether it is paused or not. Absent for other peers. See [legacy peers](cli.md#legacy-peers) |
| `gonn_inbound_aborted_total` | counter | `peer` | Articles that the peer began to send and did not end, as the connection broke or it sent nothing for too long. A few are normal; many mean a bad line. |
| `gonn_outbound_replies_total` | counter | `peer`, `result` | Replies from each outbound peer: `accepted`, `refused`, `deferred` |
| `gonn_outbound_failures_total` | counter | `peer`, `step` | Connections to the peer that failed, by the [step](#failed-connections-to-a-peer) |
| `gonn_outbound_not_queued_total` | counter | `peer` | Accepted articles for the peer that its queue did not take: the queue could not be opened, had failed, or the append failed. The peer does not get them from gonn. |
| `gonn_outbound_aborted_total` | counter | `peer` | Offers with `IHAVE` that the peer accepted, and that gonn ended with the connection, since the article had been cancelled or overwritten meanwhile. No fault, if there are few. |
| `gonn_outbound_dropped_total` | counter | `peer`, `reason` | Articles that left the peer's queue before it could get them: `expired` were older than the queue window, the text of `overwritten` was gone, and `malformed` cannot be forwarded. `withdrawn` were cancelled, which is no loss. `gonn peer purge` counts nothing here. |
| `gonn_outbound_waiting` | gauge | `peer` | Articles waiting in the peer's queue, not counting transfers in progress. It can include [some that will not be sent](peer-files.md#the-queue) |
| `gonn_outbound_connections` | gauge | `peer` | Connections to the peer that are open and logged in, or for a [legacy peer](cli.md#legacy-peers) open and greeted; 0 for a peer with none |
| `gonn_outbound_round_trip_seconds` | histogram | `peer`, `command` | Time from sending `ihave`, `check` or `takethis` to a downstream to its reply |

### Decisions

| `decision` | Transit replies | Meaning |
|---|---|---|
| `accepted` | `235`, `239` | Stored |
| `refused` | `435`, `438`, some `437` and `439` | Already known, [rejected before](nntp-responses.md#rejected-articles), or offered with a [Message-ID no article may have](nntp-responses.md#message-ids), counted when the offer is declined; or transferred with a `Path` that already names this site ([Path](nntp-responses.md#path)) |
| `junk` | `235`, `239` | Stored in [the group `junk`](nntp-responses.md#articles-for-unknown-groups) only, and not passed on, because it names no carried group. `accepted` and `gonn_accepted_bytes_total` do not include it. |
| `spam` | `235`, `239` | Dropped by [the spam filter](nntp-responses.md#the-spam-filter): not filed in its groups and not passed on, with or without a copy in [the group `spam`](nntp-responses.md#the-group-spam). `accepted` and `gonn_accepted_bytes_total` do not include it. |
| `rejected` | `437`, `439` | Transferred but not taken: no carried group (unless it is `junk`), too old, dated more than 24 hours ahead, not [approved](nntp-responses.md#approval) for a moderated group, a [malformed](nntp-responses.md#malformed-headers) header, a Message-ID mismatch, too large for the buffer, over `articles.max-bytes`, or badly framed. An article of the last two kinds counts here, and only here, also if its `TAKETHIS` names a Message-ID that gonn knows or would defer. Most rejected articles are offered [only once](nntp-responses.md#rejected-articles): later offers count as `refused`. |
| `deferred` | `436` after the transfer, `400` to `TAKETHIS` | Transferred but not taken now; the sender should retry. A storage error or a failed commit. Offers that gonn puts off are counted [on their own](#deferred-offers). |

A transferred article counts at most once.

**Reader posts are not counted in `gonn_articles_total`, `gonn_offers_deferred_total` or `gonn_accepted_bytes_total`.** They do appear in `gonn_filing_items_total`. A reader post refused as a duplicate Message-ID is counted as `refused`, but not one for a moderator.

### Hits of the spam filter

`gonn_spam_hits_total` counts an article once for each `check` that hits it: `crosspost`, `binary`, `body`, `sender`, `host`, or `rule` for all your rules together. So the sum over the checks can be higher than the number of articles. `gonn stats` has the articles: `articles spam` and `articles spam reported`.

| `action` | Meaning |
|---|---|
| `report` | The check only reports, or an exception holds, such as [`peer spam`](cli.md#gonn-peer). The article may still be dropped because of another check. |
| `drop` | The check drops the article, or refuses the post |

**Posts of readers have no peer.** They are in `gonn_spam_hits_total` and `gonn_spam_rule_hits_total`, but not in `gonn_spam_peer_hits_total`, and not in the two lines of `gonn stats`. A post for a moderator counts when it comes back, or if the filter refuses it.

An article that gonn defers does not count until it comes again.

### Deferred offers

`gonn_offers_deferred_total` counts each offer that gonn puts off, with `CHECK`, `IHAVE` or `TAKETHIS`. It counts offers, not articles: a peer that asks again counts again.

| `reason` | Replies to `CHECK`, `IHAVE`, `TAKETHIS` | Meaning |
|---|---|---|
| `in_transfer` | `431`, `436`, `439` | Another session is sending the article just now. Normal with several upstreams. |
| `admission_stopped` | `431`, `436`, `400` | gonn takes no articles: the [admission state](#admission-state) is not `running` |
| `store_error` | `431`, `436`, `400` | The article store could not say whether gonn has the article. Should be zero. |

`TAKETHIS` sends the article together with the offer. If gonn puts the offer off, it does not look at the article, and counts the offer here and nothing in `gonn_articles_total`. An article that is too large or badly framed is `rejected` instead. A `TAKETHIS` without a valid Message-ID gets `501` and is counted nowhere.

### Control messages

gonn checks the signature of each `newgroup`, `rmgroup` and `checkgroups` that would change something, and of those that would not if they have one. Unsigned messages without an effect, and a `checkgroups` with an [old serial](checkgroups.md#applied-serials), are not checked or counted. Of the messages that name no carried group, only signed ones are, and only if a key that is on is good for their groups; the genuine ones are accepted, and the others [treated as articles for unknown groups](nntp-responses.md#control-messages-for-groups-not-carried). A `newgroup` can be on the review list without being counted here. The [review list](cli.md#signatures) has the same words, with spaces.

| `state` | Meaning |
|---|---|
| `good_signature` | Signed with a key of the site that is on and is for all the groups the message is about. It [takes effect](cli.md#genuine-messages) unless a newer one did, or something is wrong: then it is on the review list |
| `key_switched_off` | A good signature, but its key is off |
| `wrong_hierarchy` | A good signature, but its key is not for all these groups |
| `unknown_key` | Signed with a key that the site does not have |
| `cannot_be_checked` | Signed, but the check is switched off, gonn cannot use the kind of signature, or the signature leaves out `Message-ID` or `Date` |
| `unsigned` | Without a signature |
| `bad_signature` | Forged or damaged, or by a revoked key. Logged, and not on the list |

`gonn_control_check_ready` is 0 if no message can have a good signature: `controls.check-signatures` is `false`, or no key is on. `control message check` in `gonn stats` gives the reason.

### Commands of newsreaders

`gonn_reader_commands_total` counts what a session in reader mode sends after its login. `command` is a group:

| `command` | Commands |
|---|---|
| `article` | `ARTICLE`, `HEAD`, `BODY`, `STAT` |
| `overview` | `OVER`, `XOVER`, `HDR`, `XHDR` |
| `search` | `XPAT` |
| `list` | `LIST` with all its keywords |
| `group` | `GROUP`, `LISTGROUP`, `NEXT`, `LAST` |
| `news` | `NEWNEWS`, `NEWGROUPS` |
| `post` | `POST` |
| `other` | All others, also words that are no command |

| `result` | Meaning |
|---|---|
| `ok` | Answered, also with "no such article" or "wrong command" |
| `busy` | A search or a [long range](nntp-responses.md#long-ranges) that waited 10 seconds for others, and got `403 Too many …` |
| `failed` | gonn could not answer: `403 … temporarily unavailable`, `441 Posting temporarily unavailable`, an error in the middle of an answer, or one that took too long |
| `aborted` | The connection ended before the whole answer: the newsreader went, or took nothing for too long |

### Requests to the other apps

`gonn_web_requests_total` counts all requests to paths below `/admin/` and `/peers/`: the pages and files of the app, and its calls. It goes by the status of the answer, with the results of the web newsreader below: `ok`, `refused`, `failed` and `aborted`. A `503` is always `refused`, also when the server is busy. While an app is off, a request to it is `refused` with `404`.

### Web reader results

`call` is the method and path of a call as the [reader API reference](reader-api.md#calls) lists them, such as `GET /groups/{group}/menu`, never the path that a client sent. `other` stands for requests to an address that is no call, and for changing requests from another site. A `HEAD` counts as its `GET`.

| `result` | Replies | Meaning |
|---|---|---|
| `ok` | `2xx`, `304` | Answered. Counts also if the client did not take the whole reply. |
| `refused` | `4xx`, `503` | Not carried out: wrong, not allowed, not found, or over a limit. A `503` also comes from a login without a free password check slot, and from a gonn that is stopping. |
| `failed` | `500`, `503` to a post | An error of gonn, or a post that it could not file or mail, such as with a full disk or an unusable mail server. The log has the cause, for a damaged user database at most once a minute. |
| `aborted` | | The client went away before gonn had the answer |

### Outbound results

| `result` | Peer replies |
|---|---|
| `accepted` | `235`, `239` |
| `refused` | `435`, `437`, `438`, `439` |
| `deferred` | `436`, `431` |

Series for a peer appear while it has an outbound agreement, and disappear when the agreement is removed. The counters are sums over all connections to the peer. They keep their values if the agreement is added again before a restart. `gonn_outbound_waiting` is omitted for a peer whose queue cannot be read; `gonn stats` shows `unknown` with the error.

### Latency histograms

Each histogram has the usual `_bucket`, `_sum` and `_count` series. The buckets are the same for all of them, a 1-2-5 series from 10 µs to 50 s (`le="1e-05"`, `"2e-05"`, `"5e-05"`, `"0.0001"` … `"50"`, `"+Inf"`). What each one times:

| Series | From | To |
|---|---|---|
| `gonn_transit_reply_duration_seconds{command="ihave"}` | The end of the article | The `235`, `436` or `437` reply, including the wait for a free ingest worker. The `335`, `435` and `436` replies to the offer itself are not timed. |
| `…{command="check"}` | Reading the `CHECK` line | Its reply. A reply waits behind earlier `TAKETHIS` replies on the same session, so this includes that wait. |
| `…{command="takethis"}` | The end of the article | Its reply, including the waits until enough of the session's earlier articles are filed, for a free ingest worker, and behind earlier replies |
| `gonn_reader_post_duration_seconds` | The end of the article | The `240` or `441` reply. A `240` waits for a sync round, so this includes the round, and the reverse lookup of the reader's address (at most 1 s). The `340` reply to `POST` itself is not timed, and neither are posts to moderated groups that go to the moderator, mailed or not, since the time is the mail server's. |
| `gonn_reader_command_duration_seconds` | Reading the command line | The end of the answer. The newsreader has to take it, so a slow line makes it longer. A search and a long range include the wait for others. |
| `gonn_mail_duration_seconds` | The first connection to the mail server | Its last reply, or the failure. Posts for which gonn did not ask the mail server are not timed. |
| `gonn_web_reader_request_duration_seconds` | The end of the request, its body included | The beginning of the reply. The time to send it depends on the client's line and is not included. The time of a login includes the wait after failed logins, and for a password check slot. |
| `gonn_spam_check_seconds` | | All checks and rules on one article of a peer or post of a reader. It is a few microseconds for most, so nearly all are in the first bucket, and the average (`_sum` by `_count`) tells more than the p50. |
| `gonn_search_duration_seconds` | | One look through the header file. Looking up the hits in the article store is not included. |
| `gonn_filing_batch_duration_seconds` | | One commit of the filing writer, with the articles it files together |
| `gonn_spool_sync_duration_seconds` | | One data sync of a buffer |
| `gonn_sync_round_duration_seconds` | The start of a sync round | Its end, every store synced |
| `gonn_database_sync_duration_seconds` | | One sync of a store's write-ahead log; the checkpoint of `metadata.sqlite` that follows it in the round is not included. For a queue, saving its progress and syncing its new files and changed segments in one round, often several files. |
| `gonn_outbound_round_trip_seconds{command="ihave"}` | Sending `IHAVE` | The final reply: the whole offer, the article included |
| `…{command="check"}`, `…{command="takethis"}` | Writing the command | Reading its reply |

Inbound replies are timed when they are handed to the connection, so the time to send them over the network is not included. Syntax errors (`501`) and `400 Inbound feed temporarily unavailable` are not timed; `400 Article transfer temporarily unavailable` to `TAKETHIS` is.

The p50 and p99 that `gonn stats` shows are estimates from these buckets, made the way Prometheus's `histogram_quantile` makes them: by linear interpolation within the bucket that holds the quantile. They can be off by up to the width of that bucket; one slow sync of 30 ms among few samples can show as a p99 near 50 ms. A quantile above 50 s is shown as 50s.

Spool series appear for every configured buffer, retired ones included, until it is removed. Retired buffers receive no writes, so their counters stay still.

### Sync rounds

[Chapter 6](../handbook/06-storage.md#the-sync-round) of the handbook explains what a sync round does, and when one runs. A round that finds nothing changed still counts in `gonn_sync_rounds_total` and is timed, but syncs no file, so on an idle site the round counter rises while the sync series stay still.

`gonn_sync_round_waiting` (`sync round waiting` in `gonn stats`) counts the reader posts that are filed and wait for a round that has not started yet, usually because a round is still running. These are the articles gonn has taken from a reader but not yet confirmed, and no peer can send them again. A nonzero value for a moment is normal while posts arrive during a round. A value that stays above zero means rounds are slow or stalled, so posts wait for a sync: look at `sync round p99` and the per-store sync times, and at the disk. The buffers' syncs in a round are the spool syncs above; a buffer also syncs on its own when it writes a cursor reservation, and those syncs are not counted.

`gonn_sync_round_overdue_seconds` (`sync round overdue seconds`) shows a round that hangs: it grows until the round ends. A slow disk lets it rise for a moment. It is 0 between rounds, however long `sync.interval` is.

The `articles` and `metadata` series are always there. Filing articles changes only the article store, so `metadata` grows when a group is added or removed, or a control message is held or reviewed. A peer queue's series appears once its queue is opened, which happens at the start if the queue exists, or when the first article is queued for the peer, and stays until the daemon stops, also after the outbound agreement is removed. `peer remove` ends it, since it deletes the queue.

### Article store

The article store (`storage/articles.pebble`) writes each filing to its log, collects the entries in memory, and writes them from there to sorted tables: a flush. Compactions later merge the tables into larger ones. So an article's metadata is written several times. These series show how much that is.

| `source` of `gonn_article_store_written_bytes_total` | What it counts |
|---|---|
| `log` | Every commit, of filings, expiry and storage changes |
| `flush` | Entries going from memory to tables, about once per 64 MiB of them. A start also flushes what it finds in the log. |
| `compaction` | Tables written by merging others, finished or not |

The store's list of its tables and a few small files are not counted. A write is counted when it is complete, so one that waits for space is not in the number yet. Like all counters these start at zero with the daemon, while `gonn_article_store_size_bytes` is what is on disk.

**Bytes written per filed article**, over a day:

```promql
sum without (source) (increase(gonn_article_store_written_bytes_total[1d]))
  / increase(gonn_filing_items_total[1d])
```

Use a long range. The log grows with each article, but flushes and compactions follow in bursts. An hour without a compaction shows too little, and the next one too much. The denominator also counts reader posts and the history entries of rejected articles, which write to the store too. Without the `sum`, and with `/ ignoring (source) group_left`, the same expression shows the three parts.

`gonn_article_store_size_bytes` adds up the lengths of the store's files: tables, logs, and files that are replaced but not deleted yet. It rises during a compaction, which writes the new tables before it deletes the old ones. Space that the filesystem has reserved for the log beyond its end is not included, so `du` can show more, by the size of a log or two.

`gonn_article_store_compaction_debt_bytes` stands for the compactions that are waiting. The store does not count those; it estimates how many bytes compactions have to rewrite until its tables are in order. The value goes up with each flush and down with each compaction, and a small store or an idle one need not reach zero. A value that grows for hours means that compactions do not keep up with filing, usually because the disk is too slow.

The debt is not known while the store writes its list of tables. If that takes longer than half a second, because the disk is slow or full or has failed, the series is absent from that scrape, and `gonn stats` shows `unknown` with the reason. The size is treated the same way if the directory cannot be read. Reading these values does not hold up filing.

### Searches

The header file holds the subjects and authors that searches read. [`gonn search status`](cli.md#gonn-search) shows the same values and says what the states mean; `gonn stats` does not have them.

`gonn_searches_total` counts passes over the header file, not requests: one request can need several. It counts neither `XPAT` nor searches without the header file.

| `result` | Meaning |
|---|---|
| `ok` | Answered, also if nothing was found |
| `failed` | The file could not be read |
| `aborted` | The search ended before it had the answer, because the client went away or its time was up |

A request of a client can take more than one search. A search that finds no header file is not counted, and neither is one without a word to look for, or NNTP's `XPAT`, which does not use the file.

`gonn_search_behind_articles` and `gonn_search_lag_seconds` are absent while search is off, and when the article store cannot be asked. In normal use the lag is about a second, also while the file is made again, since the old one stays in use. **In the state `rebuilding` there is no complete file yet, and the lag is the age of the article that gonn has reached**, which can be weeks, so an alert should leave that state out:

```promql
gonn_search_lag_seconds > 600
  unless on (job, instance) gonn_search_state{state="rebuilding"} == 1
```

### Admission state

The admission state says whether gonn takes new articles. Filing, posting and expiry consult it.

| `state` | Set by | Offers (`IHAVE`, `CHECK`, `TAKETHIS`) | Reader posts | Expiry | Ends |
|---|---|---|---|---|---|
| `running` | start | taken | taken | runs | |
| `disk_full` | an article store without space: less than 10 MB free on its filesystem, or a write that finds no space and is held, or a file that it cannot open because too many are open, which the reason then says instead of `out of space`. `GONN_MIN_FREE=0` does not turn it off | deferred without an attempt to file: `436`, `431`, and `400` to `TAKETHIS`, which closes the connection. An article that is being filed when its write is held gets no reply until it is stored | `441 Posting temporarily unavailable` | runs, so it can free space; while a write is held, it returns an error if it has something to write | by itself, once no write is held and, after a fall below 10 MB, at least 20 MB are free. gonn looks twice a second |
| `low_space` | a sync round that finds less than `GONN_MIN_FREE` free on a filesystem holding the article store, `metadata.sqlite` or a peer queue ([free space](environment.md#free-space)); the reason names each such filesystem and its free space | deferred: `436`, `431`, and `400` to `TAKETHIS`, which closes the connection | `441 Posting temporarily unavailable` | runs, so it can free space | the first round that finds enough space on all of them. A filesystem that had too little needs 5 % more than `GONN_MIN_FREE`, or 100 MiB more if that is more; until then the reason says at which size gonn goes on |
| `failed` | a permanent failure of the article store or of `metadata.sqlite` | deferred, as for `low_space` | `441 Posting temporarily unavailable` | skips every write to the article store; expires the peer queues only, and `gonn storage expire` reports the skip | a restart |

Readers, posts mailed to moderators, and `gonn stats` keep working in every state. So does the delivery of queued articles; see the peer queue below for a queue that cannot be written. If more than one applies, the state is the most severe: `failed` before `disk_full` before `low_space`. Each change of state is logged once, as `admission state changed state=<state> reason=… from=<state>`: at error level for `failed`, with the store and the error, at warning level for `disk_full` and `low_space`, and at info level for the return to `running`. A change that nobody asks about is logged after the next sync round. For `low_space`, the reason names each filesystem by the directory of a store on it:

```text
WARN admission state changed state=low_space reason="low free space: /srv/news/storage has 812 MiB free, below 1 GiB" from=running
INFO admission state changed state=running reason="enough free space: /srv/news/storage has 1.4 GiB free, minimum 1 GiB" from=low_space
WARN admission state changed state=disk_full reason="out of space: article store: no space left on device" from=low_space error="article store: no space left on device"
WARN admission state changed state=low_space reason="low free space: /srv/news/storage has 600 MiB free, below 1 GiB" from=disk_full
```

gonn keeps the last 10 MB for expiry and for the work of the article store itself, so `disk_full` begins before the disk is quite full.

**Stopping.** gonn stops in its usual time in every state. Articles that wait for space then get no reply, or a deferral. As after `kill -9`, the next start shows whether they were stored, and everything gonn had acknowledged is there. The log has `close article store` with `no space left on device`. A start needs a little space too: without any, it logs `start waits for space to open the article store` and waits. It can be stopped meanwhile. With not even a block free, `metadata.sqlite` cannot be opened either, and the start fails with `open metadata database` and an error of SQLite: free some space and start gonn again.

**Temporary and permanent failures.** A failed write counts by its errno where it has one: `ENOSPC` is temporary, and `EIO` and `EROFS` permanent. A failed write to a database carries only SQLite's result code: `SQLITE_FULL` is temporary, and the `SQLITE_IOERR` and `SQLITE_READONLY` codes are permanent, as are `SQLITE_CORRUPT` and `SQLITE_NOTADB`, a damaged database. `gonn storage check` fails a store the same way when it finds damage. The article store recovers by itself from `ENOSPC`, and fails permanently on any other error of a write, and on damage it reads, also if a reader or an offer meets it. A failed sync is permanent, because the kernel may have dropped what it could not write. The exception is a sync of the article store that finds no space, which some filesystems, such as APFS, report only then: gonn still has what was written since the last sync, and writes it again once there is space. Only a directory of the store that cannot be synced for lack of space is a permanent failure.

What each store does on a failure:

| Store | Temporary failure | Permanent failure |
|---|---|---|
| the article store | A write that finds the disk full is repeated until there is space, and the articles being filed wait for it. The state is `disk_full`, and further articles are deferred. A compaction, which rewrites the store's tables in the background, does not wait: it deletes its output and starts again after a pause of a second to a minute, or as soon as there is more space than before. A write of an expiry run fails only that run. A sync round that cannot finish logs `sync waits for space` once, and reader posts waiting for it get `441`. | The state becomes `failed`, also for a write of an expiry run |
| `metadata.sqlite` | The control message is not held, or the creation time of a group not recorded, with a warning in the log. Articles are filed. A checkpoint in a sync round that finds no space logs `sync waits for space` once and is tried again in every round; the changes themselves are safe in the write-ahead log. Meanwhile reader posts get `441`. | The state becomes `failed` |
| a buffer | The filing is deferred; the next filing tries again | A failed write or a failed sync marks the buffer failed: it takes no more writes until a restart, and filings to it are deferred. Readers still retrieve its articles. The state is unchanged. |
| a peer queue | The article stays accepted but is not queued for the peer, and nothing of its line stays in the file. One warning, `append outbound queue after article acceptance`, is logged until an append succeeds again, which logs `outbound queue appends resumed`. Delivery, expiry and `peer purge` go on. What was delivered may be offered once more if gonn restarts before there is space to save the progress. | Queuing for the peer stops until a restart, logged once as `outbound queue failed, queuing stopped until a restart`. Delivery goes on. The state is unchanged. |

A queue that cannot be opened for another reason, such as the mode of its directory, does not fail: gonn tries again with each article, and logs the warning for each it could not queue. Lines that cannot be read are no failure either. gonn skips them and logs `outbound queue has lines that cannot be read, they are skipped` once for each file. A file that cannot be read at all stays out of use until a restart, logged once as `outbound queue cannot read a file, its articles wait there until a restart`; the rest of the queue goes on.

Each article a peer's queue did not take, in all these cases, counts in `gonn_outbound_not_queued_total` and in `outbound <peer> not queued` in `gonn stats`.

A failed sync is also logged once per store as `sync failed store=<store>`. A buffer whose write failed permanently asks for a sync round at once; the round syncs what the buffer wrote before, and reports the write failure the same way, as `sync failed store=cycbuff:<name> error="buffer write failed: …"`, so it reaches `gonn_store_failed` within one round. A failed sync of a cursor reservation, which a filing runs outside the round, asks for a round in the same way and is reported as `sync failed store=cycbuff:<name> error="buffer sync failed: …"`, also on a site with no other writes. Every permanently failed store appears in `gonn_store_failed` and in the `admission` line of `gonn stats`, with its first error, until a restart.

### Refused connections

`gonn_nntp_connections_refused_total` and `gonn_web_connections_refused_total` count connections that gonn turned away, by `reason`:

| `reason` | NNTP | Web |
|---|---|---|
| `full` | All sessions are taken. | The listener has as many connections as it may have. |
| `login_full` | Too many sessions have not logged in. | |
| `address` | Too many of them are from this address. | The address has too many connections. |
| `peer`, `account`, `readers` | The peer, the reader's account, or all readers together have their share. | |
| `displaced` | The session had not logged in, and gonn needed its place for another network. | |
| `accept_failed` | The system did not hand over a connection, mostly because too many files are open. gonn tries again ten times a second, and each time counts. | The same |

All but `accept_failed` are limits that hold, and no fault by themselves. The [handbook](../handbook/17-troubleshooting.md#connections-are-refused) says what to do about both.

### Failed connections to a peer

`gonn_outbound_failures_total` counts by `step`:

| `step` | What failed |
|---|---|
| `connect` | All that comes before the login: the name in the DNS, the connection, the certificate, the greeting. |
| `login` | The login. For a [legacy peer](../handbook/08-peers.md#legacy-peers), it wants a login or TLS, or takes nothing from the address of this site. |
| `negotiate` | The question whether the peer streams, after the login. |
| `session` | The peer closed the connection, or sent something wrong, while it had offers or articles without an answer. |
| `timeout` | The peer did not answer an offer or an article within 30 seconds. |

A peer that defers everything (`431`, `436`) has no failures: `gonn_outbound_replies_total{result="deferred"}` rises. A further connection that the peer refuses counts too, though the feed goes on. `gonn peer status` shows the latest failure with its reason.

### Logins

`gonn_logins_total` has the logins of these services:

| `service` | Logins |
|---|---|
| `transit` | NNTP before `MODE READER`: peers |
| `reader` | NNTP after it: newsreaders |
| `web_reader` | The web newsreader |
| `admin` | The admin interface |
| `peer` | The peers' app and API. Each request to the API is a login of its own. |

and with these results:

| `result` | Meaning |
|---|---|
| `ok` | The password was right. Over NNTP, a [limit for sessions](#refused-connections) can still refuse the login. |
| `failed` | The name is unknown, or the password is wrong. |
| `locked_out` | The address is locked out. The password was not checked. |
| `busy` | All places for password checks were taken for as long as a login waits. The password was not checked, and may be right. |

A login that ends before it has its result is not counted: the client gave up, gonn stopped, or a later attempt for the same name from the same address took its turn. No name and no address is in the metrics. The [log](log-messages.md#logins-and-connections) has them, and the [journal](cli.md#logins-in-the-journal) has a part. Both call two services by other names: `web-reader` for `web_reader`, and `management` for `peer`.

## The history of metrics

gonn keeps a short past of its metrics by itself, for the charts of its web interfaces. It does so while `web.enabled` is on with `web.peers` or `web.admin`, and needs nothing from Prometheus. It does not replace Prometheus: nothing raises an alert from it. A peer sees [its own part and some sums](management-api.md#get-peersapiv1peerstatistics) in the peers' app.

Once a minute gonn takes a sample. It keeps a value for each minute for 48 hours, and one for each hour for 90 days, in [`storage/metrics-history.sqlite`](site-directory.md#the-history-of-metrics).

| Of a | It keeps | An hour has |
|---|---|---|
| counter | How much it gained in a second | The mean of its minutes |
| gauge | The value | The last value |
| histogram | The 99th percentile of what came in that minute, and nothing if nothing came | The highest of its minutes |

The names are those of the series above. Where a label is left out, the value is the sum over it. The history has these:

- **The feed:** `gonn_admission_state` for `running`, `gonn_articles_total`, `gonn_offers_deferred_total`, `gonn_accepted_bytes_total`, `gonn_transit_reply_duration_seconds`.
- **Connections:** `gonn_nntp_sessions`, and of `gonn_nntp_connections_refused_total` and `gonn_web_connections_refused_total` those with the reason `accept_failed`.
- **Logins:** `gonn_logins_total` by result.
- **Storage:** `gonn_storage_free_bytes`, the three `gonn_article_store_…` series, all of `gonn_filing_…`, `gonn_sync_round…` and `gonn_spool_sync_duration_seconds`, `gonn_spool_syncs_total`, `gonn_spool_sync_seconds_total`, both `gonn_metabuf_…` series, and `gonn_database_sync_duration_seconds` with its count and sum for `articles` and `metadata`.
- **Readers:** `gonn_reader_post_duration_seconds` and its count, the `gonn_posts_…` series, and `gonn_web_reader_…` without the open databases, with the time for menus only.
- **Searches:** `gonn_searches_total`, `gonn_search_duration_seconds`, `gonn_search_size_bytes`, `gonn_search_behind_articles`, `gonn_search_lag_seconds`.
- **The spam filter:** `gonn_spam_hits_total`, `gonn_spam_errors_total`, and `gonn_spam_rule_hits_total` for the 50 rules with the most hits. If a rule is no longer among them, its line ends.
- **Each outbound peer:** all `gonn_outbound_…` series but `gonn_outbound_failures_total`, and `gonn_outbound_dropped_total` without `withdrawn`.
- **Each peer that may send articles:** `gonn_spam_peer_hits_total`, with `report` and `drop` together.

After a restart there is a gap of a minute or two, and also where gonn did not run. A sample has at most 1,000 series. On a site with more, which takes about sixty outbound peers, the peers with the fewest replies since the start have only the seven series that the warnings of the admin interface need: what they accept and refuse, their queue, what was not queued, and what was lost from it. The hits on the articles of a peer that only sends count as such replies here.

## `gonn stats`

`gonn stats --output json` prints the same values as one JSON document; its fields are in [JSON output](json-output.md#gonn-stats).

```text
gonn is running
NNTP implicit TLS: 127.0.0.1:1563
NNTP STARTTLS: 127.0.0.1:1119
management HTTPS:
metrics HTTP:
uptime: 7m11s
admission: running
storage free bytes: 412316860416
storage minimum free bytes: 1073741824
certificate ends: 2027-03-01T10:00:00Z
expiry runs ok: 0
expiry runs failed: 0
expiry failing: no
articles accepted: 2
articles accepted bytes: 578
articles refused: 1
articles rejected: 2
articles deferred: 0
articles junk: 0
articles spam: 0
articles spam reported: 0
spam filter failures: 0
spam filter p50: 5µs
spam filter p99: 9.9µs
spam filter keys body: 3
spam filter keys dropped body: 0
spam filter keys sender: 4
spam filter keys dropped sender: 0
spam filter keys host: 0
spam filter keys dropped host: 0
offers deferred in transfer: 0
offers deferred admission stopped: 0
offers deferred store error: 0
transit ihave reply p50: 412µs
transit ihave reply p99: 1.96ms
transit check reply p50: none
transit check reply p99: none
transit takethis reply p50: none
transit takethis reply p99: none
reader post p50: 35ms
reader post p99: 49.7ms
reader posts over limit: 0
reader moderated posts over limit: 0
reader posts forwarded: 0
reader posts forward failed prepare: 0
reader posts forward failed wait: 0
reader posts forward failed connect: 0
reader posts forward failed tls: 0
reader posts forward failed login: 0
reader posts forward failed sender: 0
reader posts forward failed recipient: 0
reader posts forward failed message: 0
moderator mail p50: none
moderator mail p99: none
control message check: ready
control messages good signature: 0
control messages key switched off: 0
control messages wrong hierarchy: 0
control messages unknown key: 0
control messages cannot be checked: 0
control messages unsigned: 0
control messages bad signature: 0
genuine control messages applied: 0
genuine control messages older than the last one applied: 0
group proposals: 0
control messages waiting: 0
reader commands ok: 5321
reader commands busy: 0
reader commands failed: 0
reader commands aborted: 3
reader command article p50: 350µs
reader command article p99: 4.6ms
reader command overview p50: 7.5ms
reader command overview p99: 96ms
reader command search p50: none
reader command search p99: none
reader command list p50: 1.5ms
reader command list p99: 9.8ms
web app admin requests ok: 97
web app admin requests refused: 2
web app admin requests failed: 0
web app admin requests aborted: 0
web app peers requests ok: 31
web app peers requests refused: 0
web app peers requests failed: 0
web app peers requests aborted: 0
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
filing batches: 11
filing batch items: 11
filing busy: 3ms
filing batch p50: 175µs
filing batch p99: 495µs
spool default syncs: 8
spool default sync time: 42ms
spool default sync p50: 4.38ms
spool default sync p99: 9.9ms
metabuf default size bytes: 1073729536
metabuf default written bytes: 634
sync rounds: 431
sync round waiting: 0
sync round overdue seconds: 0
sync round p50: 17.5µs
sync round p99: 9.9ms
database articles syncs: 8
database articles sync p50: 3.5ms
database articles sync p99: 4.97ms
database metadata syncs: 1
database metadata sync p50: 3.5ms
database metadata sync p99: 4.97ms
database queue downstream.example.com syncs: 6
database queue downstream.example.com sync p50: 3.25ms
database queue downstream.example.com sync p99: 4.95ms
article store size bytes: 3604
article store log written bytes: 621
article store flush written bytes: 0
article store compaction written bytes: 0
article store compaction debt bytes: 0
outbound downstream.example.com accepted: 2
outbound downstream.example.com refused: 0
outbound downstream.example.com deferred: 0
outbound downstream.example.com not queued: 0
outbound downstream.example.com aborted: 0
outbound downstream.example.com failures connect: 0
outbound downstream.example.com failures login: 0
outbound downstream.example.com failures negotiate: 0
outbound downstream.example.com failures session: 0
outbound downstream.example.com failures timeout: 0
outbound downstream.example.com dropped expired: 0
outbound downstream.example.com dropped overwritten: 0
outbound downstream.example.com dropped malformed: 0
outbound downstream.example.com dropped withdrawn: 0
outbound downstream.example.com waiting: 0
outbound downstream.example.com open connections: 1
outbound downstream.example.com ihave round trip p50: none
outbound downstream.example.com ihave round trip p99: none
outbound downstream.example.com check round trip p50: 750µs
outbound downstream.example.com check round trip p99: 1.98ms
outbound downstream.example.com takethis round trip p50: 1.5ms
outbound downstream.example.com takethis round trip p99: 4.95ms
storage metabuf default members: default
storage metabuf default articles: 2
storage metabuf default oldest arrived: 2026-12-11T11:26:42Z
...
storage default state: active
storage default capacity bytes: 1073741824
...
```

| Line | Series |
|---|---|
| listener lines | Bound addresses; empty when off |
| `uptime` | now − `gonn_start_time_seconds` |
| `admission` | `gonn_admission_state`, `gonn_store_failed`. The state, then `; reason: <reason>` unless running, then `; failed: <store> (<error>), …` for each failed store. For example `admission: failed; reason: article store failed; failed: articles (write …: input/output error)`. The reason is `metadata database failed` for `metadata.sqlite`. |
| `storage free bytes` | `gonn_storage_free_bytes`; `unknown` and the reason if they cannot be read |
| `storage minimum free bytes` | `gonn_storage_min_free_bytes` |
| `certificate ends` | `gonn_certificate_expiry_timestamp_seconds`, as a date in UTC |
| `expiry runs ok`, `failed` | `gonn_expiry_runs_total` |
| `expiry failing` | `gonn_expiry_failing` |
| `nntp sessions login`, `reader`, `peer` | `gonn_nntp_sessions` |
| `nntp sessions limit` | `gonn_nntp_sessions_limit` |
| `nntp connections refused full`, `login full`, `address`, `peer`, `account`, `readers`, `displaced`, `accept failed` | `gonn_nntp_connections_refused_total` |
| `web <service> connections` | `gonn_web_connections` |
| `web <service> connections limit` | `gonn_web_connections_limit` |
| `web <service> connections refused full`, `address`, `accept failed` | `gonn_web_connections_refused_total` |
| `logins transit ok`, `failed`, `locked out`, `busy` | `gonn_logins_total` |
| `logins reader ok`, `failed`, `locked out`, `busy` | `gonn_logins_total` |
| `logins web reader ok`, `failed`, `locked out`, `busy` | `gonn_logins_total` |
| `logins admin ok`, `failed`, `locked out`, `busy` | `gonn_logins_total` |
| `logins peer ok`, `failed`, `locked out`, `busy` | `gonn_logins_total` |
| `login addresses locked` | `gonn_login_addresses_locked` |
| `articles accepted`, `refused`, `rejected`, `deferred`, `junk`, `spam` | `gonn_articles_total` |
| `articles spam reported` | Articles of peers with a hit that were not dropped. `gonn_spam_hits_total`, `gonn_spam_peer_hits_total` and `gonn_spam_rule_hits_total` count the hits; [`gonn spam status`](cli.md#gonn-spam) shows those of the last day and week. |
| `spam filter failures` | `gonn_spam_errors_total` |
| `spam filter p50`, `p99` | `gonn_spam_check_seconds` |
| `spam filter keys <check>` | `gonn_spam_keys` |
| `spam filter keys dropped <check>` | `gonn_spam_keys_dropped_total` |
| `offers deferred in transfer`, `admission stopped`, `store error` | `gonn_offers_deferred_total` |
| `articles accepted bytes` | `gonn_accepted_bytes_total` |
| `transit <command> reply p50`, `p99` | `gonn_transit_reply_duration_seconds` |
| `reader post p50`, `p99` | `gonn_reader_post_duration_seconds` |
| `reader posts over limit`, `reader moderated posts over limit` | `gonn_posts_over_limit_total` |
| `reader posts forwarded` | `gonn_posts_forwarded_total` |
| `reader posts forward failed <step>` | `gonn_posts_forward_failed_total` |
| `moderator mail p50`, `p99` | `gonn_mail_duration_seconds` |
| `control message check` | `gonn_control_check_ready`. `ready`, or `not ready` and the reason. |
| `control messages good signature`, `key switched off`, `wrong hierarchy`, `unknown key`, `cannot be checked`, `unsigned`, `bad signature` | `gonn_control_messages_checked_total` |
| `genuine control messages applied`, `older than the last one applied` | `gonn_control_messages_genuine_total` |
| `group proposals` | `gonn_group_proposals`; `unknown` and the reason if they cannot be counted |
| `control messages waiting` | `gonn_control_messages_waiting`; `unknown` and the reason if they cannot be counted |
| `reader commands ok`, `busy`, `failed`, `aborted` | `gonn_reader_commands_total`, over all groups. The JSON form has each. |
| `reader command <command> p50`, `p99` | `gonn_reader_command_duration_seconds` |
| `web app <app> requests ok`, `refused`, `failed`, `aborted` | `gonn_web_requests_total` |
| `web reader requests ok`, `refused`, `failed`, `aborted` | `gonn_web_reader_requests_total`, over all calls |
| `web reader requests running` | `gonn_web_reader_requests_running` |
| `web reader requests over user limit`, `over site limit` | `gonn_web_reader_over_limit_total` |
| `web reader menu p50`, `p99` | `gonn_web_reader_request_duration_seconds` with the call `GET /groups/{group}/menu`. The other calls are in the JSON form. |
| `web reader sessions active` | `gonn_web_reader_sessions_active` |
| `web reader databases open` | `gonn_web_reader_databases_open` |
| `filing batches` | `gonn_filing_batches_total` |
| `filing batch items` | `gonn_filing_items_total` |
| `filing busy` | `gonn_filing_busy_seconds_total` |
| `filing batch p50`, `p99` | `gonn_filing_batch_duration_seconds` |
| `spool <buffer> syncs`, `sync time` | `gonn_spool_syncs_total`, `gonn_spool_sync_seconds_total` |
| `spool <buffer> sync p50`, `p99` | `gonn_spool_sync_duration_seconds` |
| `metabuf <metabuf> size bytes`, `written bytes` | `gonn_metabuf_size_bytes`, `gonn_metabuf_written_bytes_total` |
| `sync rounds` | `gonn_sync_rounds_total` |
| `sync round waiting` | `gonn_sync_round_waiting` |
| `sync round overdue seconds` | `gonn_sync_round_overdue_seconds` |
| `sync round p50`, `p99` | `gonn_sync_round_duration_seconds` |
| `database articles syncs`, `database metadata syncs`, `database queue <peer> syncs` | `_count` of `gonn_database_sync_duration_seconds` |
| `database articles sync p50`, `p99`; `database metadata sync p50`, `p99`; `database queue <peer> sync p50`, `p99` | `gonn_database_sync_duration_seconds` |
| `article store size bytes` | `gonn_article_store_size_bytes` |
| `article store log written bytes`, `flush written bytes`, `compaction written bytes` | `gonn_article_store_written_bytes_total` |
| `article store compaction debt bytes` | `gonn_article_store_compaction_debt_bytes` |
| `legacy peer <peer> inbound`, `legacy peer <peer> outbound` | `gonn_legacy_peer`. The line also has where the peer connects from (`from …`), or the address where gonn feeds it. Only for [legacy peers](cli.md#legacy-peers). |
| `inbound <peer> aborted` | `gonn_inbound_aborted_total` |
| `outbound <peer> accepted`, `refused`, `deferred` | `gonn_outbound_replies_total` |
| `outbound <peer> not queued` | `gonn_outbound_not_queued_total` |
| `outbound <peer> aborted` | `gonn_outbound_aborted_total` |
| `outbound <peer> failures <step>` | `gonn_outbound_failures_total` |
| `outbound <peer> dropped <reason>` | `gonn_outbound_dropped_total` |
| `outbound <peer> waiting` | `gonn_outbound_waiting` |
| `outbound <peer> open connections` | `gonn_outbound_connections` |
| `outbound <peer> <command> round trip p50`, `p99` | `gonn_outbound_round_trip_seconds` |
| `storage ...` | none; see [Storage in `gonn stats`](../handbook/06-storage.md#storage-in-gonn-stats) |

Totals of time are rounded to the millisecond, uptime to the second. The p50 and p99 lines are rounded to three significant digits and written as Go durations (`412µs`, `1.96ms`, `2.5s`); `none` means nothing was timed yet. A peer that streams has `none` for `ihave`, and one that does not has `none` for `check` and `takethis`.

## See also

- [Monitoring](../handbook/11-monitoring.md)
- [Prometheus examples](../examples/prometheus/)
- [Management API reference](management-api.md)
