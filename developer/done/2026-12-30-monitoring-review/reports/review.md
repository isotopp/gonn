# Monitoring review: findings

Reviewed at `e597fcd7` (v0.10.0), by RED and USE. Trials ran on macOS, on sites on 127.0.0.1 with the fault hooks (`gonnfaults`) and without real syncs (`gonnnosync`). The alert rules were tried with `promtool test rules` 3.17 (already installed), on series that have the shape seen in the trials. The product was not changed.

**Confirmed** means shown by a trial, or plain from the code where that is said. **Suspected** means only read.

## Summary

The numbers for articles are right and complete for the site as a whole. The gaps are:

1. States that last without an alert: a failed buffer, and a sync that never ends (M-01, M-02).
2. An alert that a state which comes and goes never lets fire (M-03).
3. Limits that have no number: sessions, logins, workers, files (M-05, M-06).
4. A reason that is only in the debug log (M-04).

## The two tables

`-` with a finding is a gap. "Not needed" has its reason.

### RED, by service

| Service | Rate | Errors | Duration |
|---|---|---|---|
| Transit: `IHAVE`, `CHECK`, `TAKETHIS` | `gonn_articles_total`, `gonn_accepted_bytes_total`, `_count` of the reply histogram. Site only; by sending peer: M-08 | `gonn_articles_total{decision}`, `gonn_offers_deferred_total{reason}`. Transfers broken off by the peer: M-15 | `gonn_transit_reply_duration_seconds{command}`. Includes the wait for a worker, for earlier commands and for the writer. Ends before the flush to the socket |
| Delivery to peers | `gonn_outbound_replies_total{peer,result}` | `result="deferred"`, `gonn_outbound_not_queued_total`. Failed connections and sessions: M-04. Articles dropped from the queue: M-07 | `gonn_outbound_round_trip_seconds{peer,command}` |
| Reader over NNTP, posting | `_count` of `gonn_reader_post_duration_seconds` | `gonn_posts_over_limit_total{limit}`, `gonn_posts_forward_failed_total{step}`. Other refusals: M-15 | `gonn_reader_post_duration_seconds`, with the sync that a 240 waits for |
| Reader over NNTP, reading | - M-15 | - M-15 | - M-15 |
| Web newsreader | `gonn_web_reader_requests_total{call,result}` | `result` = refused, failed, aborted | `gonn_web_reader_request_duration_seconds{call}`, successful calls only. Good: a refusal would lower the times |
| Admin interface | - M-15 | - M-15 (log only: `admin request failed`) | - M-15 |
| Peers' app and API | - M-15 | - M-15 (log only: `manage peer subscription`) | - M-15 |
| Handbooks, welcome page | Not needed: static pages from memory | same | same |
| Logins, all kinds | - M-05 | log only, M-05 | Not needed: fixed cost of a hash; the wait for a slot is M-05 |
| Mail to moderators | `gonn_posts_forwarded_total` | `gonn_posts_forward_failed_total{step}` | - M-15 |
| Searches | `gonn_searches_total` | by result; `gonn_search_state`, lag | `gonn_search_duration_seconds` |
| Spam filter | `_count` of `gonn_spam_check_seconds` | `gonn_spam_errors_total` | `gonn_spam_check_seconds` |
| Control messages | `gonn_control_messages_checked_total{state}` | same, and `gonn_control_check_ready` | Not needed: rare, and nobody waits |
| Daily expiry, key refresh | - M-09 | log only, M-09 | Not needed: once a day |
| `/metrics` itself | from Prometheus: `up` | same | `scrape_duration_seconds`. About 1 ms in all trials |

### USE, by resource

Limits are from the code at the reviewed commit.

| Resource and limit | Utilisation | Saturation | Errors |
|---|---|---|---|
| Filing writer: one, batches of up to 256 | `gonn_filing_busy_seconds_total` | - M-13. Indirect: items per batch near 256, reply time | `gonn_admission_state` |
| Buffers, article store, metadata, queues: disk | `gonn_storage_free_bytes`; sync histograms | `gonn_sync_round_waiting` (posts only), compaction debt. A sync that hangs: M-02 | `gonn_store_failed`, without an alert: M-01. Metadata writes: M-10 |
| Sync rounds: one at a time, stores in order | `gonn_sync_round_duration_seconds` | - M-02 | log `sync failed` |
| Free-space limit `disk.min-free` | `gonn_storage_free_bytes`, storage directory only | - M-14 (the limit itself is not a series) | `gonn_admission_state`, M-03 |
| Peer queues: age window, buffer wrap | `gonn_outbound_waiting` | same. In transfer is not in it: M-04 | not queued; dropped later: M-07 |
| Deferred entries of a queue: 10,000 | - M-13 | - M-13 | Not needed: the rest waits in the queue |
| Outbound connections: at most 16 for each peer | `gonn_outbound_connections` | waiting | - M-04 |
| NNTP sessions: 256; waiting for login: half; 8 for each address; a quarter for each legacy peer | - M-06 | - M-06 | - M-06 |
| Connections being refused: 16 | Not needed: M-06 counts the refused | same | same |
| Pipeline of a session: 64 commands | Not needed: a sender's own limit; slows only itself | same | same |
| Ingest workers: 8 for each thread | - M-06 | - M-06 (in the reply time) | Not needed: they cannot fail |
| Password hashes: 4 for NNTP, 4 for the web | - M-05 | - M-05 | - M-05: 400 or 503 on a timeout, neither logged nor counted |
| Tables of failed logins: 100,000 addresses, 100,000 names | - M-05 | - M-05 | Not needed: the bound holds |
| Web newsreader: 64 for the site, 8 working and 32 in all for each user, 32 shared | `gonn_web_reader_requests_running` | `gonn_web_reader_over_limit_total{limit}` | by result |
| User databases: 64 open; 50 sessions for each user | `gonn_web_reader_databases_open` | Not needed: closes the oldest | `result="failed"` |
| Admin API: 16 calls, 8 for read-only, 1 change, 2 rule checks, 4 jobs, 20 sessions | - M-15 | - M-15 | - M-15 |
| Searches: 4 `XPAT`, 4 web; wait 10 s | rate × duration | - M-15: a refusal is `refused` in the web, nothing over NNTP | by result |
| Mail: 4 at once, 30 s | - M-15 | `forward_failed{step="wait"}` | by step |
| Spam tables: 100,000 keys for each check | `gonn_spam_keys` | `gonn_spam_keys_dropped_total` | `gonn_spam_errors_total` |
| Spam hits 10,000; floods 1,000; rules 1,000 | Not needed: records for people, oldest go | same | same |
| Waiting control messages: 10,000; checkgroups 64 MiB; unknown groups 10,000 | `gonn_group_proposals` only: M-15 | log only | log |
| Journal: 10,000 | Not needed: see the audit log | same | log only: M-10 |
| History: 1,000 series | Not needed: documented what goes first | same | log |
| Article cache: 288 MiB | - M-16, low | Not needed | Not needed |
| Locks: daemon, groups, posts | - M-16 | - M-16. The groups lock is known and accepted in `future-work.md` | - |
| Memory, goroutines, processor | - M-16 | - M-16 | - M-16 |
| Open files | - M-06, M-16 | - M-06 | - M-06 |
| Certificate | from outside, with blackbox: M-14 | - | `GonnCertificateExpiring` |

Corrections to the plan's tables: searches and the spam filter are complete as the plan says. Saturation of the writer is really absent. Delivery "errors by peer" counts only what a peer answers, not failed connections or sessions (M-04).

## Findings

### M-01 A failed buffer raises no alert, and the admin interface says that all is well

- **Rank:** high.
- **Where:** `docs/examples/prometheus/alerts.yml` (no rule uses `gonn_store_failed`); `internal/attention/attention.go:337` (looks only at the admission state); `internal/admissionstate/state.go:166-188` (a buffer leaves the state alone).
- **Evidence:** Confirmed. With `EIO` on `default.cycbuff`, every article got 436. `gonn_store_failed{store="cycbuff:default"}` was 1, but `gonn_admission_state{state="running"}` stayed 1. `GET /admin/api/attention` answered `{"items":[]}` 70 s later. `promtool`: one deferral in two seconds for three hours, while other buffers accept, fires neither `GonnDeferring` (needs more than 1/s), `GonnAdmissionStopped` nor `GonnFeedStopped`.
- **Tried to refute:** on a site with one buffer, `GonnFeedStopped` comes after an hour. With several, nothing comes at a low rate. A busy feed does pass 1/s and gets a ticket after 15 minutes at the earliest.
- **Consequence:** the buffer for one hierarchy has a bad sector. Its articles are deferred until a restart, and are lost once the peers give up. A failed queue has an alert only while articles arrive for it (`GonnArticlesNotQueued`).
- **Proposal:** a rule `GonnStoreFailed`, `gonn_store_failed == 1`, page for buffers and stores, ticket for `queue:*`; the same item in `internal/attention`. **Small.** No new metric.

### M-02 A sync that never ends stops the rounds and the check of free space, and nothing says so

- **Rank:** high.
- **Where:** `cmd/gonn/sync_round.go:111-122` (the space check runs after a round); `internal/syncround` (stores in order, no time limit); `alerts.yml`, `GonnSlowSync`.
- **Evidence:** Confirmed. With the sync of the buffer held for 20 s, gonn accepted 198 of 198 articles over `IHAVE`; `gonn_sync_rounds_total` did not move; the state was `running`; the log had only the line of the fault hook; attention was empty after 70 s. The same with metadata and a peer queue held. With the article store held, the next filing got no answer within 5 s, and again nothing but a flat counter. `promtool`: after three hours of this `GonnSlowSync` does not fire, since 0/0 is no value, and neither do `GonnAdmissionStopped` and `GonnFeedStopped`.
- **Tried to refute:** posts of readers wait, so `gonn_sync_round_waiting` rises if somebody posts. No rule looks at it. With the article store held, `GonnFeedStopped` comes after an hour.
- **Consequence:** a disk or controller hangs. gonn takes the feed for hours and has it only in the memory of the kernel; a crash loses it, although the peers got 235. The limit of free space is not checked either.
- **Proposal:** `gonn_sync_round_running_seconds` (below): age of the round that runs, else 0. Rule: over 30 s for 2 minutes, page. A WARN line `sync takes long store=…` after 10 s names the store. The same item in attention. Take the space check out of the round. Extend `GonnSlowSync` to `gonn_database_sync_duration_seconds`, which no rule uses. **Small to medium.**

### M-03 Free space around the limit keeps `GonnAdmissionStopped` from firing

- **Rank:** high (an alert that is wrong).
- **Where:** `cmd/gonn/free_space.go:59-76`: one limit for both directions, checked after each round. `disk_full` has a margin, `low_space` has none. `alerts.yml`, `GonnAdmissionStopped`, `for: 5m`.
- **Evidence:** Confirmed that the state follows each reading: free space of 1 GiB - 1 byte and 1 GiB in turn gave `running` = 0 1 0 1 0 1 … and a pair of log lines each time. Confirmed with `promtool`: if one scrape in four sees `running`, the alert does not fire in 38 minutes. **Suspected** that real sites do this: while admission stops, compaction and expiry free some space, admission starts, and the feed takes it again.
- **Consequence:** the site takes a part of its feed for days without a page. The log fills with pairs of lines.
- **Proposal:** a margin as `disk_full` has, for example resume at the limit plus 5 % or 100 MiB, whichever is more; and the rule as `avg_over_time(gonn_admission_state{state="running"}[10m]) < 0.9`. **Small.**

### M-04 Why a peer gets nothing is only in the debug log

- **Rank:** medium. `GonnOutboundStuck` normally comes, after an hour, and does not say why.
- **Where:** `internal/outbound/delivery.go:176` and `connections.go:354` (`slog.Debug`); only failures to connect and log in are WARN (`connections.go:340-348`). There is no log level setting, so nobody sees Debug.
- **Evidence:** Confirmed with four peers that accept the login and then (a) never answer `CHECK`, (b) never answer `TAKETHIS`, (c) close after the first `CHECK`, (d) defer all. In two minutes gonn logged nothing about any of them. `gonn peer status` said `outbound: active`. For (a) and (c) no counter moved at all; for (c) even `gonn_outbound_connections` was 0 at every sample.
- **Also confirmed:** what is in transfer is not in `gonn_outbound_waiting`. With one article for peer (b) the gauge was 0 for 30 s and 1 for about 3 s, in turn. `promtool`: `GonnOutboundStuck` then never fires. With six articles it stayed at 5 or 6 after the first try, so this concerns only a queue of a single article.
- **Consequence:** the operator sees "nothing delivered for 30 minutes" and has no way to tell a hanging peer from a proxy that cuts sessions.
- **Proposal:** WARN on the first failed session after one that worked, and INFO when it works again, as for connections; the last error in `gonn peer status`; `gonn_outbound_failures_total{peer,step}`; and `gonn_outbound_in_flight{peer}`, added to the rule. **Small to medium.** Not on the path of incoming articles.

### M-05 Logins have no numbers, and guessing raises no alert

- **Rank:** medium.
- **Where:** `internal/loginguard/log.go:28-47`; `internal/nntp/session.go:255-300`; `internal/weblogin/weblogin.go:25`.
- **Evidence:** Confirmed. Wrong passwords over NNTP as reader and as peer, and 26 at the admin interface, which began a lockout: no series changed. In the web newsreader only `requests_total{call="POST /session",result="refused"}` rose, which also counts other refusals. Attention shows nothing. The log is good: a WARN line for each failure with service, name and address, and `login lockout started`. Confirmed by reading: a login that waits too long for a hash gets 400 or 503, and that is neither logged nor counted.
- **Consequence:** an attack from many addresses, each below the lockout of 20, is seen only by somebody who reads the log. If the four slots are always taken, users cannot log in and nothing says why.
- **Proposal:** `gonn_logins_total{service,result}` and `gonn_login_addresses_locked`; rules for many failures (ticket) and any `busy` over 10 minutes. The same in attention. **Small.**

### M-06 NNTP sessions, refused connections and workers have no numbers, and a failed accept is silent

- **Rank:** medium.
- **Where:** `internal/nntp/service.go:342-357` (error of `Accept` dropped, retried every 100 ms); `internal/nntp/logins.go:138-166` (refusals: one INFO line a minute for each address).
- **Evidence:** Confirmed. With 12 of 12 sessions in use, 50 of 50 further connections were refused; no series about it changed, and the log had one INFO line without the count. With `ulimit -n 60`, only 31 of 90 connections got an answer to TLS, the others hung; **no log line, no series**, and the scrape on its kept connection still worked, so `up` stays 1.
- **Tried to refute:** `GonnListenerDown` sees the second case, if the operator runs the blackbox exporter. It does not see one peer that is refused.
- **Consequence:** a reader program that leaks connections, or one peer with too many, locks others out. The operator hears it from users.
- **Proposal:** `gonn_nntp_sessions{state}`, `gonn_nntp_connections_refused_total{reason}`, `gonn_nntp_ingest_workers_busy` with the limits as gauges; a WARN for a failed accept, once until it works again, counted as `reason="accept_failed"`. Rule: sessions above 90 % of the limit for 10 minutes, or any `accept_failed`. **Small.** Workers are on the path of every article: load check.

### M-07 Articles that a peer never gets, because they are too old or overwritten, are not counted

- **Rank:** medium. It is a loss, but `GonnOutboundBacklog` or `GonnOutboundStuck` usually comes first.
- **Where:** `internal/outbound/delivery.go:390-405` and `423-438` (settled without a counter), `409-417` (malformed, WARN).
- **Evidence:** Plain from the code, not tried. The line of the daily expiry has a sum over all peers of what it removed itself. What delivery drops is in no log.
- **Consequence:** a slow peer has 8,000 articles waiting for weeks, below the alert. The buffer wraps, and it misses a part. `gonn_outbound_not_queued_total`, which the handbook calls "Articles lost to a peer", stays 0.
- **Proposal:** `gonn_outbound_dropped_total{peer,reason}` with `expired`, `overwritten`, `malformed`; `withdrawn` is no loss and gets its own value. Rule like `GonnArticlesNotQueued`. **Small.**

### M-08 What comes in cannot be told apart by peer

- **Rank:** medium. This is the item in the backlog.
- **Where:** `internal/counters/counters.go` (one `Inbound` for the site); `internal/admission/admission.go:319-321`, `427`, `440-451`.
- **Evidence:** Confirmed by reading: only the spam hits have the peer. So `GonnMostlyRejected`, `GonnDeferring` and `GonnFeedStopped` cannot name one, and no alert tells that one of several feeds stopped.
- **Which peer counts:** the one whose session gets the decision. The first to complete the transfer has `accepted`; the others have `refused` or `deferred` for the same article. So the sum over the peers is the number for the site, and `accepted / (accepted + refused)` says how often a peer is first, which is what the operator wants to know.
- **Series:** see the table. No histogram for each peer: 72 series each, and the site has one. A sum and a count for each command give the mean.
- **Proposal:** two metrics below; keep the site's own series, or all rules change. Hold a pointer to the counters in the session, so an article costs one more atomic addition and no lookup. **Medium**, with the load check.

### M-09 That the daily expiry fails or does not run is only in the log

- **Rank:** medium.
- **Where:** `internal/admission/schedule.go:59-71`; attention has no item for it.
- **Evidence:** Confirmed by reading: WARN `scheduled expiry incomplete`, or nothing if it never runs. The handbook asks the operator to notice that a line is missing.
- **Consequence:** the article store grows until free space runs out, weeks later.
- **Proposal:** `gonn_expiry_last_success_timestamp_seconds`, absent until the first; rule: older than 50 hours, and the uptime above that. The time must outlive a restart, or a site that restarts daily never alerts: keep it in `metadata.sqlite`. **Small.**

### M-10 A metadata database that cannot be written shows only if a control message comes

- **Rank:** medium.
- **Where:** `cmd/gonn/journal.go:102-104` (a failed entry is a WARN and no more); `internal/admissionstate/state.go:148` (`ControlWrite` is called for control messages, spam and groups only).
- **Evidence:** Confirmed. With `EIO` on writes of `metadata.sqlite`, a command logged `write the journal of changes … disk I/O error`. `gonn_store_failed` had no `metadata` and the state stayed `running`.
- **Tried to refute:** a failed sync, a control message or a hit of the spam filter sets it later. On a quiet site this may take long.
- **Consequence:** changes happen without an entry in the journal. With the audit log this matters more: that is the loss of the record itself.
- **Proposal:** the journal reports its error to `ControlWrite` too. **Small.** With M-01 this gives an alert.

### M-11 The journal lacks logins, changes by readers and peers, old values, and who used a command

- **Rank:** medium.
- **Where:** `cmd/gonn/journal.go:85-105`; `internal/adminapi/calls.go:56`, `internal/readerapi/readerapi.go:131-151`, `internal/management/subscription_api.go:172-206`.
- **Evidence:** Confirmed: after a login and 26 failures at the admin interface, `gonn admin log` had none of them. By reading: a logout, and a peer's successful change of its own subscription, have neither an entry nor a log line.
- **Consequence:** a peer narrows its subscription and later says that gonn sends too little. Nobody can show what happened.
- **Proposal:** the audit log below. **Medium to large**; it can be split as said there.

### M-12 The first page of the admin interface cannot show M-01 to M-06, M-09 and M-10

- **Rank:** medium.
- **Where:** `internal/attention/attention.go`.
- **Evidence:** Confirmed for M-01 and M-02, read for the others. The test that compares it with `alerts.yml` keeps both equal, so both have the same gaps.
- **Differences found:** `CompactionBehind` also counts when the peak of the past is unknown (line 386), which the rule in Prometheus does not. Attention has more than the rules: certificate, low free space, floods, what it cannot read. That is fine.
- **Proposal:** each new rule comes with its item, and the test stays. Work for the tickets of those findings. **Small.**

### M-13 What waits for the filing writer is not visible

- **Rank:** low.
- **Where:** `internal/writebatch` (unbounded queue, in practice at most the number of ingest workers); `internal/peerqueue` (10,000 deferred).
- **Evidence:** Read. `gonn_filing_busy_seconds_total` near 1 and the reply times show the effect.
- **Proposal:** `gonn_filing_waiting`, a gauge read at the scrape. Together with M-06. **Small.** Load check only if it needs a new counter in the batcher.

### M-14 The alerts for a full disk and for the certificate need other exporters, although gonn knows both

- **Rank:** low.
- **Where:** `alerts.yml`: `GonnDiskFilling` (node exporter), `GonnCertificateExpiring` (blackbox exporter). Attention computes both itself.
- **Evidence:** Read. Without those exporters the rules are silent, and nothing says that they have no data.
- **Proposal:** `gonn_certificate_expiry_timestamp_seconds` and `gonn_storage_min_free_bytes`; a rule `gonn_storage_free_bytes < 2 * gonn_storage_min_free_bytes`, as in attention. Keep the outside check. **Small.**

### M-15 Services without numbers, and small errors in the numbers

- **Rank:** low, all of it.
- **NNTP reading:** `gonn_reader_commands_total` and a duration by group of commands. Slow `OVER` is seen only by readers.
- **Admin interface, peers' app and API:** requests by app and result. Few users, who see the error themselves.
- **`XPAT` refused** because too many search (`internal/nntp/xpat.go:73`, reply 403): not counted, and not logged.
- **Damaged blocks of the header file** (`gonn_search_damaged_blocks`): there is a number, and no rule looks at it.
- **Mail to moderators:** no duration. A poster waits up to 30 s for it.
- **Waiting control messages:** count is in attention, not in `/metrics`.
- **Transfers broken off** by the sender, and outbound `Aborted`: counted nowhere. A peer with a bad line looks like a quiet one.
- **The history lacks `decision="spam"`** (`internal/management/history.go:61-65`), while `docs/reference/metrics.md:324` says it has `gonn_articles_total`. A chart of decisions is short of the dropped spam.
- **The handbook** calls `gonn_outbound_not_queued_total` "Articles lost to a peer", see M-07.
- **Proposal:** the history and the handbook now, **small**; the others together, **medium**.

### M-16 gonn says nothing about its own process

- **Rank:** low.
- **Where:** `internal/management/metrics.go`.
- **Evidence:** Read: no memory, goroutines, open files or processor time. The node exporter has them only for the machine.
- **Proposal:** the usual names from `runtime/metrics` and `/proc`: `go_goroutines`, `process_resident_memory_bytes`, `process_open_fds`, `process_max_fds`, `process_cpu_seconds_total`. Open files matter most, see M-06. No library is needed. **Small.** Wait times for locks and hits of the article cache are not worth a series until somebody asks.

## Proposed metrics

"Large site" is 100 peers that send, 100 that receive, 10 buffers. Nothing here has a label that strangers fill, or the name of a reader. Peers are named by the operator.

For scale: a receiving peer has about 104 series today, 96 of them from four histograms, so 100 peers have about 10,000.

| Name | Type | Labels | Series, large site | Question | Path of every article |
|---|---|---|---|---|---|
| `gonn_sync_round_running_seconds` | gauge | - | 1 | Does a sync hang? | no |
| `gonn_outbound_failures_total` | counter | `peer`, `step` (`connect`, `login`, `negotiate`, `session`, `timeout`) | 500 | Why does this peer get nothing? | no |
| `gonn_outbound_in_flight` | gauge | `peer` | 100 | Is something stuck in transfer? | no, read at the scrape |
| `gonn_outbound_dropped_total` | counter | `peer`, `reason` (4) | 400 | What did this peer lose? | no, only what is dropped |
| `gonn_logins_total` | counter | `service` (`transit`, `reader`, `web_reader`, `admin`, `peer`), `result` (`ok`, `failed`, `locked_out`, `busy`) | 20 | Is somebody guessing? Can people log in? | no |
| `gonn_login_addresses_locked` | gauge | - | 1 | How many are shut out? | no |
| `gonn_nntp_sessions` | gauge | `state` (`login`, `reader`, `peer`) | 3 | Who fills the sessions? | no |
| `gonn_nntp_sessions_limit` | gauge | - | 1 | How near is the limit? | no |
| `gonn_nntp_connections_refused_total` | counter | `reason` (`full`, `login_full`, `address`, `legacy_peer`, `accept_failed`) | 5 | Who is turned away, and why? | no |
| `gonn_nntp_ingest_workers_busy`, `…_limit` | gauge | - | 2 | Do articles wait for a worker? | **yes**, unless it is `len` of the channel at the scrape |
| `gonn_filing_waiting` | gauge | - | 1 | Do articles wait for the writer? | only read at the scrape |
| `gonn_peer_articles_total` | counter | `peer`, `decision` (6) | 600 | Which peer is worth having? Whose feed stopped? | **yes** |
| `gonn_peer_accepted_bytes_total` | counter | `peer` | 100 | How much comes from it? | **yes** |
| `gonn_peer_reply_seconds_sum`, `_count` | summary without quantiles | `peer`, `command` (3) | 600 | Do we answer this peer slowly? | **yes**; leave it out if the load check shows it |
| `gonn_expiry_last_success_timestamp_seconds` | gauge | - | 1 | Did expiry run? | no |
| `gonn_certificate_expiry_timestamp_seconds` | gauge | - | 1 | When does it end? | no |
| `gonn_storage_min_free_bytes` | gauge | - | 1 | How near is the limit? | no |
| `gonn_reader_commands_total` | counter | `command` (about 8 groups, others as `other`), `result` (2) | 16 | Do newsreaders get answers? | no |
| `gonn_reader_command_duration_seconds` | histogram | `command` (4 groups) | 96 | Are they slow? | no |
| `gonn_web_requests_total` | counter | `app` (`admin`, `peers`), `result` (4) | 8 | Do the other web apps fail? | no |
| `gonn_mail_duration_seconds` | histogram | - | 24 | Is the mail server slow? | no |
| `gonn_control_messages_waiting` | gauge | - | 1 | Is there something to decide? | no |
| `process_*`, `go_goroutines` | as usual | - | 5 | Does gonn leak? | no |

Together about 2,500 series, 1,300 of them for M-08.

Commands and names must come from fixed lists. A command that gonn does not know is `other`, or strangers make series.

## Trials

An alert's time is that of the rule, not measured: `promtool` ran the rules on synthetic series.

| Trial | What moved | Alert | After | Does the log say why? |
|---|---|---|---|---|
| Full disk (`ENOSPC`, a post held) | `admission_state{disk_full}` 1; scrapes took 1 ms, also during `group add` and `reload` | `GonnAdmissionStopped` | 5 min | yes, `admission state changed state=disk_full` |
| Free space around the limit | `running` 0 1 0 1 … | **none**, M-03 | - | yes, with the bytes |
| Hanging disk: sync of buffer, metadata or queue | nothing; `sync_rounds_total` stood still | **none**, M-02 | - | **no** |
| Hanging disk: sync of the article store | nothing; the next article had no reply in 5 s | `GonnFeedStopped` | 1 h | **no** |
| Slow disk (slow, not hanging) | not tried by itself. Read: `spool_sync_seconds` rises | `GonnSlowSync`, buffers only | 15 min or more | no |
| Peer hangs after `CHECK` | `outbound_connections` only | `GonnOutboundStuck` | about 1 h | **no**, M-04 |
| Peer hangs in `TAKETHIS` | round trips of `CHECK`; `waiting` 0 in transfer | the same; **none** with one article | 1 h | **no** |
| Peer closes after the first command | nothing | `GonnOutboundStuck` | 1 h | **no** |
| Peer defers all | `replies_total{deferred}` 282 in 2 min | `GonnOutboundStuck` | 1 h | no |
| Flood of connections, sessions full | nothing | **none**, M-06 | - | one INFO line a minute, no count |
| Flood of `CHECK`: 1.7 million in 5 s, never sent | `transit_reply_duration_seconds_count{check}` | none. Reply times stayed low, about 17 µs on average | - | no; the peer cannot be named, M-08 |
| Too few open files | nothing | `GonnListenerDown`, only with blackbox | 5 min | **no**, M-06 |
| Mail server gone | `posts_forward_failed_total{step="connect"}` | `GonnModeratorMailFailing` | next evaluation | yes, step and error |
| Buffer fails | `store_failed`, `articles_total{deferred}` | **none** below 1/s, M-01 | - | yes, `sync failed`, and a line for each article |
| Article store fails | `admission_state{failed}`, `store_failed`, `offers_deferred_total` | `GonnAdmissionStopped` | 5 min | yes |
| Metadata cannot be written | nothing | **none**, M-10 | - | WARN of the journal |
| Peer queue fails | `store_failed`, `outbound_not_queued_total` | `GonnArticlesNotQueued` | next evaluation | yes |
| Passwords guessed | nothing, or `refused` in the web newsreader | **none**, M-05 | - | yes, each one, and the lockout |

In the 25 parallel guesses at the admin interface, 22 got 401 and 3 got 429. The lockout of 20 counted all of them.

## Audit log: proposal

It stays the table `journal` in `metadata.sqlite`, `gonn admin log`, and the page of the journal.

### Which events

| Event | In? | Reason |
|---|---|---|
| Changes and checks, as today | yes | |
| Old and new value | yes, for settings, access, limits, addresses, patterns, rules | Without the old value nobody can undo a change. For a secret only `changed`; for long lists what was added and removed, at most 500 characters |
| Admin login, logout, end of a session by an operator | yes | Few, and these accounts can do everything. The end by time is not entered; the login entry has the length of a session |
| Reader login and logout in the web | yes | The backlog asks for it. A session lasts long, so there are few |
| Peer in the app or API | the first use in a day for each login and address, and each change | The API sends the password with each request; there is no login to enter |
| Logins over NNTP | no | Newsreaders and feeds connect all the time. The metric of M-05 counts them |
| Failed logins, all services | yes, summed up | See below |
| A reader's own changes | only those to the account. There are none today: a reader cannot change the password or the address in the web. Later a password, a second factor | Subscriptions, marks, rules and settings of the newsreader are what a person reads, and not the operator's business |
| Posts and cancels of readers | no | The article itself shows them; it would be a record of what a person writes |
| A peer's own change of its subscription | yes, old and new | It leaves no trace today, not even in the log (M-11) |
| What gonn does by itself | yes, by `gonn`: a signed control message that creates, removes or changes a group; a key that a refresh changed; a buffer it removed; an expiry that failed | "Who removed this group?" is the question the journal exists for. A message that has no effect and a successful expiry are not entered |

### What is stored

New columns: `kind` (`change`, `login`, `failed_login`, `own`), `service`, `address`, `old`, `new`, `count`, `until`. Rows that exist become `change`. An index on `(kind, id)`.

The name of a failed login is stored only if an account of that name exists. Otherwise the entry says `unknown name`: people type their password into the wrong field. Today's log line has the name as typed, which the review of privacy should look at.

### How long

| Kind | Limit |
|---|---|
| `change` | the last 10,000, as today |
| `own` | the last 10,000 |
| `login` | 90 days, at most 20,000 |
| `failed_login` | 90 days, at most 10,000 |

Each kind deletes only its own rows. The expiry of each day deletes by age. 90 days is what the backlog suggests, and it matches the history of metrics.

### How a flood is kept out

1. **Own limit for each kind.** So failed logins cannot push out a change or a login. This alone answers the question.
2. **One entry for each service, address and hour**, with the number of tries, the first and the last time, and whether a lockout came.
3. **At most 20 addresses in an hour.** The rest share one entry `other addresses`, with their number. So a flood from many addresses makes at most 21 rows an hour for each service.
4. **Collected in memory and written once a minute**, not at each try. Otherwise a stranger decides how often gonn writes its database. A crash loses one minute; the log has each line.

At the full rate, 21 rows an hour for each of 5 services reach the limit of 10,000 in about four days. Then the oldest failures go, and nothing else.

### Personal data

- New in the journal: addresses of readers with name and time. IPv6 addresses often name a household. Names of admins are there today.
- Addresses of readers are cleared after 30 days, those of admins and peers with the entry.
- If a reader account is removed, its login entries go too. The change `user.remove` stays.
- Whether 30 and 90 days are right belongs to the review of privacy.
- The program's log has the same addresses already, for as long as the system keeps it.

### Who may read it

- Accounts with full access, and whoever may use `gonn admin log`, as today. Accounts with read-only access do not see it, and should not get addresses.
- Readers and peers do not see it. A peer could later see changes to its own agreement.
- Nobody can change or delete an entry with gonn. Somebody with the user of the daemon can change the file. The log, sent to another machine, is the copy that such a person cannot reach. The handbook should say so.

### Who used a command

- The socket can tell the uid of the caller. With `sudo -u` that is always the user of the daemon, so it alone says little.
- `gonn` can send `SUDO_USER`. The entry then is `command (alice)`. It is a hint: whoever can use the socket can send any name. They can also change the database, so nothing is lost. The page must call it "as the command said".
- **Proposal:** take `SUDO_USER`, else the name of the uid if it is not that of the daemon, else `command`. The filter `--by command` must still find all.

### Order and size

1. Kinds with own limits, and reports of failed entries (M-10): small. First, since all others need it.
2. Admin logins and logouts, failed logins: medium.
3. Peer's subscription, and what gonn does itself: small.
4. Old and new values: medium. The web computes the present state for its marks already.
5. Reader logins with the clearing of addresses: small.
6. Who used a command: small.

An entry may wait 2 s for the database (`journalWait`). For a login this must not hold up the answer: write it after the reply.

## Good as it is

- **An error counts once.** Each decision about an article is counted in one place in `internal/admission`. Posts are not counted twice, although two files call `RecordPost`: one of them is only for an article that is too large or badly framed.
- **Durations include what the client waits for:** the worker, earlier commands and the writer for transit; the sync for a post.
- **Buckets** go from 10 µs to 50 s in steps of 1-2-5. `CHECK` at about 17 µs and a slow sync of seconds both fit.
- **Absent instead of 0** where a value cannot be read: free space, debt, waiting. Counters begin at 0, so `increase` sees the first event. `gonn_store_failed` appears only with a failure, which is documented, and `== 1` works with it.
- **Labels:** peers, buffers, metabufs and rules only. Calls of the web are the patterns of the routes, not the paths. No reader is named.
- **A scrape does not hang** with a full disk, held syncs, a group added or a reload during them: about 1 ms.
- **The reference agrees with the code.** Tests in `internal/management` compare every series, label value and line of `gonn stats` with `docs/reference/metrics.md`; they pass. The one difference found is that of the history, M-15.
- **The rules parse, and their own tests pass** with promtool.
- **The log** on failed stores, mail, logins and lockouts says what and why.
- **The journal** has failed changes and hides secrets.
- **Spam and search numbers** are complete for RED and USE.

## Not looked at

- A real full disk on a small image; the fault hooks were used. A file system that hangs in `statfs`: a scrape would then probably hang, and `GonnDown` would come.
- A slow disk that is not hanging, under load. Any load check: no metric was built.
- Linux. All trials ran on macOS, without real syncs.
- A trial of M-07, of the expiry (M-09), and of slots for hashes that are all taken.
- Prometheus against a running site for hours. Times of alerts are from the rules.
- The charts of the admin interface in a browser, and the numbers that peers see in their app, beyond their source.
- The values of `gonn stats --output json` against `/metrics` on one running site. Names and structure were read, and both come from the same snapshot.
- Out of scope by the plan: traces, collecting logs, Grafana, privacy as a whole.

The probes and the test of the rules are in [`probes/`](probes/) (run with `GONN_PROBE=1`). Their output was not kept.
