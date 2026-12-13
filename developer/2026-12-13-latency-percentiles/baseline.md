# Latency percentiles and the load baseline

Item 1 of the improvement plan, done on 2026-12-13 without a review, as the plan allowed.

## What was added

- `internal/latency`: a fixed-bucket histogram (1-2-5 series from 10 µs to 50 s), atomic and allocation-free on the article path, with a `histogram_quantile`-style estimate.
- Timed: transit replies per command (`ihave`, `check`, `takethis`), each filing batch, each cycbuff sync, and the outbound round trip per peer and command.
- Prometheus: `gonn_transit_reply_duration_seconds`, `gonn_filing_batch_duration_seconds`, `gonn_spool_sync_duration_seconds`, `gonn_outbound_round_trip_seconds`. The existing counters are unchanged.
- `gonn stats`: a p50 and a p99 line for each of them.

What each histogram measures, from where to where, is in `docs/reference/metrics.md#latency-histograms`.

## Load baseline

The last baseline was taken on the package split's starting commit. This one is the first after the split, and it also shows what the timing costs.

- Machine: Apple M5 Max (Mac17,7), 18 cores, 128 GiB, macOS 27.2.1, internal SSD, Go 1.27.4.
- Base: `main` at `d6cc97a`. New: this change on top of it.
- `make load CONNS=1`, `make load CONNS=4` and `make relay-load` (four connections), 20,000 articles of about 2 KiB each, TLS on loopback.
- Five rounds, base and new alternating in each round, so drift in the machine hits both alike.

| Run | Base median (range) | New median (range) | Change |
|---|---|---|---|
| `load CONNS=1` | 22,536 (22,358–23,144) | 22,993 (21,958–23,540) | +2.0 % |
| `load CONNS=4` | 27,690 (26,818–27,844) | 27,124 (26,322–27,586) | −2.0 % |
| `relay-load` | 11,057 (10,546–11,125) | 10,896 (10,177–11,113) | −1.5 % |

In articles per second. The ranges overlap in every row, so the timing costs nothing measurable.

### Latency in a relay run

From the last new relay run (11,113 articles/s). "origin" feeds the articles and relays them to "relay".

| | p50 | p99 |
|---|---|---|
| origin: inbound `takethis` reply | 14.7 ms | 42.3 ms |
| origin: filing batch | 3.38 ms | 8.66 ms |
| origin: cycbuff sync | 5 ms | 9.9 ms |
| origin → relay: `check` round trip | 6.28 ms | 17.7 ms |
| origin → relay: `takethis` round trip | 6.43 ms | 18.7 ms |
| relay: inbound `check` reply | 6.63 µs | 1.6 ms |
| relay: inbound `takethis` reply | 3.36 ms | 7.94 ms |
| relay: filing batch | 1.07 ms | 3.94 ms |
| relay: cycbuff sync | 7.5 ms | 9.95 ms |

At the origin, the feeder's four connections keep far more articles in flight than one ingest pass can take, so a `takethis` reply waits for an ingest worker and behind earlier replies. That is why its p50 is several filing batches long. The sync p99 values just under 10 ms are estimates inside the 5–10 ms bucket, and the `check` p50 below 10 µs is interpolated inside the first bucket.
