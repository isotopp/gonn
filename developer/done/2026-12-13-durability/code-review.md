# Durability: final code review

Review of `epic/durability` from its starting commit `4243636` to `b41cc41` (75 commits, 85 files), against the [user stories](user-stories.md), the [ticket plan](tickets.md) with its Notes, and [ADR 0001](adr/0001-consistency-not-durability.md). Two reviewers worked separately: one on the repository's standards, one on the spec.

## Standards

The repository has no separate coding standard. The sources were the package-layering ADR (`developer/done/2026-12-11-package-split/adr/0001-package-layering.md`), `tests/layering_test.go`, the Makefile, the commit style, and the epic's shared definition of done. No concurrency defect was found: the `syncround` hand-over, the spool lock order and the shutdown order were checked.

| # | Finding | Kind | Resolution |
|---|---|---|---|
| S1 | `internal/management/metrics_test.go` tests the unexported `countersText` and `prometheusText`, against "No test reaches into private helpers". | Documented rule; the file worked this way before the epic. | Accepted. The functions are pure renderers and the file's existing practice predates the rule; changing it is test-review work, not this epic's. |
| S2 | `cmd/gonn/free_space.go` holds domain logic and rebuilds outbound's file layout (`filepath.Join(queueRoot, peer, outbound.QueueFile)`). | Judgement (ADR §2, Feature Envy). | Fixed in R-01: outbound reports its queues' paths. |
| S3 | The package-layering ADR's leaf list lacks `admissionstate`, `faults`, `syncround`, `walsync` (and `latency` from before). | Documented, minor. | Fixed in R-01. |
| S4 | `openDB` and the four sync forwarders are duplicated in `metadata` and `queue`; `FileSync`, `Connector` and `CheckpointPages` travel together in both `Options`. | Judgement (Duplicated Code, Data Clumps). | Accepted. Two stores, small and stable; a shared type would couple two packages that the layering keeps apart. |
| S5 | Store names (`"cycbuff:"`, `"metadata"`, `"queue:"`) are built and parsed as strings in five places. | Judgement (Primitive Obsession). | Fixed in R-01: one set of helpers in `admissionstate` builds and parses them. |
| S6 | Loop variable `fs` in `free_space.go` reads like `io/fs`. | Judgement, minor. | Fixed in R-01 with S2. |

## Spec

| # | Finding | Kind | Resolution |
|---|---|---|---|
| P1 | After one failed queue sync, every later reader post gets `441` until a restart, because the failed queue's error comes back from every round and `SyncNow` returns it. US-06: a failed queue "stops queuing for that peer until a restart … admission is not affected". The handbook says the same. | Wrong. | Fixed in R-01: a post waits only on the errors that make it not durable (cycbuffs and metadata); queue failures stop queuing for their peer and are not the post's error. |
| P2 | A failed cursor-reservation sync marks the buffer failed without making it "changed", so on a quiet site the round never reports it: no log line, no `admission:` entry, no `gonn_store_failed`. US-06: "gonn stats shows which store failed … Each failure is logged once." | Wrong. | Fixed in R-01: the buffer reports the failure to the round the way a failed write does (T-08B). |
| P3 | Only filing commits classify metadata write errors; an expiry write failing with `EIO` or `EROFS` does not set `failed` until the next sync fails. T-08: "a metadata write failing with `EIO` or `EROFS`, sets `failed`". | Partial. | Fixed in R-01 for expiry, the other writer that runs without an operator. Storage and group commands return their error to the operator who ran them; the next round's sync still catches a failing disk. |
| P4 | US-07 asks for `gonn_admission_state` with a `reason` label and one series; T-08 specified a `state` label, and all four states are exported at 0 or 1. | Spec inconsistency. | Decided: keep T-08's form. The state is a small fixed set, which suits a label and lets an alert tell 0 from missing; the reason is free text and is in the `admission:` line. US-07 is annotated. |
| P5 | The power-loss VM hard reset in `demo.md` has not been run. | Run on 2026-12-16, see `demo.md`. | Left for the operator, as T-10 allows: it kills the Podman VM without a shutdown. |

No significant scope creep. `gonn_store_failed` comes from T-08B; the checkpoint fallbacks follow the checkpoint decision; the "free space unknown" warning is a small, harmless addition.

## Summary

Standards: six findings, none a defect; the worst is S2, domain logic in `cmd/gonn`. Spec: five findings; the worst is P1, posts refused after one queue failure.

## Resolution

R-01 fixed P1, P2, P3, S2, S3, S5 and S6, merged as `ed9d529` ([report](reports/R-01.md)). `make check` and `make test-race` pass on the merged tree, which is identical to the R-01 branch. The full race run also passed on `b41cc41`, before the fixes. S1 and S4 are accepted as recorded above; P4 is settled in US-07; P5 awaits the operator.

The demo was run at `14e892b`. R-01 changes no behaviour the demo exercises: queue sync failures, reservation sync failures and expiry write failures are not demo steps.
