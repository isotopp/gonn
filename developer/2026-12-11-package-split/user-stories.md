# Package split

## Problem statement

All of gonn's daemon and command code is one `package main` of about 9,500 lines in `cmd/gonn`. One `controlServer` holds every subsystem, and one mutex guards most of their state. Each feature file mixes a command, a control-socket handler and domain logic. As a result:

- a change to one subsystem means reading the whole daemon;
- a test of one subsystem has to build and run the whole binary;
- the coming epics (security, operator interface, protocol conformance, test review) would each spread their changes over the same files.

The maintainers want the code split into layered packages under `internal/`, with `cmd/gonn` reduced to commands, the control socket and wiring. The black-box daemon tests should move to `tests/`. Nothing an operator or a peer can observe may change. See the [refactoring review](refactoring-review.md) and [ADR 0001](adr/0001-package-layering.md).

## Out of scope

- Any change an operator or peer can observe: commands, flags, files and their formats, log messages, protocol replies, metrics, timing defaults.
- Reshaping configuration and the command line, the override order (YAML < env < option), and keeping YAML comments. Those belong to the operator-interface epic, which builds on this one.
- Latency percentiles and the P1 leftovers. These are separate work items that come after this epic.
- Rewriting test assertions, or deciding which tests to keep. That's the test review epic. This epic only moves tests and changes how they call code.
- New features, performance work, and API polish beyond what the split needs.

## Shared acceptance criteria and definition of done

These apply to every story:

- **No behaviour change.** Tests may change their imports, package clauses and how they call code, but no expected value, status code, output line or timing constant changes. If a test can't be moved without changing what it checks, it stays where it is, and the reason goes in the story's report.
- `make check` passes after every merged ticket.
- `make test-race` passes after each package extraction lands, and at the end of the epic.
- **Performance stays within noise.** `make load` (20,000 articles, 1 and 4 connections) and `make relay-load` stay within 10% of the baseline measured on the epic's starting commit, on the same machine. Check after the admission and nntp stories, and at the end.
- Imports follow ADR 0001. The layering test (US-01) passes.

## US-01 · Layering rule enforced by a test

As a maintainer, a test fails when a package imports a package in a higher layer, so the structure can't decay silently.

- The ADR 0001 layer order is written down once, as data in the test.
- The test runs in `make check`.
- It fails when a package imports a package in a higher layer, and when a package exists that is not in the table. The failure names the package and the import.
- While the split is in progress, packages not yet extracted are allowed. The table grows with each story.

**Completion evidence.** The test passes on the current tree. A temporary import that breaks the layering makes it fail with a message naming both packages; record this check in the report.

## US-02 · Leaf packages that break the cycles

As a maintainer, the helpers that every layer uses live in leaf packages, so the domain packages can be extracted without cycles.

- `internal/sitefile`: site paths, atomic file and YAML replacement (`atomic.go`), and the size and time parsers.
- `internal/nntpwire`: reading a dot-stuffed article, token splitting, framing errors, buffer sizes.
- `internal/counters`: the inbound, delivery and outbound counters and their snapshots.
- The article header helpers move into `internal/article`.
- `cmd/gonn` uses these packages, and its copies are gone.

**Completion evidence.** Package tests for each leaf cover the functions that moved. Move existing tests where they exist; otherwise add tests that pin today's behaviour, such as the capacity strings that parse and those that are refused, and dot-unstuffing and framing errors. `make check` passes.

## US-03 · Site configuration package

As a maintainer, `site.yaml` loading, validation and saving, and the runtime settings from the environment, live in `internal/site`, with no reference to the daemon.

- `siteConfig` and its parts, `readSite`, validation, `initSite`'s file creation, and `runtimeSettingsFromEnv` move.
- Built-in defaults come from the packages that own them (ADR 0001).
- Daemon tests that only needed `readSite`, `siteConfig` or `sitePath` import `site` or `sitefile` instead.

**Completion evidence.** Package tests for loading, validation errors and runtime settings, moved from `runtime_settings_test.go` and the site tests in `cmd/gonn`. `make check` passes.

## US-04 · Storage package

As a maintainer, article storage lives in `internal/storage` and owns its locks: cycbuffs, metabufs, rules, the lifecycle (sync, retire, drain, remove), expiry, the wrap sweep, the ring horizon and storage metrics.

- The storage commands' handlers in `cmd/gonn` call the package's API. The storage state no longer relies on the daemon's mutex.
- The documented lock order is kept and stated in the package documentation, adjusted only where the daemon mutex is replaced by the package's own lock.

**Completion evidence.** The storage, metabuf, retire, removal, wrap sweep, ring horizon, expiry and storage metrics tests pass, as package tests where they no longer need a running daemon. `make test-race` passes.

## US-05 · Peer flow and outbound packages

As a maintainer, per-peer link state (`internal/peerflow`) and delivery to peers (`internal/outbound`) are packages with their own locks.

- Pause, resume and purge, queue wakeups, streaming delivery and the delivery counters keep their behaviour.

**Completion evidence.** The outbound queue, delivery, retry, streaming and peer flow tests pass. `make test-race` and `make relay-load` meet the shared criteria.

## US-06 · Admission package

As a maintainer, filing an article lives in `internal/admission`: checks, storage, history, queueing for peers, and group control messages. It has no reference to NNTP sessions.

**Completion evidence.** The admission, supersedes, withdrawal, control message and group number tests pass. `make load` meets the shared criterion.

## US-07 · NNTP package

As a maintainer, listeners and sessions (transit and reader), reader accounts and reader posting live in `internal/nntp`.

- Listener reload keeps its prepare/commit form.
- `reader_post.go` moves here from the admission group.

**Completion evidence.** The transit, streaming, IHAVE, reader, reader post, reader cancel and overview tests pass. `make load` meets the shared criterion.

## US-08 · Management package

As a maintainer, the HTTPS management API, the subscription app and API, and the metrics HTTP endpoints live in `internal/management`. The web assets still come from `gonn/web`.

**Completion evidence.** The management, management app, subscription, subscription recovery and metrics tests pass.

## US-09 · Thin `cmd/gonn`

As a maintainer, `cmd/gonn` holds only commands, the control socket with its handlers, and the daemon type that wires the packages together and runs reload as prepare, publish, commit.

- The daemon's own mutex guards only the daemon's own state (ADR 0001, point 3).
- `cmd/gonn` has no domain logic left. Each remaining file is a command, a handler or wiring.

**Completion evidence.** A list of the files left in `cmd/gonn`, with what each holds, in the final report. Reload tests (all-or-nothing on failure) pass. `make test-race` passes.

## US-10 · Daemon tests in `tests/`

As a maintainer, tests that build and run the binary live in `tests/`, use only the binary and the exported packages, and run with `make test`. Fast package tests can be run separately.

- Tests that still need daemon internals stay in `cmd/gonn`. Each one is listed in the report with the reason.
- The Makefile gets `test-daemon` (only `tests/`). `test-internal` keeps running the package tests.

**Completion evidence.** The list of tests that moved and those that stayed, and `make check` and `make test-race` passing. Report the time of `make test-internal` against `make test`.

## Decisions

Approved as a whole set on 2026-12-11, with the proposed answers to the open questions:

1. Package names as in ADR 0001.
2. A 10% tolerance for performance noise.
3. Design snags are decided during implementation, recorded in the ADR or the tickets, and reported afterwards. Scope changes still need approval.

## Notes

- After the leaves (US-02), the stories form a chain, because each extraction changes the wiring in `cmd/gonn`. Expect little parallel work: US-02's three leaves can run in parallel, and US-03 with them, since `site` depends only on leaves. After that it is one story at a time.
- US-01 comes first, so every later story is checked against the layering as it lands.
- The order US-04 (storage) → US-05 (outbound) → US-06 (admission) → US-07 (nntp) → US-08 (management) follows the layers from the bottom up. Each package then depends only on packages that already exist.
