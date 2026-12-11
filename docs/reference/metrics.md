# Metrics reference

gonn keeps counters from the moment the daemon starts. A restart resets them to zero. They are available as text from `gonn stats` and in the Prometheus text format (version 0.0.4) from `/metrics`. Chapter 11 of the handbook explains what to watch.

## Endpoints

| Where | Settings | Authentication |
|---|---|---|
| `gonn stats` | always | control socket (daemon user) |
| `http://<metrics.address>/metrics` | `metrics.enabled`, `metrics.address` (default `127.0.0.1:9564`) | none |
| `https://<management.address>/metrics` | `management.enabled` and `metrics.token-file` | `Authorization: Bearer <token>` |

The token file is relative to the site directory unless absolute. It is read on every request, so it can be replaced without a reload; surrounding white space is ignored. Without `metrics.token-file`, the HTTPS endpoint returns `404`. With a missing or empty file it returns `503 Metrics unavailable` and logs `metrics token unavailable`. A wrong token gets `401` with `WWW-Authenticate: Bearer realm="gonn metrics"`. Peer management logins cannot read metrics.

## Prometheus series

| Series | Type | Labels | Meaning |
|---|---|---|---|
| `gonn_start_time_seconds` | gauge | | Daemon start time, Unix seconds |
| `gonn_articles_total` | counter | `decision` | Transit articles by decision: `accepted`, `refused`, `rejected`, `deferred` |
| `gonn_accepted_bytes_total` | counter | | Bytes of accepted transit articles |
| `gonn_filing_batches_total` | counter | | Database transactions run by the filing writer |
| `gonn_filing_items_total` | counter | | Filings committed by the writer, including reader posts |
| `gonn_filing_busy_seconds_total` | counter | | Time the filing writer spent running transactions |
| `gonn_spool_syncs_total` | counter | `buffer` | Data syncs of each active cycbuff |
| `gonn_spool_sync_seconds_total` | counter | `buffer` | Time spent in those syncs |
| `gonn_outbound_replies_total` | counter | `peer`, `result` | Replies from each outbound peer: `accepted`, `refused`, `deferred` |
| `gonn_outbound_waiting` | gauge | `peer` | Articles waiting in the peer's queue, not counting transfers in progress |

### Decisions

| `decision` | Transit replies | Meaning |
|---|---|---|
| `accepted` | `235`, `239` | Stored |
| `refused` | `435`, `438` | Already known; counted when the offer is declined |
| `rejected` | `437`, `439` | Transferred but not taken: no carried group, too old, too large, malformed, or Message-ID mismatch |
| `deferred` | `436`, `431`, some `439` | Not taken now; the sender should retry. Storage errors, no matching storage rule, or the same article in transfer from another peer. |

**Reader posts are not counted in `gonn_articles_total` or `gonn_accepted_bytes_total`**, although the series' help text says "offered or posted". They do appear in `gonn_filing_items_total`. A reader post refused as a duplicate Message-ID is counted as `refused`.

### Outbound results

| `result` | Peer replies |
|---|---|
| `accepted` | `235`, `239` |
| `refused` | `435`, `437`, `438`, `439` |
| `deferred` | `436`, `431` |

Series for a peer appear while it has an outbound agreement, and disappear when the agreement is removed. Its reply counters keep their values if the agreement is added again before a restart. `gonn_outbound_waiting` is omitted for a peer whose queue cannot be read; `gonn stats` shows `unknown` with the error.

Spool series appear for every configured cycbuff, retired ones included, until it is removed. Retired cycbuffs receive no writes, so their counters stay still.

## `gonn stats`

```text
gonn is running
transit implicit TLS: 127.0.0.1:1564
transit STARTTLS: 127.0.0.1:1118
reader implicit TLS:
reader STARTTLS:
management HTTPS:
metrics HTTP:
uptime: 7m11s
articles accepted: 2
articles accepted bytes: 578
articles refused: 1
articles rejected: 2
articles deferred: 0
filing batches: 11
filing batch items: 11
filing busy: 3ms
spool default syncs: 8
spool default sync time: 42ms
outbound downstream.example.com accepted: 2
outbound downstream.example.com refused: 0
outbound downstream.example.com deferred: 0
outbound downstream.example.com waiting: 0
storage metabuf default members: default
storage metabuf default articles: 2
storage metabuf default oldest arrived: 2026-12-11T11:26:42Z
...
storage default state: active
storage default capacity bytes: 1073741824
...
```

| Line | Series |
|---|---|
| listener lines | Bound addresses; empty when off |
| `uptime` | now − `gonn_start_time_seconds` |
| `articles accepted`, `refused`, `rejected`, `deferred` | `gonn_articles_total` |
| `articles accepted bytes` | `gonn_accepted_bytes_total` |
| `filing batches` | `gonn_filing_batches_total` |
| `filing batch items` | `gonn_filing_items_total` |
| `filing busy` | `gonn_filing_busy_seconds_total` |
| `spool <buffer> syncs`, `sync time` | `gonn_spool_syncs_total`, `gonn_spool_sync_seconds_total` |
| `outbound <peer> accepted`, `refused`, `deferred` | `gonn_outbound_replies_total` |
| `outbound <peer> waiting` | `gonn_outbound_waiting` |
| `storage ...` | none; see [Storage in `gonn stats`](../handbook/06-storage.md#storage-in-gonn-stats) |

Durations are rounded to the millisecond, uptime to the second.

## See also

- [Monitoring](../handbook/11-monitoring.md)
- [Prometheus examples](../examples/prometheus/)
- [Management API reference](management-api.md)
