# Append queue: tickets

**Approved by the operator on 2026-12-17, provisionally.** Derived from the approved [user stories](user-stories.md) and [ADR 0001](adr/0001-peer-queues-in-append-only-files.md). They were written against `epic/data-out-of-etc` at `f563851`, where the queues are already in `queues/<peer>.sqlite`.

**Done on 2026-12-17.** The work began after the release of `v0.2.0`, and is out with [`v0.3.0`](reports/release.md). See the [code review](code-review.md) and the [demo](demo.md).

```mermaid
flowchart TB
  T01["T-01: Measure relaying without opening the queue"]
  T02["T-02: Segments: append, read, recover"]
  T03["T-03: Progress, retries and deletion"]
  T09["T-09: The queue hands out its entries"]
  T04["T-04: Delivery and the daemon use the new queue"]
  T05["T-05: Crashes and disk faults through the daemon"]
  T06["T-06: Remove the SQLite queue"]
  T07["T-07: Measure the result"]
  T08["T-08: Documents"]
  T02 --> T03
  T03 --> T04
  T09 --> T04
  T04 --> T05
  T04 --> T06
  T01 --> T07
  T05 --> T07
  T06 --> T07
  T07 --> T08

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T09 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Prerequisites | Merge commit |
|---|---|---|
| 🟢 [T-01: Measure relaying without opening the queue](#t-01) | none | `6f21252` |
| 🟢 [T-02: Segments: append, read, recover](#t-02) | none | `270f646` |
| 🟢 [T-03: Progress, retries and deletion](#t-03) | [T-02](#t-02) | `768dda4` |
| 🟢 [T-09: The queue hands out its entries](#t-09) | none | `b398c5a` |
| 🟢 [T-04: Delivery and the daemon use the new queue](#t-04) | [T-03](#t-03), [T-09](#t-09) | `8e6ad18` |
| 🟢 [T-05: Crashes and disk faults through the daemon](#t-05) | [T-04](#t-04) | `72667ef` |
| 🟢 [T-06: Remove the SQLite queue](#t-06) | [T-04](#t-04) | `ae826a7` |
| 🟢 [T-07: Measure the result](#t-07) | [T-01](#t-01), [T-05](#t-05), [T-06](#t-06) | `0f0f865` |
| 🟢 [T-08: Documents](#t-08) | [T-07](#t-07) | `a833cc6` |

## Before work starts

1. `data-out-of-etc` is merged to `main` and `v0.2.0` is released, or the operator has told us to start.
2. The coordinator reads what changed on `main` since `f563851` in `internal/outbound`, `internal/queue`, `cmd/gonn`, `tests/` and `docs/`, and corrects these tickets.
3. If scope, acceptance criteria or prerequisites change, the operator approves the whole plan again. If only names and places change, the commit message says so.
4. The integration branch `epic/append-queue` is made from `main`, and its starting commit is recorded here: `9f2969a`.

Checked on 2026-12-17 against `9f2969a`, the commit that closes `data-out-of-etc`. Only names and places had changed: the image test now looks for a peer's queue, which is added to T-04.

## Integration

- T-01, T-02 and T-09 can run in parallel, and T-03 beside T-09. So can T-05 and T-06. T-05 only adds tests and fixes what they find. If a fix touches `internal/queue` or its remains, T-06 merges first.
- T-07 runs on a quiet machine, with no other agents at work.
- The code review and `demo.md` come after T-08.

## Definition of done, for every ticket

- The acceptance criteria hold, with the evidence the ticket names.
- Go code is written test first, against the behavior under **Tests**. `make check` passes on the ticket's branch and on the merged result, and takes no longer than before. Tests use a clock that they control and do not sleep. Where a case would cost much time for little, the report names the gap instead.
- `/peers/api/v1/` and `/readers/api/v1/` do not change. `TestTheCodeKeepsTheRecord` passes.
- A report is committed as `reports/T-nn.md` and merged with the work.

<a id="t-01"></a>

## T-01: Measure relaying without opening the queue

**Story:** US-01. **Prerequisites:** none.

**Outcome.** The load tests can compare an SQLite queue with the new one, because they no longer open a queue file.

- `TestRelayLoad` ends when the downstream has every article, as its own counters say, and not when the origin's queue is empty. The last check, that each article is known there, stays.
- It reports articles accepted per second, the time until the downstream has all of them, and the CPU time of the sending daemon.

**Tests.** None of their own: these are load tests. A small run in the report.

**Evidence.** The baseline at the starting commit, on the Mac: medians and ranges of three runs of `empty` and `relay`, in the report. The figures for `relay` may differ from those in chapter 14, because the end of a run is defined differently.

<a id="t-02"></a>

## T-02: Segments: append, read, recover

**Story:** US-02, US-03, US-04. **Prerequisites:** none.

**Outcome.** A new package `internal/peerqueue` keeps one peer's queue in a directory of segments. Nothing uses it yet.

Its whole interface, with T-03, is about this. The ticket may improve it, and its report then says how:

```go
Open(dir, Options) (*Queue, error)          // makes nothing until the first Append
Read(dir) ([]Entry, error)                  // what is waiting; changes nothing, also beside a running gonn
(*Queue) Append(Entry) error                // written to the kernel when it returns
(*Queue) Take(now, cutoff, max) []Entry     // the next entries to offer; nobody else gets them
(*Queue) Settle([]Entry)                    // done, for whatever reason
(*Queue) Defer([]Entry, until)              // offer again at that time
(*Queue) Release([]Entry)                   // not offered; next in line again
(*Queue) Waiting(inTransfer) int
(*Queue) Purge(inTransfer) (int, error)
(*Queue) Expire(cutoff, gone) (int, error)
(*Queue) Changed() bool
(*Queue) Sync() error
(*Queue) Close() error
```

- A line holds arrival time, token and Message-ID. An entry also knows its segment and its place in it.
- An append is one `write()` under the queue's lock. A short or failed write is cut back to the last whole line. If that fails too, the segment is closed, and the next append starts a new one.
- A new segment starts at 4 MiB or after an hour. Both limits are constants that tests can set through `Options`.
- `Take` returns from the newest segment that has entries nobody has taken, in order of arrival. It reads the file and does not keep the backlog in memory.
- `Open` cuts a torn last line off the newest segment. It skips lines that it cannot read, and logs each affected file once.
- `Sync` syncs the segments written to since the last one, and the directory if it has a new file. Appends do not wait for it.
- Directories have mode `0700`, files `0600`.

**Tests.** Package tests through the interface:

- What was appended comes back, across segments and after opening again. The order is that of US-02, also when entries arrive while a backlog is being read.
- A segment cut at each byte of its last two lines, with zeros at its end, and with a damaged line in the middle: every whole line comes back, and new appends are readable.
- Short write, no space, an I/O error, and a failed cut: no partial line is ever returned, and earlier entries stay.
- An append finishes while a sync is held.
- `Read` beside an open queue, and on a torn line, changes no file.
- Appends from many goroutines while entries are taken, with the race detector.

**Evidence.** The tests, and a benchmark of `Append` next to the one of `internal/queue`.

<a id="t-03"></a>

## T-03: Progress, retries and deletion

**Story:** US-02, US-03, US-04, US-05. **Prerequisites:** T-02.

**Outcome.** The package does all that ADR 0001 decides.

- Each segment has a progress file: up to where everything is settled, and which later entries are. `Sync` and `Close` write it when it has changed, by replacing it. It has a checksum and is not synced.
- Without a valid progress file, all of the segment is offered again.
- Entries that are taken or deferred do not count as settled in it, so they are offered again after a restart.
- A segment is deleted as soon as all of it is settled. The current one is also closed for that when an hour is over, so an idle queue leaves no files behind.
- Retry times are in memory. With 10,000 entries deferred, `Take` returns nothing until the first is due.
- `Take` settles entries older than the cutoff instead of returning them.
- `Expire` deletes segments whose entries are all older than the cutoff or whose bodies are all gone, as the function `gone` says from the token. It deletes no segment that has entries in transfer.
- `Purge` removes everything but the entries in transfer. It deletes files before it writes progress, so it works on a full disk, and purged entries do not come back after a restart.
- `Waiting` is a counter. `Open` rebuilds it by reading the segments.
- If a progress file cannot be written because the disk is full, that is no failure. The next round tries again.

**Tests.** Package tests:

- A long random series of append, take, settle, defer, release, expire, purge, sync, close and open, compared with a simple model in memory: nothing is lost, nothing settled comes back after a close, and the counter is right. A second run stops without `Close`: what was settled after the last `Sync` may come back, and nothing else.
- Progress missing, cut short, damaged, and from a segment with the same name that no longer exists.
- Each way a segment can be deleted, and that one entry in transfer or deferred keeps it.
- The limit of 10,000, set low.
- Settling, expiry and purge while every write fails for lack of space.

**Evidence.** The tests, and a benchmark that opens a queue with one million entries: less than two seconds on the Mac.

<a id="t-09"></a>

## T-09: The queue hands out its entries

**Story:** US-02, US-05. **Prerequisites:** none.

**Outcome.** The SQLite queue keeps track of which entries are with a connection, and delivery no longer does. Nothing changes for operators or peers: files, order and numbers stay the same. T-04 then exchanges the queue without changing delivery much.

- `internal/queue` gets `Take`, `Settle`, `Defer` and `Release` with the meaning they have in T-02. `Take` gives an entry to one caller only, until it is settled, deferred or released. It still returns the newest first.
- `peerDelivery` uses them. Its map of claims goes, and so does the larger read that made up for claimed entries. The comment that explains claims moves to the queue and gets shorter.
- A connection gives back what it did not settle on every way out, as today.
- What `unwritten.go` remembers when the disk is full stays until T-04.
- T-02 and this ticket agree on the four calls. Whichever merges second follows the first.

**Tests.** The existing tests of `internal/outbound` pass without changed expectations. New tests of the queue: an entry is taken once, also by many goroutines; a released entry comes back and a settled one does not; a deferred one comes back at its time.

**Evidence.** The tests, also once with the race detector. T-06 deletes the added code in `internal/queue`; it should stay small.

<a id="t-04"></a>

## T-04: Delivery and the daemon use the new queue

**Story:** US-01, US-02, US-04, US-05, US-06. **Prerequisites:** T-03, T-09.

**Outcome.** gonn runs on `internal/peerqueue`. `internal/queue` is still there, but nothing outside its own tests uses it.

- **Queuing.** `outbound.Service.Enqueue` appends to each matching queue in turn. It needs the token of the article: `admission` passes it on from the filing.
- **Delivery.** It makes the same calls as after T-09, now on the new queue. `unwritten.go` goes.
- **Bodies.** An overwritten body is recognized by its token before the offer. The article store is asked once before a body is sent, so that a withdrawn article is not. With `IHAVE` this happens before the offer, as a `335` cannot be taken back.
- **Daemon.** The sync round, the free-space check, `peer status`, `purge`, `remove`, `storage expire`, the metrics and `gonn stats` work on the new queue under their present names. The sync of a queue that was discarded meanwhile is no failure. This closes the open point in T-01 of `data-out-of-etc`.
- **Start.** gonn opens the queues that exist when it starts, so counting a long backlog does not hold up the connection that files the first matching article.
- **Layout.** A queue is the directory `queues/<peer>/`. The warning for a queue without a peer, the discarding of a left queue, and the error of `peer remove` mean the directory. Nothing looks for SQLite queues, and the message for an old `metadata.sqlite` no longer lists queues.
- **Faults.** In a `gonnfaults` build, write and sync faults for `queue:<peer>` reach the new files.

**Tests.**

- The tests of `internal/outbound` and the daemon's tests pass. Tests that expect strict newest-first order expect the order of US-02. The helpers use `peerqueue.Read` instead of opening the database. The report lists every test whose expectation changed, and why.
- New, against the fake peer: new articles arrive during a backlog of several segments, over one and four connections, streaming and `IHAVE`; an article withdrawn after queuing is never sent; after a normal stop and start, no answered article is offered again.
- The tests of `unwritten.go` become tests that delivery goes on with a full disk and offers nothing twice.
- `tests/image_test.go` looks for the directory `queues/down`.
- A daemon test for two of the criteria of US-06: `TestQueueWithoutAPeer` and `TestPeerRemoveDiscardsWaitingWorkAndMovesThePeerAside` in the new form.

**Evidence.** The tests, also once with `make test-race`. One run of `make relay-load` before and after, as a first look.

<a id="t-05"></a>

## T-05: Crashes and disk faults through the daemon

**Story:** US-03, US-04. **Prerequisites:** T-04.

**Outcome.** The promises of US-03 and US-04 are shown on a running gonn, and what the tests find is fixed.

**Tests.**

- `kill -9` with a backlog and with deliveries going on: every queued article reaches the downstream after the restart, and repeated offers are refused.
- The recovery table (`tests/recovery_table_test.go`) has its cases for the new files: the queue is older than the article store, the article store is older than the queue, the last line is torn, the end of the file is zeros, progress is lost.
- Faults by the fault file: no space (counted as `not queued`, delivery and `peer purge` go on, queuing resumes by itself), and a failed sync (`failed: queue:<peer>`, other peers and filing go on).
- `tests/recovery_trace_linux_test.go` loses its part on the queue. It shows that opening a queue reads no more when the queue is longer, and that is given up on purpose: opening reads all segments to count them. The limit is now the benchmark of T-03. Its other parts stay.

**Evidence.** The tests on the Mac and on Linux. The report has the added test time.

<a id="t-06"></a>

## T-06: Remove the SQLite queue

**Story:** US-06, US-07. **Prerequisites:** T-04.

**Outcome.** No code for SQLite queues is left.

- `internal/queue` and its tests go. Before that, each of its tests is matched with one of `internal/peerqueue` or with the reason why it is not needed. The report has the list.
- `sqlbatch.InTransaction` goes, because only the queue used it. The Batcher stays for the article store. Its comments, and the name of the package if it no longer fits, follow.
- `GONN_WRITE_BATCH` applies to filing only, also in its comments.
- `walsync`, the checkpoint errors in the sync round and the SQL fault hooks stay for `metadata.sqlite`. Comments that name the queues are corrected.
- `tests/layering_test.go` knows the new package.

**Tests.** None new. The existing ones pass.

**Evidence.** `make check`, and a search for `internal/queue` and for SQLite next to queues in `cmd/`, `internal/` and `tests/` that finds nothing.

<a id="t-07"></a>

## T-07: Measure the result

**Story:** US-01, US-05. **Prerequisites:** T-01, T-05, T-06.

**Outcome.** gonn stays within the limits of US-01.

- `tests/load-compare.sh` with `empty` and `relay`, the starting commit against the epic, on a Linux server: medians and ranges of alternating runs. The operator dropped the runs on the Mac on 2026-12-17, as production runs on Linux.
- The length of a queue's sync before and after, from `gonn stats`.

**If a limit is missed,** the report shows where the time goes, with a profile, and proposes what to do. Further work is a change of plan and needs approval. There is no tuning within the limits: the simpler code wins.

**Evidence.** The report, with machine, revisions and all numbers.

<a id="t-08"></a>

## T-08: Documents

**Story:** US-07. **Prerequisites:** T-07.

**Outcome.** All criteria of US-07 hold. The text is based on what `data-out-of-etc` wrote.

- **Reference:** the queue in `peer-files.md` (files, lines, order, when an entry leaves), `site-directory.md`, `environment.md` (sync round, `GONN_WRITE_BATCH`), `site-yaml.md`, `metrics.md` (a queue's sync, a full disk, the two differences in the waiting count), and the glossary: _segment_.
- **Handbook:** chapters 1 and 8 (order), 6 (sync round, crashes, full disk), 12 (expiry), 13 (backup, recovery table), 14 (the new numbers, and the sentence that the queue is the limit), 17 (a failed or unreadable queue, a full disk), 18 if it names the files. The handouts for peers that promise "newest first".
- **Nothing in `docs/`** mentions SQLite queues, old queue files or a way to upgrade them.
- `future-work.md`: the body is read only after the peer has asked for it. Delivery is the next limit of a relaying site, with the numbers of T-07.
- An amendment in the durability ADR, as the article store has one.

**Verification.** The commands in the changed sections run as printed against a gonn with a backlog, and their output matches. `grep` for `queues/.*sqlite`, `outbound.sqlite` and "newest first" in `docs/` finds nothing that is no longer true. `make image-test` passes.

**Evidence.** The log of these runs in the report.

## Notes

- **Two differences from today show only under stress.** After a crash, a peer may be offered articles again that it answered in the last second. And at 10,000 deferred articles, delivery to that peer pauses for up to two seconds.
- **Appending to the queues one after the other** takes about 2 µs for each matching peer on the Mac, so about 20 µs for ten. That is simple and fast enough, so it is not measured on its own.
