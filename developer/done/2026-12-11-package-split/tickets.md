# Package split tickets

Derived from the approved [user stories](user-stories.md), the [refactoring review](refactoring-review.md) and [ADR 0001](adr/0001-package-layering.md).

```mermaid
flowchart TB
  T01["T-01 Baseline and layering test"]
  T02["T-02 sitefile leaf"]
  T03["T-03 nntpwire leaf"]
  T04["T-04 counters leaf, headers to article"]
  T05["T-05 site package"]
  T06["T-06 storage core package"]
  T07["T-07 storage lifecycle, metrics, expiry"]
  T08["T-08 peerflow package"]
  T09["T-09 outbound package"]
  T10["T-10 admission package"]
  T11["T-11 nntp package"]
  T12["T-12 management package"]
  T13["T-13 thin cmd/gonn"]
  T14["T-14 daemon tests to tests/"]
  T01 --> T05
  T02 --> T05
  T03 --> T06
  T04 --> T06
  T05 --> T06
  T06 --> T07
  T07 --> T08
  T08 --> T09
  T09 --> T10
  T10 --> T11
  T11 --> T12
  T12 --> T13
  T13 --> T14
```

## Decisions made while planning

These were decided under the approved rule for design snags (user stories, decision 3), and amend the review and the ADR:

- **Defaults belong to `site`.** The review suggested that `site` import built-in defaults (`maxNNTPSessions`, `outboundStreamWindow`, `storageMetricsInterval`, `defaultExpiryTime`) from the packages that own them. But `site` sits below those packages, so that would be an upward import. Instead, `site` defines the configuration defaults, and the packages receive the effective values. Defaults that are already in leaf packages (`spool.Default*`, `sqlbatch.DefaultSize`) stay there.
- **`operator.go` is a command, not configuration.** `operatorCommand`, `showConfig` and `setConfig` stay in `cmd/gonn`. `applySiteSetting` and `applyArticleSetting` move to `site`, because they validate and change a `site.Config`.
- **The daemon opens the metadata store.** `articleAdmission` owns `*metadata.Store` today, and the storage lifecycle reaches it through `s.admission`. After the split, the daemon opens the store and passes it to `storage` and `admission`. Storage no longer goes through admission.
- **Expiry is split by data.** Per-buffer and per-member expiry go to `storage` (T-07), and queue expiry goes to `outbound` (T-09). The daily run that calls all of them is the "expire" operation in `admission` (T-10). Until T-10, it stays in `cmd/gonn`, calling the packages.

## Shared definition of done

Every ticket meets the [shared acceptance criteria](user-stories.md#shared-acceptance-criteria-and-definition-of-done), and in particular:

- **Tests: moved, not rewritten.** Code tickets follow TDD in the form a move allows. First, the existing tests for the moved code are moved into the new package, or kept calling through it, and must pass unchanged in what they assert. Then any new exported function that no test covers gets a package test. Pure moves don't need new tests.
- **Checks on the ticket branch:** `make check`. On tickets T-05 to T-13, also `make test-race`. On T-10, T-11 and T-14, also `make load` and `make relay-load` against the T-01 baseline (10% tolerance).
- **The layering test (T-01) passes,** with the new package added to its table.
- **Report and commits.** A report committed at `reports/T-NN.md`. It lists what moved, decisions made, what was exported and why, and check results with times. Commits follow the `git-commit` skill, with the prefix `package-split: T-NN -`.
- **Merge.** Merged into the integration branch one ticket at a time. `make check` passes on the merged result before dependents start.

## Shared-code conflicts

Every extraction ticket edits the daemon wiring (`control.go`, the `controlServer` struct, `serveSiteWithCertificateChecks`). T-05 to T-14 therefore run strictly one after another, which the graph already enforces.

T-01 to T-04 have no prerequisites and run in parallel. T-02, T-03 and T-04 each rewrite call sites in many `cmd/gonn` files, but they touch different names, so merge conflicts should be small. Merge them one at a time and rebuild after each.

## T-01 · Baseline and layering test

Stories: US-01. Prerequisites: none.

- **Baseline.** Record the performance baseline on the integration starting commit, in `reports/T-01.md`: `make load` with `CONNS=1` and `CONNS=4`, and `make relay-load`, 20,000 articles each, three runs each. Report the median and range.
- **Layering test.** Add `internal/layering_test.go`, or `tests/layering_test.go` if `tests/` exists by then. It runs `go list -deps -json ./...` (or uses `golang.org/x/tools/go/packages` only if it is already vendored; otherwise `go list`). It checks every `gonn/...` import against the ADR 0001 layer table, written once as data. It fails on an upward import, and on a `gonn/...` package missing from the table. The failure message names both packages.
- At this point the table holds `cmd/gonn`, `web`, and the existing `internal/*` packages as leaves.

**Evidence.** The test passes. Add a temporary upward import (for example from `internal/spool` to `internal/queue`), confirm the test fails with both names, revert it, and record the output in the report.

## T-02 · `internal/sitefile`

Stories: US-02. Prerequisites: none.

- Move `sitePath`, the staged and atomic file and YAML writers (`atomic.go`: `stagedFile`, `stageFile`, `stageYAML`, `replaceFile`, `replaceYAML`), and the size and time parsers and formatters (`parseBufferCapacity`, `formatBufferCapacity`, `parseExpiryTime`, and the related helpers they use).
- Update `cmd/gonn`, including its tests, to call `sitefile`.

**Evidence.** Package tests: `Path` joins and keeps absolute paths as `sitePath` does today. A replace is atomic, leaving the old content when a write fails. Accepted and refused capacity strings (moved from the existing capacity tests, plus the documented forms `KiB`, `MiB`, `GiB` and bare bytes). Accepted and refused expiry times.

## T-03 · `internal/nntpwire`

Stories: US-02. Prerequisites: none.

- Move `readNNTPArticle` and its framing errors (`errArticleFraming`, `errArticleTooLarge`), `splitNNTPToken`, `nntpBufferSize`, and the dot-stuffing helpers they need.
- Session code stays in `cmd/gonn` for now.

**Evidence.** Package tests: a dot-stuffed article is unstuffed, a lone `.` ends the article, an over-limit article returns the too-large error after consuming to the terminator (as today), a bad line ending returns the framing error, and tokens split as today. Move existing tests where they exist.

## T-04 · `internal/counters`, and headers to `internal/article`

Stories: US-02. Prerequisites: none.

- Move the counter types and snapshots from `metrics.go` (`inboundCounters`, `deliveryCounters`, `outboundCounters`, `countersSnapshot`, `spoolSnapshot`, `peerSnapshot`) into `internal/counters`. The disposition values they count (`transferAccepted`, …, `deliveryAccepted`, …) move with them, because they are what is counted, so admission and outbound can import them from below.
- Rendering `stats` text and the Prometheus format stays in `cmd/gonn` until T-12.
- Move `article_headers.go` (`encodedHeader`, `headerContinuation`, `headerPath`, `headerXref`) into `internal/article`.

**Evidence.** Package tests: concurrent increments, and a snapshot reports what was counted. These come from `metrics_test.go` where they already exist. The header helper tests move with them. `stats` output is unchanged (the existing metrics tests).

## T-05 · `internal/site`

Stories: US-03. Prerequisites: T-01, T-02.

- Move `siteConfig` and its parts (`nntpSettings`, `articleSettings`, `listener`, `metricsSettings`, `tlsSettings`, `dataPaths`), `readSite`, validation, the site file creation in `initSite`, `applySiteSetting`, `applyArticleSetting`, loading certificates from the configuration, and `runtimeSettings` with `runtimeSettingsFromEnv`.
- Move the defaults, following the planning decision above.
- `cmd/gonn` keeps the commands, `serveSite`, and the certificate watch loop.
- Add `site` to the layering table.

**Evidence.** The tests from `runtime_settings_test.go`, and the config validation tests, move to the package. Daemon tests that only used `readSite`, `siteConfig` or `sitePath` now use `site` or `sitefile`. `make test-race` passes.

## T-06 · `internal/storage` core

Stories: US-04. Prerequisites: T-03, T-04, T-05.

- Move `storage.go`, `storage_rules.go`, `storage_sequential.go`, `ring_horizon.go` and `wrap_sweep.go`: the storage manager, buffers, configuration and `storage.yaml` handling, the metabuf rotation, the ring horizon and the wrap sweeper.
- Storage receives `*metadata.Store` from the daemon (planning decision above).
- Its lock replaces `controlServer.mu` for storage state. Write the lock order in the package documentation.
- Lifecycle commands still run in `cmd/gonn`, calling the package.

**Evidence.** The storage, sequential, metabuf, metabuf add, ring horizon and wrap sweep tests pass. Tests that don't need a daemon become package tests. `make test-race` passes.

## T-07 · Storage lifecycle, metrics and buffer expiry

Stories: US-04. Prerequisites: T-06.

- Move the 13 `controlServer` methods in `storage_lifecycle.go` (retire, drain, remove, automatic removal, cleanup, listing, removal readiness), the 7 in `storage_metrics.go`, and the buffer and member expiry from `expiry.go`.
- They become methods of the storage manager.
- The storage command handlers in `cmd/gonn` call them.

**Evidence.** The storage lifecycle, retire, removal, metrics, passive drain and expiry tests pass. `gonn storage buffer list` and `gonn stats` output is unchanged (existing tests). `make test-race` passes.

## T-08 · `internal/peerflow`

Stories: US-05. Prerequisites: T-07.

- Move `peer_flow.go`: per-peer inbound and outbound links, pause, resume, attach and detach. Its 14 `controlServer` methods become methods of a `peerflow` type with its own lock.

**Evidence.** The peer flow tests pass. Pausing and resuming a peer during an inbound session and during delivery behave as before (existing tests). `make test-race` passes.

## T-09 · `internal/outbound`

Stories: US-05. Prerequisites: T-08.

- Move `outbound_queue.go`, `outbound_delivery.go`, `outbound_nntp.go`, `outbound_streaming.go` and `outbound_article.go`, plus peer queue expiry. The streaming client uses `nntpwire`, and the counters come from `counters`.
- The delivery state gets its own lock in place of `controlServer.mu`.

**Evidence.** The outbound queue, delivery, retry, streaming and article tests pass. `make test-race` passes.

## T-10 · `internal/admission`

Stories: US-06. Prerequisites: T-09.

- Move `article_admission.go`, `article_withdrawal.go`, `control_message.go` and the daily expiry run (planning decision above).
- The `server *controlServer` back pointer goes. Admission receives the metadata store, storage, outbound enqueueing, groups and the settings it uses.

**Evidence.** The transit, IHAVE, supersedes, withdrawal, control message, group number and expiry tests pass. `make test-race` passes. `make load` and `make relay-load` are within 10% of the baseline.

## T-11 · `internal/nntp`

Stories: US-07. Prerequisites: T-10.

- Move `nntp_*.go`, `transit.go`, `reader_accounts.go` and `reader_post.go`.
- Listener reload keeps its prepare and commit (`nntpChange`).
- Inbound authentication (`authenticateInbound`) moves with the sessions, taking the peer registry it needs.

**Evidence.** The transit, streaming, reader, reader post, reader cancel, reader browse, retrieval, overview snapshot and identity migration tests pass. `make test-race` passes. `make load` is within 10% of the baseline.

## T-12 · `internal/management`

Stories: US-08. Prerequisites: T-11.

- Move `management.go`, `management_app.go`, `management_subscription.go`, `metrics_http.go`, the Prometheus and `stats` rendering from `metrics.go`, and the subscription files and their logic from `subscription.go`.
- The subscription commands stay in `cmd/gonn`.

**Evidence.** The management, management app, management subscription, subscription, subscription recovery and metrics tests pass. `make test-race` passes.

## T-13 · Thin `cmd/gonn`

Stories: US-09. Prerequisites: T-12.

- Rename `controlServer` to a daemon type that holds the packages and the active configuration.
- Reduce its mutex to what ADR 0001 point 3 allows.
- Rewrite `applySiteConfig` as prepare, publish, commit across the packages.
- Move any remaining domain logic out of `cmd/gonn`.

**Evidence.** In the report, list every file in `cmd/gonn` and what it holds. The reload tests pass, including all-or-nothing on failure. `make test-race` passes.

## T-14 · Daemon tests in `tests/`

Stories: US-10. Prerequisites: T-13.

- Move each test file that builds and runs the binary to `tests/` (package `tests`), along with the shared helpers such as `buildControlTestBinary`, which now builds `./cmd/gonn` from the module root.
- Tests that still need daemon internals stay in `cmd/gonn`, each listed in the report with the reason.
- Move the layering test to `tests/` if it isn't there yet.
- Add `make test-daemon`.

**Evidence.** Report the lists of moved and staying tests. `make check`, `make test-race`, `make load` and `make relay-load` meet the shared criteria. Report the time of `make test-internal` against `make test`.

## Notes from implementation

- T-06 changes the order of startup steps: the metadata store now opens before the cycbuffs. If storage then fails to open, an empty `metadata.sqlite` can be left behind. That only affects a failed startup, and the file is harmless: the next start opens it. The final review found the store opens earlier still: before the control socket, its lock and `.control-address`. On a broken site the first error reported can therefore differ (for example a SQLite error for a missing data directory), and a long metadata migration runs before `.control-address` exists. Accepted as recorded: it only affects startups that fail or migrate, and the operator-facing commands and outputs are unchanged. Shutdown now closes the metadata store after storage instead of before; harmless.
- After T-06, the lifecycle commands still run under the daemon mutex as well as the storage lock. T-07 or T-13 narrows that.
- T-07: storage owns the expiry exclusion (`Manager.BeginExpiry`); the wrap sweep loop moved into storage. Automatic removal now runs under the storage lock only, not the daemon mutex. `handle` still holds `s.mu` for storage actions; T-13 narrows it.
- T-08: `peerflow.Flow` keeps its own copy of the peer registry, so attach and publish stay one step; every registry change goes through `publishPeerRegistry`. Lock order: daemon mutex, then the Flow's lock. `peerStatus` no longer takes `s.mu`.
- T-09: `outbound.Service` reads peers, transit and path identity from a `Settings` copy under its own lock; lock order daemon mutex, Service, Flow. During a reload the configuration reaches outbound just before the registry (both under `s.mu`); T-13 should publish both in reload's prepare/publish/commit. `readArticleToken` became `storage.Manager.ReadArticle`.
- T-10: the daemon holds the metadata store (`controlServer.history`); admission owns the catalogue, pending control messages and `groups.yaml`, and reload holds the groups lock from read to publish (`PrepareGroupsReload`). Lock order: daemon mutex, groups lock, settings lock, storage lock. `outbound.ExpireQueues` reads outbound's own registry, so expiry no longer reads window and registry in one locked step (separate data). The reader post is split at the credential check; T-11 moves the session half to nntp.
- T-11: one `nntp.Access` holds the published session settings (registry, reader accounts, reader service on, catalogue copy, path identity) and the post lock. Readers' browse, login, `MODE READER` and `CAPABILITIES` no longer wait on `s.mu` during a reload or command; they see the state from just before the change. Posts still wait through the post lock. Lock order: post lock, daemon mutex, admission/storage locks, Access lock (a leaf).
- T-12: management reaches daemon state only through a callback (`Options.Locked`) that runs under `s.mu`, so each former locked section keeps its content and blocking; a subscription PUT still checks, writes and publishes in one step. Lock order: daemon mutex, then admission's groups lock.
- T-13: `controlServer` is now `daemon`; its doc comment holds the whole lock order. Reload and config set run prepare, write, commit; outbound gets configuration and registry in one `Publish` (closes T-09's gap). Storage, group and control-message commands no longer take the daemon mutex. One documented exception: reload reads the catalogue (groups lock) while holding storage's lock; no section holding the groups lock takes storage's lock, so it cannot deadlock (checked by the orchestrator). `managementLocked` and the listener slots stay under the mutex, on purpose.
- T-14: 42 of 43 daemon test files moved to `tests/`; only `TestCertificateRotation` stays in `cmd/gonn` (it injects certificate-check ticks in process). The test binary is now built once per test process, which cut `make check` from about 105 s to 62 s. `outbound_retry_test.go` moved too, with a small `retryTestDaemon` wired as the daemon wires the packages.

## Integration

- Integration branch: `epic/package-split`.
- Starting commit: `299df02` (main, 2026-12-11).

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified | `3103ac8` (merge of T-01, plus the nntpwire row) |
| T-02 | merged, verified | `dad9dad` |
| T-03 | merged, verified | `2aa3a7f` |
| T-04 | merged, verified | `8fe45f0` |
| T-05 | merged, verified | `c0f95a9` |
| T-06 | merged, verified | `a5ad173` |
| T-07 | merged, verified | `9fecd71` |
| T-08 | merged, verified | `ce5decb` |
| T-09 | merged, verified | `0e9b27c` |
| T-10 | merged, verified (load medians: CONNS=1 22837 +2.1%, CONNS=4 27559 +31.5%, relay 11158 +3.3%) | `e7bb876` |
| T-11 | merged, verified (load medians: CONNS=1 22963 +2.7%, CONNS=4 27707 +32.2%, relay 11198 +3.7%) | `58e2a71` |
| T-12 | merged, verified | `83bafcd` |
| T-13 | merged, verified | `fde1f71` |
| T-14 | merged, verified (load medians: CONNS=1 22742 +1.7%, CONNS=4 27726 +32.3%, relay 11297 +4.6%; make test-internal 1.6 s vs make test 61.4 s) | `2c0342a` |
| Final review | done, fixes merged and verified ([code-review.md](code-review.md)) | `af8bac0` |

The epic is complete. There is no `demo.md`, because the epic changes no operator-visible behaviour (ADR 0001 point 5). The two accepted timing changes, readers not waiting on reload (T-11) and the earlier metadata open at startup (T-06), are recorded above.
