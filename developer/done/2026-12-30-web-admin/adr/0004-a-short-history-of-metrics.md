# 0004 · gonn keeps a short history of its metrics

Status: accepted, 2026-12-30, with the [stories](../user-stories.md), which the operator approved in advance.

## Context

gonn counts since its start and keeps no past. A page with only such totals cannot show whether the feed is slower than yesterday. Prometheus can, but not every site of this size has it.

## Decision

- While the web port is on with `web.admin` or `web.peers`, gonn takes a sample of chosen series every minute: rates from counters, values from gauges, p99 from what the histograms gained in that minute.
- It keeps a value for each minute for 48 hours, and one for each hour for 90 days.
- They are in a SQLite file of their own, `storage/metrics-history.sqlite`, written in one transaction a minute, without a sync to disk each time.
- The number of series has a limit of 1,000. Beyond it, the peers with the least traffic have only the four that the warnings look at, since a peer that takes nothing has the least traffic of all.

## Consequences

- With 20 peers that is about 200 series and 10 to 20 MB.
- The file is a convenience. A crash can lose its last minutes, a damaged file is set aside and a new one begun, and it needs no backup. It never stops the feed.
- A file of its own, since its writes must not wait for those of `metadata.sqlite`, nor hold them up.
- It replaces neither Prometheus nor its alerts. The handbook goes on recommending them.

- The peers' app shows a part of it to each peer: the series of that peer, and totals of the site. The other peers' series are never sent there.

## Not chosen

- **In memory only:** it is gone after each upgrade, when one wants to compare.
- **Asking a Prometheus server:** a setting, a login and a query language for something that the site may not have.
