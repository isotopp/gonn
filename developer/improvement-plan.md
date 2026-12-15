# gonn improvement plan

This plan lists the open work. Finished work is in the git history: the throughput plan of 2026-12-10 (spool group commit, batched SQLite writes, pipelined ingest and delivery, runtime settings, expiry and wrap sweep under load) is in this file as of `0593e98`, the package split is in `developer/done/2026-12-11-package-split/`, the latency percentiles and the load baseline after the split are in `developer/done/2026-12-13-latency-percentiles/`, and the durability epic (one sync round for all stores, synced reader posts, admission states for full and failing disks) is in `developer/done/2026-12-13-durability/`, merged 2026-12-14, and the security-review epic (uniform login cost, hashing-slot waits and limits on sessions that have not logged in, login delays and address lockouts, pending controls in the metadata database, the `checkgroups` script, private key files, the refused blank before a header colon) is in `developer/done/2026-12-13-security-review/`, merged 2026-12-14, and the test-review epic (the race run from 57 minutes to about 4.5, package and failure-path tests, Linux on ext4 and XFS) is in `developer/done/2026-12-13-test-review/`, merged 2026-12-14. Three small items followed on 2026-12-14: package tests for `internal/walsync`; damaged metadata tables, which now fail the store (`SQLITE_CORRUPT` and `SQLITE_NOTADB` count as permanent), stop the start (`metadata.check-at-start`, default true, runs `PRAGMA quick_check`) and are found on a running daemon by `gonn storage check`; and the login waits as reloadable settings, `login.deadline` and `management.login-wait`. Load check (`08c7d42` against `main` at `4a93e85`, three alternating rounds, Apple M5 Max, articles/s, median and range): `load CONNS=1` 22,476 (21,992–22,741) against 22,422 (22,275–22,473), +0.2 %; `load CONNS=4` 26,863 (26,740–27,161) against 27,232 (27,165–27,536), −1.4 %; `relay-load` 10,566 (10,264–10,638) against 10,686 (10,536–10,822), −1.1 %. Nothing on the per-article path changed, so this is within the run-to-run spread. Then articles not queued for a peer: each accepted article that a peer's queue does not take counts in `gonn_outbound_not_queued_total{peer}` and in `outbound <peer> not queued` in `gonn stats`, with an example alert `GonnArticlesNotQueued`; a queue database that cannot be opened because it is corrupt now fails the store (`gonn_store_failed{store="queue:<peer>"}`) and stops queuing for the peer until a restart, instead of warning for every article. Load check against `main` at `254d5a0`, three alternating rounds on a quiet machine, articles/s: `load CONNS=1` 22,425 (22,263–22,426) against 22,468 (22,407–22,633), −0.2 %; `load CONNS=4` 27,345 (26,963–27,572) against 27,459 (25,895–27,832), −0.4 %; `relay-load` 10,614 (10,503–10,694) against 10,494 (10,492–10,722), +1.1 %. The ranges overlap in every row.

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

- **No cgo.** gonn stays on `modernc.org/sqlite`, although SQLite is the ingest bottleneck and `mattn/go-sqlite3` would be faster (2026-12-11). The one exception is `make test-race` on Linux, where Go's race detector needs cgo and a C compiler; the binary and every other target stay `CGO_ENABLED=0` (2026-12-14, test review T-13).
- **Load check before an ingest change.** Before merging a change that touches the ingest path (NNTP transit, admission, filing, the spool, the metadata writes or the sync round), run `make load` and `make relay-load` and compare with the baseline in `developer/done/2026-12-13-latency-percentiles/baseline.md` on the same machine; record the numbers in the epic (decided 2026-12-14 in the test review).
- **No CI for now.** The `Makefile` holds the checks: `make check` before a merge, `make test-race`, `make load` and `make relay-load` (2026-12-11), and `make vulncheck` by hand before a release and after a dependency or Go update, since it needs network access (2026-12-14; see the README).
- **Tests run without disk syncs.** Nearly every test makes a site or a database, and side by side they spent much of `make check` queuing for the disk. The tag `gonnnosync` (`internal/disksync`) turns the syncs off in the tests and the daemons they build; release builds never have it. Real syncs stay covered by `internal/disksync`, `internal/spool` and `internal/walsync`, which `make check` also runs without the tag, by `make test-race` and the load tests, and by `make check SYNC=1` (2026-12-15).
- **No `src/` tree.** Unit tests stay next to their code; black-box tests that build and run the daemon live in `tests/` (2026-12-11).
- **Reviews become epics.** Each epic starts with a review file of ranked findings with file and line references. The operator picks which findings to act on, and those become `user-stories.md`, then `tickets.md`, then worktrees, under the specialization workflow. The review is the planning input; it doesn't replace grilling and approval.

## Order

1. **Epic: operator interface** (`developer/done/2026-12-13-operator-interface/`). Configuration shape and command-line shape together. Done 2026-12-14: sixteen tickets, final review and demo; merged into `main`.
2. **Epic: protocol conformance** (`developer/done/2026-12-13-protocol-conformance/`). Done 2026-12-15: a harness that compares gonn with a test INN (`tests/conformance`), the missing reader commands and `LIST` keywords, `Path` updated on acceptance, group creation times and descriptions, a message of the day, and the differences from INN documented; twenty-one tickets, final review and demo; merged into `main`.
3. **Epic: test review** (`developer/done/2026-12-13-test-review/`). Done 2026-12-14: `make test-race` from 57 minutes to about 4.5 and `make check` to under a minute, package tests for the packages that had only daemon tests, failure-path tests, and a Linux run on ext4 and XFS; thirteen tickets, final review and demo; merged into `main`.
4. **Epic: moderated groups and mail** (`developer/done/2026-12-15-moderated-groups/`). Done 2026-12-15: unapproved articles from peers refused, posts to moderated groups mailed to the moderator (wrapped or plain), approved posts by accounts that moderate, `LIST MODERATORS` and status `m`, post limits per account, and a handout for moderators; ten tickets, final review and demo; merged into `main`.

## Small open items

- `make test-daemon` takes about 40 s, not the test review's target of 30 s. The two login tests that waited out the 20 s login deadline now set `login.deadline` and `management.login-wait` to 2 s (3.6 s and 4.8 s); what is left is spread over the run, with the slowest tests at 9–14 s (the login-delay tests, failure paths and recovery).
- The `gonn` command's control timeout (`internal/control.Timeout`, 5 s) fails daemon tests when more than about 50 run at once (`-parallel 54` and above, found by T-04 of the test review). The Makefile runs 18 at a time, so nothing fails now; a busy production host could hit the same limit with slow commands.
- More than one outbound connection per peer. A deep `GONN_OUTBOUND_WINDOW` gives most of the benefit; a downstream that handles each connection on one thread would still gain.
- A deferral caused by an error on `TAKETHIS` still closes the session, since RFC 4644 has no "retry later" reply for it.
- Mutual TLS for peers: a client certificate per peer, as a stronger peer identity than a login where addresses say nothing (cloud hosting). Low priority, no deadline (decided 2026-12-14 in the security-review grilling, which rejected address allowlists).
- Mutation testing with [Gremlins](https://github.com/go-gremlins/gremlins). The test-review agents checked their new package tests with 5 to 30 hand mutations each; a tool would try every mutation its operators allow and list the survivors. Run it once on `internal/peerflow` (installed with `go install`, not vendored; `GOFLAGS=-mod=vendor`; package tests only, never `tests/`), record the score and the run time, then decide on a `make mutate PKG=...` target (decided 2026-12-14).

## Epics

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

Check gonn against RFC 3977 (NNTP), RFC 4644 (streaming), RFC 4643 (AUTHINFO), RFC 5536 (article format) and RFC 5537 (netnews architecture), and against INN as the reference peer. The test INN at `developer/done/2026-11-29-gonn/inn-relay` is available. Use it for both directions of transit, and compare reader command output with INN's for the same spool. Findings are either deviations to fix or documented differences.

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

Outcome (2026-12-14, `developer/done/2026-12-13-test-review/`): `make test-race` takes 257–269 s and `make check` about 40–55 s on the Apple M5 Max, against 3,436 s and about 240 s at the start. The daemon tests run 18 at a time (`PARALLEL` in the `Makefile`), each test configures its daemon's environment directly, and sites are cloned from a template instead of running `gonn init` (and writing a 1 GiB buffer) per test. Every wait on a daemon goes through one stretched guard or waits on a condition. `nntp`, `management`, `outbound`, `peers`, `password` and `peerflow` have package tests (coverage 55–100%), and the detailed daemon tests they cover moved there; five daemon test names went, each accounted for in `test-list-after.txt`. Failure paths now tested: a metadata batch failing midway, a corrupt queue database, a damaged `site.yaml` or peer file on reload, a corrupt metadata database at start. Two gaps found are in the small items above.

### Moderated groups and mail

Done 2026-12-15: `developer/done/2026-12-15-moderated-groups/`. Refuse unapproved articles from peers (RFC 5537 section 3.7 step 5, a MUST), approved posts from accounts that moderate a group, forwarding to the moderator by mail submission, `LIST MODERATORS` and status `m`, and post limits per account.

### PGP support

Recorded 2026-12-15, after the moderated-groups epic. A theme with probably three epics, on one vendored OpenPGP library and a store for keys:

- Sign the articles readers post here.
- Verify signed articles in general, optional. PGP Moose signatures on approved articles may belong here.
- Verify signed control messages (`X-PGP-Sig`, as INN's `pgpverify` does). One that checks out skips the approval queue.

Questions: where keys come from and who trusts them; which signature formats are still in use (some hierarchies signed with old MD5-based keys, which current GnuPG rejects); which library is pure Go and maintained.

### Further reviews to consider later

- Failure and operations: disk full, a corrupt SQLite file, backup and restore, and upgrades across schema and cursor versions. The handbook now has chapters on these; the review would check that the code does what they say.
- Privacy and retention: what logs, reader accounts and posting identities keep, and for how long.
