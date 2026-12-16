# ADR 0001: Layered packages under a thin `cmd/gonn`

Status: accepted (2026-12-11)

## Context

All daemon and command code lives in `package main` (`cmd/gonn`). One `controlServer` value holds every subsystem, and one mutex guards most of their state. The [refactoring review](../refactoring-review.md) found that each feature file mixes a cobra command, a control-socket handler and the domain logic. It also found that the obvious package groups form four import cycles.

## Decision

1. **Layers.** Code moves into `internal/` packages arranged in layers. A package may import only packages in lower layers. From top to bottom:
   - `cmd/gonn`
   - `management`
   - `nntp`
   - `reader` (added by the reader-interface epic)
   - `admission`
   - `outbound`
   - `storage`
   - `site`
   - `peerflow`
   - the leaf packages: `sitefile`, `nntpwire`, `counters`, and the existing `article`, `groups`, `metadata`, `password`, `peers`, `queue`, `spool`, `sqlbatch` and `withdrawal`. Later epics added `latency`, `admissionstate`, `faults`, `syncround` and `walsync`. Leaf packages may import each other; Go rules out cycles among them. `tests/layering_test.go` holds the current list.

   `tests/` (the daemon tests) sits above `cmd/gonn` and may import any package. `web` (the embedded subscription app) is a leaf. A test in the repository checks that the actual imports follow these layers.
2. **`cmd/gonn` is the composition root.** It holds the cobra commands, the control socket and its handlers, and the daemon type that builds the subsystems and runs reload. Domain logic does not stay there.
3. **Each package owns its state and its locks.** The daemon-wide mutex shrinks to guarding what the daemon itself owns: the active configuration and the order of reload steps. A package that needs configuration receives values, or reads a snapshot, and does not take the daemon's lock. Existing lock orders inside storage are kept.
4. **Reload stays prepare, publish, commit.** Each package that reacts to configuration offers a prepare step returning a change it can commit or discard. The daemon prepares them all, writes the file, then commits them all, as `applySiteConfig` does today.
5. **No behaviour change.** The split doesn't change commands, files, output, the protocol or the metrics. Tests may change their imports and how they call code, but not what they expect.
6. **Exported names are only as wide as callers need.** Everything is under `internal/`, so exporting a name doesn't make it public outside the module. Even so, each package exports only what higher layers call.

## Consequences

- The cycles in the review are broken by moving shared pieces down into leaf packages: site files and units, NNTP wire helpers, article headers, and counters. Peer flow becomes its own package, and reader posting moves to `nntp`.
- Daemon tests can import `site`, `sitefile` and `nntpwire`. Most of them can then move to `tests/` as black-box tests.
- The operator-interface epic (configuration override order, keeping YAML comments) changes `site` and `sitefile` instead of code spread over the daemon.
- The steps form a chain, because each step touches the wiring in `cmd/gonn`. Only the leaf extractions can run in parallel.
