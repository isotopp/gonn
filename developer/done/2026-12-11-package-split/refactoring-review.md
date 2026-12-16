# Refactoring review: splitting `cmd/gonn` into packages

Reviewed at `2d7f33a`, the first commit after the move to `cmd/gonn`. A parser-based script (the method was `go/ast`; the script itself is not kept) recorded two things for `cmd/gonn`: which top-level names each file uses from the other files, and which `controlServer` fields and methods each server method touches. The files were grouped into the candidate packages from the improvement plan (`developer/improvement-plan.md`, last at `ba87992`). This review summarises the result.

## Size

There are 47 non-test files and about 9,500 lines in `package main`. `controlServer` has 31 fields and 102 methods, spread over 24 files. 35 of the 48 test files build and run the binary; the rest call functions directly.

## Finding 1: each feature file mixes three layers

Almost every candidate group refers to `controlServer`, `controlRequest` and `runControlCommand` in `control.go`. That's because each feature file holds three things together:

1. the cobra command (`gonn storage buffer retire ...`),
2. the control-socket handler, which is a method on `controlServer`,
3. the domain logic, such as retiring a member.

**Consequence.** A file can't move as a whole. Its domain logic goes to an `internal/` package. Its command and its handler stay in `cmd/gonn` and call that package.

## Finding 2: one mutex guards unrelated state

`controlServer.mu` guards `cfg`, `peers`, `groups`, the outbound queue state, peer flow, and some storage state. The outbound files lock it 15 times, management 4 times, and storage 4 times. In a single package that works. Split into packages, it would mean every package takes a lock that belongs to the daemon.

**Consequence.** Each package must own its state and its lock. The daemon keeps only what is shared: the configuration snapshot that is replaced on `reload`. Code that reads `cfg` under `mu` gets the values it needs passed in, or reads an `atomic.Pointer` snapshot instead.

## Finding 3: the candidate packages form cycles

These are the dependencies between groups, counting names used from another group. Every group also depends on `cmd`, because of Finding 1.

| From | To | Names used |
|---|---|---|
| site | storage | `parseBufferCapacity`, `defaultExpiryTime`, `parseExpiryTime`, `storageMetricsInterval`, `expiryCommand` |
| storage | site | `sitePath`, `replaceYAML` |
| site | nntp, outbound | `maxNNTPSessions`, `outboundStreamWindow` (defaults) |
| admission | nntp | `readNNTPArticle`, `nntpSession`, `readerIdentity`, framing errors, `readerAccessLocked` |
| nntp | admission | `articleAdmission`, transfer dispositions, header helpers |
| outbound | nntp | `splitNNTPToken`, `nntpBufferSize` |
| nntp | outbound | peer flow: `attachInbound`, `beginInbound`, `finishInbound`, `detachInbound`, `readArticleToken` |
| outbound | management | `deliveryCounters`, `counters` |
| management | outbound, admission | delivery results and transfer dispositions, which it counts |

That gives four cycles: site ↔ storage, admission ↔ nntp, nntp ↔ outbound, and outbound ↔ management. Each comes from a small shared piece sitting in the wrong group:

- **Site files and units.** `sitePath`, the atomic file and YAML writers (`atomic.go`), and parsers for sizes and times (`parseBufferCapacity`, `parseExpiryTime`) are used by every layer. They belong in a leaf package that depends on nothing.
- **NNTP wire format.** Reading a dot-stuffed article, token splitting, buffer sizes and framing errors are wire-level helpers, not session logic. They belong in a leaf package that admission, nntp and outbound can all import.
- **Article headers.** `article_headers.go` (`encodedHeader`, `headerContinuation`, `headerPath`, `headerXref`) belongs in the existing `internal/article`.
- **Counters.** `metrics.go` defines the counters (inbound, delivery, outbound, snapshots) that admission and outbound increment. Counting belongs in a leaf. Serving the counters belongs in management.
- **Peer flow.** `peer_flow.go` tracks inbound and outbound links per peer for pause and resume. Both nntp (inbound) and outbound use it. It is its own small package below both.
- **Reader posting.** `reader_post.go` is reader-session behaviour that runs on an `nntpSession`. It belongs in nntp, not admission. Admission then no longer needs the session.
- **Defaults.** Built-in values such as `maxNNTPSessions` and `outboundStreamWindow` should be defined by the package that uses them, and `site` should import that package's constant. Alternatively, `site` defines them and the other packages receive values. The first matches the layering below, because `site` sits above them.

## Finding 4: reload is already prepare/commit

`applySiteConfig` prepares every listener (transit, reader, management, metrics), then publishes the file, then commits. If any step fails, it discards what was prepared. Storage has the same shape (`preparedStorage`). This is a good seam: each package can offer `Prepare(cfg) (Change, error)` with `Commit` and `Discard`, and the daemon runs the sequence. Reload doesn't need a new design.

## Finding 5: the daemon tests reach into the code

The test files that run the binary also call about 50 internal names. The most frequent are `sitePath` (14 uses), `replaceYAML` and `readNNTPArticle` (8 each), `siteFile`, `siteConfig` and `replaceFile` (6 each), and `readSite` and `controlServer` (5 each). Most of these move to the leaf and `site` packages, so the tests can import them. The few that drive daemon internals directly (`storageManager`, `wrapSweeper`, `runDailyExpiry`, `serveSiteWithCertificateChecks`) are really package tests of `storage` or the daemon. They move with their package, or stay in `cmd/gonn`.

## Proposed layering

Each layer may import only layers below it. [ADR 0001](adr/0001-package-layering.md) records this.

```
cmd/gonn            commands, control socket, daemon wiring (reload sequence)
internal/management HTTPS API, subscription app and API, metrics HTTP
internal/nntp       listeners, sessions (transit and reader), reader accounts, reader posting
internal/admission  filing an article: checks, storage, history, queueing, group control messages
internal/outbound   queues, delivery, streaming client
internal/storage    cycbuffs, metabufs, rules, lifecycle, expiry, wrap sweep, storage metrics
internal/site       site.yaml model, load, validate, save; runtime settings
internal/peerflow   per-peer link state, pause and resume
-- leaves --
internal/sitefile   site paths, atomic file and YAML replacement, size and time parsing
internal/nntpwire   article reading, tokens, framing errors, buffer sizes
internal/counters   counters and snapshots
internal/article, groups, metadata, password, peers, queue, spool, sqlbatch, withdrawal (existing)
```

The names are proposals. Two rows are uncertain:

- **outbound vs. management.** Outbound uses `s.counters`. Once counters are a leaf, this goes away.
- **admission vs. outbound.** Admission calls `s.enqueueRetained`, which queues a filed article for peers, so admission depends on outbound. Once the header helpers are in `internal/article`, outbound uses nothing from admission, so the layering above puts outbound below admission. If that turns out wrong, admission can take an enqueue interface instead.

## Risks

- **Behaviour drift.** Moving code that holds locks can change lock order. The lock order is documented in `storage_sequential.go` (control mutex, turn lock, buffer gate) and `expiry.go` (`expiryMu`, then the control mutex). Keep it, and run `make test-race` after each package lands.
- **Performance.** Interfaces at the new seams could add allocations on the per-article path (admission, nntp sessions). Compare `make load` against the baseline after the admission and nntp steps.
- **Merge conflicts.** Every step touches `control.go` and the wiring, so the steps can't run in parallel: they form a chain. The leaf extractions are the exception and can run side by side.
