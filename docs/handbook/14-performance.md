# 14. Performance tuning

gonn's defaults suit most sites; a small site never needs this chapter. Read it when the metrics in chapter 11 show a bottleneck, or before putting a large feed on new hardware.

## Where time goes

An incoming article passes through three stages, each with its own limit:

1. **Sessions and ingest workers.** Each transit session reads commands; streaming sessions read up to 64 ahead, but take in no more once about 1 MiB of articles is not filed yet. The next article is read and waits, so with a high `articles.max-bytes` it can be two articles of that size. Articles are parsed and checked by a shared pool of `GONN_INGEST_WORKERS`.
2. **The filing writer.** One writer records every article in the article store. It groups concurrent filings into one batch of up to `GONN_WRITE_BATCH`. It waits while a sync round syncs the store's log.
3. **Sync rounds.** Bodies are written to the buffer at once. One sync round, every `GONN_SYNC_INTERVAL` or early after `GONN_SYNC_BYTES`, syncs the buffers, then the article store, then `metadata.sqlite` and the peers' queues ([Durability](06-storage.md#durability)). Replies to peers never wait for it; a reader post does.

Outgoing, each downstream has up to the agreed number of connections (4 by default, [chapter 8](08-peers.md)), opened while articles are waiting. Filing writes one line to the queue of each peer that gets the article, and does not wait for delivery. A streaming connection has up to `GONN_OUTBOUND_WINDOW` offers outstanding.

## Reference figures

All rates are articles per second, with articles of 2 KiB over TLS on loopback, unless a line says otherwise. Compare figures only inside one table: each comes from one machine and one day.

**A Mac**: 18-core Apple laptop (M5 Max, macOS) with its internal SSD, 2026-12-17, the CPUs about 83 % idle before the runs. Medians of three runs of 100,000 articles with numbered Message-IDs in one group:

| Workload | Rate |
|---|---|
| Ingest, one streaming connection | about 54,000 |
| Ingest, four connections | about 85,600 |

### Relaying

A Linux server (Ryzen 7 5700G, 16 threads, Linux 5.14), 2026-12-17, on an XFS volume on its NVMe SSD. 100,000 articles with random Message-IDs in 500 groups, over 4 connections, and 4 connections to the peer, another gonn on the same machine. Medians and ranges of five runs:

| Load | Rate |
|---|---|
| Accepted, without a peer | 76,806 (75,237–80,111) |
| Accepted, while relaying to one peer | 48,684 (45,923–49,989) |
| Relayed, until the peer has every article | 35,781 (34,721–36,816) |

The server was also doing other work: its CPUs were 77 to 99 % idle before the runs, and once 40 %. Both daemons and the sender shared it.

**On a relaying site, delivery is the next limit, not the queue.** gonn accepts articles faster than it sends them to this one peer, and the queue holds the difference. Here the peer had everything 0.7 s after the feed ended. The details are in `developer/done/2026-12-17-append-queue/reports/T-07.md`.

### A large history

Ten million articles in history hardly slow gonn down. These loads have random Message-IDs, 500 groups and 4 connections, and alternate between the last gonn with its history in SQLite (`6f5e521`) and one with the article store (`a38288d`). Medians and ranges of three runs.

The Mac from above, 2026-12-17, the CPUs 85 to 93 % idle before the runs:

| Load | SQLite | Article store | Change |
|---|---|---|---|
| Empty site | 19,068 (18,943–19,099) | 80,317 (78,042–80,945) | 4.2x |
| 10 million entries in history | 10,892 (10,798–10,898) | 79,235 (78,395–79,359) | 7.3x |
| 15,000 articles of 64 KiB | 6,775 (6,614–6,826) | 8,207 (8,124–8,305) | 1.2x |

A Linux server (Ryzen 7 5700G, 16 threads, EL 9, Go 1.27.5), 2026-12-17, on an XFS volume on a SATA SSD, the CPUs 92 to 99 % idle before the runs:

| Load | SQLite | Article store | Change |
|---|---|---|---|
| Empty site | 9,728 (9,686–9,933) | 62,754 (62,149–65,746) | 6.5x |
| 10 million entries in history | 6,233 (6,071–6,244) | 59,139 (56,151–59,523) | 9.5x |
| 15,000 articles of 64 KiB | 4,265 (4,237–4,506) | 4,686 (4,622–4,839) | 1.1x |

The same server, 2026-12-17, on an XFS volume on its NVMe SSD, the CPUs 92 to 97 % idle before the runs:

| Load | SQLite | Article store | Change |
|---|---|---|---|
| Empty site | 11,274 (11,124–11,291) | 79,032 (77,936–79,162) | 7.0x |
| 10 million entries in history | 7,225 (7,203–7,226) | 74,335 (74,181–75,567) | 10.3x |
| 15,000 articles of 64 KiB | 8,217 (8,213–8,310) | 10,748 (10,736–10,936) | 1.3x |

A run of 100,000 articles takes the article store less than two seconds. A single run of a million articles on the NVMe SSD, with 10 million entries in history and the CPUs 90 to 96 % idle before it, gave 77,765 articles/s with the article store, against 7,852 with SQLite.

Articles of 64 KiB are limited by how fast the disk takes the bodies.

### Size of the article store

Measured on the same Mac, 2026-12-17. The size does not depend on how busy the machine is:

| Content | Size | For each million |
|---|---|---|
| 10 million Message-IDs of articles whose bodies are gone | 418 MB; in SQLite it was 1,510 MB | 42 MB |
| 1.2 million articles with their bodies, each in one group, just filed | 259 MB, of which 145 MB are logs | |
| The same after a restart, which empties the logs | 105 MB | 87 MB |

An article whose body is still in a buffer takes more than one that only history remembers, and each group it was posted to adds a little. The logs stay below 200 MB or so. During a compaction the old and the new tables are both there.

gonn writes about 900 bytes to the article store for each article, with ten million articles in history: first to the log, then to a table, and again each time tables are merged (measured with the store alone, `developer/done/2026-12-16-article-store/reports/T-04.md`). In the run of a million articles on Linux, gonn wrote 3,001 bytes for each article in all, the 2 KiB body included. With SQLite it was 21,381.

### The header file for searches

Measured on the same Mac, 2026-12-29, while it also did other work. All articles were made up, since no real ones were at hand. Longer subjects and names make the file larger and searches slower.

**Disk.** A row takes 92 to 133 bytes, depending on the length of the subject and the name. That is up to 0.66 GB for 5 million articles. Rows of articles that are gone stay for a while. During a rebuild there are two files.

**Time and memory of a search** in 5 million rows, which is 663 MB, without the network and without looking up the hits in the article store. Load average 15:

| Search | File in the file cache | Not in the cache |
|---|---|---|
| A frequent word, the newest 50 hits | 0.2 ms | |
| Nothing found, so all is read | 34 ms | 136 ms |
| A whole thread | 65 ms | 171 ms |

The time grows with the number of rows. An account that may not see all groups, or a search in some groups only, can take up to half as long again when little is found, about 2 ms more for each million rows, because gonn then looks at the groups of each row before the words. gonn has no index of words, because reading the whole file is fast enough. A search holds up to 1.3 MB of buffers, and at most [four run at a time](10-readers.md#searching).

**Making the file.** gonn added 61,000 to 94,000 rows a second in a rebuild of a million articles, at load averages of 14 to 24, with the articles in the file cache. At that rate 5 million articles take one to one and a half minutes. Otherwise the disk decides, because gonn reads each article.

**Cost for the feed.** Filing does not wait for the file. A million articles from four connections were filed at 70,100 a second (59,100–73,600) with the file and at 68,000 (55,100–73,900) without, medians and ranges of eight runs. The ranges are too wide to show a loss of a few percent. At this speed the file fell behind, by 12 seconds in 13, and caught up afterwards.

**`XPAT`** reads the articles. In a group of 100,000 articles of 3 kB it took 0.33 to 0.40 s with the articles in the file cache, and 0.8 to 0.9 s without, at load averages of 17 to 22.

**Not measured:** a slow disk, Linux, many searches at once, and searches beside a feed.

### The spam filter

Measured on the same Mac, 2026-12-30, on one core, without the rest of gonn. The filter works on the threads that read the articles, not in the filing writer, and it reads nothing from the disk.

| Article | All five checks, no rules |
|---|---|
| Text, 2 kB | about 3 µs; 4 µs with many headers |
| Text, 64 kB | 17 to 29 µs |
| yEnc, 64 kB | about 2 µs in groups that take binaries, 64 µs in others |
| Lines of base64 that hold text, 64 kB | about 0.15 ms |

**Rules** come on top. A search with 100 rules in a text of 2 kB took about 4 µs, and one with 1,000 rules about 10 µs, if each pattern has some fixed text. A rule without fixed text of three letters or more, such as `\d{10}`, costs about 15 µs for each article of 2 kB if it is for the body. `gonn spam rule add` warns of it. If you have many rules, look at `spam filter p50` and `p99` in `gonn stats`.

**The feed does not get slower.** `v0.7.0` and this gonn took turns, with the text, subject and sender different in each article, 500 groups, 4 connections and random Message-IDs. Medians and ranges of the runs that began with the CPUs at least 88 % idle, 3 to 5 of each:

| Load | `v0.7.0` | All five checks | And 100 rules |
|---|---|---|---|
| Accepted, 2 kB, articles/s | 71,400 (57,200–73,800) | 79,200 (64,900–82,900) | 79,300 (78,600–80,000) |
| CPU time for 200,000 of them | 17.6 s | 15.7 s | 18.3 s |
| Relayed, 2 kB, articles/s | 33,100 (31,300–36,300) | 30,600 (20,500–32,500) | 35,500 (33,000–38,400) |
| CPU time for 200,000 of them | 33.4 s | 33.2 s | 32.2 s |

The filter does not make gonn faster. With more memory in use, Go collects garbage less often, and with `GOGC=150` `v0.7.0` is as fast. The rates of the relay vary more than they differ, so go by the CPU time there. Articles of 64 kB of text cost about 0.4 ms more CPU time each with 100 rules, and none without; the disk remained the limit.

**Memory:** about 30 MB for the three tables of counts, whatever the feed. The daemon's peak under full load rose by about 80 MB, from 290 to 370 MB, since Go keeps room for garbage in proportion. **Disk:** the buffer of 64 MiB for copies, and up to about 30 MB in `metadata.sqlite` when all three tables are full. What has changed is written once a minute. A dropped article costs a write to that buffer and to the article store, like any other.

### Several connections to a peer

Measured on the Mac from above on 2026-12-16, three runs each, in articles per second. The peer is the limit here, not gonn. The details are in `developer/done/2026-12-16-closeout/reports/T-02.md`:

| Peer | 1 connection | 4 connections |
|---|---|---|
| Takes 1 ms for each command, one at a time on each connection; streaming | 437 | 1,454 |
| The same, `IHAVE` | 778 | 2,462 |

A peer that works through each connection on one thread gains most. Over a long round trip, each streaming connection is limited to `GONN_OUTBOUND_WINDOW` articles in a round trip, so further connections help there too. The number is a setting of the peer's agreement, not of the environment; [chapter 8](08-peers.md#choosing-the-number-of-connections) says how to agree on it.

### What the sync round costs

Measured on the same Mac, 2026-12-17, from `gonn stats` of the sending daemon after each of three relay runs. Each run takes about four seconds, so these are few rounds:

| | p50 | p99 |
|---|---|---|
| Article store sync | 3.1–4.5 ms | 5–20 ms |
| Buffer sync | 4 ms | 9.8 ms |

Replies to peers do not wait for a round, but **new articles wait while the article store syncs its log**: about 4 ms in each second here. On the Linux server above it was about 7 ms on NVMe and 22 ms on a SATA SSD.

The sync of a peer's queue took 6.25–8.75 ms at the median and 19.5–19.8 ms at the 99th percentile in the [relay runs on Linux](#relaying). It covers several files. Neither filing nor delivery waits for it.

A reader post waits for one round of its own. While four connections fed the same Mac at full speed, 40 posts one after another took 14 ms each at the median, and 20 ms at most. Each post starts a round, so many posts mean many rounds.

The percentiles are estimates inside the buckets of the histograms.

A Linux VM with a virtual disk on the same laptop sustained a capped 150 articles/s of 8 KiB articles with three peers while restarting under load, with no loss (`developer/done/2026-11-29-gonn/inn-relay/README.md`). Real feeds carry larger articles; bytes per second, not articles, usually set the disk load.

## Measuring your hardware

The repository has an opt-in load test that starts a real daemon and streams articles into it over TLS. Run it on new hardware before putting it into service:

```sh
GONN_LOAD_ARTICLES=20000 go test -mod=vendor -count=1 -run 'TestTransitLoad$' -v ./tests
```

`make load` runs the same test, and `make relay-load` runs `TestRelayLoad`. Both take `ARTICLES` and `CONNS`, for example `make load ARTICLES=50000 CONNS=4`.

A site with months of history should be about as fast as an empty one. To check that, fill a site first, then use copies of it. Ten million entries take half a minute, 1 GB of memory and 1.5 GB of disk space:

```sh
make prefill PREFILL=/var/tmp/history ENTRIES=10000000
make load ARTICLES=100000 RANDOM_IDS=1 GROUPS=500 PREFILL=/var/tmp/history
```

`tests/load-compare.sh` runs these loads several times, for one revision of gonn or alternating between two, and prints medians and ranges. Its first lines describe the settings.

```text
load_test.go:38: 20000 of 20000 articles accepted over 1 connections in 894ms: 22363 articles/s, 45.1 MB/s
```

Options, as environment variables:

| Variable | Meaning | Default |
|---|---|---|
| `GONN_LOAD_ARTICLES` | Number of articles; the test is skipped without it | |
| `GONN_LOAD_CONNS` | Parallel connections | 1 |
| `GONN_LOAD_BODY` | Body size in bytes | 2048 |
| `GONN_LOAD_BUFFER` | Buffer size; small values make it wrap during the run | `1GiB` |
| `GONN_LOAD_RANDOM_IDS` | 1 for random Message-IDs instead of numbered ones | 0 |
| `GONN_LOAD_GROUPS` | Number of groups, with uneven traffic; 0 puts all articles into one | 0 |
| `GONN_LOAD_UNKNOWN` | For `TestTransitLoad`: 1 for groups that the site does not carry, so that all articles go to [`junk`](07-groups.md#the-group-junk) | 0 |
| `GONN_LOAD_JUNK` | 1 switches `junk` on for articles of carried groups | 0 |
| `GONN_LOAD_TRIES` | 1 keeps a [`gonn spam rule try`](../reference/cli.md#trying-a-rule) running beside the load (`make load` only, with `TRIES=1`) | 0 |
| `GONN_LOAD_ADMINS` | That many browsers with the overview of the [web admin interface](20-admin-interface.md) open (`make load` only, with `ADMINS=1`) | 0 |
| `GONN_LOAD_TEXT` | 1 gives each article a text, subject and sender of its own; without it all are alike (`TEXT=1`) | 0 |
| `GONN_LOAD_RULES` | Rules of the [spam filter](../reference/cli.md#spam-rules) to add, none of which fits (`RULES=100`) | 0 |
| `GONN_LOAD_PREFILL` | A site with a large history, made by `make prefill`; the test uses a copy | |
| `GONN_LOAD_SECONDS` | Ends the feed after so many seconds, also if articles are left | |
| `GONN_LOAD_READERS` | People who [read in the web newsreader](#readers-of-the-web-newsreader-beside-a-load) meanwhile | 0 |
| `GONN_LOAD_GREEDY` | Users who ask for large menus without a pause | 0 |
| `GONN_LOAD_AT_ONCE` | How many requests each greedy user keeps running | 100 |
| `GONN_LOAD_BINARY` | The gonn executable to measure | built from the source tree |
| `GONN_LOAD_RTT` | For `TestRelayLoad`: added round trip in milliseconds | 0 |
| `GONN_LOAD_OUTBOUND_CONNS` | For `TestRelayLoad`: agreed number of connections to the second daemon | 4 |

`TestRelayLoad` measures relaying to a second daemon. The daemon under test inherits the `GONN_*` runtime settings, so you can try values before using them. It needs the source tree and Go. The test site is always created under `/tmp`, so the result reflects the disk behind `/tmp`. Where `/tmp` is a tmpfs, it measures memory, not your disk; mount the disk you want to test on `/tmp` for the run, or treat the figure as an upper bound.

### Readers of the web newsreader beside a load

`make load` and `make relay-load` take `READERS`, the number of people who use the web newsreader during the load. Each has an account, a session and an HTTPS connection of his own, and is in a hurry: he gets the list of his groups, opens the menu of one, chooses up to five articles, reads each for one to three seconds and marks it read, answers now and then, and marks the rest of the group read. That is about one request a second. `GREEDY` adds users who ask for a menu of up to 5,000 articles again and again without a pause, `AT_ONCE` at a time each, and do not wait after a refusal.

```sh
make load READERS=50 ARTICLES=400000 GROUPS=500
make load READERS=50 GREEDY=1 AT_ONCE=100 ARTICLES=100000 GROUPS=500
```

Use enough articles for half a minute, or the readers hardly get to read. The run ends with a table of the requests: how many were answered, their median, 99th percentile and slowest time, and the refusals.

`make reader-load` does the whole comparison: both loads with and without 50 readers, and a load with greedy users who go beyond the [limits](../reference/reader-api.md#limits). The runs take turns, so that other work on the machine concerns all of them. At the end is a table with the rate of each run, the load average before it, and the CPU time and memory of gonn. Where greedy users are, the feed ends after 30 seconds.

```sh
make reader-load                       # 3 rounds, about 15 minutes
make reader-load KINDS=ingest RUNS=6   # one part; the others are relay and limits
make reader-load ARTICLES=1500000      # on a fast machine, so that a run takes half a minute
```

A difference means something only if it is larger than the spread of the runs of one kind.

### The menu of the web newsreader

`make menu-load` runs `TestMenuLoad`, which measures how long the web newsreader waits for a menu of 1,000 and of 5,000 unread articles, over HTTPS from a real daemon. It feeds a group of 100,000 articles between 400,000 others, and then asks for menus with one user and with 20 at the same moment. Each case is measured twice: with the files in the system's file cache, and from a daemon that has just started, with none of them there.

```sh
make menu-load
make menu-load ROUNDS=3 PREFILL=/var/tmp/history
```

| Variable | Meaning | Default |
|---|---|---|
| `MENU_ARTICLES` (`GONN_MENU_ARTICLES`) | Articles in the group, at least 100,000; the test is skipped without it | 100000 in `make` |
| `OTHERS` (`GONN_MENU_OTHERS`) | Articles of other groups that arrive with each of them | 4 |
| `ROUNDS` (`GONN_MENU_ROUNDS`) | How often each case is measured; with 20 users a third as often | 10 |

`GONN_LOAD_PREFILL` and `GONN_LOAD_BINARY` work here too. The run ends with a table. The last column but one shows what the daemon read from the disk: it must be about 0 with a warm file cache, and the system's file cache must be large enough for the site. No run needs the rights of root.

## Tuning by symptom

| Symptom (chapter 11) | Likely cause | What to change |
|---|---|---|
| `rate(gonn_filing_busy_seconds_total)` near 1 | The filing writer is saturated | Faster disk for the article store. Raise `GONN_WRITE_BATCH` (more filings per batch). |
| Sync time per sync high (tens of ms or more), or `spool <buffer> sync p99` or `database articles sync p99` high | Slow disk, or `F_FULLFSYNC` on macOS | Faster disk. Raise `GONN_SYNC_INTERVAL` to sync less often, so that filing waits less often, at the cost of more loss in a power loss or OS crash (a process crash loses nothing). |
| `sync round p99` near `GONN_SYNC_INTERVAL` | The disk cannot write the stores out once an interval | Faster disk. Rounds then follow each other without a pause, and the bound on what a power loss costs grows with them. |
| `reader post p99` high | Each post waits for a sync round | Look at `sync round p99`; a post costs one round. |
| `transit takethis reply p99` high, CPU idle, writer not busy | Too few ingest workers | Raise `GONN_INGEST_WORKERS`. |
| `transit takethis reply p99` high and `filing batch p99` high | The filing writer waits for the article store | Look at `database articles sync p99` and the compaction debt. Faster disk. |
| `article store compaction debt bytes` grows for hours | The disk cannot keep up with rewriting tables, or there is little free space, so that compactions give up and start again | Faster disk, or more free space ([chapter 6](06-storage.md#disk-space)). A limit on the feed helps until then. |
| `outbound <peer> check round trip` far above the network round trip | The downstream is slow to answer | Look at the downstream. If it handles each connection on one thread and `gonn peer status` shows the agreed number open, agree on more connections. |
| Connections get `400 Too many connections` | `GONN_MAX_SESSIONS` reached | Raise it, or find the client opening many connections. |
| Connections get `400 Too many connections of this peer` | The peer has a quarter of `GONN_MAX_SESSIONS` open. At the address of a [legacy peer](08-peers.md#legacy-peers) readers count too, until they send `STARTTLS` or `MODE READER` | Let the peer open fewer (`max-connections` in `innfeed.conf`), or raise `GONN_MAX_SESSIONS`. |
| Logins get `400 Too many connections of this account` or `of readers` | One account has `reader.max-sessions-per-account` sessions, or all readers together three quarters of `GONN_MAX_SESSIONS` | Raise the one or the other. |
| Connections get `400 Too many sessions waiting for login` (`... from your address`) | Half of `GONN_MAX_SESSIONS` (or `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` from one address) have connected but not logged in | Find the client that connects without logging in. Raise `GONN_MAX_SESSIONS`, or the per-address limit for many clients behind one address. |
| Logins answered late, or `400 Authentication temporarily unavailable` | All four password checks of the NNTP service, shared by peers and readers, were busy; a login waits for one until its login deadline, 20 s after connecting by default (`login.deadline`). Or a name failed often from one address, and its logins wait for each other | Many logins at once, or someone guessing: look for `login failed` lines (chapter 15). |
| `gonn_outbound_waiting` grows for a distant peer whose link is not full | Too few offers outstanding for the round trip | Agree on more connections (`--connections`), which concerns this peer alone, or raise `GONN_OUTBOUND_WINDOW`, which holds for each connection to every peer. |
| Readers slow while the feed runs | Much of the article store is read from the disk | Raise `GONN_ARTICLE_CACHE` if there is free memory; otherwise a faster disk. |
| CPU saturated | More work than cores | Raise `GONN_THREADS` if it was set lower than the core count; otherwise more cores. |

Change one setting at a time, restart, and compare the same metric over the same time of day.

## The settings

All are read at start. Set them in `site.yaml` ([chapter 5](05-configuration.md#runtime-tuning)) or, as here, in a systemd drop-in, and restart. The [environment reference](../reference/environment.md) has the details.

```ini
# /etc/systemd/system/gonn.service.d/tuning.conf
[Service]
Environment=GONN_WRITE_BATCH=512
Environment=GONN_OUTBOUND_WINDOW=1024
```

```sh
systemctl daemon-reload
systemctl restart gonn
journalctl -u gonn -n 5 | grep 'runtime settings'
```

**`GONN_THREADS`** (default: CPU count, or the container's CPU limit). Sets how many OS threads run Go code, and the defaults for the ingest pool and the cache of the article store. Lower it to leave cores for other services on the host.

**`GONN_INGEST_WORKERS`** (8 × threads). Articles parsed and filed at once across all transit sessions. More workers let more filings join each writer transaction. Rarely needs changing.

**`GONN_WRITE_BATCH`** (256). Largest number of filings in one batch. Larger batches mean fewer commits under load; a single filing still commits at once.

**`GONN_ARTICLE_CACHE`** (16 MiB × threads, at least 256 MiB, at most 1 GiB). Memory for what was read from the article store. Offers hardly need it; readers who browse many groups do. Beside it the store uses up to 128 MiB for new entries ([reference](../reference/environment.md#memory-of-the-article-store)).

**`GONN_MAX_SESSIONS`** (256). NNTP sessions, of peers and readers together. Each costs a goroutine and a read buffer of 64 KiB, so 256 sessions take up to 16 MiB. A peer may have a quarter of them and all readers together three quarters ([shares](../reference/environment.md#shares-of-the-sessions)).

**`GONN_OUTBOUND_WINDOW`** (256). Offers outstanding on each streaming connection to a downstream. The maximum rate of a connection is about the window divided by the round-trip time; each outstanding article is held in memory. Raise it for distant peers.

**`GONN_SYNC_INTERVAL`** (1s), **`GONN_SYNC_BYTES`** (64 MiB), **`GONN_SPOOL_RESERVE`** (64 MiB). Trade what a power loss costs against disk work. See [Durability](06-storage.md#durability) before changing them.

**`GONN_MIN_FREE`** (1 GiB). Free space below which admission pauses. It costs one `statfs` per store and round. Below 10 MB, admission pauses whatever the setting is.

## Linux and macOS

On Linux, gonn syncs with `fdatasync`. On macOS it uses `F_FULLFSYNC` for the buffers, the article store and the peers' queues, and SQLite's `fullfsync` for the databases, which force data through the drive's cache and are much slower. Do not judge Linux performance from a Mac.

On Linux, new buffers are allocated with `fallocate`, so creating a large buffer is quick on ext4 and XFS.

## Storage layout

- Put the storage directory on the fastest disk you have. The article store needs short sync times, the buffers need bandwidth.
- Separate buffers by retention (chapter 6), not for speed: one sync round syncs them one after another, and all share one disk.

## See also

- [Monitoring](11-monitoring.md)
- [Environment variable reference](../reference/environment.md)
- [Setting up storage](06-storage.md)
