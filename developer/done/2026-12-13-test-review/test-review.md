# Test review

Review date: 2026-12-13, at commit `524d0e6`. The questions come from the "Test review"
section of
the improvement plan (`developer/improvement-plan.md`, last at `ba87992`).
The plan puts this epic last, after the package split, which is now
merged.

This is the planning input for the epic. The operator picks which
findings to act on, and those become `user-stories.md`.

## Measurements (2026-12-13, Apple Silicon Mac, `524d0e6`)

| Run | Result |
|---|---|
| `go test -cover ./internal/...` | 4.6 s wall, all pass |
| `go test ./tests/...` (`make test-daemon`) | 87.5 s wall, 81 top-level tests, all pass |
| Sum of the daemon tests' own times | 83.8 s, so the package runs almost entirely serially |
| `make test-race` | about 15 minutes (improvement plan; not rerun) |

Slowest daemon tests: `TestSubscriptionAPISerializesConditionalUpdatesAndRoutesNewArrivals`
4.1 s, `TestOutboundStreamingCorrelatesPipelineResponses` 3.2 s,
`TestOutboundIHAVESettlesOnlyTerminalResponses` 2.7 s,
`TestRetiringMembersWhileFeedsFile` 2.6 s,
`TestHTTPSPeerManagementAuthorization` 2.6 s. Nothing dominates: the
time is spread over many tests of 0.5–2.5 s each.

Statement coverage of the internal package tests alone, without the
daemon tests:

| Package | Coverage | Package | Coverage |
|---|---:|---|---:|
| counters | 100% | metadata | 65.6% |
| nntpwire | 100% | groups | 60.0% |
| sitefile | 87.7% | storage | 48.9% |
| sqlbatch | 85.2% | withdrawal | 42.5% |
| site | 82.4% | admission | 32.4% |
| spool | 77.6% | nntp | 16.4% |
| queue | 73.9% | peers | 9.8% |
| article | 72.0% | outbound | 8.5% |
| | | management | 2.3% |
| | | password, peerflow | no tests |

## Findings

### T1. The daemon tests run one at a time

There is one `t.Parallel()` in `tests/` and none in `internal/`. Each
daemon test starts its own daemon in its own temporary site, on port 0,
so most could run in parallel. The 87 s run is the sum of the tests; with
`t.Parallel()` it should come down to roughly the slowest few tests plus
the build. The race run is slow for the same reason: about 6× per test,
added up serially.

Proposal: mark the daemon tests parallel, except those that need
exclusive resources. List those first: the load tests, the recovery
trace test on Linux, and any test that sets process-wide environment.
Then measure `make test-daemon` and `make test-race` again. Target:
under 30 s and under 5 minutes.

### T2. The make target descriptions are out of date

`Makefile` says `test-daemon` takes "several minutes"; it takes 1.5.
After T1, update the descriptions with measured numbers, and say on
what machine they were measured.

### T3. Race-built daemons need stretched waits

`tests/control_test.go:86-90` says race-built daemons "are too slow for
the fixed client deadlines in several tests". `daemonWait`
(`:290-298`) multiplies some waits by 6, but only where a test calls it.
The tests that build with fixed deadlines and don't call it are the
flakiness risk. Proposal: find every fixed client deadline and timeout
in `tests/`, and route each through one helper. Better still, wait on
a condition instead of a duration.

### T4. Fixed sleeps that are not polls

Most `time.Sleep` calls in tests sit inside poll loops, which is fine.
Two do not:

- `tests/storage_retire_test.go:137`: `settle` sleeps 200 ms
  (stretched by `daemonWait`) and then assumes the daemon has finished.
- `tests/storage_metabuf_add_test.go:49`: a 10 ms pacing sleep in a
  racing filer. That one is intended.

Proposal: replace `settle` with a wait on an observable condition,
such as a `stats` line or the buffer list.

### T5. Which daemon tests could be package tests

Coverage is low in `management`, `outbound`, `peers` and `nntp`, because
their behaviour is tested only through the daemon. The package split
made package tests possible. Candidates, with the package interface
they would cover:

- `nntp`: command parsing, capability lists, the auth state machine
  and reply codes over a `net.Pipe`, with fake `Access` and `Admission`.
  This is also where the conformance epic's fixes will want unit tests.
- `management`: the subscription API and the authentication paths over
  `httptest`, with a fake `Daemon`. The security epic's S1–S3 fixes
  need these.
- `outbound`: the streaming and IHAVE reply state machines against a
  scripted fake peer. `TestOutboundStreamingCorrelatesPipelineResponses`
  and `TestOutboundIHAVESettlesOnlyTerminalResponses` are the slowest
  daemon tests and test exactly that.
- `peers`: registry loading and validation, which is pure.
- `password`: no tests at all; it needs at least hash/verify round
  trips, rejection of malformed verifiers, and a known-answer vector.
- `peerflow`: no package tests (a follow-up from the package-split
  review).

Keep a daemon test for each end-to-end path. Move only the detailed
cases.

### T6. Failure paths are not tested

Nothing in the tests mentions disk full, `ENOSPC`, or a corrupt
database. The handbook has chapters on these situations, and the
improvement plan lists "failure and operations" as a later review.
Proposal, as package tests with fault injection behind a small
interface:

- the spool write or sync fails: the article is refused with a deferral
  code, and no token is recorded;
- a metadata write fails in the middle of a batch: no partial filing is
  visible, and the spool cursor stays consistent;
- an outbound queue database fails: the article is still accepted, the
  failure is logged and counted (`internal/outbound/queue.go:116-129`);
- `site.yaml` or a peer file is unreadable or corrupt on `reload`: the
  old configuration stays (partly tested already);
- a corrupt SQLite file at startup: the daemon refuses to start with a
  clear message, and does not create a new empty database.

### T7. Test helpers duplicated from `cmd/gonn`

`tests/cmd_copies_test.go` holds copies of code from `cmd/gonn`, so that
the black-box tests can speak the control protocol. The package-split
review already lists a shared control-protocol package as a follow-up.
That package would remove the copies. Either do it here, or point to
it.

### T8. Load tests are not part of any check

`make load` and `make relay-load` exist but run only on request, and
there is no recorded baseline after the package split (a package-split
follow-up). Proposal: record a baseline in the epic directory with the
machine, revision, articles/s and p99, and add a step to the merge
checklist to compare against it when a change touches the ingest path.
No CI (decision 2026-12-11).

## Proposed order

1. T1 and T2: parallel daemon tests, then new measurements. Everything
   after that gets faster.
2. T3 and T4: waits on conditions. Do this together with T1, because
   parallel runs make timing problems show up.
3. T5: package tests, one package per ticket. These are independent and
   can run in parallel. Do `nntp` and `management` before or alongside
   the security and conformance epics.
4. T6: failure-path tests.
5. T7 and T8.

## Notes

- The security and conformance epics will add tests to `nntp` and
  `management`. If they run before this epic, T5 shrinks. If this epic
  goes first, those epics get a test harness to build on. The plan's
  order puts this epic last. Recommendation: still do T1–T4 first, since
  they are cheap and speed up the other epics' work.
