# 14. Performance tuning

gonn's defaults suit most sites; a small site never needs this chapter. Read it when the metrics in chapter 11 show a bottleneck, or before putting a large feed on new hardware.

## Where time goes

An incoming article passes through three stages, each with its own limit:

1. **Sessions and ingest workers.** Each transit session reads commands; streaming sessions read up to 64 ahead. Articles are parsed and checked by a shared pool of `GONN_INGEST_WORKERS`.
2. **The filing writer.** One writer records every article in the metadata database. It groups concurrent filings into one transaction of up to `GONN_WRITE_BATCH`. This is usually the ceiling.
3. **Sync rounds.** Bodies are written to the buffer at once. One sync round, every `GONN_SYNC_INTERVAL` or early after `GONN_SYNC_BYTES`, syncs the buffers, then `metadata.sqlite`, then the peer queues, outside the filing path ([Durability](06-storage.md#durability)). Replies to peers never wait for it; a reader post does.

Outgoing, each downstream has up to the agreed number of connections (4 by default, [chapter 8](08-peers.md)), opened while articles are waiting. A streaming connection has up to `GONN_OUTBOUND_WINDOW` offers outstanding.

## Reference figures

Measured on an 18-core Apple laptop (M5 Max, macOS) with its internal SSD, with 2 KiB articles over TLS on loopback. The loopback figures are medians of five runs of 20,000 articles, from `developer/done/2026-12-13-durability/reports/T-10.md`. The relay figures are for one connection to the peer; the next section has those for 4, the default:

| Workload | Rate |
|---|---|
| Ingest, one streaming connection | about 22,500 articles/s |
| Ingest, four connections | about 27,500 articles/s |
| Relay to another gonn, loopback | about 10,700 articles/s |
| Relay to another gonn, 40 ms round trip, default window | about 3,300 articles/s |
| Relay, 40 ms, window 1,024 | about 5,700 articles/s |

### Several connections to a peer

Measured on the same laptop, three runs each, in articles per second; the details are in `developer/done/2026-12-16-closeout/reports/T-02.md`:

| Peer | 1 connection | 4 connections |
|---|---|---|
| Takes 1 ms for each command, one at a time on each connection; streaming | 437 | 1,454 |
| The same, `IHAVE` | 778 | 2,462 |
| Another gonn, 40 ms round trip | 3,262 | 6,088 |
| Another gonn, loopback | 10,585 | 11,328 |

The peer that works through each connection on one thread gains most. Over a long round trip the gain is smaller, and on loopback it is about 7 %. The number is a setting of the peer's agreement, not of the environment; [chapter 8](08-peers.md#5-choose-the-number-of-connections) says how to agree on it.

### What the sync round costs

The same runs, alternating with a build that has no sync round:

| Workload | Without | With the sync round | Change |
|---|---|---|---|
| Ingest, one connection | 23,057 (22,310–23,502) | 22,567 (21,761–22,866) | −2.1 % |
| Ingest, four connections | 27,748 (27,370–27,927) | 27,487 (27,398–27,665) | −0.9 % |
| Relay, loopback | 11,292 (10,524–11,381) | 10,662 (10,262–10,706) | −5.6 % |

Medians and ranges in articles per second. Ingest pays for the extra database syncs about once a second and is within the noise. The relay pays most, because both daemons sync their databases each round, with `F_FULLFSYNC` on macOS. On Linux a sync is `fdatasync`, which is cheaper.

Latency, from longer relay runs of 200,000 articles (about 15 seconds each, three runs, taken from `gonn stats` of the origin daemon):

| | p50 | p99 |
|---|---|---|
| Sync round | 31.5–32.9 ms | 49.6–49.7 ms |
| `metadata.sqlite` sync | 4.5–5.3 ms | 9.9 ms |
| Peer queue sync | 4.5 ms | 9.9 ms |
| Buffer sync | 3.8–4.1 ms | 9.7–9.8 ms |
| Reader post, end of article to `240`, under the same load | 34.9–35.2 ms | 49.7–50.5 ms |

A round is longer than its syncs added up, because it also checkpoints the databases. A reader post waits for one round, about 35 ms here; the newsreader posting during the runs saw 31–33 ms at p50 and 46–50 ms at p99. Each post starts a round of its own, so many posts mean many rounds: with a post every 50 ms, about twelve rounds a second instead of one, the relay ran at 12,100 articles/s instead of 13,400. The p99 figures near 50 ms are estimates inside the 20–50 ms bucket of the histograms.

A Linux VM with a virtual disk on the same laptop sustained a capped 150 articles/s of 8 KiB articles with three peers while restarting under load, with no loss (`developer/done/2026-11-29-gonn/inn-relay/README.md`). Real feeds carry larger articles; bytes per second, not articles, usually set the disk load.

## Measuring your hardware

The repository has an opt-in load test that starts a real daemon and streams articles into it over TLS. Run it on new hardware before putting it into service:

```sh
GONN_LOAD_ARTICLES=20000 go test -mod=vendor -count=1 -run 'TestTransitLoad$' -v ./tests
```

`make load` runs the same test, and `make relay-load` runs `TestRelayLoad`. Both take `ARTICLES` and `CONNS`, for example `make load ARTICLES=50000 CONNS=4`.

A site with months of history is slower than an empty one, because Message-IDs are random and the history index is large. To measure that, fill a site first, then use copies of it. Ten million entries take about a minute, 3.5 GB of memory and 2.5 GB of disk space:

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
| `rate(gonn_filing_busy_seconds_total)` near 1 | The filing writer is saturated | Faster disk for `metadata.sqlite`. Raise `GONN_WRITE_BATCH` (more filings per transaction). |
| Sync time per sync high (tens of ms or more), or `spool <buffer> sync p99` or `database metadata sync p99` high | Slow disk, or `F_FULLFSYNC` on macOS | Faster disk. Raise `GONN_SYNC_INTERVAL` to sync less often, at the cost of more loss in a power loss or OS crash (a process crash loses nothing). |
| `sync round p99` near `GONN_SYNC_INTERVAL` | The disk cannot write the stores out once an interval | Faster disk. Rounds then follow each other without a pause, and the bound on what a power loss costs grows with them. |
| `reader post p99` high | Each post waits for a sync round | Look at `sync round p99`; a post costs one round. |
| `transit takethis reply p99` high, CPU idle, writer not busy | Too few ingest workers | Raise `GONN_INGEST_WORKERS`. |
| `transit takethis reply p99` high and `filing batch p99` high | The filing writer's transactions are slow | Faster disk for `metadata.sqlite`. |
| `outbound <peer> check round trip` far above the network round trip | The downstream is slow to answer | Look at the downstream. If it handles each connection on one thread and `gonn peer status` shows the agreed number open, agree on more connections. |
| Connections get `400 Too many connections` | `GONN_MAX_SESSIONS` reached | Raise it, or find the client opening many connections. |
| Connections get `400 Too many sessions waiting for login` (`... from your address`) | Half of `GONN_MAX_SESSIONS` (or `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` from one address) have connected but not logged in | Find the client that connects without logging in. Raise `GONN_MAX_SESSIONS`, or the per-address limit for many clients behind one address. |
| Logins answered late, or `400 Authentication temporarily unavailable` | All four password checks of the service were busy; a login waits for one until its login deadline, 20 s after connecting by default (`login.deadline`) | Many logins at once, or someone guessing: look for `login failed` lines (chapter 15). |
| `gonn_outbound_waiting` grows for a distant peer whose link is not full | Too few offers outstanding for the round trip | Agree on more connections (`--connections`), which concerns this peer alone, or raise `GONN_OUTBOUND_WINDOW`, which holds for each connection to every peer. |
| Readers slow while the feed runs | Too few database readers | Raise `GONN_METADATA_READERS`. |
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

**`GONN_THREADS`** (default: CPU count, or the container's CPU limit). Sets how many OS threads run Go code, and the defaults for the ingest pool and database readers. Lower it to leave cores for other services on the host.

**`GONN_INGEST_WORKERS`** (8 × threads). Articles parsed and filed at once across all transit sessions. More workers let more filings join each writer transaction. Rarely needs changing.

**`GONN_WRITE_BATCH`** (256). Largest number of filings, or appends to one peer's queue, in one database transaction. Larger batches cost fewer transactions under load; a single filing still commits at once.

**`GONN_METADATA_READERS`** (threads). Database connections for reader commands, offers, and delivery, beside the writer.

**`GONN_MAX_SESSIONS`** (128). Sessions per service. Each costs a little memory and a goroutine.

**`GONN_OUTBOUND_WINDOW`** (256). Offers outstanding on each streaming connection to a downstream. The maximum rate of a connection is about the window divided by the round-trip time; each outstanding article is held in memory. Raise it for distant peers.

**`GONN_SYNC_INTERVAL`** (1s), **`GONN_SYNC_BYTES`** (64 MiB), **`GONN_SPOOL_RESERVE`** (64 MiB). Trade what a power loss costs against disk work. See [Durability](06-storage.md#durability) before changing them.

**`GONN_MIN_FREE`** (1 GiB). Free space below which admission pauses. It costs one `statfs` per store and round.

## Linux and macOS

On Linux, gonn syncs with `fdatasync`. On macOS it uses `F_FULLFSYNC` for the buffers and SQLite's `fullfsync` for the databases, which force data through the drive's cache and are much slower. Do not judge Linux performance from a Mac.

On Linux, new buffers are allocated with `fallocate`, so creating a large buffer is quick on ext4 and XFS.

## Storage layout

- Put the site directory on the fastest disk you have. The metadata database matters more than the buffers for the filing rate.
- Separate buffers by retention (chapter 6), not for speed: one sync round syncs them one after another, and all share one disk.

## See also

- [Monitoring](11-monitoring.md)
- [Environment variable reference](../reference/environment.md)
- [Setting up storage](06-storage.md)
