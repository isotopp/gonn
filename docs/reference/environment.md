# Environment variables

These variables tune concurrency and disk flushing. `gonn serve` reads them once at start; change them and restart to apply. An invalid value stops the daemon at start with an error naming the variable. The daemon logs the effective values in its first log line:

```text
INFO runtime settings threads=8 ingest-workers=64 max-sessions=128 metadata-readers=8 write-batch=256 outbound-window=256 sync-interval=1s sync-bytes=67108864 spool-reserve=67108864
```

Administrative commands ignore them.

## Concurrency

| Variable | Default | Meaning |
|---|---|---|
| `GONN_THREADS` | CPU count, or the container's CPU limit | OS threads running Go code (`GOMAXPROCS`). Also the base for the two defaults below. |
| `GONN_INGEST_WORKERS` | 8 × `GONN_THREADS` | Articles being filed at once, across all transit sessions. |
| `GONN_MAX_SESSIONS` | `128` | Concurrent NNTP sessions per service: transit and reader each have this many. Further connections are closed at once. |
| `GONN_METADATA_READERS` | `GONN_THREADS` | Metadata database connections for queries, alongside the single writer. |
| `GONN_WRITE_BATCH` | `256` | Most concurrent article filings, or queue appends for one peer, that share one database transaction. |
| `GONN_OUTBOUND_WINDOW` | `256` | Most `CHECK` commands awaiting a reply on each streaming downstream. A link carries at most this many articles per round trip, and each holds its article in memory until answered. |

All are positive integers.

## Storage figures

| Variable | Default | Meaning |
|---|---|---|
| `GONN_STORAGE_METRICS_INTERVAL` | `1m` | How often the article count of each cycbuff in `gonn stats` is refreshed. A Go duration. |

## Flushing article storage

| Variable | Default | Meaning |
|---|---|---|
| `GONN_SYNC_INTERVAL` | `1s` | Longest time between flushes of each cycbuff. A Go duration such as `500ms`. |
| `GONN_SYNC_BYTES` | `64MiB` | Bytes written to one buffer that trigger an early flush. |
| `GONN_SPOOL_RESERVE` | `64MiB` | Positions reserved ahead of the write position by each cursor update. Capped at a sixteenth of each buffer. |

Sizes take a number and a unit: `KiB`, `MiB`, or `GiB` (`K`, `KB`, `M`, `MB`, `G`, and `GB` mean the same binary units).

A crash can lose articles accepted since the last flush. After a crash, writing resumes at the reserved position, and the oldest articles in the reserved stretch become unavailable. A clean shutdown loses nothing. See [Setting up storage](../handbook/06-storage.md#durability).
