# ADR 0001: Keep cycbuffs; no NATS JetStream article storage for now

**Status:** Accepted, 2026-12-13

## Context

NATS JetStream, embedded in the gonn process, was examined as a replacement for cycbuffs and metabufs. The model maps onto gonn's well:

| gonn | JetStream |
|---|---|
| Metabuf | One stream with limits retention, `MaxBytes`, and discard-old: oldest first, like a ring |
| Storage token | Stream sequence number. Sequence numbers only increase and are never reused, so a stale token cannot resolve to newer bytes. |
| Ring horizon, wrap sweep | The stream's first sequence number |
| Add or retire a member | Change `MaxBytes` while the stream runs |
| Withdrawal | Delete one message by sequence number |

Message-ID lookup, group numbers, and overview would stay in SQLite. Each stream would use one subject, so JetStream keeps no per-article subject index. The server is pure Go and runs in-process without a listener (`DontListen`), so it does not conflict with the decision against cgo.

## Decision

gonn keeps its own cycbuff spool and metabufs. JetStream is not a target backend. It may be reconsidered, but the bias is against it, for these reasons:

1. **Weaker single-node durability.** JetStream's default `sync_interval` is two minutes, and it counts on replication within a cluster for safety. gonn syncs every second or every 64 MiB, and its reserved cursor bounds what a crash can lose. `sync_interval: always` is documented as dropping to a few hundred messages per second, against about 22,000 articles/s for gonn. The setting applies to the whole server, not per stream.
2. **Correctness record.** Jepsen's analysis of NATS 2.12.1 (December 2025) found lost acknowledged writes, and corruption of `.blk` files that went undetected on minority nodes. A single-node gonn has no replica to recover from.
3. **It undoes metabufs.** Most of the metabuf design ([ADR](../../2026-12-10-cycbuff-metabufs/adr/0001-sequential-metabufs.md)) would become redundant. Spreading one site's storage over several disks gets harder, because the embedded server has a single store directory.
4. **A different operator model.** Preallocated files with a fixed disk footprint would become block files of 8 to 16 MB that grow and shrink. Withdrawals would leave interior deletes, which become a memory cost at scale. The buffer commands and the storage and backup chapters of the handbook would change.
5. **Payload limits.** `max_payload` defaults to 1 MB; it can go to 64 MB, but NATS recommends 8 MB or less. Admission would have to enforce whatever limit the server is set to.
6. **Cost against gain.** The change would add the nats-server module tree to replace about 650 lines of `internal/spool` and part of `internal/storage`, code whose crash behavior is already understood and tested.

## When to revisit

JetStream's real strength is replication over Raft: one site's storage spread across several machines. gonn gets redundancy from NNTP peering between independent sites instead. Reconsider JetStream only if one site needs replicated storage for high availability, and then:

- as an optional backend behind a storage interface, with cycbuffs remaining the default (today about 20 call sites, mostly in `internal/storage` and `internal/metadata`, use the spool directly);
- only after the failure scenarios from Jepsen's report pass on the nats-server version in use, with the sync setting gonn would ship.

## Sources

- NATS docs: [`sync_interval`](https://docs.nats.io/reference/config/jetstream/sync_interval), [server configuration](https://docs.nats.io/running-a-nats-service/configuration)
- [Jepsen: NATS 2.12.1](https://jepsen.io/analyses/nats-2.12.1) and [Synadia's response](https://www.synadia.com/blog/jepsen-nats-2-12-1)
- [Synadia: high interior deletes](https://www.synadia.com/insights/checks/nats-high-interior-deletes-on-stream)
- [nats-server issue #5174](https://github.com/nats-io/nats-server/issues/5174) (`DontListen` also disables cluster listeners)
