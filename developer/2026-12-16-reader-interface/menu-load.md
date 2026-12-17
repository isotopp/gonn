# How long a menu takes

Measured on 2026-12-16 for US-14 (T-13), on the Apple M5 Max (18 cores, 128 GB, internal SSD) with macOS.

## Result

- **On the new article store (Pebble), one reader gets every menu within the targets**, also from a daemon that has just started: 1,000 articles in 7 ms (target 100 ms), 5,000 in 31 ms (target 500 ms); with nothing cached 49 to 65 ms and 143 to 192 ms. The worst case, 5,000 unread among 95,000 read ones, takes 49 ms, and 231 to 321 ms with nothing cached (one menu 589 ms).
- **20 readers at the same moment** stay within the targets with a warm cache. From a daemon that has just started they miss them: up to 175 ms for 1,000 and 0.9 s for 5,000.
- **On today's store (SQLite), a single reader of the newest articles is within the targets with a warm cache.** 20 at once miss them by far: 1.7 s for 1,000 and 6 s for 5,000. With the worst case, one round of 20 in three had no answer at all, because the listener ends a reply after 15 s.
- **So no cache of decoded rows was built.** This epic is merged into `main` only after the epic `article-store`, so no reader will meet the menu on SQLite.
- **Confirmed on 2026-12-17 with the real daemon on the article store** (`8df84cd` with `main` at `bfb21fc`): see "On the article store".

## Method

`make menu-load` runs `TestMenuLoad` (`tests/menu_load_test.go`). It starts a real daemon as a release build, with syncs, and uses it from outside only:

1. A peer feeds 510,000 articles over TLS: 100,000 for the group, between each two of them four for another group, and 10,000 for the case of the older articles. One in 20 of the group is crossposted.
2. Twenty accounts log in and mark articles read over HTTPS. Each has a connection of his own (HTTP/2).
3. One user, or all 20 at the same moment, ask for the menu. The time runs from sending the request to the last byte of the answer. Each answer must have the right number of unread articles.

**The articles.** 3.1 KB on average: a header of 1.2 KB and a body of 1.2 KB in the median and up to 60 KB. Six in seven answer an earlier article, about 300 back on average, and carry up to 21 references. A third of the subjects and a fifth of the names are encoded. These shapes are my assumption of a text group, not taken from a real feed. Message-IDs are random.

| Case | What it is for |
|---|---|
| The newest 5,000 or 1,000 | The targets of US-14 |
| 5,000, for each user others | 20 users who share nothing. Together they read the whole group |
| 5,000, one in 20 | Unread articles scattered among 95,000 read ones: a query for each, and thousands of older articles to look up |
| 5,000 replies to 5,000 read ones | Exactly 5,000 lookups of older articles |

### The cold file cache

Before each cold round the test stops the daemon and starts it again, so it has nothing in its own memory. Then it drops every file of the site from the system's file cache. No root is needed:

- **macOS:** `msync` with `MS_INVALIDATE` on a mapping of the file. (`F_NOCACHE` concerns only the descriptor it is set on, which here is the daemon's.)
- **Linux:** `fsync`, then `posix_fadvise` with `POSIX_FADV_DONTNEED`.

The test then asks `mincore` how much is still cached, and fails if it is more than a thousandth. It also reads from the system how many bytes the daemon got from the disk. In a trial, 5,000 random reads from a file of 512 MB took 4 ms before and 364 ms after.

**What this shows:** the first menu after a restart, or of a group nobody has read for long, on this disk.

**What it does not show:**

- A slow disk. This SSD answers a random read in less than 0.1 ms.
- The cache inside of the SSD, which stays. The articles were also written minutes before, one after the other.
- With 20 users: only the first one really waits for the disk, unless each reads other articles.
- A site with much more data than memory, where the cache is never warm. The cold row is the bound for it.

## Numbers

Median / slowest. A case has 10 menus with one user and 60 with twenty. Load is the range of the load averages noted during the runs. Other work, including another measurement, ran on the machine; a quiet one would be faster.

| Unread articles | Users | Cache | SQLite | Pebble, run 1 | Pebble, run 2 | Target |
|---|---|---|---|---|---|---|
| The newest 1,000 | 1 | warm | 62 / 63 ms | 7 / 8 ms | 7 / 8 ms | 100 ms |
| | 20 | warm | 1,704 / 1,776 ms | 75 / 84 ms | 62 / 72 ms | |
| | 1 | cold | 105 / 106 ms | 49 / 58 ms | 65 / 94 ms | |
| | 20 | cold | 470 / 478 ms | 124 / 128 ms | 158 / 175 ms | |
| The newest 5,000 | 1 | warm | 226 / 251 ms | 30 / 34 ms | 31 / 34 ms | 500 ms |
| | 20 | warm | 5,990 / 7,817 ms | 294 / 313 ms | 288 / 308 ms | |
| | 1 | cold | 301 / 353 ms | 143 / 154 ms | 192 / 221 ms | |
| | 20 | cold | 1,603 / 1,678 ms | 428 / 433 ms | 657 / 699 ms | |
| 5,000, for each user others | 20 | warm | 7,048 / 7,393 ms | 299 / 321 ms | 318 / 349 ms | |
| | 20 | cold | 2,065 / 2,089 ms | 610 / 627 ms | 828 / 898 ms | |
| 5,000, one in 20 | 1 | warm | 389 / 408 ms | 47 / 48 ms | 49 / 52 ms | |
| | 20 | warm | 6,980 ms / no answer for 20 of 60 | 364 / 389 ms | 361 / 393 ms | |
| | 1 | cold | 1,610 / 2,553 ms | 231 / 402 ms | 321 / 589 ms | |
| | 20 | cold | 4,115 / 5,167 ms | 618 / 628 ms | 761 / 875 ms | |
| 5,000 replies to 5,000 read ones | 1 | warm | 172 / 214 ms | 32 / 32 ms | 33 / 35 ms | |
| | 20 | warm | 2,684 / 3,075 ms | 296 / 328 ms | 300 / 318 ms | |
| | 1 | cold | 293 / 403 ms | 127 / 172 ms | 171 / 222 ms | |
| | 20 | cold | 1,875 / 1,881 ms | 425 / 433 ms | 759 / 827 ms | |
| Load average | | | 10 to 25 | 7 to 9 | 9 to 17 | |

A cold menu of the newest 5,000 for one user read 157 MB from the disk with SQLite and 84 to 86 MB with Pebble: about 17 KB for an article of 3 KB, since the system reads whole pages and some ahead. A warm one read nothing.

**Why SQLite is slow.** In a profile of `BenchmarkMenu`, most of the time went into SQLite's system calls: it locks and unlocks its file for each of the thousands of small queries. With many users at once these get in each other's way.

A shorter third run on SQLite, at a load of 10 to 16, gave 60 ms and 1.7 s for 1,000 and 194 ms and 5.5 s for 5,000 with a warm cache. There the 20 users with scattered articles waited 13.8 s.

**A daemon on SQLite that has just filed half a million articles is about three times slower than after a restart.** That is why 20 users have better times there with a cold cache than with a warm one. An earlier SQLite run, which restarted the daemon after the first case, had 2.1 s in place of 6 s. I did not look for the cause. Pebble does not have this.

## The build with Pebble

The daemon does not use the new store yet (T-07 of `article-store`). For these numbers I merged that epic, up to its T-04, into this branch in a temporary directory. The daemon there filed each article into both stores, and the reader core read from Pebble. Nothing else was changed, and nothing of it is in the repository. What the real daemon will do differently: expiry, the sync round and the statistics of the new store were not there.

## How to repeat it

```sh
make menu-load                                  # 3 to 7 minutes, 4 GB in /tmp
make menu-load ROUNDS=3                         # shorter
make menu-load PREFILL=/var/tmp/history         # with 10 million history entries, see make prefill
GONN_LOAD_BINARY=/path/to/gonn make menu-load   # another build
```

On Linux the same command works in the same way. `/tmp` must be on the disk to be measured and not a tmpfs, whose pages cannot be dropped: the test then fails and says so. The Linux code compiles, but has not run.

## What would change the answer

Repeat `make menu-load` when the daemon uses the new store, before this epic is merged. Build the cache of decoded rows if then, at a load average below about 15:

- one user waits more than **100 ms for 1,000 or 500 ms for 5,000** articles with a warm cache, or
- 20 at once have a median above **500 ms for the newest 5,000** with a warm cache (now 290 ms), also while a peer feeds (T-18).

The cache would go in front of `readMenuRow`, keyed by Message-ID. It helps only for articles that somebody has had in a menu before, so not for a cold menu. It does not save the queries that find out which articles there are, nor the lookups of older ones.

## Proposal: no overview store

An overview store is a table with the decoded subject, name, date, references and number of lines of each article, written when the article is filed. A menu would then read the table and not the articles.

**I propose not to build it.** It would save the reading and decoding of the articles. That is at most 31 ms of a warm menu of 5,000, and about 0.1 to 0.2 s of a cold one on an SSD. All of that is within the target already.

What it would cost (estimates from the articles of this measurement, not measured):

| Cost | Size |
|---|---|
| Disk space | About 350 bytes for an article, three quarters of it references: 350 MB for a million retained articles before compression |
| Writes | The row goes into the log, a table, and each compaction: about 1 to 2 KB for an article. The new article store writes 0.9 KB now, so its writes would double or triple |
| Filing | Each article is decoded when it arrives, also in groups that nobody reads on the web |
| A second copy to keep right | The row must go with a cancelled, expired or overwritten article. A repaired decoder does not repair old rows: they have to be made again |

**When to ask again:** if the buffers are on a slow disk. A cold menu of 5,000 makes 5,000 random reads, four at a time. To stay below 500 ms, a read may take about **0.3 ms**. Any NVMe disk and most SATA SSDs should do that. A spinning disk needs about 8 ms. Then 1,000 articles would take some 2 s, and 5,000 some 10 s, near the limit of 15 s after which there is no answer.

Before a table, two cheaper things should be tried on such a disk: read the articles in the order of their place in the buffer, and more than four at a time. `make menu-load` on the test server's SATA volume would show whether it matters.

## On the article store

`make menu-load` on 2026-12-17 on the epic branch with the article store of `main`. The machine was busy, with load averages of 18 to 27.

| Unread articles | Users at once | File cache | Median | Slowest | Menus | Read from disk for each | Load average |
|---|---|---|---|---|---|---|---|
| the newest 5,000 | 1 | warm | 37 ms | 43 ms | 10 | 0.0 MB | 26.63 to 26.63 |
| the newest 5,000 | 20 | warm | 397 ms | 432 ms | 60 | 0.0 MB | 26.63 to 26.02 |
| the newest 1,000 | 1 | warm | 11 ms | 12 ms | 10 | 0.0 MB | 26.02 to 26.02 |
| the newest 1,000 | 20 | warm | 73 ms | 85 ms | 60 | 0.0 MB | 26.02 to 26.02 |
| 5,000, for each user others | 20 | warm | 372 ms | 458 ms | 60 | 0.0 MB | 26.02 to 26.02 |
| 5,000, one in 20 | 1 | warm | 51 ms | 52 ms | 10 | 0.0 MB | 26.02 to 24.65 |
| 5,000, one in 20 | 20 | warm | 426 ms | 493 ms | 60 | 0.0 MB | 24.65 to 24.65 |
| 5,000 replies to 5,000 read ones | 1 | warm | 46 ms | 52 ms | 10 | 0.0 MB | 24.65 to 24.65 |
| 5,000 replies to 5,000 read ones | 20 | warm | 359 ms | 404 ms | 60 | 0.0 MB | 24.65 to 24.65 |
| the newest 5,000 | 1 | cold | 190 ms | 258 ms | 10 | 93.3 MB | 23.24 to 21.70 |
| the newest 5,000 | 20 | cold | 537 ms | 847 ms | 60 | 4.8 MB | 21.70 to 21.70 |
| the newest 1,000 | 1 | cold | 52 ms | 61 ms | 10 | 28.1 MB | 21.70 to 20.44 |
| the newest 1,000 | 20 | cold | 152 ms | 158 ms | 60 | 1.5 MB | 20.44 to 20.44 |
| 5,000, for each user others | 20 | cold | 795 ms | 875 ms | 60 | 67.9 MB | 20.44 to 20.32 |
| 5,000, one in 20 | 1 | cold | 234 ms | 248 ms | 10 | 153.1 MB | 20.32 to 19.10 |
| 5,000, one in 20 | 20 | cold | 647 ms | 726 ms | 60 | 7.9 MB | 19.10 to 19.10 |
| 5,000 replies to 5,000 read ones | 1 | cold | 134 ms | 197 ms | 10 | 54.3 MB | 19.10 to 17.89 |
| 5,000 replies to 5,000 read ones | 20 | cold | 557 ms | 709 ms | 60 | 2.7 MB | 17.89 to 19.10 |

With a warm cache all are within the targets (100 ms for 1,000 and 500 ms for 5,000), also the slowest with 20 users at the same moment. From a daemon that has just started, one reader is within them and 20 at once miss them: up to 158 ms and 875 ms. So there is still no cache of rows.

### With the limit for all menus

Since [T-18's measurement on the new store](load.md#on-the-article-store), all menus together read at most half as many articles at once as there are processors, 9 here. Measured after that, at load averages of 9 to 11:

| Unread articles | Users at once | File cache | Median | Slowest | Menus | Read from disk for each | Load average |
|---|---|---|---|---|---|---|---|
| the newest 5,000 | 1 | warm | 35 ms | 36 ms | 10 | 0.0 MB | 10.00 to 10.00 |
| the newest 5,000 | 20 | warm | 485 ms | 491 ms | 60 | 0.0 MB | 10.00 to 10.00 |
| the newest 1,000 | 1 | warm | 8 ms | 8 ms | 10 | 0.0 MB | 10.00 to 10.00 |
| the newest 1,000 | 20 | warm | 127 ms | 130 ms | 60 | 0.0 MB | 10.00 to 10.00 |
| 5,000, for each user others | 20 | warm | 541 ms | 547 ms | 60 | 0.0 MB | 10.00 to 10.00 |
| 5,000, one in 20 | 1 | warm | 48 ms | 51 ms | 10 | 0.0 MB | 10.00 to 10.00 |
| 5,000, one in 20 | 20 | warm | 566 ms | 579 ms | 60 | 0.0 MB | 10.00 to 10.00 |
| 5,000 replies to 5,000 read ones | 1 | warm | 34 ms | 36 ms | 10 | 0.0 MB | 10.00 to 9.59 |
| 5,000 replies to 5,000 read ones | 20 | warm | 522 ms | 530 ms | 60 | 0.0 MB | 9.59 to 9.59 |
| the newest 5,000 | 1 | cold | 168 ms | 169 ms | 10 | 91.7 MB | 9.59 to 9.15 |
| the newest 5,000 | 20 | cold | 865 ms | 874 ms | 60 | 4.7 MB | 9.15 to 9.29 |
| the newest 1,000 | 1 | cold | 51 ms | 53 ms | 10 | 27.5 MB | 9.29 to 9.29 |
| the newest 1,000 | 20 | cold | 265 ms | 267 ms | 60 | 1.4 MB | 9.29 to 9.29 |
| 5,000, for each user others | 20 | cold | 1379 ms | 1412 ms | 60 | 67.9 MB | 9.35 to 9.40 |
| 5,000, one in 20 | 1 | cold | 243 ms | 278 ms | 10 | 153.4 MB | 9.40 to 10.57 |
| 5,000, one in 20 | 20 | cold | 1279 ms | 1291 ms | 60 | 7.8 MB | 10.57 to 9.88 |
| 5,000 replies to 5,000 read ones | 1 | cold | 125 ms | 127 ms | 10 | 55.8 MB | 9.88 to 9.88 |
| 5,000 replies to 5,000 read ones | 20 | cold | 764 ms | 844 ms | 60 | 2.7 MB | 9.88 to 9.81 |

One reader notices nothing. 20 who open menus of 5,000 at the same moment wait longer: 485 to 566 ms in the median with a warm cache, where it was 359 to 426 ms, and up to 1.4 s from a daemon that has just started. The target of 500 ms is for one reader. This is the price for the feeds, and is accepted (D-52).
