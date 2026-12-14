# Code review

Review of `epic/security-review` from its starting commit `bd27b8f` to `c37bd44` (83 commits, 98 files), after every code ticket had merged, against the [user stories](user-stories.md), the [ticket plan](tickets.md) with its Notes, and [ADR 0001](adr/0001-login-throttling-and-control-review.md). The documentation ticket T-12 was still in progress and is not part of this diff. Two reviewers worked separately: one on the repository's standards, one on the spec. Fixes are in review ticket R-01.

## Standards

The repository has no separate coding standard. The sources were the package-layering ADR (`developer/done/2026-12-11-package-split/adr/0001-package-layering.md`), `tests/layering_test.go`, the Makefile, the commit style, and the epic's shared definition of done. Every commit follows the commit style, the two new packages `checkgroups` and `loginguard` are leaves, and every ticket has its report. No concurrency defect was found: the login counter's locking and event delivery, the release of sessions that have not logged in, management's `Close`, the sweep goroutine and the verify hook were checked. The `checkgroups` script was found shell-safe: values are single-quoted, the heredoc delimiter is quoted, change lines carry only checked names, and message text appears only in comments.

| # | Finding | Kind | Resolution |
|---|---|---|---|
| S1 | `internal/sitefile/sitefile_test.go` swaps the private `syncDirectory` to make a directory sync fail, against "No test reaches into private helpers … storage faults through the `gonnfaults` hooks". | Documented rule. | Accepted. The fault hooks act in the daemon; `sitefile` is a leaf package with no fault set, and a fault line for directory syncs would be new surface for one package test. The seam is one function variable, documented as a test seam. |
| S2 | `internal/outbound/article_test.go` adds cases that call the private `outboundArticleBytes`. | Documented rule. | Accepted. The file called it before the epic; T-10B only added cases. Changing that is test-review work. |
| S3 | `internal/site/runtime_test.go` names the private setting-name constants. | Documented rule, borderline. | Accepted for the same reason as S2. |
| S4 | A comment in `cmd/gonn/reload.go` was extended to about 120 columns. | Minor. | Fixed in R-01. |
| S5 | Possible Duplicated Code: NNTP (`nntp/session.go`) and management (`management/management.go`) each write the login sequence (check, lockout, log, delay, slot, fail or succeed), and the timed waits are near twins. | Judgement. | Accepted. The two differ where it matters: NNTP waits past the login deadline and answers `400`, management ends on the request context and answers `503` or `429`. A shared helper would need both behaviours injected. The logging and counting, which must be the same, are already in `loginguard`. |
| S6 | Possible Duplicated Code: a nil counter selects a default in both services; checkgroups limits are defaulted in `site` and again in `checkgroups`. | Judgement. | Accepted. Each package stays usable on its own and from its tests. |
| S7 | Possible Primitive Obsession: group changes (`add`, `remove`, `moderate`) and pending-control kinds are bare strings, and `admission.groupChange` repeats `checkgroups.Change`. | Judgement. | Accepted. The strings are the script's and the control protocol's words; the two types sit on either side of the script, which is text. |
| S8 | `Counter.Options()` is in `loginguard/log.go`. | Judgement. | Accepted: it exists for the log line. |
| S9 | `cmd/gonn/daemon.go` calls `CheckgroupsLimits()` more than once. | Minor. | Fixed in R-01. |
| S10 | The `gonnfaults` verify hook is set process-wide and never cleared. | Minor. | Accepted. Only the `gonnfaults` build sets it, and its tests start daemons as separate processes. |

## Spec

| # | Finding | Kind | Resolution |
|---|---|---|---|
| P1 | The sample runtime-settings line in `environment.md` lacked the three checkgroups keys T-07B added. | Missing. | Fixed in R-01, from a real run. |
| P2 | US-08: "Each reported vulnerability that affects gonn's code paths becomes a ticket." T-11 found GO-2026-7052 and GO-2026-7038, fixed in Go 1.27.5, and proposed an upgrade; there is no ticket. | Partial. | Put to the operator at the end of the epic, since a toolchain change is outside the approved scope. |
| P3 | US-02: a refused connection "gets a `400` greeting". Beyond 16 refusals being greeted at once, a connection is closed without one. | Beyond the spec. | Accepted (T-02): unlimited greetings would let a flood force unlimited TLS handshakes. Documented in `nntp-responses.md`. |
| P4 | The control socket's request limit grew from 64 KiB to 8 MiB. | Not asked for. | Accepted (T-06): `group apply` batches need it. |
| P5 | A `checkgroups` that changes nothing is listed, while `newgroup` skips no-ops. | Not asked for. | Accepted (T-07): the operator learns that the hierarchy's list matches, and the entry is bounded by both limits. |
| P6 | The improvement plan gained the race-run goal. | Not asked for. | The operator asked for it during the epic. |
| P7 | T-04 asked for "the name quoted"; slog quotes only when needed, so plain names appear bare. | Implementation differs. | Accepted: a line cannot be broken either way, and bare names are easier to read. The fail2ban filter in chapter 15 (T-12) matches both forms. |
| P8 | US-06 asked for "the same rule as for peer files"; `sitefile.CheckPrivate` refuses any group or other bit and follows symlinks, while peer files refuse symlinks. | Implementation differs. | Accepted as a decision: TLS keys from certbot are symlinks, and the rule is stricter on bits. Documented in `site-yaml.md`. |
| P9 | US-03 counts "failures within `GONN_LOGIN_WINDOW`"; the counter keeps a count while failures are less than a window apart. | Implementation differs. | Accepted (T-01): slow guessing keeps adding up. Documented. |
| P10 | US-06: the directory sync covers "the site config", but `gonn init` published `site.yaml` with a bare rename. | Missing. | Fixed in R-01: `init` publishes through `sitefile.ReplaceFile`. |
