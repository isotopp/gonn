# Refactoring review: findings

Reviewed on 2026-12-30 at `e597fcd7`, by the [plan](plan.md). This is the list with the decisions. The [report of the reviewer](reports/review.md) has the measurements, the full evidence, both designs where there are two, and what is good as it is. The [cross-check](reports/cross-check.md) is by somebody else, who tried to refute each finding; the ranks here are those after it.

**The operator approved the choice in advance (2026-12-30), so the decisions are Claude's and can be changed until the work starts.**

| ID | Finding | Rank | Size | Decision |
|---|---|---|---|---|
| R-01 | The article of a stranger is made visible in three ways, and they differ | high | small | **do** |
| R-02 | One action of the operator is spread over three switches and two lists | high | medium for the first step | **do** the first step; typed input **later** |
| R-03 | The frame around a JSON call is there twice, and has drifted | medium | medium | **do** |
| R-04 | The spam desk is domain logic in `cmd/gonn`, with list and show written twice | medium | large | **do** |
| R-05 | `internal/admission` has two modules in one package | medium | large | **later**, before stage 3 of the spam filter |
| R-06 | The files of a site are loaded twice, at the start and at a reload | medium | medium | **later**, with the next new file |
| R-07 | Each number is written by hand in four lists | medium | medium | **later** |
| R-08 | `internal/management` has four responsibilities | medium | medium | **later**, with passwords in the web |
| R-09 | Rules of gonn are written again in TypeScript, and one differs | medium | small | **do** |
| R-10 | Domain packages take the words of a command line | low | small each | **later**, `reader` and `admins` with passwords in the web |
| R-11 | `headerfollow.go` also looks after its directories | low | small | **no**, it is at rest |
| R-12 | `app.ts` is one class for the whole newsreader | low | large | **no**, until a new screen is planned |
| R-13 | Small duplicates | low | small | **later**, each when it is touched |
| R-14 | Dead code, and code for stores that no release has written | low | small | **do** |
| R-15 | One thing, several names | low | small | **later**: a table in the [glossary](../../../docs/reference/glossary.md), no second glossary |

## What was picked, and why

**R-01.** `internal/admission/control_details.go:230`, `cmd/gonn/spam_web.go:348`, `cmd/gonn/spam_hits.go:467`. Confirmed twice with one article: the terminal shows `cheap<U+200B>pills gpj.exe`, the browser `cheap[U+200B]pills [U+202E]gpj.exe`. So an operator judges two different texts. The cross-check found a smaller change than the reviewer: one function in `articletext` that joins the parts to a text, and `Visible` in place of `safe`. **The output of `gonn spam show` and `gonn spam list` changes by this.**

**R-02.** `cmd/gonn/control.go:168`, `:323`, `:337`, `:462` and `internal/control/actions.go`. An action is named in up to six places, and the function it stands in decides which lock it runs under. The danger is smaller than the reviewer thought: when the cross-check took five entries out of the list of actions that hold posts, daemon tests failed for all five. What is left is the cost, since `control.go` is changed for every new feature. The first step is one map from the name to its lock, whether it holds posts, and its function. Typed input for all 90 actions mostly moves code.

**R-03.** `internal/adminapi/frame.go:372-573`, `internal/readerapi/frame.go:122-335`. Four functions and the probe for 404 and 405 are the same line for line. The drift is two headers, and it does little harm. It is worth doing now because the monitoring epic counts requests in both.

**R-04.** `cmd/gonn/spam_*.go`, about 2,600 lines. The cross-check would wait for stage 2 of the spam filter, since a move alone makes nothing easier. **Picked nevertheless,** because large modules and duplicates are what the operator asked for, `cmd/gonn` is the largest package and changed most, and list and find, and show and view, are the largest real duplicate that was found.

**R-09.** The address of a reader is checked in `internal/readerapi/settings.go:30` and in `web/readers/src/logic/write.ts:332`. `joe@intranet` can be set and then not used; `a..b@example.org` is the other way round. **This is a bug that readers meet,** so it comes first. Names of peers, readers, groups and buffers are equal today, and nothing keeps them so.

**R-14.** `printable` in `internal/pgpcontrol/check.go:86` has no caller. The pending messages in `groups.yaml` were last written on 2026-12-14, before v0.1.0. A site that still had them would get an error for an unknown key.

## What was left, and why

- **R-05** is on the path of every article and moves the code that writes the formats on disk. Nothing planned for the next weeks touches it. When it is done: first two types in one package, then the package `internal/catalogue`, both with the load checks, and after Q-01 of the [test review](../2026-12-30-test-review/findings.md).
- **R-06 and R-07** cost a ticket each and save time only with the next file or a handful of new numbers. The monitoring epic adds some numbers; if it turns out tedious, R-07 moves there.
- **R-08 and R-10** touch the logins and accounts, which the epic for passwords in the web changes anyway.

## Not looked at

Only by name and number: `outbound` (its `deliverStreamingBatch` has the highest cognitive complexity of all, 70), `userdb`, `articles`, `pebblefs`, `headerfile`, `spamfilter`, `pgpcontrol`, `controlkeys`, `metrichistory`, `attention`, `threads`. No finding there does not mean that they are good. No suite and no load check was run for this review.
