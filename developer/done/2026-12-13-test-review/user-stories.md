# Test review: user stories

Planning input: [test-review.md](test-review.md) (findings T1–T8, 2026-12-13) and the operator's goal of 2026-12-14 in the improvement plan (`developer/improvement-plan.md`, last at `ba87992`): bring `make test-race` down by a factor of 10.

## Problem statement

The developer (operator and agents) runs `make check` before every merge and `make test-race` on tickets that touch concurrency. In the security-review epic the race run took 49 and 55 minutes on an Apple M5 Max, almost all of it in `tests/`, where about 150 daemon tests start daemons one after another. A run that long is skipped or blocks a ticket for an hour. The daemon tests also stretch some fixed deadlines for race-built daemons and not others, so timing failures can appear when the machine is busy. Several packages (`management`, `outbound`, `peers`, `nntp`, `password`, `peerflow`) are tested only through the daemon, and some failure paths are not tested at all. The developer needs a race run of about 5 minutes that drops no test, waits that do not depend on machine speed, and package tests where the daemon tests are the only check today.

## Out of scope

- CI of any kind (decision 2026-12-11). The checks stay `make` targets.
- cgo SQLite drivers (decision 2026-12-11).
- Changes to production behaviour, except seams that tests need (a small interface for fault injection, a shared control-protocol package). Bugs that the new tests find are fixed in the ticket that finds them only when the fix is small; otherwise they go to the improvement plan.
- Disk-full and failing-disk paths of the spool and the admission states: the durability epic tested them (`tests/admission_state_test.go`, `tests/cycbuff_write_failure_test.go`, `internal/spool/write_failure_test.go`).
- A new load baseline: `developer/2026-12-13-latency-percentiles/baseline.md` records one after the package split. This epic only links it from the merge checklist.
- Protocol conformance tests against INN (protocol-conformance epic).

## US-01 · The race run takes about 5 minutes

As the developer, I run `make test-race` on a ticket and get the result in about 5 minutes instead of about 50, with every test that runs today still running under the race detector.

Acceptance criteria:

- `make test-race` passes in at most about 5 minutes wall time on the Apple M5 Max, measured on the merged result and recorded with machine, revision and the per-package times.
- No test is dropped or skipped that runs today. The list of test names from `go test -list` (all packages, with and without `GONN_TEST_DAEMON_RACE=1` and `-tags gonnfaults`) before and after the epic is compared, and every removed name is accounted for by a moved or renamed test.
- Tests that exercise the daemon's concurrency (ingest, streaming, outbound, sync rounds, storage lifecycle) still run against a race-built daemon.
- `make test-daemon` also comes down, target under 30 s.

## US-02 · Daemon tests run in parallel

As the developer, I see the daemon tests run side by side, each with its own site, ports and environment, so that the package's time is set by the slowest tests, not their sum.

Acceptance criteria:

- Every daemon test in `tests/` calls `t.Parallel()`, except the ones listed in one place with the reason each needs the machine to itself (for example the load tests and tests that set process-wide environment).
- No test sets process-wide environment for the daemon it starts; environment goes to the child process.
- Running `go test -race -count=3 ./tests/...` passes on the M5 Max, and under `-cpu`/`-parallel` settings that load the machine more than a normal run.

## US-03 · Tests wait on conditions, not on durations

As the developer, I don't see daemon tests fail because a machine is slow or busy, and I don't wait on sleeps that a fast machine doesn't need.

Acceptance criteria:

- Every client deadline, timeout and wait on a test daemon in `tests/` goes through one helper, which stretches it for race-built daemons. No bare fixed deadline is left (checked by a grep recorded in the ticket report).
- Sleeps that assume the daemon has finished something (`settle` in `tests/storage_retire_test.go`, and any others found) become waits on an observable condition, such as a `stats` line, a log line or a listing.
- Intended pacing sleeps stay and carry a comment saying why.

## US-04 · Packages tested only through the daemon get package tests

As the developer, I can change `nntp`, `management`, `outbound`, `peers`, `password` and `peerflow` and get fast package tests for the detailed cases, while the daemon tests keep one end-to-end test per path.

Acceptance criteria:

- `password`: hash/verify round trips, rejection of malformed verifiers, and a known-answer vector.
- `peers`: registry loading and validation cases.
- `peerflow`: package tests of its public interface.
- `nntp`: command parsing, capability lists, the auth state machine and reply codes over a `net.Pipe`, with fake collaborators.
- `management`: the subscription API and the authentication paths over `httptest` with a fake daemon.
- `outbound`: the streaming and IHAVE reply state machines against a scripted fake peer.
- Detailed daemon tests that the package tests now cover are moved, not duplicated; each moved case is listed in the ticket report. Coverage per package before and after is recorded.

## US-05 · Remaining failure paths are tested

As the developer, I know what gonn does when a database or a configuration file goes bad, because a test says so.

Acceptance criteria:

- A metadata write that fails in the middle of a batch leaves no partial filing visible, and the spool cursor stays consistent.
- An outbound queue database that fails does not refuse the article; the failure is logged and counted.
- An unreadable or corrupt `site.yaml` or peer file on `reload` keeps the old configuration.
- A corrupt SQLite file at startup makes the daemon refuse to start with a clear message, and it does not create a new empty database.
- Where a test finds that gonn does something else, the ticket either fixes it (small fix) or records it in the improvement plan and marks the test as an expected failure with a reference.

## US-06 · One control-protocol package for the CLI and the tests

As the developer, I change the control protocol in one place, and the black-box tests speak the same code as `cmd/gonn`.

Acceptance criteria:

- An internal package holds the control-protocol client code that `cmd/gonn` and `tests/` both use.
- `tests/cmd_copies_test.go` is gone.
- `gonn` control commands behave as before (existing daemon tests pass unchanged in what they check).

## US-07 · The make targets and checklist describe what they do

As the developer, I can tell from `make help` how long each test target takes and when to run the load tests.

Acceptance criteria:

- The `test`, `test-daemon` and `test-race` descriptions in the `Makefile` give measured times and name the machine.
- The merge checklist (where the project keeps it) says to run `make load` and compare against the recorded baseline when a change touches the ingest path, and links `developer/2026-12-13-latency-percentiles/baseline.md`.
- The improvement plan's test-review section records the outcome and moves the epic to finished work.

## Shared acceptance criteria and definition of done

- Code tickets follow TDD where they add behaviour or seams; refactors of tests keep them green at every commit.
- `make check` passes on every ticket and on the merged result; `make test-race` passes on the merged result of every ticket that changes `tests/` or concurrency, and its time is recorded.
- Each ticket commits a report in `reports/` with the evidence for its criteria.
- Measured numbers come from real runs on the integration branch, with machine and revision.

## Decisions

The operator approved the story set on 2026-12-14, with these answers as proposed.

- **Q1. Is "about 5 minutes" a hard limit?** Proposed: aim for at most 5 minutes; if the measured floor after US-02 and US-03 is above it (for example one test that takes 4 minutes on its own under race), the ticket report shows where the time goes and proposes the next step, and the epic still merges if the run is at least 5× faster. Reason: the factor of 10 is a goal set before measuring.
- **Q2. A plain daemon for tests that don't exercise concurrency?** Proposed: only if US-02 does not reach the goal on its own. Reason: it halves race coverage of the daemon for the tests it touches.

## Notes

- Findings T1 and T4 assumed one serial package of 81 tests; since then the security and durability epics added tests (about 150 now), so the measurements are retaken at the start of the epic on the merged main.
- Running tests in parallel will surface timing bugs; US-02 and US-03 are planned together for that reason.
