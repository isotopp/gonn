# Append queue: keep the peer queues in append-only files

Approved by the operator on 2026-12-17.

## Problem statement

Each peer's queue is an SQLite database, which is more machinery than a queue needs. It has a schema, a write batcher, a log with checkpoints, and a memory of delivered articles for the case that the disk is full, because SQLite needs space even to remove one. Filing also waits for a commit in the queue of every matching peer.

Operators and developers need queues that are simple to understand, and that stay simple when a disk fills or a machine crashes. **Simplification is the goal.** Speed is welcome but not a target: the result only must not be much slower.

The decision is to append each article to a file per peer, as INN does, and to let the existing delivery goroutines work through it: [ADR 0001](adr/0001-peer-queues-in-append-only-files.md). It has the measurements. Terms are in the [glossary](../../../docs/reference/glossary.md).

**This epic starts after `data-out-of-etc` has been merged to `main` and released as `v0.2.0`.** That epic (branch `epic/data-out-of-etc`, approved on 2026-12-17) moves the queues to `queues/<peer>.sqlite` in the storage directory, and sets rules for queues without a peer. Here only the form of the queue changes, not its place or those rules. "The starting commit" below is the one after that merge.

## Out of scope

- **An upgrade path.** No site has queues to keep. gonn ignores an SQLite queue without a word, and the documents do not mention it.
- **The place of the queues.** `data-out-of-etc` settles it.
- **The crash gap between filing and queuing.** It stays, as it is in INN.
- **Faster delivery.** Reading the body only after the peer has asked for it, and other work on the sending side, are a later step.
- **INN's tools and file format.** gonn's files are similar, but `innxmit` and `nntpsend` cannot use them.
- **The JSON interfaces, the metrics and the output of `gonn stats`.** Their names and meanings do not change, except where US-05 says so.

## US-01 · Relaying does not become much slower

As a site operator, I do not pay for the simpler queue with my feed.

- With one downstream peer, gonn accepts at least 80 % as many articles per second as at the epic's starting commit, and the last article reaches the peer after at most 1.25 times the time.
- Without a peer, filing is no slower than at the starting commit, within the range of the runs.

**Completion evidence.** Medians and ranges of alternating runs against the starting commit on a Linux server, as production runs on Linux (operator, 2026-12-17), recorded in the epic directory with the machine and revision. The end of a relay run is when the downstream has every article, not when the queue looks empty.

## US-02 · Every queued article is offered, fresh news first

As a downstream operator, I get new articles at once, also while I catch up after an outage.

- Every article queued for a peer is offered until the peer accepts or refuses it, it is older than the queue window, or it is no longer available.
- Newly queued articles go out before a backlog. Of the backlog, the newest segment goes first. Within a segment, articles go out in order of arrival.
- An article is on one connection at a time, and one the peer has answered is not offered again while gonn runs.
- An article the peer defers is offered again after two seconds or later. It does not hold up others, unless 10,000 wait for a retry.
- A withdrawn article is never sent, although its body may still be in the buffer.
- One peer's outage or failure does not affect the others.

**Completion evidence.** Tests against a fake peer: a backlog of several segments with new articles arriving meanwhile, over one and four connections, with streaming and with `IHAVE`; deferrals; a withdrawal after queuing; an overwritten body. The existing delivery tests pass. Those that check strict newest-first order are changed to the new order and nothing weaker.

## US-03 · Queues survive crashes

As a site operator, I do not have to repair a queue after a crash.

- After `kill -9`, every article that was queued is still queued. At most, articles answered since the last sync round are offered again.
- After a normal stop and start, no answered article is offered again.
- After a power loss, the queue opens by itself and has lost at most what was queued since the last sync round.
- A torn last line is cut off. A line that cannot be read is skipped, and each affected file is logged once. Damaged progress only causes repeated offers.

**Completion evidence.** Package tests that cut a segment at every byte of its last lines, overwrite its end with zeros, and damage or remove the progress file. The daemon's crash tests and the Linux power-loss trace cover the new files.

## US-04 · A full or failing disk is handled predictably

As a site operator, I can tell what a disk problem does to a queue, and I can always empty one.

- With no space left, delivery goes on, and settling, expiry and `gonn peer purge` still work and free space.
- An article that cannot be queued counts as `not queued`, as today. Queuing resumes by itself when there is space, and no partial line stays behind.
- A failed sync or an I/O error stops queuing for that peer until a restart and shows as `failed: queue:<peer>`, as today. Other peers and filing go on.
- The free-space check covers the filesystem that holds the queues.

**Completion evidence.** Fault-injection tests for a short write, no space, an I/O error and a failed sync, at the package and through the daemon.

## US-05 · Operators manage queues as before

As a site operator, I keep the commands and numbers I know.

- `peer status`, `peer pause`, `peer resume`, `peer purge`, `peer remove` and `storage expire` work as before, also while articles are in transfer.
- The number of waiting articles is right after a restart and a purge. Two differences are allowed and documented: entries past the queue window may count for up to an hour longer, and entries whose article is gone count until gonn reaches or expires them.
- Expiry deletes segments that are older than the queue window or whose articles are all gone. An expired article in a segment that stays is skipped.
- A peer that is removed and added again starts with an empty queue.
- Opening a queue with one million waiting articles takes less than two seconds on the Mac.

**Completion evidence.** The existing daemon tests for these commands, tests of both differences, and a benchmark for opening.

## US-06 · The layout and its rules stay

As a site operator, I find the queues where `data-out-of-etc` puts them.

- A peer's queue is the directory `queues/<peer>/` in the storage directory, mode `0700`, with files of mode `0600`. It is made when the first article is queued.
- The rules of `data-out-of-etc` hold for the new form. A queue without a peer is kept, with one warning at the start, and is used again if the peer comes back. A new peer always starts with an empty queue. If `peer remove` cannot delete a queue, it names what is left.

**Completion evidence.** The tests of `data-out-of-etc` for these rules, adapted to the new form and not weakened. `make image-test` passes.

## US-07 · The documents match

As a site operator, I find the new queues in the handbook.

- The handbook, the reference and the handouts describe the files, their order of delivery, backup, recovery, full disks and the two differences of US-05. Nothing in `docs/` mentions an SQLite queue, its files, or how to handle an old one. Finished epics and ADRs keep their text.
- The performance chapter has the new measurements, and no longer calls the queue the limit if it is not.
- `developer/future-work.md` lists reading the body only after the peer has asked for it.
- The durability ADR has an amendment for the queues.

**Completion evidence.** A search for the old names, and a review of the changed chapters against the running daemon.

## Decisions

By the operator, 2026-12-17:

- **The implementation waits for `v0.2.0`.** The tickets are written before that and are provisional: they are checked against the merged code before work starts.
- **There is no installed base,** so old SQLite queues need no upgrade path, no warning and no documentation.
- **The gap between filing and queuing is acceptable.**
- **The epic is worth it for the simplification alone.** Speed is not a goal, as long as gonn does not become much slower. The limits in US-01 are the planner's reading of that.

## Notes

- **The prototype was about 1.6 times as fast** as the SQLite queue, but it did no syncs, no recovery and no expiry.
- **The 4 MiB, one hour and 10,000 are first choices,** not measurements. 4 MiB is about 30,000 articles. They are constants, not settings.
- **`GONN_WRITE_BATCH` will apply only to filing.** It keeps its name and default.
- **Tests that open a running daemon's queue** need a way to read it without changing it. The new package must offer one, because opening a queue normally cuts off a torn line.
- **A release is not part of this epic.**
- **Documentation starts from the text of `data-out-of-etc`,** whose T-04 rewrites chapters 13 and 18.
