# Verification of the monitoring, refactoring and test findings

Checked at `e597fcd7`. **Run** means I ran it myself; **read** means I read the code named. "Now" means in the epic of that review, "later" means future work or together with a named change. All trial changes are reverted.

## Monitoring

| ID | Verdict | Rank | When | Evidence |
|---|---|---|---|---|
| M-01 failed buffer | holds, smaller rule | high | now | Run: `write cycbuff:default EIO` gives 436 each time, `store_failed` 1, `running` 1. `attention.go` never reads `Admission.Failed`. The log (`ERROR sync failed`) and the admission line of `gonn stats` do show it, so it is no alert, not no trace |
| M-02 sync that hangs | holds with changes | high | now | Run: 193,716 small articles got 235, then filing stopped. The loss is bounded by the reservation, see below. `rate(gonn_sync_rounds_total[5m]) == 0` finds it today (promtool) |
| M-03 flapping free space | holds with changes | **medium** | now | Run: 1 GiB and 1 GiB - 1 in turn change the state each time. But another item and another alert show it, see below. That real sites flap is still only suspected |
| M-04 why a peer gets nothing | holds, without one metric | medium | now | Read: `delivery.go:176`, `connections.go:354` are Debug, and the level is fixed. `gonn peer status` has `outbound_in_flight` already |
| M-05 logins | holds | medium | now, after the security fixes | Read: `session.go` answers 400 and `weblogin.go` 503 without log or count. No login metric |
| M-06 sessions, refusals, accept | holds, without the workers | medium | now, after the security fixes | Read: `service.go:342-357` drops the error. One exception: if the article store also lacks files, the state is `disk_full` and `GonnAdmissionStopped` comes |
| M-07 dropped from a queue | holds | medium | now | Read: three `settle` without a counter; malformed has a WARN |
| M-08 incoming by peer | holds | medium | later, as an epic item of its own | Read. Costs more than said: `RejectTransfer` and `RejectUnoffered` do not get the peer today. Needs the load check |
| M-09 expiry | holds with changes | medium | now | Read: `schedule.go:59-71`. Simpler proposal below |
| M-10 journal write fails | holds; needs a decision | medium | now, before the audit log | Read: `journal.go:91` only warns. The proposal has a side effect, see below |
| M-11 audit gaps | holds | medium | with the audit log | Read: `storeSubscriptionReply` publishes without a log line; admin logins are in the log only |
| M-12 first page has the same gaps | **not a finding of its own** | - | merge into the others | The test in `alerts_test.go` forces an item for each rule. Wrong for M-03: `free-space-low` is there |
| M-13 waiting for the writer | holds | low | no | Read. Busy time and reply times answer the question |
| M-14 disk and certificate | holds | low | later | Read. If only one: `gonn_storage_min_free_bytes` |
| M-15 small gaps | holds | low | history and handbook now, the rest later | Read: `history.go` lacks `spam`; handbook 11, line 286, says "lost" |
| M-16 own process | holds | low | later; `process_open_fds` with M-06 | Read |

### Where I disagree

**M-02, "takes the feed for hours".** Only until the reservation of the buffer is used up. `StorePreserving` calls `publishCursor` when `next > reserved`, and that syncs too. The reservation is 64 MiB, or a sixteenth of the buffer if that is less. In my trial the next article then got no answer, and the state still said `running`. So:

- At most about 64 MiB for each buffer is at risk. On a busy site that is minutes, on a small text site it can still be a day.
- After that nothing is accepted, and `GonnFeedStopped` pages after an hour.
- It stays high: for a small site the time without an alert is long, and nothing names the disk.
- **The metric `gonn_sync_round_running_seconds` is not needed.** Idle rounds count too (`metrics.md:215`), so a counter that stands still is the sign. The history has the series, so the first page can use it as well. What is left is a rule, its item, and the WARN line with the store. **Small**, and no new series.
- Moving the space check out of the round is a change of its own. Leave it out: when filing hangs, little more is written.

**M-01, the rule.** `gonn_store_failed == 1` for all stores would page twice, since `articles` and `metadata` also set `failed` and fire `GonnAdmissionStopped`. Limit it to `store=~"cycbuff:.*"` (page) and `store=~"queue:.*"` (ticket).

**M-03.**

- `attention` shows `free-space-low` below twice the minimum, so all the time in this state. With the node exporter, `GonnDiskFilling` came long before: with 1 GiB left, any disk above 5 GiB is over 80 % full. So something shows the fault, but as a ticket and not as a page.
- The rule as proposed is wrong. Run with promtool: `avg_over_time(…[10m]) < 0.9` alone fires after an outage of two minutes. With `for: 5m` it does not, and it still catches one scrape in four and one in two. Take it with `for: 5m`.
- The margin when it resumes is good and small.

**M-04.** Leave out `gonn_outbound_in_flight`. It helps only for a queue of exactly one article. The WARN line, the last error in `gonn peer status`, and the counter of failures are what the operator needs.

**M-09.** No timestamp in `metadata.sqlite`. `gonn_expiry_runs_total{result}` and `increase(…{result="failed"}[25h]) > 0` report a failed run at once. A scheduler that never fires has not been seen.

**M-10.** `ControlWrite` with a permanent error sets `failed`, and gonn then takes no articles until a restart. So an admin's command would stop the feed. That is consistent, since any other write to this database does the same, but the operator should decide it. A slow database does no harm: a timeout is not permanent (`Classify`).

### Audit log

The proposal is sound: one table, a limit for each kind, failures collected in memory. Four remarks:

1. It leaves out what readers change in their own subscriptions. The backlog asks for "changes that readers and peers make to their own accounts and subscriptions". I agree with leaving it out, but it differs from the operator's text, so ask.
2. Collect IPv6 by /64, or 20 addresses are nothing. The security fixes for login limits need the same.
3. Old and new values make one security finding worse: a mistyped setting is written with its value (the security epic). Fix that first.
4. The epic for passwords and a second factor needs the kinds and the login entries. Build steps 1 and 2 before it. The rest can wait.

## Refactoring

| ID | Verdict | Rank | When | Evidence |
|---|---|---|---|---|
| R-01 a stranger's article | holds, smaller change | high | now | Run: the terminal shows `cheap<U+200B>pills gpj.exe`, the browser `cheap[U+200B]pills [U+202E]gpj.exe`. `collect` and `writeParts` are the same but for attachments |
| R-02 control actions | holds with changes | high | first step now, typed input later | Read. The danger is overrated: tests caught all five entries that I removed, see below |
| R-03 JSON frames | holds, overrated | **medium** | now, small | Read: `readJSON`, `probe`, `checkContentType`, `sendJSON` are equal line for line. The drift is two headers |
| R-04 spam desk | holds, overrated | **medium** | later, with stage 2 | Read: 2,631 lines, two parsers, two lists |
| R-05 `admission` | holds | medium | later, before stage 3 | Read: the clusters of fields are as said. The function with eight parameters is `fileCarried`, not `fileArticle` (five) |
| R-06 loading twice | holds | medium | later, when a file is added | Read: seven files are loaded alike in `daemon.go` and `reload.go`. Accounts and peers load differently on purpose |
| R-07 four lists of numbers | holds | medium | later; only before M-05 to M-08 if all of them are chosen | Read. The lists differ on purpose in part |
| R-08 `management` | holds | medium | later, with passwords in the web | Read: five `Admin…` options only pass through |
| R-09 rules twice | holds | medium | now | Run: the four addresses differ as said. Read: the names of peers, readers, groups and buffers are equal, as said |
| R-10 words of a command line | holds | **low** | with passwords in the web, for `reader` and `admins` only | Read. The tests of both packages would have to be rewritten |
| R-11 `headerfollow` | holds | low | no | Read: 12 commits, all from two days |
| R-12 `app.ts` | holds | low | no, until a new screen is planned | 4 commits since 12-17 |
| R-13 small duplicates | holds | low | only when touched | Read. I count 19 places with `Cut` in the product, not 24 |
| R-14 dead code | holds | low | now | Read: `printable` in `pgpcontrol` has no caller. The pending messages may go, since there is no installed base |
| R-15 names | holds with changes | low | later | `docs/reference/glossary.md` exists. Add to it, and make no second one |

### Where I disagree

**R-01.** A module `Show(raw, limits)` with options for three callers is more than needed. Enough is one function in `articletext` that joins the parts to a text, with a callback for attachments, and `Visible` in place of `safe` in `contentOf` and `hitField`. **Small.** The handbook promises the visible numbers only for the browser (chapter 19), so the output of `gonn spam show` and `gonn spam list` changes: a decision, and I would take it.

**R-02.**

- "A forgotten entry is a race that no compiler sees" is true, but tests see it. I removed `user.disable`, `group.describe`, `group.unknown.create-like`, `user.limit` and `moderators.clear` from `changesReaderPostPolicy`. The daemon tests failed for each of the five; the tests of `cmd/gonn` passed. So the gap is a new action, not the present ones, and it need not be closed first.
- The first step does not remove "the three switches" by moving facts into `actions.go`. The name still has to lead to a function. What works is one map in `cmd/gonn` from name to `{lock, holdsPosts, run}`. **Medium, not small.** It also ends the parsing of source in Q-07.
- Typed input for about 90 actions (the rest of design A) mostly moves code. Do it only for a family that is changed anyway.

**R-03.** That the headers are missing has almost no effect: the answers are JSON with `nosniff`, and `data.go` sets both headers where bytes of strangers are sent. "Counting twice" is weak too, since the numbers of the admin interface are low (M-15). Share the four functions and `probe` in one leaf package. Leave errors, routes and `ServeHTTP` where they are. Adding the headers to `readerapi` keeps `v1`.

**R-04.** "Nothing of it can be tested without a daemon" is wrong: `pageOfHits`, `contentOf` and `viewContent` are tested as functions. The move by itself makes nothing easier until stage 2. With R-01 done and list and find joined, much of the pain is gone.

**R-09.** The address rule is a bug that a reader meets: `joe@intranet` can be set and not used. Fix it now, without waiting for the examples.

## Tests

| ID | Verdict | Rank | When | Evidence |
|---|---|---|---|---|
| Q-01 formats on disk | **confirmed** | high | now, first | Run, three changes: all five magics in `spool`; three key prefixes in `articles`; position and length swapped in a queue line. Tests of `spool`, `storage`, `admission`, `articles` and `peerqueue` pass each time. The daemon tests in `tests/` with all three kinds of change at once: one failure, by a time limit (Q-08), none by the format |
| Q-02 start files | **confirmed** | high | now, newsreader only | Run: no key arrives, no draft is saved, nobody is asked before leaving. All 1,246 web tests and `tsc` pass. `admin/main.tsx` is wiring: leave it |
| Q-03 skip on a lost race | holds, overrated | **medium** | now | Read. The skip hides no wrong behaviour: article 17 is overwritten, so clearing it is right. Only the path of a retired member goes untested |
| Q-04 value from the table | **confirmed in one of three places** | high for `pgpcontrol`; others **refuted** | now | Run, see below |
| Q-05 half a daemon | holds | medium | with R-02 or R-06 only | 25 literals in 14 files, 135 methods |
| Q-06 private state | holds, overrated | **low** | when touched | Run for `controlkeys`: renaming the field breaks the build of the tests, not their sense. An editor renames both |
| Q-07 names in the source | holds | medium | first half with R-02; second half no | Read. `waitForGoroutine` has three uses in one test |
| Q-08 real sleeps | holds | medium | when touched; `full_disk_test.go:234` now | Read: places as said. Run: `TestCommandsGiveUpWhileAFilingIsHeld/post` failed once in a full run (`all this took 4.03s`), with the changes of Q-01 in place and other work running; alone, with the original code, it passed 2 of 2 |
| Q-09 fuzz tests | holds | medium | now | **Already written** by the security review: for `article`, `checkgroups`, `moderators`, `nntpwire` and `withdrawal`. Only move them in |
| Q-10 many conditions | holds | low | when touched | Not counted again |
| Q-11 long tests | holds | low | no | Not counted again |
| Q-12 same helpers | holds | low | when touched | 11 copies of the log helper, confirmed. They return four different types, so one package is not quite free |
| Q-13 names | holds | low | the one name, now | Read: `…WriteVersion2` checks `version: 3` |
| Q-14 real lockouts | holds | low | no | - |
| Q-15 CSS classes | holds | low | no | - |

### Where I disagree

**Q-01: there is a promise.** Chapter 16 of the handbook says that a new version updates the databases, that "the stores hold the version of their format", and that an old binary starts on the same stores if the schema did not change. So the owner need not confirm it first. But `articles` has only the format version of Pebble, and the queues have none. After a change of gonn's own rows, nothing would refuse the store. That is a doubt for the owner: a version in the article store, or another sentence in the handbook.

**Q-04.**

- `pgpcontrol`: without SHA-384 all tests pass, and also with an extra hash 12 (SHA3-256). Confirmed.
- `attention`: **refuted.** Deleting a kind fails, and so does deleting the kind together with its code: `TestTheExampleForTheApp` compares with a file, and `TestEachItemOnBothSidesOfItsLimit` misses it.
- `spamfilter`: **refuted.** The test checks a sum that must hold. Not counting evictions, or counting them twice, fails in two tests.

**Q-03.** "Nobody outside `internal/storage` can start a sweep" is wrong: `NewWrapSweeper` is exported, and three tests in `tests/` use it. What they cannot do is hold the one of the daemon. The proposal stays good, and also ends the flaky test in future work.

### New: Q-16, a second flaky test

`TestWebStorage` (`tests/web_storage_test.go:130`) failed once in a full run of `tests/` with `436` in place of `335`, and passed 6 of 6 alone. **Suspected cause:** the test sets the free space low and then high again, and offers an article at once. gonn sees the space only after the next round, up to a second later. The run had my change in `changesReaderPostPolicy`, which this path does not use. **Medium, small:** wait for `running` before the offer.

## What belongs together

| Change | Solves |
|---|---|
| **Rules and items for the first page** | M-01, M-02, M-03, M-09, and with them M-12. Mostly YAML, `attention.go` and its tests |
| **One map of actions in `cmd/gonn`** | R-02 step 1, Q-07 first half, a part of Q-05 |
| **Showing an article** | R-01, the double view in R-04, the last row of R-15, and S-09 of the security review (the script shows unseen characters) |
| **Limits of sessions and logins with their numbers** | M-05, M-06 and the security fixes for sessions, slots and web connections. The counters go where the limits are changed |
| **Journal** | M-10, M-11, the audit log, and the mistyped setting of the security review |
| **Fuzz tests** | Q-09 and the fixes for the slow parsers. They come in with the fixes |
| **Examples for both sides** | R-09, and the address bug |
| **Sweep tests in `internal/storage`** | Q-03 and the flaky `wrap_sweep` |

### Order

1. **With the security fixes:** Q-09, and Q-04 for `pgpcontrol`. M-05 and M-06 right after the limits have changed, not before.
2. **At once, since they depend on nothing:** the rules of M-01 to M-03. They are the best value of all three files.
3. **Before any refactoring:** Q-01, since R-05 moves code that writes these formats. Q-02 before R-12, if that ever comes.
4. **Refactoring now:** R-14, R-09, R-01, R-03, then the map of R-02 with Q-07.
5. **Monitoring now:** M-04, M-07, M-09, M-10, and the two small items of M-15.
6. **Before passwords in the web:** steps 1 and 2 of the audit log, R-10 for `reader` and `admins`, R-08.
7. **Before stage 2 of the spam filter:** R-04. **Before stage 3:** R-05, with the load check.
8. **M-08** by itself, with the load check. It does not need R-07.

Nothing here conflicts with `v1` of the JSON interfaces, with `site.yaml`, or with the list of dropped items.

## Not checked

- M-04, M-05, M-06, M-07, M-09, M-10 and M-11 were read, not tried. The descriptor trial of M-06 was not repeated.
- M-01 on a site with several buffers, and M-02 with a disk that really hangs. My trial used the fault hook, on macOS.
- The first page of the admin interface in a browser. That M-01 is missing there is from the code.
- Whether real sites flap (M-03).
- The counts of Q-10, Q-11 and Q-15, the clone and complexity numbers of the refactoring review, and most of its lists of tests that would break.
- R-05, R-06, R-07 and R-08: I read the places, but tried no design.
