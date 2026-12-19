# ADR 0001: Keep article metadata in Pebble

Status: accepted (2026-12-16)

Amends [Write the stores out together](../../../done/2026-12-13-durability/adr/0001-consistency-not-durability.md): the metadata becomes two databases, and the reaction to a full disk changes.

## Context

`metadata.sqlite` limits how fast gonn files articles. On the Linux test server, one writer is busy all the time, and gonn writes 2 to 3 KB of database log for an article of 2 KB, plus the checkpoint that copies it into the database.

The cause is the shape of the data. A Message-ID is random, so each new history entry lands on a random page of the index. SQLite logs whole pages of 4 KiB, so an entry of some 60 bytes costs a page in the log and the same page again in the database. The larger the history, the fewer entries share a page and the more pages must be read first. So gonn gets slower as its history grows.

Pebble is the storage engine of CockroachDB, a log-structured merge tree in pure Go. It logs only the changed entry, sorts entries in memory, writes them out in sorted files and merges those files later. Random keys cost it no more than sequential ones.

## What the spike found

A prototype on the branch `prototype/pebble-metadata` was measured on an Apple M5 Max. **Linux has not been measured yet.**

### Throughput

The whole daemon, 4 feeding connections over TLS, articles of 2 KB, random Message-IDs, disk syncs on. The ranges are from three runs each, on a machine that was also doing other work.

| Load | SQLite, articles/s | Pebble, articles/s |
|---|---:|---:|
| Empty history, 500 groups | 13,300–18,400 | 54,400–65,600 |
| 10 million history entries, 500 groups | 8,000–10,800 | 40,700–71,000 |
| Relay to a second gonn, empty history | 7,900–10,800 | 11,000–16,300 |
| Articles of 64 KB | 5,400–6,800 | 6,100–8,200 |

Relaying gains less, because the peer queues stay in SQLite. Large articles gain little, because their cost is in the bodies.

The store alone, 10 million history entries, 144 concurrent filings and three repeat offers for each article:

| | SQLite | SQLite, tuned | Pebble |
|---|---:|---:|---:|
| Articles/s | 6,100 | 7,000 | 73,500 |
| Written to disk per article | 63 KB | 59 KB | 1.3 KB |
| Size, with 2 million retained articles | 2.2 GB | 1.6 GB | 1.0 GB |
| Forget the oldest week of history | 23 s | | 1 ms |

"Tuned" drops the columns that nothing reads and uses a cache of 256 MB. It does not change the picture.

Most reads are faster too. An offer of an unknown Message-ID takes 13 µs instead of 73 µs, or 42 µs if history covers 52 weeks. The exception is an offer of an old, known ID: 11 µs instead of 4 µs. Nearly all repeat offers are for articles that have just arrived, and those take 2 µs.

### Full and broken disks

By itself, Pebble ends the process when it cannot write its log. It also confirms a commit before the log is written, so `kill -9` lost up to 0.3 % of the acknowledged articles in the test. Both would break what gonn promises today.

A file layer of about 250 lines between Pebble and the disk solves both. It holds a write that finds the disk full and tries again until there is space. With it:

- On a real volume that was filled completely, writes waited, readers carried on, and filing resumed within 0.1 s of space being freed.
- Nothing acknowledged was lost in 36 `kill -9` runs with about 870,000 articles.
- After an I/O error or a failed sync, filing stops, readers carry on, and a restart finds everything that was synced.
- The database was consistent after each of 300 simulated power losses.

### Correctness

The prototype gave the same answers as the SQLite store in 40 random histories of thousands of operations. gonn's own test suite passes on it, also with the race detector, except for six tests:

- Three expect an expired Message-ID to be forgotten at once. See decision 4.
- Two damage or alter the SQLite file to provoke an error. They need a counterpart for Pebble.
- One checks the package layering, which does not know the new packages.

Tests in five files had to be adapted, because they open or copy the database themselves. Pebble allows only one process, so those that look at a running daemon's data read a copy.

## Decision

1. **Article metadata moves to Pebble:** history, articles, group numbers and their high-water marks, post ownership, and the state of the metabufs. These change together, so they stay in one store and one commit.
2. **The rest stays in SQLite:** pending control messages, group creations, applied checkgroups, and the peer queues. The first three are small and change rarely, and the queues are not worth the change now. No transaction spans both databases.
3. **A Message-ID names exactly one article.** gonn relies on this. The ID therefore also determines the posting date, and since gonn refuses articles dated more than a day ahead, an article cannot have arrived more than a day before its date. Filing searches history only from that day on, and the result is exact.
4. **History is kept by week of arrival, and forgotten by the week.** A whole week goes in one operation. An ID is remembered up to eight days longer than `articles.history-window` says, and never shorter. Entries whose body is still retained are kept.
5. **One writer.** Pebble has no locks and no constraints. All changes go through a single writer, as today, and the duplicate check runs before an article queues for it. Uniqueness and the removal of dependent entries become gonn's own code, checked by tests.
6. **Writes are held, not failed, when the disk is full.** Less than 10 MB free counts as full: gonn stops filing and leaves the rest to expiry and to Pebble's own work. `low_space` at `GONN_MIN_FREE` stays as it is and normally comes first. An I/O error or a failed sync still means `failed` until a restart.
7. **Commits wait for the log's write, not for the disk.** The shared sync round stays, and Pebble's log takes the place of `metadata.sqlite` in it.
8. **No migration.** A site starts with an empty article store.

## Consequences

- gonn files articles four to six times as fast, and its speed depends much less on the size of the history.
- The peer queues are the next limit for a relaying site.
- **Two database engines.** The binary grows from 21 to 38 MB, and the modules built into it from 16 to 45. It stays pure Go.
- **More of the correctness is ours.** Key encodings, uniqueness and cleanup were SQLite's job. A test that runs the same random operations against both stores comes first in the epic. It can stay only as long as the SQLite code does.
- **The file layer is critical code.** It depends on how Pebble uses files, so its tests must run again on every Pebble update. The log format must stay at `FormatColumnarBlocks`: newer ones record how far the log was synced, which is wrong when syncs are skipped, and Pebble then refuses to open after a power loss.
- **No SQL on article metadata.** The `sqlite3` tool no longer shows it, and no second process can open it while gonn runs. `gonn storage check` needs a counterpart for Pebble, which keeps a checksum for each block.
- **Compaction needs spare room,** because Pebble writes merged files before it deletes the old ones. The handbook will tell operators to keep the spool filesystem below 80 % full. Cycbuffs are preallocated, so only metadata moves that number.
- Marking a whole buffer unavailable is no longer one transaction. It runs in pages and can be repeated after a crash.

## Alternatives

- **Tune SQLite.** Measured above: at most a third faster, and still slower as history grows.
- **Move only the history.** It is the largest part, but not the only one: group numbers and articles cause 60 % of the log on the server. Filing would also need a commit across two databases.
- **A history file of our own, like INN's.** It would save the dependency, but gonn would own crash recovery and compaction as well. Not measured.

## Not yet known

- The speed on Linux, on the NVMe and the SATA volume of the test server. The ADR was accepted without it, so the epic measures it.
- How much spare room compaction takes at its peak, and the behaviour over days of steady load. We decided not to measure this.
