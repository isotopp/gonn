# Durability: write the stores out together

## Problem statement

An accepted article lives in three stores: its body in a cycbuff, its history, numbers and overview in `metadata.sqlite`, and a delivery entry per matching downstream in that peer's `outbound.sqlite`. gonn syncs them independently. Each cycbuff has its own flusher (every `GONN_SYNC_INTERVAL` or `GONN_SYNC_BYTES`). The two databases sync only when SQLite checkpoints, so after a power loss they can lose an unbounded tail, and the stores can disagree in ways nobody has listed or tested. Reader posts, the only articles that exist nowhere else, are no safer than transit articles. The docs say that any crash, `kill -9` included, can lose acknowledged articles, which is not true. And gonn has no answer to a full disk or a failing one beyond deferring each article as its commit fails.

Operators need gonn to stay fast while keeping its stores consistent. That means writing the stores out together about once a second, recovering from whatever disagreement a power loss leaves, syncing reader posts before confirming them, and handling full and failing disks predictably and visibly. They do not need acknowledged transit articles to survive a power loss: Usenet is redundant, and peers have other feeds. [Design decision](adr/0001-consistency-not-durability.md) · [Glossary](../2026-11-29-gonn/GLOSSARY.md)

## Out of scope

- Guaranteeing that an acknowledged transit article survives a power loss. There is no `GONN_SYNC_MODE` and no group commit (ADR 0001).
- Fixing article numbers that a rolled-back metadata database hands out again. They are documented, not prevented.
- Recovering lost delivery entries. A downstream that misses an article gets it from another feed.
- Handling space accounting on copy-on-write filesystems (ZFS, Btrfs) beyond documenting it.
- `site.yaml` keys and command-line flags for the new and changed settings. The operator-interface epic adds them for every runtime setting at once. This epic uses environment variables.
- More than one outbound connection per peer, and the `TAKETHIS` deferral that closes a session.

## US-01 · One sync round writes the stores out together

As a site operator, I know that the cycbuffs, the metadata database and the peer queues are written to disk together, about once a second, so a power loss leaves them agreeing up to the last round.

- One site-wide flusher replaces the per-cycbuff flushers. Each round syncs, in this order: every cycbuff written to since the last round, then `metadata.sqlite`, then every peer queue that changed since the last round.
- A round starts every `GONN_SYNC_INTERVAL` (still settable, default `1s`). A round also starts early when one cycbuff has taken `GONN_SYNC_BYTES` (still settable, default `64MiB`) since its last sync. An early round syncs everything, not only that buffer.
- A store with no writes since the last round is skipped. An idle site starts rounds but syncs no files.
- The success replies (`235`, `239`) do not wait for a round.
- A clean shutdown finishes with a full round, as today.
- On macOS the databases use SQLite's `fullfsync` and `checkpoint_fullfsync`, matching the cycbuffs' `F_FULLFSYNC`. Linux keeps `fdatasync` for the cycbuffs and SQLite's default.
- The databases keep WAL with `synchronous=NORMAL`. A database sync makes every commit before it durable without making each commit wait.

**Completion evidence.** Daemon tests: under a steady feed for several intervals, the number of rounds and of syncs per store follows the interval, not the article count, and every cycbuff sync in a round comes before the metadata sync, which comes before the queue syncs. An idle site syncs no file across several intervals. A buffer that passes `GONN_SYNC_BYTES` starts a round that also syncs the databases. A package test shows that a database sync covers commits made before it.

## US-02 · A reader post is on disk before gonn confirms it

As a reader, when gonn answers my post with `240`, my article survives even a power loss.

- Every reader `POST`, including a cancel or supersede sent through `POST`, starts a round at once. gonn sends `240` only after that round has finished. The post's body, its history and ownership, and its delivery entries are all covered.
- Posts that arrive while a round runs share the next round. A post never waits for the next tick of the interval.
- If the round fails, the post is not confirmed. It gets `441` with a temporary-failure message, and the rules of US-06 apply.

**Completion evidence.** Daemon tests: with the interval set long, a post is answered with `240` well before the interval ends, and a round with metadata and queue syncs happened between submission and reply. A test hook that holds a round back holds the `240` back too. Concurrent posts complete with fewer rounds than posts.

## US-03 · A process crash loses nothing acknowledged

As a site operator, I can rely on gonn surviving `kill -9`, the OOM killer or a panic without losing any article it has acknowledged. Only an OS crash or a power loss can cost me the last round.

- After `SIGKILL` and a restart, every article that was acknowledged with `235`, `239` or `240` is retrievable, its history entry and numbers are intact, and its delivery entries are queued.
- No code changes are expected. This story establishes the fact and makes the docs say it.

**Completion evidence.** A daemon test feeds articles, kills the daemon with `SIGKILL` in the middle of the feed with a long sync interval, so nothing has been synced, and restarts it. Every acknowledged article is retrievable and queued.

## US-04 · gonn recovers from any disagreement a power loss leaves

As a site operator, I know which disagreements between the stores a power loss can leave, and that gonn handles each one without a repair command.

- The handbook's crash recovery chapter lists each disagreement and what gonn does about it:

  | Disagreement | Handling |
  |---|---|
  | History row, body missing or damaged | The checksum check makes the article unavailable. Expiry clears the reference. |
  | Queue entry, article missing or unavailable | Delivery settles the entry without offering it. |
  | Body without a history row | Harmless. The ring overwrites it. A peer's later offer is accepted again. |
  | History row without its delivery entries | Accepted. The downstream gets the article from another feed. |
  | Metadata rolled back while a cycbuff kept later writes | Article numbers can be handed out again, and a newsreader that saw the old number may skip the new article. Accepted and documented. |
  | Metabuf state (current member, turn end, ring horizon) older than the cycbuffs | Handled as the metabuf ADR describes: a stale row hands off safely, and a lost horizon starts again at zero. |
  | Ownership row of a reader post lost | Cannot happen for a confirmed post (US-02). |

- Each "handled" claim is shown by a daemon test that builds the disagreement on a stopped site and starts gonn on it.
- If a test finds a disagreement that gonn does not handle as the table says, the fix is part of this epic.

**Completion evidence.** One daemon test per handled row. Each builds the state (for example by restoring a cycbuff, a database or a queue from an earlier copy of the same site), starts the daemon, and checks retrieval, delivery, expiry, and that no error repeats in the log. The rows on metabuf state check filing and retrieval in both directions of rollback.

## US-05 · A full disk defers articles, and gonn pauses before it is full

As a site operator, a filesystem that fills up, because of gonn or anything else, does not lose data or wedge gonn. gonn stops taking articles before space runs out and starts again by itself.

- **Free-space pause.** gonn checks the free space on each filesystem that holds `metadata.sqlite` or a peer queue, with every sync round. Below `GONN_MIN_FREE` (settable, default `1GiB`, same size syntax as `GONN_SYNC_BYTES`) on any of them, admission pauses: offers are deferred (`436` for `IHAVE`, `431` for `CHECK`) and reader posts get `441` with a temporary-failure message. Expiry, readers and outbound delivery keep working. Admission resumes on the first round that finds enough space everywhere.
- **Running out anyway.** A write or commit that fails with `ENOSPC` or `EDQUOT` is treated as temporary: the article is deferred and nothing is lost, because the failed transaction rolled back. A queue append that fails this way is logged and the article stays accepted.
- Each pause, and each run of temporary write failures, is logged once when it starts and once when it ends, not once per article.
- `gonn stats` shows the admission state and the reason, and a gauge reports it (US-07).

**Completion evidence.** Daemon tests with `GONN_MIN_FREE` set above the test filesystem's free space: offers are deferred, a post is refused with `441`, readers can still retrieve, and lowering the threshold through a restart resumes admission. A test hook makes filing fail with `ENOSPC`: articles are deferred, one warning is logged, and filing resumes when the hook is lifted. The free-space check uses a seam, so tests do not fill a real disk.

## US-06 · A failing disk stops writes and says so

As a site operator, when a sync fails, the filesystem turns read-only, or a write fails with an I/O error, gonn stops writing to what it can no longer trust, keeps serving readers, and tells me why.

- A failed sync of a cycbuff, or a write to it that fails with `EIO` or `EROFS`, marks that cycbuff failed, as a failed sync does today. A filing that would go to it is deferred.
- A failed sync of `metadata.sqlite`, or a write to it that fails with `EIO` or `EROFS`, stops admission until a restart: offers are deferred, posts get `441`, and expiry does not write. Readers keep reading what they can.
- A failed sync of a peer queue, or a write to it that fails with `EIO` or `EROFS`, stops queuing for that peer until a restart. The failure is logged, and admission is not affected.
- gonn stays up in every case. `gonn stats` shows which store failed, with the error, and a gauge reports it (US-07). Each failure is logged once, as an error.

**Completion evidence.** Daemon tests with test hooks that make the sync of each store fail in turn: the stated writes stop, readers and `gonn stats` keep working, the error is logged once, and a restart with the hook lifted resumes. A package test maps `ENOSPC`/`EDQUOT` to temporary and `EIO`/`EROFS` to permanent failures.

## US-07 · Sync and posting latency, and the admission state, are visible

As a site operator, I can see whether the one-second target holds, how long a synced post takes, and whether gonn is refusing writes.

- New histograms, in the form of the existing latency histograms:
  - `gonn_sync_round_duration_seconds`: one whole round.
  - `gonn_database_sync_duration_seconds{database="metadata"}` and `{database="queue",peer="…"}`.
  - `gonn_reader_post_duration_seconds`: from the end of a post's article to its reply.
- A counter `gonn_sync_rounds_total`, and a gauge `gonn_admission_state` with a `reason` label: `running`, `low_space`, `disk_full` or `failed`, one series at 1 at a time. (Settled in the final review, P4: the label is `state`, as T-08 specified, and all four series are exported with exactly one at 1; the reason is in the `admission:` line.)
- `gonn stats` gets p50 and p99 lines for each new histogram, the round count, and an `admission:` line giving the state, the reason and, when failed, the store and its error.
- The metrics reference documents every new series and line.

**Completion evidence.** Package tests for the rendering. The daemon tests of US-01, US-02, US-05 and US-06 also check the related series and lines.

## US-08 · The documentation states what gonn promises and what it costs

As a site operator, I can read what a crash, a power loss, a full disk and a failing disk cost, and what the sync round costs in throughput and post latency on reference hardware.

- Handbook chapters 6 (durability), 13 (crash recovery), 14 (performance) and 17 (troubleshooting), the environment reference and the metrics reference describe:
  - the difference between a process crash and an OS crash or power loss,
  - the sync round and what `GONN_SYNC_INTERVAL` and `GONN_SYNC_BYTES` now cover,
  - the recovery table of US-04,
  - `GONN_MIN_FREE`, the admission states, and what to do in each,
  - that on ZFS and Btrfs a cycbuff's preallocation reserves no space, with a recommendation to give the site's dataset a reservation or quota.
- The performance chapter states the measured cost: `make load` (`CONNS=1` and `4`) and `make relay-load`, alternated against the epic's starting commit over five rounds, with medians and ranges, and the p50/p99 post latency and round duration under load. The numbers are recorded in the epic directory with the machine and revision.

**Completion evidence.** A documentation ticket, without tests: every statement about behaviour is checked against the merged code and its tests, and the measurements are run on the integrated result. The examples in the docs are taken from real runs.

## Shared acceptance criteria and definition of done

- **Test first.** Code stories are built test-first with the project's TDD skill. Tests drive the public surface: daemon behaviour through the `tests/` helpers, or the exported APIs of `spool`, `metadata`, `queue` and `latency`. Fault injection goes through narrow test hooks or seams, not through filling or breaking real disks.
- **Checks.** `make check` on every ticket branch and after every merge. `make test-race` on tickets that change the flusher, the post path or admission state.
- **Throughput.** `make load` and `make relay-load` stay within 10 % of the starting commit (US-08 records the numbers).
- **Docs follow behaviour.** A story that changes what an operator sees updates the reference docs in the same ticket. US-08 does the handbook pass.
- **Glossary.** New terms (sync round, admission state) go into the shared [glossary](../2026-11-29-gonn/GLOSSARY.md).
- **Done** means: the acceptance criteria hold, the completion evidence exists and passes, the ticket is merged into the integration branch and the merged result passes the checks. The epic is done after the final code review, and after `demo.md` covers the sync round, a synced post, the free-space pause and a simulated failed sync.

## Notes

- **WAL sync technique.** A database sync must make all earlier commits durable without switching every commit to `synchronous=FULL`. Candidates are a passive checkpoint, which syncs the WAL before copying it, and an explicit `fsync` of the `-wal` file. Ticket planning settles which works through `modernc.org/sqlite` and how each interacts with concurrent writers.
- **TAKETHIS during a pause.** A deferred `TAKETHIS` closes the session (out of scope above). With the pause applied at `CHECK` (`431`), streaming peers rarely send `TAKETHIS` while paused. A peer that sends `TAKETHIS` without `CHECK` will see session closes while gonn is paused. This is acceptable for a rare state, and the protocol-conformance epic may revisit it.
- **Power-loss test.** The daemon tests cover ordering and recovery but cannot cut power. A manual hard reset of the Linux VM from the INN fixture under load is part of `demo.md`: afterwards every confirmed reader post is retrievable, and the site starts without a repair command.
