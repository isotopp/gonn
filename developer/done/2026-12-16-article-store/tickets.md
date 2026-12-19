# Article store: tickets

Derived from the approved [user stories](user-stories.md) and [ADR 0001](adr/0001-article-metadata-in-pebble.md).

```mermaid
flowchart TB
  T01["T-01 Comparison test"]
  T02["T-02 Load tests and baseline"]
  T03["T-03 File layer under Pebble"]
  T04["T-04 Filing and reading"]
  T05["T-05 Weekly history and expiry"]
  T06["T-06 Callers behind one interface"]
  T07["T-07 The daemon uses the new store"]
  T08["T-08 Measurement on Linux"]
  T09["T-09 Full and failing disks"]
  T10["T-10 Check and refuse damage"]
  T11["T-11 Statistics"]
  T12["T-12 Remove the old tables"]
  T13["T-13 Handbook and final numbers"]
  T01 --> T04
  T03 --> T04
  T04 --> T05
  T05 --> T07
  T06 --> T07
  T02 --> T08
  T07 --> T08
  T08 --> T09
  T08 --> T10
  T08 --> T11
  T09 --> T12
  T10 --> T12
  T11 --> T12
  T12 --> T13
```

T-08 was planned as a gate. The operator has approved it in advance (2026-12-16), whatever it measures, so work goes on after it. **Its result must be presented in the final summary of the epic.**

**Merges into `main`** (operator, 2026-12-16): the first after T-07 has passed its checks, before T-08. T-08 to T-13 follow as they finish. The epic `reader-interface` merges after that and adjusts to this one; this epic does not adjust to it.

## Integration

- Integration branch: `epic/article-store`, from `main` **after the closeout epic has merged**. That epic changes the load test, the recovery tests, the outbound service and much of the documentation.
- The planning commits (ADR, stories, tickets) are taken over from `prototype/pebble-metadata`. The prototype itself stays on its branch and is not merged.
- Starting commit: `6f5e521` (main, 2026-12-16, with the closeout epic merged).

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified (see reports/T-01.md) | `10f9979` |
| T-02 | merged, baseline measured (see reports/T-02.md) | `8433b3d` |
| T-03 | merged, verified after an independent review (see reports/T-03.md) | `315a07c` |
| T-06 | merged, verified (see reports/T-06.md) | `ad8e770` |
| T-04 | merged, verified (see reports/T-04.md) | `252d1bd` |
| T-05 | merged, verified (see reports/T-05.md) | `dfd0415` |
| T-07 | merged, verified (see reports/T-07.md) | `171590d` |
| T-08 | merged: 9.7x on SATA, 10.9x on NVMe (see reports/T-08.md) | `cf337e0` |
| T-09 | merged, full-volume test run on macOS and Linux (see reports/T-09.md) | `b8a5807` |
| T-10 | merged before T-09, as it was ready first (see reports/T-10.md) | `518423a` |
| T-11 | merged before T-09, as it was ready first (see reports/T-11.md) | `60a2a21` |
| T-12 | merged (see reports/T-12.md) | `a38288d` |
| T-13 | merged (see reports/T-13.md) | `53e4180` |
| T-14, findings of the final review | merged (see code-review.md, reports/T-14.md) | `569053c` |
| T-15, a sync without space, found by the demo | merged (reports/T-15.md) | `bacdab4`, `e140f5a`, `912e4bc` |

## Shared definition of done

Every ticket meets the [shared acceptance criteria and definition of done](user-stories.md#shared-acceptance-criteria-and-definition-of-done). In particular:

- **Test first** through the public surface named in the ticket: the exported API of a package, or the `gonn` binary through the `tests/` helpers.
- **Checks on the ticket branch:** `make check`. Also `make test-race` on T-03, T-04, T-05, T-07 and T-09.
- **Report:** each ticket commits `reports/T-NN.md` in the epic directory, with what was built, the evidence, the check results and any decision taken.
- **Reference docs** change in the ticket that changes the behaviour. The handbook is T-13.
- **Merged** into `epic/article-store` one at a time. The merged result passes `make check` before dependent tickets start.

## Shared-code conflicts

These tickets do not depend on each other but edit the same code, so they merge one after another in the order given:

- `cmd/gonn` (daemon wiring): T-09, T-10, T-11.
- `internal/management` and `docs/reference/metrics.md`: T-09, T-11.
- The article store's package: T-09, T-10, T-11.

T-01, T-02, T-03 and T-06 share no code and can run in parallel.

## T-01 · Comparison test

**Stories** US-02, US-03. **Prerequisites** none.

**Outcome.** A test runs one long random series of operations against two article stores and compares every answer. It defines what the new store must do.

**Acceptance criteria.**
- The operations cover filing with and without groups and ownership, filings that fail halfway, offers, lookups, withdrawal, group listings and watermarks, references of a buffer, clearing references, marking a buffer unavailable, forgetting history, and reopening the store.
- An ID always comes with the same posting date, as the axiom in US-03 says. Dates run from a day ahead to the full history window.
- The one allowed difference is named in the test: an expired ID may be known up to eight days longer.
- A failure prints the seed and the step, and the seed repeats it.
- Until the new store exists, the test compares two SQLite stores.

**Evidence.** The test passes with 40 seeds in under 10 seconds. The report shows that it finds three faults put in on purpose: a reused article number, a lost group entry, and a filing that stays half done.

## T-02 · Load tests and baseline

**Stories** US-01. **Prerequisites** none.

**Outcome.** The load tests show the cost of a large history, and the starting commit's numbers are on record.

**Acceptance criteria.**
- `TestTransitLoad` and `TestRelayLoad` can use random Message-IDs, a number of groups with uneven traffic, and a site whose history was filled beforehand. `make load` and `make relay-load` pass the settings through. The defaults stay as they are.
- A command outside the production binary fills a site's history with a given number of entries, spread over the window. It can be extended to the new store.
- A script alternates runs of two revisions and prints medians and ranges.

**Evidence.** The baseline on the Mac in `reports/T-02.md`: empty history, 10 million entries, relay, and articles of 64 KB, at least three runs each, with the load of the machine noted. No other load test may run at the same time.

## T-03 · File layer under Pebble

**Stories** US-05, US-06, US-07. **Prerequisites** none.

**Outcome.** A package stands between Pebble and the filesystem. It holds writes while the disk is full, stops them after a failure, and lets a commit wait for the log's write without a disk sync. This ticket also adds Pebble to `vendor`.

**Acceptance criteria.**
- A write without space is tried again until it succeeds, also after a part of it was written. An error that Pebble asks about, such as a missing file, passes through.
- After any other error, or a failed sync, no write or sync is ever tried again, and the error can be read. Reads go on in both cases.
- The log is synced only when a sync round asks for it. A log file that is closed is synced first, so no round can miss it.
- The state (`running`, `full`, `failed`), the free space and the number of held writes can be read without blocking. Less than 10 MB free counts as full.
- The package states which Pebble log format it needs and why. Opening a database with a newer one fails with a clear message.
- `go.mod` gets only what Pebble needs. `make vulncheck` passes, and the report lists the new modules, their licences, and the size of the binary before and after T-07.

**Evidence.** Package tests with a filesystem that fails on demand: a partial write, a full disk during every kind of file operation Pebble uses, a failed sync. Tests with a real Pebble database on top: several hundred simulated power losses, and a killed process that loses nothing it acknowledged. The report shows that the last two tests fail without the layer.

## T-04 · Filing and reading

**Stories** US-02, US-03, US-05. **Prerequisites** T-01, T-03.

**Outcome.** A package `internal/articles` files articles and answers every question about them, with Pebble underneath.

**Acceptance criteria.**
- One writer applies all changes, in batches. Filing looks for duplicates before it queues, and checks again in the writer only for what arrived since.
- Filing searches from the week of the posting date minus 24 hours. Offers search all weeks.
- A filing that fails leaves nothing behind, and the others in its batch are not affected.
- Article numbers, watermarks, withdrawal and ownership work as in the old store. The columns that nothing reads are not carried over.
- `Sync` covers every change made before the call, and `Changed` says whether there is one, as in the old store.
- A search for an unknown ID uses the Bloom filters of every level.
- Nothing outside the package sees a Pebble type.

**Evidence.** The comparison test, without expiry, runs the new store against the old one. Package tests: the same article filed by many connections at once is stored once; concurrent filing and reading under the race detector; the rules of the store (each number has its article, each article its history) hold after power losses and kills.

## T-05 · Weekly history and expiry

**Stories** US-04. **Prerequisites** T-04.

**Outcome.** The store forgets history by the week, and clears, marks and lists the references of a buffer.

**Acceptance criteria.**
- A week is forgotten in one operation when all of it is older than the window. Entries with a retained body are kept, and stay in every answer.
- Filing goes on while a week is forgotten. A crash in the middle leaves either state, and the next expiry finishes the work.
- Clearing overwritten references and raising the metabuf's ring horizon happen together. The turn of a metabuf is in the same store.
- Marking a whole buffer unavailable works in pages. If interrupted, it can be repeated.
- A changed `articles.history-window` applies at the next expiry. 52 weeks work.

**Evidence.** The comparison test runs with all operations. Package tests with a set clock check the lower and the upper limit of US-04, a retained body older than the window, 52 weeks, and power losses during expiry. The report gives the longest time a filing waited while a week of 10 million entries was forgotten.

## T-06 · Callers behind one interface

**Stories** US-02. **Prerequisites** none.

**Outcome.** The code that uses article metadata no longer depends on `*metadata.Store`, and is separate from the code that uses the control tables. Behaviour does not change.

**Acceptance criteria.**
- `admission`, `nntp`, `outbound`, `storage` and `management` take the operations they need as an interface. The types in it belong to neither database.
- Callers of pending controls, group creations and applied checkgroups keep `*metadata.Store`.
- No operation needs both in one transaction. If one does, the ticket stops and reports it.
- The daemon tests read article metadata through one helper, so that T-07 changes one place.

**Evidence.** `make check` passes without changes to what any test checks. `make load` stays within 5 % of the starting commit.

## T-07 · The daemon uses the new store

**Stories** US-02, US-05. **Prerequisites** T-05, T-06.

**Outcome.** gonn keeps its article metadata in `storage/articles.pebble`.

**Acceptance criteria.**
- The sync round syncs the buffers, the article store, `metadata.sqlite`, and the queues, in this order. Stores without changes are skipped.
- The article tables in `metadata.sqlite` are no longer read or written. T-12 removes them.
- A failure of either store counts as the metadata store's failure does today, until T-09 refines it.
- The fault hooks work for the store `articles`: hold or fail its sync, and fail its writes.
- The test helper reads a copy of the store while a daemon runs, because only one process may open it.
- The recovery tests copy and restore the new store.

**Evidence.** All daemon tests pass. The three tests that expect an ID to be forgotten at once follow the weekly rule, and the report lists every test that changed and why. `make test-race` passes. The Mac numbers of T-02 are repeated: at least four times the baseline with 10 million entries.

## T-08 · Measurement on Linux

**Stories** US-01. **Prerequisites** T-02, T-07.

**Outcome.** The operator knows what the change brings on the hardware gonn is meant for.

**Acceptance criteria.**
- The loads of T-02, on the starting commit and on the integration branch, on the NVMe and the SATA volume of the test server, at least three alternating runs each.
- Bytes written per article, from the kernel's counters for the process.
- The report compares the result with the limit in US-01, twice as fast with 10 million entries on either volume. Work goes on in any case, and the final summary of the epic presents the result.

**Evidence.** `reports/T-08.md` with the numbers, machine, filesystem and revisions. No test code.

**SATA volume:** the operator has mounted one on `server.local` at `/export/gonn` (XFS, 100 GB). The NVMe is the root volume.

## T-09 · Full and failing disks

**Stories** US-06, US-07. **Prerequisites** T-08.

**Outcome.** The admission state follows the article store, and a full disk needs no restart.

**Acceptance criteria.**
- `disk_full` starts when the store's filesystem has less than 10 MB free or a write is held. It defers offers and posts without trying a commit. It ends within one sync round after space returns. `GONN_MIN_FREE=0` does not turn it off.
- A filing caught by a held write gets no reply until it is stored.
- `failed` names the store, `articles` or `metadata`, with its error. Filing, expiry, posts and the sync round return the error, and none of them hangs.
- gonn stops within its usual time in every state, also while writes are held.
- Each state is logged once when it starts and once when it ends.
- `metrics.md` and `environment.md` describe the states.

**Evidence.** Daemon tests with fault hooks: full and back again without a restart, a stop while writes are held with nothing acknowledged lost afterwards, and each kind of failure. A test fills a real small volume when one is named. Its results for macOS and Linux are in the report.

## T-10 · Check and refuse damage

**Stories** US-08. **Prerequisites** T-08.

**Outcome.** gonn finds damage in the article store before readers do.

**Acceptance criteria.**
- `gonn storage check` and the check at the start read every block of the article store and verify its checksum, next to the check of `metadata.sqlite`. The output names each store and the time it took.
- A damaged store stops the start, and its files stay unchanged. If the check is off and damage is found later, the state becomes `failed`.
- A store that is in use gives a message that says so.
- The report gives the time of the check with 10 million entries. If it is over 10 seconds, it proposes what to do.

**Evidence.** Daemon tests damage a table file, the log and the manifest, with the check on and off. Further tests cover a store in use and a site without a store.

## T-11 · Statistics

**Stories** US-09. **Prerequisites** T-08.

**Outcome.** The operator sees the size of the article store and what it writes.

**Acceptance criteria.**
- `gonn_database_sync_duration_seconds{database="articles"}`, with its lines in `gonn stats`.
- New series for the size on disk, the bytes written by the log, by flushes and by compactions, and the compactions waiting. `gonn stats` shows them too.
- The filing series keep their names and meaning.
- Reading the statistics does not slow down filing.
- `metrics.md` documents every series and line, and shows how to compute the bytes written per article.

**Evidence.** Package tests for the output, and a daemon test that files articles and sees the numbers rise.

## T-12 · Remove the old tables

**Stories** US-02, US-08. **Prerequisites** T-09, T-10, T-11.

**Outcome.** No trace of the article tables is left in the SQLite store.

**Acceptance criteria.**
- The article tables, their code, their migrations and their tests are gone, and so is the comparison with the old store. What is worth keeping from the comparison test checks the new store's own rules.
- `metadata.sqlite` has a new schema version. An older file stops the start with a message that says what to delete. Nothing is deleted.
- `concurrency.metadata-readers` and `GONN_METADATA_READERS` are gone. A site that still sets them gets the usual message for an unknown setting.
- The reference documents no longer mention either.
- Optional, not urgent (operator, 2026-12-16): a setting for the cache of the article store. The default stays as it is, and `configuration.md` describes it. If it does not fit in easily, it is left for later and the report says so.

**Evidence.** A daemon test with a site of the starting commit: the start is refused, the files are unchanged, and after following the message gonn starts. `make check`, and `make test` at most 10 seconds slower than at the starting commit.

## T-13 · Handbook and final numbers

**Stories** US-10, US-01. **Prerequisites** T-12.

**Outcome.** The handbook describes gonn as it is now, with measured numbers.

**Acceptance criteria.**
- Everything listed in US-10, in chapters 1, 2, 5, 6, 12, 13, 14, 16 and 17, the glossary and the reference.
- The final numbers on the Mac and on Linux, measured on the merged result.
- A note in the durability ADR that this epic amends it.
- A section for developers on updating Pebble: which tests must run, and why the log format is fixed.
- The durability tests that need a real volume or a real power loss are listed for the operator.

**Evidence.** No tests. Every statement is checked against the code, and every command in the changed chapters is run.

## Decisions during the work

- **T-01, for T-05: the eight days count from arrival.** History is kept by week of arrival (ADR 0001), so US-04's window and its eight days start there. An article that is 29 days old when it arrives, with a window of 30 days, can be known until 67 days after its date.
- **T-01, for T-05: an ID past the window may go together with its body.** SQLite keeps such an entry until the next expiry. Admission refuses the article by its date anyway, so the comparison test may allow this second difference, but only once both the date and the arrival are older than the window.

- **T-03: `klauspost/compress` is v1.20.2** instead of Pebble's v1.17.11, as the operator decided. The older version has GO-2026-6865 and makes govulncheck crash.
- **T-03, for T-09: a compaction that fills the disk keeps it full.** The layer holds the write, so the compaction's partial output stays, also over a restart, because opening needs space too. Pebble alone would give up and delete the output. T-09 either lets compactions fail for lack of space, or documents that the operator must free space outside the store.
- **T-03, for T-08 and T-09: lack of space that shows only at a sync** makes the store `failed`, not `full`. Test on XFS whether that happens.
- **T-07, for T-09: `TestFaultFillsTheArticleStore` fails now and then under load.** Another write can find the disk full before the article is filed, which is then deferred, rightly, and not held. T-09 makes the tests of this kind reliable.

## Notes

- **The prototype saves time, not review.** T-03, T-04 and T-05 can start from its code and its tests, but each is built test first and reviewed as new code. `prototypes/pebblemeta/daemon-wiring.patch` on the prototype branch shows every place the daemon had to change.
- **Critical review.** T-03 carries the promises that Pebble does not make. It gets a review of its own before it merges, by an agent that has not seen the implementation discussed.
- **Measuring.** The spike's numbers scattered widely, because another load test ran on the Mac at the same time. T-02, T-07 and T-13 need the machine to themselves.
