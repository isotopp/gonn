# gonn improvement plan: throughput, durability batching, and threading

Review date: 2026-12-10, at commit `55aa009`.

## What gonn is

gonn is a single-binary Usenet transit and reader server in the style of INN. It:

- accepts peer feeds over TLS NNTP (`IHAVE`, and streaming `CHECK`/`TAKETHIS`) on the transit listeners,
- stores article bodies in INN-style fixed-size cyclic buffers (`internal/spool`, `*.cycbuff`),
- keeps history, header caches, group numbering and post ownership in one SQLite database (`internal/metadata`, `storage/metadata.sqlite`, pure-Go `modernc.org/sqlite`),
- queues each accepted article for every matching outbound peer in a per-peer SQLite queue (`internal/queue`, `peers/<name>/outbound.sqlite`),
- pushes queued articles to downstream peers (`outbound_delivery.go`),
- serves authenticated readers (`GROUP`, `OVER`, `ARTICLE`, `POST`, cancel and supersede),
- is administered through a Unix control socket and an HTTPS management API with a small web app.

## How an article flows in today

For each inbound `TAKETHIS` or `IHAVE`, all of this runs on the session goroutine, before the reply is sent:

1. `articleAdmission.offer`: in-memory pending map plus a SQLite `KnownForOffer` read.
2. `readNNTPArticle`: dot-unstuffing into a growing `[]byte`.
3. `article.Parse`: `textproto` header parse, plus address and date validation.
4. `commitArticle` takes the **per-buffer `writers` mutex** and then:
   - `spool.StorePreserving`: writes a new cursor, **`fsync`s the whole file**, then writes the record (with no sync afterwards);
   - `metadata.Record`: one SQLite write transaction (history insert, ownership check, articles row, one row per group, group-number high-water update and assignment).
5. `finishArticle`: another SQLite `Token` read, then `enqueueRetained`: **one SQLite transaction per matching peer** (delete stale ID, delete an expired batch, insert).
6. Reply `239` or `235`, written unbuffered straight to the TLS connection.

Outbound: one dispatcher polls every 500 ms. For each idle peer it opens a **new TLS connection**, reads up to 64 queue entries, delivers them in lock-step windows of 8 (`CHECK` ×8 → wait → `TAKETHIS` → wait), acks each entry with its own SQLite statement, and closes the connection.

## Measurements

On an Apple M-series (18 cores, APFS SSD), with microbenchmarks against the internal packages:

| Operation | Cost | Ceiling |
|---|---|---|
| `spool.Buffer.Store` (4 KiB) | 3.67 ms | ≈270 articles/s, 1.1 MB/s **per buffer** |
| `metadata.Store.File` (2 groups) | 110 µs | ≈9,000 filings/s (single SQLite writer) |
| `metadata.KnownForOffer` | 5.8 µs | — |
| `queue.Store.Enqueue` | 47 µs | paid per article × per matching peer |

Notes: on macOS, `os.File.Sync` issues `F_FULLFSYNC`, so the spool figure is pessimistic. On Linux with a good NVMe drive expect 0.1–1 ms per fsync. The fsync still dominates the write path, and it runs under a lock that serializes the whole buffer.

## Biggest problems, ranked

### P1. One fsync per article, under the buffer lock

> **Status (2026-12-10): done, except the optional strict mode.** `internal/spool` now reserves positions ahead in the cursor (`GONN_SPOOL_RESERVE`, default 64 MiB, capped at 1/16 of the buffer) and syncs data in the background every `GONN_SYNC_INTERVAL` (1 s) or `GONN_SYNC_BYTES` (64 MiB). Cursors are version 2 (generation, reserved, durable), and files with version 1 cursors still open. A clean `Close` records the exact end. On Linux a sync is `fdatasync`; Darwin keeps `F_FULLFSYNC`. A failed sync makes the buffer refuse further appends. `BenchmarkStore` (4 KiB, Apple M-series) went from 3.67 ms to about 4–6 µs per append. Not done: `GONN_SYNC_MODE=group` (replying only once the article is durable), and syncing the metadata database on the same schedule.

`internal/spool/spool.go` `StorePreserving` rewrites the cursor and calls `b.file.Sync()` for **every** article, while holding `b.writer`. `commitArticle` also holds `storageBuffer.writers` across both the spool write and the SQLite transaction. So:

- each buffer does at most one article per fsync and SQLite commit, whatever the number of peers or connections;
- all routing rules that target one buffer share that ceiling (≈270/s measured here);
- the fsync **does not make the article durable**. It runs *before* the record is written, and nothing syncs afterwards. SQLite runs `synchronous=NORMAL` in WAL mode, so its commits are not fsynced either. The design pays the full fsync cost and still loses the last articles on a power cut.

The fsync only protects one invariant: an old token must never resolve to new bytes after a crash. That needs ordering, not a sync per article.

**Fix: reserve the cursor ahead and group-commit data.**

- Persist a cursor *reservation* that runs ahead of the real end (for example `end + max(64 MiB, 1% of capacity)`) and fsync only when the write position crosses it. On recovery, treat everything between the last durable `end` and the reservation as invalid, as `recoveredEnds` already does for the last two cursors. Records carry their own position and a CRC, so a reader can never misread stale bytes. This turns roughly 1 fsync per article into 1 per 64 MiB.
- Add a background flusher per buffer (and for the metadata DB) that runs `fdatasync` (`unix.Fdatasync` on Linux, plain `fsync` rather than `F_FULLFSYNC` on Darwin, configurable) every `GONN_SYNC_INTERVAL` (default 1 s) **or** every `GONN_SYNC_BYTES` (default 64 MiB), whichever comes first. This matches INN's behaviour of trusting the page cache and syncing periodically.
- Optional strict mode (`GONN_SYNC_MODE=group`): reply `239` only after the next group commit covers the article. Waiters park on a channel that the flusher closes, so many sessions share one fsync instead of serializing on it.
- Drop the per-article `Sync` in `StorePreserving`. Keep a single `Sync` on `Close` and before a retire or drain.

### P2. All inbound work is serialized end to end

> **Status (2026-12-10): the SQLite part is done.** Done so far:
> - The buffer gate is a read/write lock. Filings hold it shared, and retire, drain, remove and expiry pages hold it exclusively.
> - `internal/sqlbatch` collects concurrent writes and runs each in its own savepoint inside one shared transaction, so a failing filing rolls back only itself. `metadata.Store.Record` and `queue.Store.Enqueue` use it, and `enqueueRetained` hands an article to every peer's queue before waiting for any of them.
> - `temp_store=MEMORY` keeps savepoint and statement journals out of a temporary file. Before, they cost one `pwrite` per changed page.
>
> Results with 144 concurrent writers on an Apple M-series machine: filing went from 112 to 56 µs per article, and queue appends from 50 to 8 µs. Serial filing is still about 110 µs, mostly SQLite writing WAL frames, since each article dirties pages in five indexes, one of them the random-order `message_id` index. The redundant `Token` read is still to do.
>
> **Status (2026-12-10): streaming sessions are pipelined.** In `nntp_pipeline.go`, a transit session reads up to 64 streaming commands ahead. It hands each `TAKETHIS` article to a shared pool of `GONN_INGEST_WORKERS` (default 8 × `GONN_THREADS`). One writer goroutine sends replies in command order through a buffered writer, flushing only when it has to wait. A repeated Message-ID within one session waits for the earlier transfer. Transit sessions read through a 64 KiB buffer. The loopback load test (`TestTransitLoad`, opt-in through `GONN_LOAD_ARTICLES`) with 2 KiB articles went from 6,967 to 12,053 articles/s on one connection, and from 11,103 to 13,115 on four. The remaining ceiling is the single SQLite writer.

Even without the fsync, the architecture caps throughput:

- **One writer per buffer, and it holds the lock across SQLite.** Move the SQLite filing outside `storageBuffer.writers`. The lock only needs to cover position allocation and the `pwrite`. Allocation can be a short critical section (`end += size`), and the `pwrite`s of different articles can then run in parallel, because they target disjoint ranges.
- **SQLite gets one transaction per article, plus one more per peer.** Replace this with a single **metadata writer goroutine** that drains a channel and commits batches (for example up to 256 articles or 5 ms per transaction). That is the standard SQLite high-ingest pattern. It cuts the 110 µs per-article cost to a few µs amortised and removes `SQLITE_BUSY` contention between ingest, expiry and readers. Sessions wait on a per-article result channel.
- **Queue fan-out runs inline.** `enqueueRetained` does N SQLite transactions on the session goroutine before replying. Push `(messageID, arrived, matched peers)` to the same batching writer, or to a per-peer appender that batches inserts. With 20 outbound peers that is about 1 ms per article today.
- **Redundant reads**: `finishArticle` re-reads `Token` after the commit. `Record` could return whether the article is still retained, since the withdrawal is applied in the same transaction.
- **`TAKETHIS` is not pipelined on the receive side.** A streaming peer sends many `TAKETHIS` commands back to back, but gonn reads, files, and replies to one before it reads the next. Split each streaming session into a reader goroutine that parses and dispatches to the worker pool (P3) and a writer goroutine that emits replies in order. NNTP streaming allows out-of-order replies, but keeping order is simpler and enough.
- **Replies are unbuffered.** `nntpSession.reply` uses `fmt.Fprintf(s.conn, …)`, so each reply becomes its own TLS record and syscall. Use a `bufio.Writer` and flush when the input buffer is empty (`reader.Buffered() == 0`) or before blocking.

### P3. No configurable worker count

> **Status (2026-12-10): done for the existing pools.** `runtime_settings.go` reads `GONN_THREADS`, `GONN_MAX_SESSIONS`, `GONN_METADATA_READERS` and `GONN_WRITE_BATCH` (renamed from `GONN_METADATA_BATCH`, because it also sizes queue batches), together with the sync settings. It logs the effective values at startup and rejects invalid ones. `GONN_INGEST_WORKERS` now sizes the ingest pool (step 5). `GONN_OUTBOUND_WINDOW` replaced the planned `GONN_OUTBOUND_CONNS` (step 6).

There is no `GOMAXPROCS` handling and no environment variable for concurrency. The only limits are hard-coded: `maxNNTPSessions = 128`, `maxNNTPAuth = 4`, `db.SetMaxOpenConns(4)`, a queue connection count of 1, and one outbound connection per peer.

Add a small `runtime_config.go` that reads, at startup, and logs the effective values:

| Variable | Meaning | Default |
|---|---|---|
| `GONN_THREADS` | Sets `runtime.GOMAXPROCS` and the default for the pools below (implemented) | Go's default |
| `GONN_INGEST_WORKERS` | Concurrent article filings across transit sessions (implemented) | 8 × `GONN_THREADS` |
| `GONN_WRITE_BATCH` | Max filings or queue appends per SQLite transaction (implemented) | 256 |
| `GONN_METADATA_READERS` | SQLite read connections, besides the writer (implemented) | `GONN_THREADS` |
| `GONN_OUTBOUND_WINDOW` | `CHECK`s outstanding per streaming downstream (implemented; replaces `GONN_OUTBOUND_CONNS`) | 256 |
| `GONN_SYNC_INTERVAL` | Group-commit interval for spool (implemented) and metadata | `1s` |
| `GONN_SYNC_BYTES` | Group-commit byte threshold per buffer (implemented) | `64MiB` |
| `GONN_SPOOL_RESERVE` | Cursor reservation ahead of the write position (implemented) | `64MiB` |
| `GONN_SYNC_MODE` | `periodic` (reply before sync) or `group` (reply after) | `periodic` |
| `GONN_MAX_SESSIONS` | Concurrent NNTP sessions per service (implemented) | 128 |

Notes:

- Go ≥1.25 already respects cgroup CPU limits for `GOMAXPROCS`. Set it explicitly only when `GONN_THREADS` is present.
- The ingest pool bounds CPU-heavy work (header parsing, CRC32, TLS) separately from the number of connections, which mostly wait on I/O.
- Use separate `*sql.DB` handles for SQLite: one writer connection (`SetMaxOpenConns(1)`) and a read pool of `GONN_METADATA_READERS`. Today's shared pool of 4 lets readers and expiry stall writers through `busy_timeout`.
- Consider these as `site.yaml` settings too, with environment variables taking precedence. The env var is what the deployment asked for.

### P4. Outbound delivery cannot keep up with a busy feed

- **A new TLS connection per batch of 64.** `deliverPeerBatch` dials, authenticates, negotiates `CAPABILITIES`, sends at most 64 articles and closes. It then waits for the next 500 ms tick. That caps each peer at roughly `64 / (handshake + RTTs + 0.5 s)`, which is about 100 articles/s on a LAN and much less over a WAN. Keep persistent connections per peer (`GONN_OUTBOUND_CONNS`), and loop on the queue while it has eligible work. Wake on enqueue through a per-peer `chan struct{}` signal instead of polling.
- **The streaming window is 8 and runs in lock-step.** Pipeline instead: keep up to `W` (for example 64–256) `CHECK`s outstanding, issue `TAKETHIS` as each `238` arrives, and use a reader goroutine for responses. With `W = 8`, a 50 ms RTT means at most about 80 articles/s per connection.
- **Each article is read twice.** In `deliverStreamingWindow`, `eligibleArticle` reads the body from the spool for the `CHECK` phase, and `prepareArticle` reads it again for `TAKETHIS`. The first read only needs an availability check (`history.Token` plus `buffer.Available`). Better still, have `CHECK` not read the body at all.
- **(Not needed.)** A foreign token fails `Buffer.Read`'s first check, an in-memory ID comparison, before any I/O, so the scan costs a few comparisons per buffer. `readArticleToken` iterates over every buffer instead of looking up the buffer by `token.BufferID`. Add a `map[[16]byte]*storageBuffer`.
- **One `Ack` per article** is one SQLite write transaction each. Ack in batches per window.

> **Status (2026-12-10): mostly done.** A delivery worker now keeps its connection open while the peer has work, and loops on the queue without waiting for a tick. It closes the connection after 30 s idle, and restarts when the agreement or path identity changes. Each queued arrival wakes the peer's worker. The streaming window is 64. Each article is read from the spool once; before `TAKETHIS`, only the queue window and history are rechecked. Settled entries are acknowledged in one transaction per window. `TestRelayLoad` feeds 20,000 2 KiB articles into one daemon over four connections, and measures how fast it forwards them to a second gonn daemon. Throughput went from 128 to 5,682 articles/s. Still open: `GONN_OUTBOUND_CONNS` (each peer still has one connection), a reader goroutine so `CHECK` and `TAKETHIS` overlap instead of running in lock-step windows, and the `readArticleToken` buffer lookup.
>
> **Status (2026-12-10): done.** A streaming connection now has a reply reader goroutine. The sender keeps up to `GONN_OUTBOUND_WINDOW` (default 256) `CHECK`s outstanding and sends each `TAKETHIS` as soon as its `238` arrives. Transfers are not counted against the window: each article spends one round trip as a `CHECK` and one as a transfer, so counting both halves the rate, back to lock-step. The delivery batch grew from 256 to 1,024 entries, because each batch drains completely and costs two idle round trips at its end. `TestRelayLoad` takes `GONN_LOAD_RTT` to insert a delaying proxy. At a 40 ms round trip, relaying went from 671 articles/s (lock-step, window 64) to 3,282 with the default window, and 5,711 with a window of 1,024. On loopback it went from 8,476 to about 10,400. A deep window on one connection gives what `GONN_OUTBOUND_CONNS` was meant to, without dividing one queue among several connections. A downstream that handles each connection on one thread would still benefit from more connections; that remains possible later. The `readArticleToken` lookup turned out not to matter.

### P5. Behaviour under load

> **Status (2026-12-10): profiled; the main cost was SQLite statement parsing.** A trace of the daemon under `TestTransitLoad` showed that the filing writer, not I/O, set the pace. It was on the CPU 80% of the time, at about 70 µs of SQLite work per article. The CPU profile hid this, because SQLite's deep stacks are truncated. The SQLite driver has no statement cache, so it parsed every statement again on every call. A filing runs about nine statements. `internal/metadata/statements.go` now prepares the filing statements and the per-offer reads (`KnownForOffer`, `Token`) once. `sqlbatch` prepares its savepoint commands once per transaction. A filing also no longer rereads its own token before queueing, since delivery already rechecks availability. Ingest went from 11,618 to 22,004 articles/s on one connection, and from 12,926 to 26,450 on four. Relaying went from 5,682 to 8,476 articles/s.
>
> Measurements also ruled out two items below. Allocation is under 2% of CPU, so pooling article buffers would not pay off. The `articles_by_buffer` index already serves the expiry query as a range scan, since SQLite appends the rowid (`history_id`) to every index. With 18 cores, `GONN_THREADS=4` was about 6% faster than the default, because idle threads spin less. The expiry lock and the incremental wrap sweep followed; see the next note.
>
> **Status (2026-12-10): expiry no longer pauses ingest, and wrapped articles are cleared within seconds.** Expiry now checks each page of references under the buffer's shared lock, which filings also take, and runs its delete after releasing it. The exclusive lock was unnecessary: a record only ever goes from available to overwritten, so a concurrent filing cannot change the answer. The shared lock still keeps the buffer from being retired or closed mid-read. A sweeper (`wrap_sweep.go`) runs every 10 s. It pages through each active buffer's references in filing order, clears those below the overwrite boundary (`spool.Buffer.OverwrittenBefore`), and stops at the first reference that is still in the buffer. A reference filed out of order waits for a later pass or for daily expiry. No new index was needed. While a 64 MiB buffer wrapped every few seconds, the sweep cost about 5% of ingest (21,700–22,500 against 23,000–23,700 articles/s), with 2,048 references per delete transaction. With 128 per transaction it cost 13%. Those deletes otherwise all ran in the nightly expiry.

- **(Partly done.)** A `TAKETHIS` for an article another feed is transferring now gets `439` and keeps the session. Before, it got `400` and was disconnected. A deferral caused by an error still closes the session, since RFC 4644 has no "retry later" reply for `TAKETHIS`.
- **A deferral on `TAKETHIS` drops the connection.** Any `transferDeferred` path, including a transient `SQLITE_BUSY` or a pending duplicate, replies `400` and closes the session. Under contention that tears down a full feed. Use `431`, or `439` for a pending duplicate, where RFC 4644 allows it, and keep the connection.
- **(Not needed: allocation is under 2% of CPU.)** Dot-unstuffing grows `article` by `append`. Pre-size it (for example 64 KiB from a `sync.Pool`) and return buffers to the pool after filing. The default `MaxBytes` is 128 KiB, so pooling slabs of that size is cheap and removes most garbage per article.
- **(Done in step 5.)** The `bufio.Reader` is 4 KiB. For transit sessions 64 KiB reads cut syscalls and TLS record handling a lot. Readers can keep 4 KiB.
- **(Done.)** Expiry pauses ingest. `expireBufferPage` takes `buffer.writers` while it runs SQLite reads and a delete transaction for each page of 128. Once the lock is narrowed (P2) this becomes harmless. Until then it competes directly with ingest at 03:14 every day.
- **(Done.)** Wrapped articles stay indexed until daily expiry. After a cycbuff wraps, `GROUP` counts and `OVER` keep listing overwritten articles until the next expiry run (as the README documents). At high ingest a buffer can wrap several times a day. Consider a light incremental sweep, triggered when the write position crosses each `capacity/N` boundary, that clears references below `end - capacity`. It can use `articles_by_buffer` plus an index on `token_position`.
- **(Not needed: checked with `EXPLAIN QUERY PLAN`.)** The metadata indexes need checking at scale. `articles_by_buffer` indexes only `token_buffer`, so `BufferReferencesAfter` filters on `history_id` after the index lookup. An index on `(token_buffer, history_id)` matches the query. (`owned_posts` is keyed by `message_id`, so its per-offer check is already a primary-key lookup.)

### P6. Engineering hygiene (lower priority)

- **The SQLite driver is a pure-Go transpilation (`modernc.org/sqlite`).** It is convenient for `CGO_ENABLED=0` builds but roughly 1.5–3× slower than `mattn/go-sqlite3`. Batching (P2) matters far more. Revisit only if profiles still show SQLite on top.
>
> **Status (2026-12-10): SQLite is now on top.** After the statement cache, the filing writer is still the ingest bottleneck, CPU-bound in SQLite. Switching to `mattn/go-sqlite3` would need cgo for every build, which is a decision for the project, not a code change.
>
> **Decision (2026-12-11): gonn stays on `modernc.org/sqlite`.** No cgo.
- **(Decision 2026-12-11: no CI for now. The top-level `Makefile` holds the agreed checks: `make check` before a merge, `make test-race`, `make load`.)** There is no load benchmark in CI. `developer/2026-11-29-gonn/inn-relay/load.py` exists. Go benchmarks now exist for `spool.Store`, `metadata.Store.File` and `queue.Store.Enqueue`, serial and parallel. `TestTransitLoad` streams articles into a real daemon over TLS and reports articles/s. It runs only when `GONN_LOAD_ARTICLES` is set, and it isn't in CI yet. `GONN_TEST_DAEMON_RACE=1` builds the test daemons with the race detector, and stretches the tests' waits on a daemon sixfold, since a race-built daemon is much slower. With `-race` as well, the whole suite passes in about 14 minutes and reports no data races. Track articles/s and p99 reply latency.
- **(Done, for `gonn stats`.)** `stats` now prints counters since start. They cover articles accepted (with bytes), refused, rejected and deferred; filing batches, items and writer busy time; syncs and sync time per cycbuff; and accepted, refused and deferred replies plus waiting depth per outbound peer. `TestRelayLoad` logs both daemons' counters. The same counters are served in the Prometheus text format: at `/metrics` on the management HTTPS listener with a bearer token from `metrics.token-file`, and on an optional unauthenticated plain-HTTP listener (`metrics.enabled`, `metrics.address`). Latency percentiles are not done.
- **Observability**: export counters (accepted, refused, deferred, bytes, fsyncs, queue depth per peer, SQLite batch size and latency). Without them it is guesswork to tell whether the server is keeping up.

## Suggested order of work

1. **Benchmarks first** (P6). Add Go benchmarks and a loopback `TAKETHIS` benchmark so every later step shows a number.
2. **Spool group commit** (P1). Reserve the cursor ahead, add a periodic flusher, remove the per-article fsync. Expect the biggest single gain, an order of magnitude or more per buffer.
3. **Runtime config** (P3). Add `GONN_*` environment variables and log the effective values at startup.
4. **Batched metadata writer and enqueue fan-out** (P2). Add a single SQLite writer goroutine and move the queue inserts into its batches.
5. **Narrow the buffer lock, and add an ingest worker pool with pipelined `TAKETHIS` and buffered replies** (P2, P3).
6. **Persistent, pipelined outbound connections** (P4).
7. **Load-behaviour fixes** (P5): deferral codes, pooled buffers, expiry lock, incremental wrap sweep.

Each step keeps the existing crash-safety invariant: a token never resolves to bytes it did not write. The recovery tests in `recovery_test.go`, `recovery_trace_linux_test.go` and `internal/spool/spool_test.go` should be extended for the reservation-ahead cursor before step 2 lands.

## Next work (operator decisions, 2026-12-11)

This replaces the operator's "Additional TODO" notes. Each review below becomes its own epic under the specialization workflow. The epic folder starts with a review file: ranked findings with file and line references. The operator picks which findings to act on, and those become `user-stories.md`, then `tickets.md`, then worktrees as usual. The review is the planning input; it doesn't replace grilling and approval.

Decided:

- **No cgo.** gonn stays on `modernc.org/sqlite`.
- **No CI for now.** `make check` is the check to run before a merge.
- **No `src/` tree, and unit tests stay next to their code.** That's the Go convention. Black-box tests that build and run the daemon go to `tests/`.

### Order

1. **Done: `Makefile` and `cmd/gonn`.** `package main` moved from the repository root to `cmd/gonn/`. The web app is embedded from a small `gonn/web` package, because `//go:embed` can't reach `..`. `make help` lists the targets. Docs now build `./cmd/gonn`.
2. **Package split.** Turn `cmd/gonn` into a thin command over packages in `internal/`. This needs design first, see below.
3. **Latency percentiles in the metrics.** For example: reply latency per transit command, filing batch time, sync time, and outbound round trip. Serve them as Prometheus histograms, and give `gonn stats` the p50/p99. Small; no review needed.
4. **The P1 leftovers.** `GONN_SYNC_MODE=group`, which replies only once the article is durable, and syncing the metadata database on the spool's schedule.
5. **Epic: security review.**
6. **Epic: operator interface.** Configuration shape and command-line shape together.
7. **Epic: protocol conformance.**
8. **Epic: test review.**

### 2. Package split

The move to `cmd/gonn` was mechanical; the split is not. Two findings:

- **`controlServer` is one object for the whole daemon.** It holds settings, counters, storage, admission, both NNTP services, reader accounts, outbound queues, the management endpoints, peer flow, group controls and expiry state. About 100 methods on it are spread over 24 files. Moving files into packages would only produce import cycles. Each package needs its own type, with the dependencies it actually uses passed in.
- **The daemon tests are only partly black-box.** 35 of the 48 test files in `cmd/gonn` build and run the binary, but they also call about 50 internal names (`sitePath`, `readSite`, `siteConfig`, `replaceYAML`, `readNNTPArticle`, `storageManager`, `wrapSweeper`, `runDailyExpiry`, and so on). They can move to `tests/` only once those names live in importable packages, or once the tests stop needing them.

The file prefixes suggest these packages:

| Package | Files today | Notes |
|---|---|---|
| `internal/site` | `site.go`, `operator.go`, `runtime_settings.go`, `atomic.go`, `certificate.go` | Config loading and saving. The operator interface epic reshapes it next. |
| `internal/storage` | `storage*.go`, `wrap_sweep.go`, `ring_horizon.go`, `expiry*.go` | Already the clearest unit. |
| `internal/admission` | `article_*.go`, `control_message.go`, `reader_post.go` | Filing an article, whether it came from a feed or a reader. |
| `internal/outbound` | `outbound_*.go`, `peer_flow.go` | Delivery to peers. |
| `internal/nntp` | `nntp_*.go`, `transit.go`, `reader_accounts.go` | Listeners and sessions. |
| `internal/management` | `management*.go`, `metrics*.go`, `subscription.go` | The HTTPS API, the app, and metrics. |
| `cmd/gonn` | `main.go`, `control.go`, the `*_commands.go` files, `groups.go`, `peers.go`, `peer_users.go` | Commands, the control socket, and the wiring. |

The table is a starting hypothesis. The first step is a dependency map of `controlServer`: for each of its fields, which methods read or write it. Then use `codebase-design` to decide where the boundaries go; some rows may merge. Do it as expand, migrate, contract, one package at a time, starting with `site` and `storage`. Keep `make check` green after each step. The daemon tests move to `tests/` as their internal calls become imports.

This does need a short design step, so it's run as a small refactoring epic, not ad hoc. It goes first because every later epic changes these files.

### 5. Epic: security review

Threat model: an internet-facing Usenet server with transit peers and readers.

- Transit and reader listeners: authentication brute force (`maxNNTPAuth`), session and pipeline limits, article size, slow or stalled clients, many connections from one address.
- The management HTTPS API and the subscription app: peer logins, which peer can see and change what, and the content security policy.
- The metrics listeners. The plain-HTTP one has no authentication: what does it reveal?
- Article handling: header injection, `Path` and `Xref` handling, control messages, cancel, supersedes and owner withdrawal (who can remove whose article), crosspost limits.
- Reader posting identity and its privacy. Reader passwords are Argon2id hashes: check their parameters.
- Files: site directory modes, operator-supplied paths in commands (`peer outbound set ../outside` is already tested), the control socket's permissions.
- TLS: versions, ciphers, certificate reload, outbound verification (`tls-mode`, `tls-ca`).
- Dependencies: `govulncheck` over the vendor tree.

### 6. Epic: operator interface (configuration and command line)

Goal: one orthogonal shape. Every runtime setting has a `site.yaml` key, a `GONN_*` environment variable and a command-line flag. The flag overrides the variable, and the variable overrides `site.yaml`. Variables that only tests use (`GONN_LOAD_*`, `GONN_TEST_DAEMON_RACE`, `GONN_RECOVERY_PROBE_*`) stay out.

**Finding: the override rule isn't implemented, because the sets don't overlap.** The ten runtime variables (`GONN_THREADS`, `GONN_INGEST_WORKERS`, `GONN_MAX_SESSIONS`, `GONN_METADATA_READERS`, `GONN_WRITE_BATCH`, `GONN_SYNC_INTERVAL`, `GONN_SYNC_BYTES`, `GONN_SPOOL_RESERVE`, `GONN_OUTBOUND_WINDOW`, `GONN_STORAGE_METRICS_INTERVAL`) exist only as variables. `site.yaml` keys such as `max-bytes` and `expire-at` have no variable. `serve` has no flags apart from `--site`. So nothing can override anything today. The epic adds the missing forms, implements the rule once, logs where each effective value came from, and says which settings `reload` applies and which need a restart.

**Files.** The target is `site.yaml`, plus the peer files and `readers.yaml`. Today the site directory also has `groups.yaml`, `storage.yaml`, `storage-proposed.yaml`, and four files per peer (`identity`, `allowed`, `requested`, `effective`). Questions for grilling:

- `storage.yaml` has a staged workflow: changes go to `storage-proposed.yaml` until `storage sync` applies them. If storage moves into `site.yaml`, the staging either covers all of `site.yaml` or only its `storage` section. **Proposal:** move it, with staging limited to the `storage` section. If that turns out awkward, keep `storage.yaml` and say why.
- `groups.yaml` is data the daemon writes (carried groups, pending control messages), not settings. **Proposal:** keep it separate, like the peer and reader files.
- One `peers.yaml`, or a directory per peer? The per-peer files are split by owner: the operator writes `allowed`, the peer writes `requested`, and gonn computes `effective`. **Proposal:** keep the directory.
- `operator config set` rewrites `site.yaml` and loses comments. Decide whether that is acceptable once more settings live there.

**Command line.** The tree is mostly noun-verb (`peer outbound set`, `storage buffer add`), with some uneven spots to review:

- `stats` and `reload` sit at the top level, but `expire` is under `operator`.
- `group` and `controlmsg` are under `operator`, but `peer`, `storage` and `user` are top-level.
- `gonn user` manages reader accounts, while `peer user` manages a peer's management logins. Would `reader` be a clearer name?
- The commands say `buffer`; the docs say cycbuff.
- Output: is there a machine-readable form? Do exit codes mean the same thing everywhere? Do destructive commands (`peer purge`, `storage buffer drain` and `remove`, `user remove`) ask for confirmation?
- Help text, and whether `docs/reference/cli.md` matches the code.

A renamed command keeps its old name as a deprecated alias for one release.

### 7. Epic: protocol conformance

Check gonn against RFC 3977 (NNTP), RFC 4644 (streaming), RFC 4643 (AUTHINFO), RFC 5536 (article format) and RFC 5537 (netnews architecture), and against INN as the reference peer. The test INN at `developer/2026-11-29-gonn/inn-relay` is available. Use it for both directions of transit, and compare reader command output with INN's for the same spool. Findings are either deviations to fix or documented differences.

### 8. Epic: test review

This goes last, because the package split reshapes the tests. Questions:

- Is the split into fast (`internal/`, `make test-internal`), daemon (`tests/`), race and load tests right?
- Can the full race run come down from about 15 minutes?
- Which daemon tests could become package tests?
- Do fixed waits cause flakiness?
- Coverage gaps, especially recovery and failure paths: disk full, a corrupt database, a failed sync.

### Further reviews to consider later

- Failure and operations: disk full, a corrupt SQLite file, backup and restore, and upgrades across schema and cursor versions. The handbook now has chapters on these; the review would check that the code does what they say.
- Privacy and retention: what logs, reader accounts and posting identities keep, and for how long.
