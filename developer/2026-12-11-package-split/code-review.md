# Code review: package split

Reviewed `epic/package-split` from the recorded starting commit `299df02` to `6309dc1`: 63 commits, 160 files. It was checked against the approved stories, the ticket plan, ADR 0001 and the refactoring review. The review has two parts, run separately: standards (ADR 0001 as the architecture standard, the shared definition of done, and a baseline of code smells) and spec (the stories and tickets). The repository has no CODING_STANDARDS or CONTRIBUTING file.

## Standards

**Hard violations (ADR 0001 point 6: "each package exports only what higher layers call")**

1. `internal/site/site.go:109`: `func Default()` was called only inside `site`. **Fixed:** unexported as `defaultConfig`.
2. `internal/sitefile/atomic.go:50`: `func StageFile` was called only inside `sitefile`. **Fixed:** unexported as `stageFile`.

**Judgement calls**

3. The lock-order documentation disagreed. `cmd/gonn/daemon.go` documents the reload-only exception: the catalogue is read while storage's lock is held. `internal/admission/doc.go` did not mention it. **Fixed:** `admission/doc.go` now states the exception and why it cannot deadlock.
4. Duplicated code: `const expiryBatch = 128` exists in `admission`, `storage` and `outbound`. Before the split it was one constant. **Follow-up:** pass the batch size in, as `queue.Expire` already takes it. Left for now because the three copies agree, and the change touches three packages' expiry for no behaviour gain.
5. Duplicated code: `cmd/gonn/daemon_helpers_test.go` copies six helpers from `tests/control_test.go`, for `TestCertificateRotation`, the one test that stays in process. **Follow-up** together with 6.
6. Duplicated code: `tests/cmd_copies_test.go` copies the control-socket wire protocol (address file, timeout, request and response types, `callControl`). A protocol change could make the tests drift from the binary. **Follow-up:** extract the wire protocol into a small leaf package (`internal/control`) used by both `cmd/gonn` and `tests/`.
7. `storage.Manager.NewWrapSweeper` is exported only for the daemon tests. ADR point 5 allows this. **Fixed:** its doc comment now says so.

The review found no stale references to `controlServer`, `s.mu` or old file names in `internal/`.

## Spec

**Checked and found sound**

- **Lock order.** Reload takes the groups lock, then storage's lock. The only reverse step is the documented `Groups()` call. No section that holds `groupsMu` calls into storage, and `State()` releases `groupsMu` before `storage.Active()`. Management callbacks reach only locks that come later in the order. The orchestrator checked this independently before merging T-13.
- **Reload is all or nothing.** Every prepare step has a deferred `Discard`, and nothing is published before the last prepare and `PublishReloadedSubscriptions` succeed. The commit order matches the old code.
- **Message text.** All 222 error and log strings and 739 string literals from `299df02` are still present, and none are new.
- **Tests.** No moved test changed an expected value.
- **Layering.** `TestLayering` passes, and the imports agree with the ADR.

**Findings**

1. "Any new exported function that no test covers gets a package test." `internal/peerflow` has no package test. It is covered only through the daemon tests in `tests/`, which was T-08's reasoning. **Follow-up** (test-review epic).
2. ADR point 3: "A package that needs configuration … does not take the daemon's lock." `management` still runs its state access under the daemon mutex through `Options.Locked`. **Accepted as recorded:** a subscription PUT must check, write and publish in one step against every other registry change (T-12, T-13).
3. The startup order changed more than the T-06 note said. The metadata store now opens before the control socket and `.control-address`. On a broken site the first error reported can differ, and a long migration runs before `.control-address` exists. Shutdown closes the store after storage. **Fixed:** the note in `tickets.md` is widened. Accepted, because it affects only startups that fail or migrate.
4. Load at CONNS=4 is about 32% above the T-01 baseline at T-10, T-11 and T-14. Each of those runs is above the baseline's highest run, so the gain is more likely real (less contention on the daemon mutex) than noise. It is not a regression. **Follow-up:** re-measure the baseline when the latency-percentile epic adds load metrics.
5. The daemon doc said every listener call runs under the mutex. Startup makes those calls without it, which is safe because startup is single-threaded. **Fixed:** the doc comment now says so.
6. US-10: `tests/outbound_retry_test.go` copies the daemon's package wiring (`retryTestDaemon`), and `tests/cmd_copies_test.go` copies the control protocol. Both can drift from `cmd/gonn`. **Accepted as recorded** (T-14). Keeping them in step is part of Standards follow-up 6.
7. The layering test has a `tests` layer and allows `web`; the ADR did not list either. **Fixed:** the ADR now names both.

## Summary

- **Standards:** 7 findings. Fixed: 1, 2, 3, 7. Follow-ups: 4, 5, 6. The worst is the copied control protocol in `tests/` (6).
- **Spec:** 7 findings. Fixed: 3, 5, 7. Accepted as recorded: 2, 6. Follow-ups: 1, 4. The worst is the widened startup-order change (3), which is now recorded and accepted.

The fixes are in one commit on `ps/review-fixes`, verified with `make check`.
