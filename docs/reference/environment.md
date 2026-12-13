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

## Syncing the stores

| Variable | Default | Meaning |
|---|---|---|
| `GONN_SYNC_INTERVAL` | `1s` | Time between sync rounds. A Go duration such as `500ms`. |
| `GONN_SYNC_BYTES` | `64MiB` | Bytes written to one cycbuff since its last sync that start a round early. |
| `GONN_SPOOL_RESERVE` | `64MiB` | Positions reserved ahead of the write position by each cursor update. Capped at a sixteenth of each buffer. |

Sizes take a number and a unit: `KiB`, `MiB`, or `GiB` (`K`, `KB`, `M`, `MB`, `G`, and `GB` mean the same binary units).

The daemon writes its stores out together in one sync round. Each round syncs, in this order, every cycbuff written to since the last round (active and retired ones), then `metadata.sqlite`, then every peer queue (`outbound.sqlite`) with commits since the last round. A store without writes is skipped, so an idle site syncs no file. A round runs every `GONN_SYNC_INTERVAL`, and early when one cycbuff has taken `GONN_SYNC_BYTES` since its last sync; an early round syncs every store, not only that cycbuff. Replies to peers do not wait for a round. A reader post does: once it is filed and queued for delivery, it starts a round at once, and gonn answers `240` only after that round has finished, so a confirmed post survives a power loss. Posts that arrive while a round runs share the next one. If the round fails, the post gets `441 Posting temporarily unavailable` and is not confirmed, although it stays filed and a later round may still write it out. This holds for cancels and supersedes sent with `POST` too. A clean shutdown ends with a final round. `gonn stats` counts the rounds and times them and each database sync; see the [metrics reference](metrics.md).

A database sync in a round also copies the database's write-ahead log into the database file (a checkpoint), so commits never wait for one. If rounds stall, a commit checkpoints itself once the log of `metadata.sqlite` reaches about 64 MiB, or a peer queue's about 4 MiB.

Apart from the rounds, each cycbuff syncs itself whenever it writes a new cursor reservation, before it writes beneath it.

An OS crash or a power loss can lose what was written since the last round, in each store, apart from reader posts already answered with `240`. After an unclean stop, writing resumes at the reserved position, and the oldest articles in the reserved stretch become unavailable. See [Setting up storage](../handbook/06-storage.md#durability).
