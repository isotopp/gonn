# ADR 0001: Keep the peer queues in append-only files

Status: accepted (2026-12-17)

Follows [ADR 0001 of the article-store epic](../../2026-12-16-article-store/adr/0001-article-metadata-in-pebble.md), which left the queues in SQLite, and keeps the sync round of [ADR 0001 of the durability epic](../../../done/2026-12-13-durability/adr/0001-consistency-not-durability.md).

## Context

Each peer's queue is a SQLite database with one row per article. The epic `data-out-of-etc` moves it from `peers/<peer>/outbound.sqlite` to `queues/<peer>.sqlite`, which changes its place but not its cost. Filing an article waits until every matching peer's queue has committed. INN does the same job with a text file: it appends a line with the storage token and the Message-ID, and a separate program works through the file.

The reason for this decision is simplicity: a queue needs appending, reading in order and forgetting, and no database. The measurements show that this does not cost speed.

Measured on 2026-12-17 on an M5 Max at `0c17a53`:

| Queue alone, per article | SQLite | One `write()` per call |
|---|---|---|
| One at a time | about 108 µs | 1.9 µs |
| In batches of 256 | about 10 µs | 0.16 µs |

The file figures leave out handing work between goroutines.

A rough prototype appended a line per article and kept the pending entries in memory. Three alternating runs of `make relay-load ARTICLES=200000 CONNS=4 RANDOM_IDS=1 GROUPS=500`:

| | SQLite | Prototype |
|---|---|---|
| Articles accepted per second while relaying | 21,701–24,492 | 36,150–39,483 |
| CPU time of the sending daemon | 38.5–41.7 s | 35.5–38.6 s |

- In a CPU profile the queue took about 14 % of the sending daemon's time. Most of the gain therefore comes from not waiting for commits.
- In one run the prototype had 25,142 of 200,000 articles still to deliver when the feed ended. Given five seconds more, all had arrived. Delivery is the next limit.
- The prototype had no sync, no recovery after a restart and no expiry, so it shows what is possible, not what to expect.

## Decision

1. **A queue is a directory of segments.** Each peer has `queues/<peer>/` in the storage directory, next to where `v0.2.0` keeps `queues/<peer>.sqlite`. A segment is a text file that only grows. gonn starts a new one when the current one reaches 4 MiB or is an hour old.
2. **One line per article:** arrival time, token, Message-ID. `less` and `wc -l` can read it.
3. **An append is one `write()` by the goroutine that files the article,** under the queue's lock. There is no batching and no buffer in gonn, so a process crash keeps everything that was queued. If a write fails part way, the file is cut back to its last whole line.
4. **The existing delivery goroutines read the segments.** gonn runs no other program and needs no flush command. Claims, several connections, `CHECK`/`TAKETHIS` and `IHAVE` stay as they are.
5. **Order: the current segment first, then the older ones from newest to oldest.** Within a segment, articles go out in the order they arrived. This replaces "newest first". Articles that wait for a retry come after all these, the one that has waited longest first, and what a broken session left without an answer comes one at a time. Otherwise an article that breaks each session would always go first and hold up the rest (code review, finding 1).
6. **Progress is kept per segment:** up to where everything is settled, and which later entries are settled too. The sync round saves it when it has changed. It has a checksum and is not synced to disk: if it is lost or damaged, the segment is offered again and the peer refuses what it has.
7. **A segment is deleted** when all of it is settled, when all of it is older than the queue window, or when all its articles are gone.
8. **Deferred articles stay where they are.** Their retry time is in memory. At most 10,000 of a peer's entries may be deferred, whether they are due or not. Then only the due ones are offered, until some are settled: as retries come after the backlog, a peer that defers everything would otherwise bring all of it into memory. Appending them again, as `innxmit` does, would need space on a full disk.
9. **The token is a shortcut, not a permission.** It tells from memory whether a body has been overwritten, before gonn offers the article. Before gonn sends a body it still asks the article store, because the body of a withdrawn article stays in its buffer.
10. **The sync round syncs the current segment,** and one that was closed since the last round, in the place the queue databases have now.
11. **No migration.** gonn ignores an SQLite queue. No site has one to keep.

## Consequences

- Filing no longer waits for a database commit for each peer.
- Expiry and purge delete files. They work on a full disk, and so does settling, so the memory of entries that could not be removed (`unwritten.go`) goes.
- Crash recovery of the queue is ours. It has three cases: a torn last line, a line that cannot be read, and lost progress.
- A crash can offer a peer articles it already has. It answers `438` or `435`.
- The space of settled articles comes back by the segment. One article that stays deferred holds its segment, at most 4 MiB, until the window ends.
- The number of waiting articles is a counter, rebuilt by reading the segments when the queue opens. Entries whose article is gone count until they are reached or expired.
- The queue no longer prevents duplicate entries. gonn files a Message-ID once, so it queues it once.
- The gap between filing an article and queuing it remains: a crash there means the peer does not get the article from gonn. The operator accepted this on 2026-12-17.
- SQLite stays in gonn for `metadata.sqlite` and the web readers.

## Alternatives

- **Keep SQLite, but do not wait for the commit.** Not measured. Filing would be faster, but a process crash could lose queued articles, and the CPU cost and the full-disk handling would stay.
- **Queue in the article store,** in the commit that files the article. This closes the gap. But all peers' backlogs would share the main store and its failures, and each delivered article leaves a deletion to compact. Not measured.
- **innfeed's way:** keep the queue in memory and write files only when a peer falls behind. It writes least, but a process crash loses what is in memory.
- **One file for all peers,** with a position for each. The cost would not grow with the number of peers, but one peer that is down would hold the file for all, and purge and expiry per peer would be harder. Worth another look if a site has very many peers.
