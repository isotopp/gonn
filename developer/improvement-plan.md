# gonn improvement plan

This plan lists the open work. Finished work is in the git history: the throughput plan of 2026-12-10 (spool group commit, batched SQLite writes, pipelined ingest and delivery, runtime settings, expiry and wrap sweep under load) is in this file as of `0593e98`, the package split is in `developer/2026-12-11-package-split/`, the latency percentiles and the load baseline after the split are in `developer/2026-12-13-latency-percentiles/`, and the durability epic (one sync round for all stores, synced reader posts, admission states for full and failing disks) is in `developer/2026-12-13-durability/`, merged 2026-12-14.

## What gonn is

gonn is a single-binary Usenet transit and reader server in the style of INN. It:

- accepts peer feeds over TLS NNTP (`IHAVE`, and streaming `CHECK`/`TAKETHIS`) on the transit listeners,
- stores article bodies in INN-style fixed-size cyclic buffers (`internal/spool`, `*.cycbuff`),
- keeps history, header caches, group numbering and post ownership in one SQLite database (`internal/metadata`, `storage/metadata.sqlite`, pure-Go `modernc.org/sqlite`),
- queues each accepted article for every matching outbound peer in a per-peer SQLite queue (`internal/queue`, `peers/<name>/outbound.sqlite`),
- pushes queued articles to downstream peers (`internal/outbound`),
- serves authenticated readers (`GROUP`, `OVER`, `ARTICLE`, `POST`, cancel and supersede),
- is administered through a Unix control socket and an HTTPS management API with a small web app.

## Decisions

- **No cgo.** gonn stays on `modernc.org/sqlite`, although SQLite is the ingest bottleneck and `mattn/go-sqlite3` would be faster (2026-12-11).
- **No CI for now.** The `Makefile` holds the checks: `make check` before a merge, `make test-race`, `make load` and `make relay-load` (2026-12-11), and `make vulncheck` by hand before a release and after a dependency or Go update, since it needs network access (2026-12-14; see the README).
- **No `src/` tree.** Unit tests stay next to their code; black-box tests that build and run the daemon live in `tests/` (2026-12-11).
- **Reviews become epics.** Each epic starts with a review file of ranked findings with file and line references. The operator picks which findings to act on, and those become `user-stories.md`, then `tickets.md`, then worktrees, under the specialization workflow. The review is the planning input; it doesn't replace grilling and approval.

## Order

1. **Epic: security review** (`developer/2026-12-13-security-review/`). Review written 2026-12-13; awaiting the operator's pick of findings.
2. **Epic: operator interface** (`developer/2026-12-13-operator-interface/`). Configuration shape and command-line shape together. Review written 2026-12-13; awaiting the operator's pick of findings.
3. **Epic: protocol conformance** (`developer/2026-12-13-protocol-conformance/`). Static review and the test-INN setup (`inn-setup.md`) written 2026-12-13; the comparison runs wait for that setup.
4. **Epic: test review** (`developer/2026-12-13-test-review/`). Last, because the epics before it change the tests. Review written 2026-12-13; awaiting the operator's pick of findings.

## Small open items

- From the package split's code review: a shared control-protocol package for `cmd/gonn` and `tests/` instead of copies in `tests/cmd_copies_test.go`, and package tests for `internal/peerflow`. Both are findings of the test review and are done there (decided 2026-12-13).
- More than one outbound connection per peer. A deep `GONN_OUTBOUND_WINDOW` gives most of the benefit; a downstream that handles each connection on one thread would still gain.
- A deferral caused by an error on `TAKETHIS` still closes the session, since RFC 4644 has no "retry later" reply for it.
- Mutual TLS for peers: a client certificate per peer, as a stronger peer identity than a login where addresses say nothing (cloud hosting). Low priority, no deadline (decided 2026-12-14 in the security-review grilling, which rejected address allowlists).

## Epics

### Security review

Threat model: an internet-facing Usenet server with transit peers and readers.

- Transit and reader listeners: authentication brute force (`maxNNTPAuth`), session and pipeline limits, article size, slow or stalled clients, many connections from one address.
- The management HTTPS API and the subscription app: peer logins, which peer can see and change what, and the content security policy.
- The metrics listeners. The plain-HTTP one has no authentication: what does it reveal?
- Article handling: header injection, `Path` and `Xref` handling, control messages, cancel, supersedes and owner withdrawal (who can remove whose article), crosspost limits.
- Reader posting identity and its privacy. Reader passwords are Argon2id hashes: check their parameters.
- Files: site directory modes, operator-supplied paths in commands (`peer outbound set ../outside` is already tested), the control socket's permissions.
- TLS: versions, ciphers, certificate reload, outbound verification (`tls-mode`, `tls-ca`).
- Dependencies: `govulncheck` over the vendor tree.

### Operator interface (configuration and command line)

Goal: one orthogonal shape. Every runtime setting has a `site.yaml` key, a `GONN_*` environment variable and a command-line flag. The flag overrides the variable, and the variable overrides `site.yaml`. Variables that only tests use (`GONN_LOAD_*`, `GONN_TEST_DAEMON_RACE`, `GONN_RECOVERY_PROBE_*`) stay out.

**Finding: the override rule isn't implemented, because the sets don't overlap.** The ten runtime variables (`GONN_THREADS`, `GONN_INGEST_WORKERS`, `GONN_MAX_SESSIONS`, `GONN_METADATA_READERS`, `GONN_WRITE_BATCH`, `GONN_SYNC_INTERVAL`, `GONN_SYNC_BYTES`, `GONN_SPOOL_RESERVE`, `GONN_OUTBOUND_WINDOW`, `GONN_STORAGE_METRICS_INTERVAL`) exist only as variables. `site.yaml` keys such as `max-bytes` and `expire-at` have no variable. `serve` has no flags apart from `--site`. So nothing can override anything today. **Decided 2026-12-11: the rule is wanted. A flag beats an environment variable, and a variable beats `site.yaml`.** The epic adds the missing forms, implements the rule once, logs where each effective value came from, and says which settings `reload` applies and which need a restart.

**Files. Decided 2026-12-11: the YAML structure stays as it is.** That means `site.yaml`, `groups.yaml`, `storage.yaml` with its staged `storage-proposed.yaml`, `readers.yaml`, and a directory per peer. New settings go into `site.yaml`. **Decided 2026-12-11: keep comments.** Commands that save a YAML file must keep the operator's comments. Today `operator config set` and the other writers rewrite the file and lose them. `go.yaml.in/yaml/v3` keeps head, line and foot comments on `yaml.Node`. A writer can decode the file into a node tree, change only the values it touches, and encode the tree again.

**Command line.** The tree is mostly noun-verb (`peer outbound set`, `storage buffer add`), with some uneven spots to review:

- `stats` and `reload` sit at the top level, but `expire` is under `operator`.
- `group` and `controlmsg` are under `operator`, but `peer`, `storage` and `user` are top-level.
- `gonn user` manages reader accounts, while `peer user` manages a peer's management logins. Would `reader` be a clearer name?
- The commands say `buffer`; the docs say cycbuff.
- Output: is there a machine-readable form? Do exit codes mean the same thing everywhere? Do destructive commands (`peer purge`, `storage buffer drain` and `remove`, `user remove`) ask for confirmation?
- Help text, and whether `docs/reference/cli.md` matches the code.

A renamed command keeps its old name as a deprecated alias for one release.

### Protocol conformance

Check gonn against RFC 3977 (NNTP), RFC 4644 (streaming), RFC 4643 (AUTHINFO), RFC 5536 (article format) and RFC 5537 (netnews architecture), and against INN as the reference peer. The test INN at `developer/2026-11-29-gonn/inn-relay` is available. Use it for both directions of transit, and compare reader command output with INN's for the same spool. Findings are either deviations to fix or documented differences.

### Test review

Questions:

- Is the split into fast (`internal/`, `make test-internal`), daemon (`tests/`), race and load tests right?
- Can the full race run come down from about 15 minutes? (Superseded by the goal below.)

Goal, set by the operator on 2026-12-14: **bring `make test-race` down by a factor of 10, to about 5 minutes.** In the security-review epic it took 49 minutes (`gonn/tests` 2,910 s, T-02) and 55 minutes (3,295 s, T-03) on an Apple M5 Max. Almost all of that is `tests/`, where 150 daemon tests build and start race-built daemons one after another; only one test file calls `t.Parallel()`. Leads to measure first:

- Run the daemon tests in parallel, with one site and free ports per test.
- Build each race-built binary once per run, not per test or per package.
- Find the slowest tests with `go test -json` and replace fixed waits and long timeouts with waits on a log line or a state change.
- Move tests that need no daemon to package tests (the question above).
- Split the run, if needed: race-built daemons for the tests that exercise concurrency, a plain daemon for the rest.

Done means a measured run of at most about 5 minutes with no test dropped, and the Makefile's estimate updated.
- Which daemon tests could become package tests?
- Do fixed waits cause flakiness?
- Coverage gaps, especially recovery and failure paths: disk full, a corrupt database, a failed sync.

### Further reviews to consider later

- Failure and operations: disk full, a corrupt SQLite file, backup and restore, and upgrades across schema and cursor versions. The handbook now has chapters on these; the review would check that the code does what they say.
- Privacy and retention: what logs, reader accounts and posting identities keep, and for how long.
