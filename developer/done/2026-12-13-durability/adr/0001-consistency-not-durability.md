# ADR 0001: Write the stores out together, not each article at once

Status: accepted (2026-12-13), amended (2026-12-17)

**Amendment.** [ADR 0001 of the article-store epic](done/../../../2026-12-16-article-store/adr/0001-article-metadata-in-pebble.md) moved history, article numbers, ownership and storage references from `metadata.sqlite` to a store of their own, `articles.pebble`. The decisions here stand: one sync round for all stores, recovery instead of prevention, and a sync before each `240`. The text below is as it was decided. These sentences have changed:

| Where | It says | Now |
|---|---|---|
| Context | "its history, group numbers and overview are in `metadata.sqlite`" | History and group numbers are in `articles.pebble`. `metadata.sqlite` keeps the pending control messages, the applied checkgroups and the creation times of groups |
| Decision 2 | "every cycbuff written since the last round, then `metadata.sqlite`, then every peer queue that changed" | Every cycbuff written since the last round, then `articles.pebble`, then `metadata.sqlite`, then every peer queue that changed |
| Decision 3 | "Article numbers that a rolled-back metadata database hands out again are accepted" | The same, for a rolled-back article store |
| Decision 5 | "So the round also runs the checkpoints, and commits never checkpoint" | This holds for `metadata.sqlite` and the queues. The article store has no checkpoints. It syncs its log with `F_FULLFSYNC` on macOS, as the cycbuffs do |
| Consequences | "throughput does not wait for syncs" | Replies still do not wait for a round. But Pebble has one writer for its log, which also syncs, so new articles wait while the log is synced, about once a second |
| Consequences | "A full disk loses nothing, because the failed commit rolls back, so it defers articles until space returns" | A full disk loses nothing, because a write to the article store that finds no space waits until there is some. Other articles are deferred meanwhile. Less than 10 MB free counts as full |

**Amendment for the queues.** [ADR 0001 of the append-queue epic](done/../../../2026-12-17-append-queue/adr/0001-peer-queues-in-append-only-files.md) replaced each peer's SQLite queue by a directory of text files that only grow. The decisions here still stand. These sentences have changed, also in the table above:

| Where | It says | Now |
|---|---|---|
| Context | "a delivery entry for each matching downstream is in that peer's `outbound.sqlite`" | It is a line in a segment in `queues/<peer>/` in the storage directory |
| Decision 2 | "then every peer queue that changed" | The round syncs the changed segments of each queue, and the directories in which files were made or deleted. It also saves which entries are settled, and does not sync that |
| Decision 3 | "It relies on a recovery for each kind of disagreement" | Three more kinds: a torn last line is cut off, a line that cannot be read is skipped, and after lost progress the segment is offered again |
| Decision 5 | "The databases use SQLite's `fullfsync`", and above "This holds for `metadata.sqlite` and the queues" | This holds for `metadata.sqlite`. The queues have no checkpoints, and use `F_FULLFSYNC` on macOS, as the cycbuffs do |
| Explainer | "a process crash loses nothing that gonn acknowledged" | Still so. But gonn offers a peer again what it answered since the last round, and the peer refuses it |
| Consequences | "A full disk loses nothing" | An article that a queue has no space for stays accepted, but that peer does not get it from gonn. It counts as not queued |

## Context

An accepted article lives in three places. Its body is in a cycbuff, its history, group numbers and overview are in `metadata.sqlite`, and a delivery entry for each matching downstream is in that peer's `outbound.sqlite`. gonn sends `235` or `239` after writing all three, but it syncs none of them on that path:

- A cycbuff is synced by its own background flusher, every `GONN_SYNC_INTERVAL` (1 s) or after `GONN_SYNC_BYTES` (64 MiB).
- Both databases run in WAL mode with `synchronous=NORMAL`. A commit reaches the disk only when SQLite next checkpoints, so there is no time bound on what they can lose.

The improvement plan proposed a group-commit mode, `GONN_SYNC_MODE=group`, in which the success reply would wait until a shared sync covered the article.

## Explainer: what a crash can and cannot lose

Writing a file and getting it onto the disk are separate steps. `write()` (and a SQLite commit, which is a `write()` to the WAL file) puts the data into the kernel's page cache and returns. The kernel writes it to the drive later. `fdatasync` forces it out and waits until the drive reports it stored.

- **A process crash** (`kill -9`, the OOM killer, a Go panic) ends gonn, not the kernel. Everything gonn wrote is still in the page cache, and the kernel writes it out as usual. So a process crash loses nothing that gonn acknowledged, synced or not. After a restart the cycbuff skips its reserved stretch, but the articles are intact.
- **An OS crash or a power loss** takes the page cache with it. Whatever was not yet synced can be gone. Each file loses its own unsynced tail: the cycbuff may keep a body whose history row is lost, or the other way round.

So the question is not *whether* to sync but *what a reply promises*. There are two possible promises:

1. **Durability.** "When you see `239`, the article survives a power loss." That needs a sync before every reply. Group commit makes it affordable, because one sync covers every article that arrived meanwhile. But each reply still waits for a sync, which takes milliseconds on Linux and tens of milliseconds on macOS. It also needs all three stores synced, because a body without history is as lost as no body.
2. **Consistency.** "After a power loss, the three stores may have lost the last moments, but they are written out together, and gonn recovers from whatever disagreement remains." That needs syncs to happen together and in a fixed order, and a known recovery for each kind of disagreement. Replies never wait.

Usenet is a bulk, redundant medium. Every article gonn relays exists at other sites, and every peer has more than one feed. A site that loses a second of articles in a power cut, and so neither keeps them nor passes them on, harms nobody: readers and downstreams get the articles elsewhere. INN makes the same trade. The only articles that exist nowhere else are local reader posts, and they are rare.

## Decision

1. **No sync mode.** gonn does not add `GONN_SYNC_MODE` or group commit. A `235`/`239` means "accepted, and written out within one sync interval". gonn optimizes for throughput.
2. **One sync round for all stores.** A single site-wide flusher replaces the per-cycbuff flushers. Every `GONN_SYNC_INTERVAL`, or early when a cycbuff has taken `GONN_SYNC_BYTES` since its last sync, it syncs in this order: every cycbuff written since the last round, then `metadata.sqlite`, then every peer queue that changed. A store with no writes since the last round is skipped, so an idle site syncs nothing. The target is about one round per second.
3. **Disagreement is recovered, not prevented.** After a power loss, the stores agree up to the last round and can disagree only about the writes since. gonn does not order writes inside a round, beyond the order of the round itself. It relies on a recovery for each kind of disagreement, documented and tested: a history row whose body is missing fails the checksum check and becomes unavailable, a queue entry whose article is gone is settled without an offer, and an orphan body is overwritten by the ring. A lost delivery entry is accepted, because peers have redundant feeds. Article numbers that a rolled-back metadata database hands out again are accepted and documented.
4. **Reader posts are always synced.** A `POST`, including a cancel or supersede, starts an immediate round, and gonn sends `240` only when the round has finished. Concurrent posts share a round.
5. **The same guarantee on macOS.** On Linux, `fdatasync` and SQLite's `fsync` both flush the drive's write cache. On macOS, plain `fsync` does not, so the cycbuffs already use `F_FULLFSYNC`. The databases use SQLite's `fullfsync` and `checkpoint_fullfsync` there too, so the three stores keep the same order on both platforms. At one round per second this costs a few milliseconds a second. `F_BARRIERFSYNC` would be cheaper, but it promises only ordering, and Apple does not document clearly how far that ordering reaches across files and devices. Full sync has a plain meaning, and the cost is too small to argue over. That holds only if SQLite's checkpoints run in the round: left to its automatic checkpoint, the full sync lands on the writer that commits, and T-03 measured a 13 % (`load`) and 27 % (`relay-load`) throughput loss on macOS. So the round also runs the checkpoints, and commits never checkpoint (amended 2026-12-13 during T-03).

## Consequences

- The `235`/`239` path does not change, and throughput does not wait for syncs. The extra database syncs once a second are the only cost on the feed path. The epic measures it.
- The databases get a time bound on what they lose, one interval, the same as the cycbuffs. Today they have none.
- The docs stop saying that a process crash can lose articles. They describe the consistency model: what a power loss costs, which disagreements remain, and how each is recovered.
- Reader posts become durable on `240` in every case. They pay one sync of latency, which the epic measures.
- Disk failures follow from the same model. A full disk loses nothing, because the failed commit rolls back, so it defers articles until space returns. A failed sync, a read-only filesystem or an I/O error may have lost data that gonn believes written, so gonn refuses new writes until a restart. The user stories give the details.
- If a site ever needs acknowledgements that survive a power cut, group commit can still be added on top of the shared round, since a reply could wait for the next round. Nothing in this design rules it out.
