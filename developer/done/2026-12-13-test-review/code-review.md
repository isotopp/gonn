# Test review: final code review

Reviewed 2026-12-14 at `ef03639`, on two axes in separate agents: standards (the README, the improvement plan's decisions, the epic's shared definition of done, and a code-smell baseline) and spec (the approved stories and tickets). The branch also holds the operator-interface epic through merges of `main`; only this epic's changes were reviewed: the first-parent diffs of the ticket merges (`4f235c0` to `b0e8c59`), `0f4f9bf`, and T-12's Makefile and plan commits.

## Standards

No hard violations: no bare durations in `tests/` beyond the exceptions `tests/wait_test.go` documents, every top-level test is parallel or on the serial list (enforced by `TestEveryTestIsParallelOrSerial`), no `t.Setenv`, production changes are seams or recorded operator decisions.

| # | Finding (judgement call) | Resolution |
|---|---|---|
| S1 | Incomplete use of the new `metadata.Filename`: tests still spelled `"metadata.sqlite"`. | Fixed in `4409e3f` for every file that already imports `metadata`; `corrupt_database_test.go` and `recovery_table_test.go` keep the literal, which names the file on disk the test damages or restores. |
| S2 | Three polling helpers (`waitUntil`, spool's `waitFor`, syncround's `eventually`). | Kept: one per package, test-only, no shared test package to put them in. |
| S3 | `internal/management/auth_test.go` sleeps 100 ms without saying why. | Comment added in `5ce6e6e`: it is a bounded look for the absence of a reply. |
| S4 | `control.LongAction` and `cmd/gonn`'s `changesReaderPostPolicy` switch over the same names. | Kept: moved, not introduced; out of this epic's scope. |
| S5 | The Makefile help names a machine; the times will go stale. | Kept on purpose: US-07 asks for measured times with the machine. |

## Spec

| # | Finding | Resolution |
|---|---|---|
| P1 | US-03: three bare 5 s command deadlines came back with the operator-interface merge (`exit_codes_test.go`, `groups_test.go`, `site_env_test.go`). | Fixed in `c1305a0`: they use `daemonGuard()`. |
| P2 | US-01: `make test-daemon` takes about 37–45 s, not under 30 s. | Accepted: two login-slot tests wait out the daemon's fixed 20 s login deadline; shortening it is a production change, recorded in the improvement plan's small items. |
| P3 | US-05: failures to queue an article for a peer are logged but not counted. | Accepted as US-05 allows: recorded in the improvement plan, test skipped with a reference (T-10). Same for damaged metadata tables. |
| P4 | US-07: the epic is not yet moved to finished work. | Done at the close of the epic, after T-13. |
| P5 | The outcome paragraph in the plan's test-review section sat between "Done means…" and the question list. | Fixed in `05fb952`: it follows the questions. |
| P6 | The partial-merge paragraph split the status table in `tickets.md`. | Fixed in `05fb952`: the paragraph follows the table. |

No scope creep beyond the seams the stories allow and the operator's decision on `sync round waiting`.

## Found by T-13 (Linux), fixed in the same round

| # | Finding | Resolution |
|---|---|---|
| L1 | `make test-race` cannot run on Linux: Go's race detector needs cgo there, and the Makefile exports `CGO_ENABLED=0`. | `65fe1b7`: the race run sets `CGO_ENABLED=1` on Linux only and needs a C compiler; builds stay without cgo. |
| L2 | Test sites always went to `/tmp`; on Ubuntu 26.04 that is tmpfs, and 18 parallel sites with a 1 GiB preallocated buffer each ran out of space. | `6b52eeb`: sites go under `TMPDIR` when the control socket path fits. |
| L3 | The template-site clone existed only on macOS. | `c9cc551`: on Linux the template is cloned with `FICLONE` (XFS with reflink, Btrfs); ext4 and tmpfs fall back to `gonn init`. |
| L4 | `TestRecoveryReadsFixedTails` expected 108 bytes of recovery reads; version 2 cursors make it 140. It failed on the epic's starting commit too. | `af6e6c1`: expects 140, with the reason. |

Checks after the fixes: `make check` on macOS 38 s, pass. The Linux results are in `reports/T-13.md`.
