# Durability: tickets

Derived from the approved [user stories](user-stories.md) and [ADR 0001](adr/0001-consistency-not-durability.md).

```mermaid
flowchart TB
  T01["T-01 Database sync primitive"]
  T02["T-02 Sync round package"]
  T03["T-03 One site-wide sync round"]
  T04["T-04 Fault hooks for daemon tests"]
  T05["T-05 Synced reader posts"]
  T06["T-06 Process crash test"]
  T07["T-07 Recovery table and tests"]
  T08["T-08 Admission state and failing disks"]
  T09["T-09 Free-space pause"]
  T10["T-10 Docs and measurements"]
  T08B["T-08B Failed cycbuff writes"]
  R01["R-01 Final review fixes"]
  T01 --> T03
  T02 --> T03
  T03 --> T04
  T03 --> T05
  T04 --> T05
  T03 --> T08
  T04 --> T08
  T05 --> T08
  T08 --> T09
  T08 --> T08B
  T08B --> T10
  T10 --> R01
  T03 --> T10
  T05 --> T10
  T06 --> T10
  T07 --> T10
  T09 --> T10
```

## Integration

- Integration branch: `epic/durability`.
- Starting commit: `4243636` (main, 2026-12-13).

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified (WAL file sync; see reports/T-01.md) | `1856f75` |
| T-02 | merged, verified (package race tests only; full `make test-race` runs on T-03) | `d39dd82` |
| T-06 | merged, verified | `c6389ba` |
| T-07 | merged, verified (no gonn change needed; one finding outside the table, see reports/T-07.md) | `a073420` |
| T-03 | merged, verified (`make test-race` pass; load −1.5 %, relay-load −5.8 % after moving checkpoints into the round; see reports/T-03.md) | `33193e9` |
| T-04 | merged, verified (fault file `<site>/gonnfaults`; see reports/T-04.md) | `fe8259b` |
| T-05 | merged, verified (`make test-race` pass; load +0.4 %, relay-load −4.9 %; see reports/T-05.md) | `398ccf8` |
| T-08 | merged, verified (`make test-race` pass; cycbuff write failures split out as T-08B; see reports/T-08.md) | `2eda74a` |
| T-09 | merged, verified (see reports/T-09.md) | `72f8be8` |
| T-08B | merged, verified (see reports/T-08B.md) | `5adc698` |
| T-10 | merged, verified (docs and demo; VM hard reset awaiting operator; see reports/T-10.md) | `3db2129` |
| R-01 | merged, verified (`make test-race` pass on the merged tree; see reports/R-01.md) | `ed9d529` |

**Epic complete** (2026-12-14): every ticket merged and verified, the final review resolved ([code-review.md](code-review.md)), the [demo](demo.md) run except the VM hard reset, which awaits the operator.

## Shared definition of done

Every ticket meets the [shared acceptance criteria and definition of done](user-stories.md#shared-acceptance-criteria-and-definition-of-done). In particular:

- **Test first** with the project's TDD skill, through the public surface named in the ticket: exported package APIs for package tests, or the `gonn` binary through the `tests/` helpers for daemon tests. No test reaches into private helpers.
- **Checks on the ticket branch:** `make check`. Also `make test-race` on T-02, T-03, T-05 and T-08, which change concurrent code. Also `make load` and `make relay-load` on T-03 and T-05 against the starting commit, within 10 %.
- **Report:** each ticket commits `reports/T-NN.md` in the epic directory, with what was built, the evidence, the check results and any decision taken. It merges with the work.
- **Reference docs** change in the same ticket as the behaviour (`environment.md`, `metrics.md`). The handbook pass is T-10.
- **Merged** into `epic/durability` one ticket at a time, and the merged result passes `make check` before dependents start.

## Shared-code conflicts

These are not dependencies, but the tickets edit the same code, so they merge one after another in the listed order:

- `internal/management/metrics.go` and `metrics_test.go`: T-03, T-05, T-08, T-09.
- `internal/nntp/post.go` and the admission post path: T-05, T-08, T-09.
- `internal/faults` and `docs/reference/metrics.md`: T-08B and T-09 both touch them; they may run in parallel, merging one after the other.
- `cmd/gonn` daemon wiring: T-03, T-04, T-08, T-09.
- `tests/layering_test.go`: T-02 adds the new package; T-08 adds one if it introduces one.

T-01, T-02, T-06 and T-07 share no code and can run in parallel.

## T-01 · Database sync primitive

**Stories** US-01. **Prerequisites** none.

**Outcome.** `metadata.Store` and `queue.Store` each gain `Sync(ctx) error`, which makes every transaction committed before the call durable, and a way to tell whether anything was committed since the last successful `Sync`. Commits keep `synchronous=NORMAL` and never wait for a sync.

**Acceptance criteria.**
- The ticket decides the technique and records why in its report. Candidates: a WAL checkpoint, which syncs the WAL only when there are frames it can backfill, so a long reader can make it a no-op; a small marker write committed with `synchronous=FULL` on the writer connection; or an explicit `fsync` of the `-wal` file. Whatever is chosen must cover every earlier commit even while readers hold snapshots, and must work through `modernc.org/sqlite`.
- `Sync` on a store with no commits since the last sync does no file sync.
- On macOS both databases open with `PRAGMA fullfsync=ON` and `PRAGMA checkpoint_fullfsync=ON`; on Linux the pragmas are not set.
- A failed sync returns its error, keeps the store marked as changed, and does not hide the error on the next call.
- Each `Sync` that syncs a file is timed into a `latency.Histogram` that the store exposes with its stats.

**Evidence.** Package tests for both stores: a commit followed by `Sync` reports clean, and a commit made after `Sync` reports changed. `Sync` with an open read transaction still covers the commit, shown through a test seam that counts the file syncs the technique performs. A failure from that seam is returned and leaves the store changed. A macOS-only test reads back both pragmas.

## T-02 · Sync round package

**Stories** US-01, US-02, US-07. **Prerequisites** none.

**Outcome.** A new leaf package, `internal/syncround`, runs rounds over ordered groups of stores. It knows nothing about cycbuffs or SQLite: a store is anything with "changed since last sync" and `Sync`.

**Acceptance criteria.**
- A round syncs the groups in order: every changed store of group 1, then group 2, then group 3. Stores within a group may sync one after another. A store that has not changed is skipped. The set of stores in each group is read at the start of each round, so buffers added or retired by `storage sync` and peers added or removed are picked up without a restart.
- Rounds start on a ticker (`interval`), on `Kick()` (for the `GONN_SYNC_BYTES` early round), and on `SyncNow(ctx) error`. `SyncNow` returns once a round that *started after the call* has finished, with that round's error. Calls that arrive while a round runs share the next round.
- A store's `Sync` error is reported to a failure callback with the store's identity. The round still syncs the remaining stores of the round.
- `Close` runs a last full round and stops.
- Stats: rounds run, a `latency.Histogram` of round duration, and the last round's error per store.

**Evidence.** Package tests with fake stores: group order inside a round, clean stores skipped, a store added between rounds included in the next one, `Kick` starting a round before the tick, `SyncNow` callers sharing one round and never returning on a round that started before them, a failing store reported while the others still sync, and `Close` running a final round. `go test -race` on the package.

## T-03 · One site-wide sync round

**Stories** US-01, US-07. **Prerequisites** T-01, T-02.

**Outcome.** The daemon runs one sync round over the cycbuffs, the metadata database and the peer queues, and the per-buffer flushers are gone.

**Acceptance criteria.**
- `spool.Buffer` no longer starts its own flusher when the daemon opens it for the round. Reaching `GONN_SYNC_BYTES` calls a kick function instead of syncing that buffer alone. A buffer still records a failed sync and refuses writes afterwards, as today. A buffer opened without a round, as the tools and tests do today, keeps its own flusher, so nothing else changes.
- `cmd/gonn` builds the round with three groups: active and retired cycbuffs from storage, the metadata store, and the open peer queues from outbound. The round uses `GONN_SYNC_INTERVAL`.
- A clean shutdown closes the round, so a final round runs before the stores close.
- Metrics and `gonn stats`: `gonn_sync_rounds_total`, `gonn_sync_round_duration_seconds`, `gonn_database_sync_duration_seconds{database="metadata"}` and `{database="queue",peer="…"}`, with p50 and p99 lines and a `sync rounds:` line. The existing per-cycbuff sync series keep working.
- `docs/reference/environment.md` and `metrics.md` describe what `GONN_SYNC_INTERVAL` and `GONN_SYNC_BYTES` now cover and list the new series and lines.

**Evidence.** Daemon tests:
- Under a steady feed over several intervals, the round count follows the interval and is far smaller than the article count, and each store was synced.
- The order inside a round is cycbuffs, then metadata, then queues, shown by the per-store sync counts and the round stats.
- An idle site over several intervals syncs no file.
- With `GONN_SYNC_BYTES` set small, rounds run more often than the interval and each one syncs the databases too.
- A clean stop leaves nothing unsynced. Every store reports clean after the restart and the articles are retrievable.

`make test-race`, `make load` and `make relay-load` within 10 % of the starting commit.

## T-04 · Fault hooks for daemon tests

**Stories** US-02, US-05, US-06 (test support). **Prerequisites** T-03.

**Outcome.** Daemon tests can delay or fail the sync of a chosen store, fail metadata and queue writes with a chosen errno, and set the free space a filesystem reports. The production binary contains none of it.

**Acceptance criteria.**
- The hooks are compiled only with the build tag `gonnfaults`. The daemon tests build that binary through `buildGonn(dir, "-tags", "gonnfaults")`.
- The hooks are controlled from the test through a file in the site directory, which the daemon reads on each round and each write. They are not controlled through the environment, so a test can change a fault while the daemon runs.
- Supported faults: hold or fail a store's sync (`cycbuff:<name>`, `metadata`, `queue:<peer>`), fail writes to `metadata` or `queue:<peer>` with `ENOSPC`, `EDQUOT`, `EIO` or `EROFS`, and report a given free space for the filesystem of a given store.
- Without the tag, the seams compile to no-ops, and a test checks that a normal build ignores the fault file.

**Evidence.** A daemon test per fault kind showing it takes effect and clears, and the no-op test above. No behaviour of gonn's own is tested here; T-05, T-08 and T-09 use the hooks.

## T-05 · Synced reader posts

**Stories** US-02, US-07. **Prerequisites** T-03, T-04.

**Outcome.** A reader post, including a cancel or supersede through `POST`, is on disk before gonn answers `240`.

**Acceptance criteria.**
- After the post commits and its deliveries are queued, the post path calls `SyncNow` and sends `240` only when it returns without error. On an error it sends `441` with a temporary-failure message, and the post stays filed (it may still become durable in a later round).
- Concurrent posts share rounds, as T-02 provides.
- `gonn_reader_post_duration_seconds` times each post from the end of its article to its reply, with p50 and p99 in `gonn stats`, in `metrics.md`.

**Evidence.** Daemon tests:
- With `GONN_SYNC_INTERVAL=1h`, a post is answered with `240` within seconds, and the round stats show a round with metadata and queue syncs before the reply.
- With the sync of `metadata` held by a fault hook, the `240` waits until the hold is lifted.
- With the sync of `metadata` failing, the post gets `441`.
- Several concurrent posts finish in fewer rounds than posts.
- A cancel through `POST` waits for a round in the same way.

`make test-race`, `make load` and `make relay-load`.

## T-06 · A process crash loses nothing acknowledged

**Stories** US-03. **Prerequisites** none.

**Outcome.** A daemon test establishes that `SIGKILL` loses no acknowledged article. It is written against today's code, and runs again after T-03 as part of the full suite.

**Acceptance criteria.**
- With `GONN_SYNC_INTERVAL=1h`, so nothing is synced during the test, a feeder sends articles to a daemon with one downstream configured and paused. It records every Message-ID acknowledged with `235` or `239` and kills the daemon with `SIGKILL` in the middle of the feed. A reader post acknowledged with `240` before the kill is included.
- After a restart, every acknowledged article is retrievable by Message-ID, has its group numbers, and is queued for the downstream (`gonn peer status` waiting count, and delivery after resuming).
- If the test fails, the ticket stops and reports. That would contradict ADR 0001's explainer, and the plan returns to the operator.

**Evidence.** The test passes. The report notes that it does not cover OS crashes, which the T-10 demo covers with a VM hard reset.

## T-07 · Recovery table and tests

**Stories** US-04. **Prerequisites** none.

**Outcome.** Each "handled" row of the US-04 table is shown by a daemon test that builds the disagreement on a stopped site and starts gonn on it. Gaps found are fixed in this ticket.

**Acceptance criteria.** One test per row. Each builds its state by copying stores between two stops of the same site, so that one store is older than the others:
- **History row, body damaged:** a cycbuff from before the articles were written, with the metadata from after. The articles are unavailable to readers and delivery, nothing loops in the log, and expiry clears the references.
- **Queue entry, article missing:** a metadata database from before, with a queue from after. Delivery settles the entries without offering them, and the queue empties.
- **Body without history:** a metadata database from before, with a cycbuff from after. A new offer of such an article is accepted and filed, and retrieval returns the new copy.
- **Metadata rolled back:** a metadata database from before, with cycbuff and queues from after. Filing continues and the stores stay usable. The test records the reused article numbers that the docs describe.
- **Metabuf state older than the cycbuffs:** metadata from before a member switch, with the cycbuffs from after. Filing resumes in a valid member and no retrievable article becomes unavailable apart from the documented reservation loss. Also the reverse, metadata from after the switch with cycbuffs from before.

If a row's behaviour differs from the table, fix gonn to match. If gonn cannot sensibly match, record the deviation in the report and the decision returns to the operator before the ticket merges.

**Evidence.** The tests pass. The report lists each row with its test name and any fix.

## T-08 · Admission state and failing disks

**Stories** US-05 (temporary write failures), US-06, US-07. **Prerequisites** T-03, T-04, T-05.

**Outcome.** gonn has one admission state that filing, posting and expiry consult. It sorts storage errors into temporary ones (`ENOSPC`, `EDQUOT`) and permanent ones (`EIO`, `EROFS`, a failed sync), and reacts to each as US-05 and US-06 say.

**Acceptance criteria.**
- The admission state is `running`, `disk_full`, `low_space` (set by T-09) or `failed`. `failed` records the store and the error, and only a restart clears it.
- **Temporary:** a metadata commit that fails with `ENOSPC` or `EDQUOT` defers the article, sets `disk_full`, and logs once. The next successful commit returns the state to `running` and logs once. A queue append that fails this way is logged once per peer while it lasts, and the article stays accepted.
- **Permanent, metadata:** a failed metadata sync from the round, or a metadata write failing with `EIO` or `EROFS`, sets `failed`. Offers are then deferred (`436`, `431`), posts get `441`, and expiry skips its writes. Readers, delivery of already queued articles, and `gonn stats` keep working.
- **Permanent, cycbuff:** a failed cycbuff sync or write keeps today's reaction, marking the buffer failed. Filings to it are deferred. It shows in the admission line as a failed store, but `failed` is reserved for metadata.
- **Permanent, queue:** a failed queue sync or write stops queuing for that peer until a restart and logs once. Admission is not affected.
- Every state change is logged exactly once.
- `gonn stats` gets an `admission:` line (state, reason, failed store and error), and Prometheus gets `gonn_admission_state{state="…"}`, one series at 1. Both are documented in `metrics.md`.
- The classification is a function of the error, with package tests.

**Evidence.** Package tests for the classification. Daemon tests with the T-04 hooks, one per row above: the stated writes stop or continue, readers keep working, the log has one line per change, the `admission:` line and the gauge are right, and a restart with the fault cleared returns to `running`. `make test-race`.

## T-08B · Failed cycbuff writes

**Stories** US-06. **Prerequisites** T-08. Added 2026-12-13 after T-08: US-06 asks that a cycbuff write failing with `EIO` or `EROFS` mark the buffer failed, but T-08's criterion only kept today's reaction, so a failed write still only deferred that one filing.

**Outcome.** A cycbuff write that fails with a permanent error marks the buffer failed, exactly as a failed sync does.

**Acceptance criteria.**
- A write to a cycbuff that fails with an error `admissionstate.Classify` calls permanent marks that buffer failed. Later filings to it are deferred, it shows as a failed store in the `admission:` line and in `gonn_store_failed`, and the admission state is unchanged. Only a restart clears it.
- A temporary write error (`ENOSPC`, `EDQUOT`) defers that filing and does not mark the buffer failed.
- `internal/faults` gains a cycbuff write fault (`write cycbuff:<name> <errno>`), compiled only with `gonnfaults`.
- `docs/reference/metrics.md` says what a failed cycbuff write does.

**Evidence.** A spool package test through a write seam, and a daemon test with the new fault: after an `EIO` write the buffer is failed and later filings are deferred while readers still retrieve earlier articles; after an `ENOSPC` write the next filing succeeds once the fault is lifted. A restart with the fault lifted returns the buffer to service. `make check`.

## T-09 · Free-space pause

**Stories** US-05, US-07. **Prerequisites** T-08.

**Outcome.** gonn pauses admission before a filesystem holding the metadata database or a queue runs out of space, and resumes by itself.

**Acceptance criteria.**
- `GONN_MIN_FREE`: default `1GiB`, same size syntax as `GONN_SYNC_BYTES` (so `1GB` is also 1 GiB), `0` turns the check off. It is listed in `environment.md` and in the runtime-settings log line.
- Each sync round checks the free space (for unprivileged users, `statfs` available blocks) of every distinct filesystem holding `metadata.sqlite` or a peer queue. Below the threshold on any of them, the state becomes `low_space`, unless it is `failed`. The first round that finds enough space everywhere returns it to `running`.
- `low_space` defers offers and refuses posts as `disk_full` does. Expiry, readers and delivery keep working, so expiry can free space.
- Entering and leaving `low_space` are each logged once, with the filesystem and the free space.

**Evidence.** Daemon tests with the T-04 free-space hook: below the threshold, offers are deferred, a post gets `441`, a reader still retrieves, expiry still runs, and the gauge and `admission:` line show `low_space`. Raising the reported space resumes admission within one round. `GONN_MIN_FREE=0` ignores the hook. A package test parses the setting.

## T-10 · Docs and measurements

**Stories** US-08. **Prerequisites** T-03, T-05, T-06, T-07, T-08B, T-09.

**Outcome.** The handbook states the consistency model, the recovery table, the admission states and the measured cost. `demo.md` walks an operator through the behaviour. This is documentation and measurement: no tests.

**Acceptance criteria.**
- Handbook chapters 6, 13, 14 and 17 updated as US-08 lists. Chapter 13 states plainly, with the reason, that cycbuffs and `metadata.sqlite` must be restored from the same moment: a cycbuff older than the metadata makes old Message-IDs return newer articles (T-07 finding; the operator decided on 2026-12-13 to document it rather than add a startup guard). The process-crash wording is corrected everywhere it appears, found by searching the docs for `crash`, `kill` and `flush`. ZFS and Btrfs preallocation is documented.
- Measurements on the integrated branch: `make load` (`CONNS=1` and `4`) and `make relay-load`, five rounds alternated against the starting commit, medians and ranges. The p50 and p99 of post latency, round duration and database sync time come from a relay run. All are recorded in `reports/T-10.md` with the machine and revision, and the figures in chapter 14 are taken from them.
- `demo.md` covers: watching rounds in `gonn stats` under a feed, a synced post with a long interval, the free-space pause through `GONN_MIN_FREE`, and a simulated failed sync with a `gonnfaults` build. It also includes the manual VM hard reset under load from the INN fixture, marked as awaiting operator verification if the VM is not available.

**Verification.** Every behavioural statement is checked against the merged code and its tests. Commands and outputs in the docs and the demo come from real runs on the integrated branch.

## R-01 · Final review fixes

**Prerequisites** T-10. Added 2026-12-14 from [code-review.md](code-review.md); fixes P1, P2, P3, S2, S3, S5 and S6 there.

**Acceptance criteria.**
- **P1:** a reader post's wait on the round fails only on errors of stores that make the post not durable (cycbuffs and metadata). A failed queue does not make later posts get `441`. A daemon test posts after a failed queue sync and gets `240`.
- **P2:** a failed cursor-reservation sync is reported through the round like a failed write: logged once, in the `admission:` line and `gonn_store_failed`. Tested through the spool seam and, if the fault hooks can reach it, the daemon.
- **P3:** an expiry metadata write failing with a permanent error sets `failed`. Daemon test with the T-04 write fault.
- **S2, S6:** outbound reports its queues' paths; `cmd/gonn/free_space.go` no longer builds them.
- **S3:** the package-layering ADR's leaf list matches `tests/layering_test.go`.
- **S5:** store names are built and parsed by one set of helpers.
- Docs that describe these behaviours stay correct.

**Checks.** `make check` and `make test-race`.

## Notes

- **T-06 and T-07 run against today's code.** Neither depends on the round. Their tests then guard T-03 and later tickets from regressing.
- **T-01's technique decides how cheap a database sync is.** If no technique covers commits while readers hold snapshots, short of `synchronous=FULL`, T-01 stops and reports, because the ADR's cost assumption would no longer hold.
- **Checkpoints move into the round (decided 2026-12-13 during T-03).** With `checkpoint_fullfsync` on macOS, SQLite's automatic checkpoint made the committing writer wait for a full drive flush, against T-01's criterion that commits never wait for a sync; `make load` lost 13 % and `relay-load` 27 %. T-03 therefore turns the automatic checkpoint off and checkpoints in each store's `Sync`, keeping the WAL bounded. ADR 0001 decision 5 is unchanged in substance and notes this.
- **A real `EDQUOT` from SQLite counts as permanent (decided 2026-12-13 after T-04).** modernc.org/sqlite reports a failed write as an SQLite code without the errno: `ENOSPC` becomes `SQLITE_FULL`, but `EDQUOT`, `EIO` and `EROFS` all become `SQLITE_IOERR_WRITE`, and `sqlite3_system_errno` is not exposed. T-08 classifies by errno where one is present (cycbuff writes, injected faults) and otherwise by code: `SQLITE_FULL` is temporary, the `SQLITE_IOERR` family and `SQLITE_READONLY` are permanent. Treating `SQLITE_IOERR_WRITE` as temporary would keep gonn writing to a failing disk, so a quota exhausted under the databases stops admission until a restart instead of pausing it. `GONN_MIN_FREE` does not see quotas. T-10 documents this.
- **Unused per-buffer flusher.** T-03 keeps it only for buffers opened without a round. If nothing but tests opens buffers that way, a later cleanup can remove it; this epic does not.
