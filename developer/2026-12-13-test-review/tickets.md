# Test review: tickets

Derived from the approved [user stories](user-stories.md) and [the review](test-review.md).

```mermaid
flowchart TB
  T01["T-01 Baseline: times and test list"]
  T02["T-02 Shared control-protocol package"]
  T03["T-03 One wait helper, condition waits"]
  T04["T-04 Parallel daemon tests"]
  T05["T-05 password and peers package tests"]
  T06["T-06 peerflow package tests"]
  T07["T-07 nntp package tests"]
  T08["T-08 management package tests"]
  T09["T-09 outbound package tests"]
  T10["T-10 Failure-path tests"]
  T11["T-11 Race run to about 5 minutes"]
  T12["T-12 Make targets, checklist, plan"]
  T01 --> T02
  T02 --> T03
  T03 --> T04
  T01 --> T05
  T01 --> T06
  T01 --> T07
  T01 --> T08
  T01 --> T09
  T04 --> T07
  T04 --> T08
  T04 --> T09
  T04 --> T10
  T04 --> T11
  T07 --> T11
  T08 --> T11
  T09 --> T11
  T10 --> T11
  T05 --> T12
  T06 --> T12
  T11 --> T12
  T13["T-13 Linux build and tests on ext4 and XFS"]
  T12 --> T13
```

## Integration

- Integration branch: `epic/test-review`, starting at `ef39c3d` (main, "Merge the security-review epic"); the approved stories and this plan are committed on top.
- Ticket branches `test-review/T-NN`, each in its own worktree based on the current integration branch.

## Shared definition of done

Every ticket meets the [shared acceptance criteria and definition of done](user-stories.md#shared-acceptance-criteria-and-definition-of-done). In particular:

- **Test first** with the project's TDD skill where a ticket adds tests of behaviour: package tests through the package's exported API with fakes for its collaborators, daemon tests through the `gonn` binary and the `tests/` helpers. A ticket that restructures tests keeps them green at every commit and changes nothing they check.
- **No test lost:** a ticket that removes, renames or moves a test lists each one in its report with where its cases went. T-01's test list is the reference.
- **Checks on the ticket branch:** `make check`. Also `make test-race` on T-02, T-03, T-04, T-09, T-10 and T-11, with its time recorded.
- **Known flakes before T-03 (decided by the integrator, 2026-12-14):** while the machine is shared with other epics, `make check` fails on the starting commit itself: daemon tests that run `gonn` commands under the fixed 5-second timeout get `signal: killed` when disk syncs stall (`TestMetabufResumesInTheRightMemberAfterRestart`, `TestSyncRoundsFollowTheIntervalUnderASteadyFeed` and others). Until T-03 merges, a ticket passes `make check` if every failing test fails the same way on the base commit, or passes when rerun alone, and the report says which. The race runs of T-02 and T-03 move to the merged result of T-04, which needs one anyway; an hour-long race run on a machine where the baseline fails proves nothing.
- **Production code** changes only as a seam a test needs, or as a small fix for a bug a test finds (named in the report). Larger bugs go to the improvement plan.
- **Report:** each ticket commits `reports/T-NN.md` in the epic directory, with what was done, the evidence, the check results and times, and any decision taken. It merges with the work.
- **Merged** into the integration branch one ticket at a time; the merged result passes `make check` (and `make test-race` where the ticket needs it) before dependents start.

## Shared-code conflicts

These are not dependencies; they decide which tickets may run side by side.

- T-02, T-03 and T-04 rewrite most files in `tests/`. They run one after another (also expressed as prerequisites).
- T-07, T-08, T-09 and T-10 delete or add daemon tests in `tests/`, so their `tests/` changes start after T-04 merges. Their package-test work in `internal/` can begin earlier on the same branch, which is rebased onto the integration branch after T-04 merges.
- T-05 and T-06 touch only their own packages and run at any time after T-01.
- T-11 touches whatever the measurements point at; it runs alone, after the others that change `tests/`.

## T-01 · Baseline: times and test list

Stories: US-01. Prerequisites: none (on the integration branch's starting commit).

Measure before changing anything, so later tickets compare against numbers from the same machine and code.

Acceptance criteria:

- `reports/T-01.md` records, on the Apple M5 Max at the starting commit: wall time of `make test-internal`, `make test-daemon` and `make test-race`; per-package times; the 20 slowest tests of `tests/` under race from `go test -json`; coverage per `internal/` package without the daemon tests.
- `developer/2026-12-13-test-review/test-list-before.txt` holds the sorted list of every test name (`go test -list '.*'` over all packages, with and without `-tags gonnfaults`, plus the subtests seen in the `-json` run).
- The report lists the tests in `tests/` that cannot run in parallel as they are, with the reason (process-wide environment, fixed ports, shared files, load tests).

Verification: research ticket, no tests; the commands and their raw outputs are in the report.

## T-02 · Shared control-protocol package

Stories: US-06. Prerequisites: T-01.

Acceptance criteria:

- A package under `internal/` (name decided in the ticket, for example `internal/control`) holds the control-socket request and response types and the client call that `cmd/gonn` uses today.
- `cmd/gonn` and `tests/` both use it; `tests/cmd_copies_test.go` is deleted.
- Package tests cover a round trip against a test listener: a request is encoded as the daemon expects, a success and an error response are decoded, and a dead or missing socket gives an error.
- All existing daemon tests pass with unchanged checks.

## T-03 · One wait helper, condition waits

Stories: US-03. Prerequisites: T-02.

Acceptance criteria:

- Every client deadline, `http.Client` timeout, `time.After` and deadline loop on a test daemon in `tests/` goes through one helper (today's `daemonWait` or its successor), which stretches it for race-built daemons. The report records the grep that shows no bare duration is left, and lists any exception with its reason.
- `controlTestCommand`'s fixed 5-second context uses the helper too.
- `settle` in `tests/storage_retire_test.go` and every other sleep that assumes the daemon finished something waits on an observable condition instead (a `stats` field, a log line, a listing). The report lists each one and its condition.
- Pacing sleeps that stay (such as `tests/storage_metabuf_add_test.go`) carry a comment saying why.
- A poll helper (wait until a function returns true, or fail with the last observed state) replaces hand-written poll loops where that makes them shorter.

## T-04 · Parallel daemon tests

Stories: US-02. Prerequisites: T-03.

Acceptance criteria:

- Every top-level test in `tests/` calls `t.Parallel()`, except those listed in one place (a comment block or a helper that refuses parallel use) with the reason each needs the machine to itself.
- No test changes the test process's environment to configure a daemon: environment goes to the child process (`exec.Cmd.Env`). `t.Setenv` remains only where the test process itself reads the variable, and those tests are on the exclusion list.
- Every daemon uses its own site directory and port 0 (or a port it was given by the kernel); no fixed ports remain.
- `go test -count=3 ./tests/...` and `GONN_TEST_DAEMON_RACE=1 go test -race -count=2 ./tests/...` pass; the report records both, plus one run with `-parallel` set to twice the CPU count.
- The report records `make test-daemon` and `make test-race` times against T-01.

**Operator decision, 2026-12-14:** no `-parallel` sweep and no repeat runs. T-04 sets `-parallel 18` (the core count) in the Makefile's test targets and verifies with one `make check` and one `make test-race`. This replaces the `-count=3`, race `-count=2` and twice-the-CPU-count runs above.

## T-05 · password and peers package tests

Stories: US-04. Prerequisites: T-01.

Acceptance criteria:

- `internal/password`: hash/verify round trip, wrong password rejected, malformed verifiers rejected (each kind of malformation the parser distinguishes), and a known-answer vector computed independently of the package.
- `internal/peers`: registry loading and validation cases that today are only checked through the daemon (the report lists which daemon tests cover them; those stay unless they are detailed cases, which move).
- Coverage of both packages before and after is recorded.

## T-06 · peerflow package tests

Stories: US-04. Prerequisites: T-01.

Acceptance criteria:

- Package tests of `internal/peerflow`'s exported interface, with fakes for its collaborators, covering its normal flow and its error returns.
- Coverage before and after is recorded.

## T-07 · nntp package tests

Stories: US-04. Prerequisites: T-01; its `tests/` changes after T-04.

Acceptance criteria:

- Package tests over a `net.Pipe` with fake collaborators cover command parsing (including malformed lines and the length limit), the capability lists in each state, the AUTHINFO state machine, and the reply codes of the reader and transit commands.
- Detailed daemon tests that these cover are moved; one end-to-end daemon test per path stays. The report lists each move.
- Coverage before and after is recorded.

## T-08 · management package tests

Stories: US-04. Prerequisites: T-01; its `tests/` changes after T-04.

Acceptance criteria:

- Package tests over `httptest` with a fake daemon cover the authentication paths (missing, wrong, right credentials; the roles each route needs) and the subscription API, including conditional updates.
- Detailed daemon tests that these cover are moved; one end-to-end test per path stays (TLS and the real daemon). The report lists each move.
- Coverage before and after is recorded.

## T-09 · outbound package tests

Stories: US-04. Prerequisites: T-01; its `tests/` changes after T-04.

Acceptance criteria:

- Package tests against a scripted fake peer cover the streaming (`CHECK`/`TAKETHIS`) and `IHAVE` reply state machines: each reply code, pipelined replies out of order where the protocol allows it, a dropped connection mid-pipeline, and which replies settle a queued article.
- `TestOutboundStreamingCorrelatesPipelineResponses` and `TestOutboundIHAVESettlesOnlyTerminalResponses` move their detailed cases to the package tests and keep one end-to-end case each.
- Coverage before and after is recorded.

## T-10 · Failure-path tests

Stories: US-05. Prerequisites: T-04.

Acceptance criteria, each as a package test with a fault behind a small interface or the `gonnfaults` hooks, or as a daemon test where only the daemon shows it:

- A metadata write that fails in the middle of a batch leaves no partial filing visible, and the spool cursor stays consistent.
- A failing outbound queue database does not refuse the article; the failure is logged and counted.
- An unreadable or corrupt `site.yaml` or peer file on `reload` keeps the old configuration (extend what exists; the report says what was already tested).
- A corrupt SQLite file at startup makes the daemon refuse to start with a clear message and leaves the file as it was; no new empty database is created.
- Where gonn behaves otherwise: a small fix in this ticket, or an entry in the improvement plan and a test skipped with a reference to it.

## T-11 · Race run to about 5 minutes

Stories: US-01. Prerequisites: T-04, T-07, T-08, T-09, T-10.

Acceptance criteria:

- Measure `make test-race` on the integration branch; if it is above about 5 minutes, take the slowest tests from `go test -json` and shorten them (condition waits, smaller data, shorter configured intervals through settings the daemon already has) until it is, or until the report shows the floor and what the next step would cost.
- If the goal is still out of reach, split the run as US-01's Q2 allows: a plain daemon for tests that don't exercise concurrency, a race-built one for the rest. The report lists which tests run against which.
- `developer/2026-12-13-test-review/test-list-after.txt` holds the list from T-01's commands; the report accounts for every name in the before list that is missing from the after list.
- The final measurement is recorded with machine, revision and per-package times, from a run where nothing else loaded the machine.

## T-12 · Make targets, checklist, plan

Stories: US-07. Prerequisites: T-05, T-06, T-11.

Verification: documentation ticket, no tests; `make help` output and the measured times quoted are checked against T-11's report.

Acceptance criteria:

- The `Makefile` descriptions of `test`, `test-daemon` and `test-race` give the measured times and the machine.
- The improvement plan's decisions say to run `make load` and compare against `developer/2026-12-13-latency-percentiles/baseline.md` before a merge that touches the ingest path.
- The improvement plan's test-review section records the outcome, and the epic moves to finished work.

## T-13 · Linux build and tests on ext4 and XFS

Stories: US-01, US-02 (the speedup must hold where gonn runs in production). Prerequisites: T-12. Added at the operator's request on 2026-12-14.

Every check so far ran on macOS/APFS. Linux has its own code paths: `internal/spool/allocate_linux.go` (`fallocate`), `tests/recovery_trace_linux_test.go` (strace), and T-04's template site, which clones on macOS and falls back to `gonn init` elsewhere.

Acceptance criteria:

- In a Linux VM on this Mac (Lima, arm64, Ubuntu on ext4, with a second disk formatted XFS with reflink), with the Go version from `go.mod`: `make build`, `make check` and `make test-race` pass with `TMPDIR` on ext4, and again with `TMPDIR` on XFS. The checkout lives inside the VM, not on a shared folder.
- The Linux-only tests run (strace installed) and pass on both, or the report says why one cannot run in a VM.
- The report records times per file system against the macOS numbers, and whether the template site falls back to `gonn init` there. If `gonn init` or a test is slow on one of them, the report says where the time goes.
- Failures are fixed when small; otherwise recorded in the improvement plan.

Verification: the runs themselves; report in `reports/T-13.md` with kernel, distribution, file system and mount options, Go version, and revision.

## Status

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged (research; see reports/T-01.md) | `4f235c0` |
| T-06 | merged, verified (peerflow 0% → 100%; daemon tests failed only on known load flakes; see reports/T-06.md) | `938818e` |
| T-05 | merged, verified (password 76.8% → 98.2%, peers 9.5% → 100%; daemon tests failed only on known load flakes; see reports/T-05.md) | `c01cbdf` |
| T-02 | merged, verified (internal/control; touched daemon tests pass on the merged result; race run moved to T-04; see reports/T-02.md) | `efdef63` |
| T-03 | merged, verified (make check 4 min 6 s on the merged result; `sync round waiting` kept as a feature by operator decision, with gauge and docs; race run moved to T-04; see reports/T-03.md) | `45c9627` |
| T-07 | phase 1 merged (nntp package tests, 14.5% → 77.9%); phase 2, the daemon-test moves, waits for T-04 | `79fa562` |
| T-08 | phase 1 merged (management package tests, 18.6% → 55.3%; seam `Options.VerifyLogin`); phase 2 waits for T-04 | `ce1e6d0` |
| T-09 | phase 1 merged (outbound package tests, 14.8% → 69.4%); phase 2 waits for T-04 | `8622b9f` |
| T-04 | merged, verified (`make test-race` 269 s on the ticket, 302 s on the merged result at load 7.7, against 3,436 s at T-01; `make check` 58 s; `-parallel 18`; covers the deferred race runs of T-02 and T-03; see reports/T-04.md) | `302d421` |
| T-08 | merged, verified (phase 2: management daemon-test moves; make check 68 s on the merged result; see reports/T-08.md) | `d56013f` |
| T-09 | merged, verified (phase 2: outbound daemon-test moves; make check 58 s on the merged result; see reports/T-09.md) | `3462594` |
| T-07 | merged, verified (phase 2: nntp daemon-test moves; make check 47 s on the merged result; see reports/T-07.md) | `54b08b8` |
| T-10 | merged, verified (failure-path tests; two gaps recorded in the improvement plan with skipped tests; make check 47 s on the merged result; race flakes handed to T-11; see reports/T-10.md) | `e4356f8` |
| T-11 | merged, verified (`make test-race` 257 s and `make check` 39 s on a quiet machine, against 3,436 s and about 240 s at T-01; three test races fixed; test-list-after.txt accounts for every removed name; see reports/T-11.md) | `b0e8c59` |
| T-12 | done on the integration branch (Makefile times, load check decision, small items, outcome; merged main and fixed the stats reading; see reports/T-12.md) | `c98ed84` |
| T-13 | done, verified (Linux, Ubuntu 26.04 in Lima: `make check` and `make test-race` pass on ext4 and on XFS with reflink; four Linux problems fixed; see reports/T-13.md) | `05fb952` |

Merged into `main` on 2026-12-14 at the operator's request, before the epic is complete: T-01, T-02, T-03, T-05, T-06 and phase 1 of T-07, T-08 and T-09, with `make check` passing on the merged result (5 min 50 s, shared machine). The race run of the merged result is still T-04's. The remaining tickets continue on `epic/test-review` and merge into `main` as they finish.

The epic is complete (2026-12-14): every ticket is merged and verified, the final review's findings are resolved (`code-review.md`), and the epic changes no operator-visible behaviour beyond the `sync round waiting` line and gauge, which `docs/reference/metrics.md` documents, so no `demo.md`.
