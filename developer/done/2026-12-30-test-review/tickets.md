```mermaid
flowchart TB
  T01["T-01: Files with the formats on disk"]
  T02["T-02: Rules for articles and cancels"]
  T03["T-03: Rules for signatures, logins and queues"]
  T04["T-04: Start the newsreader in a test"]
  T05["T-05: Storage tests that decide the order"]
  T06["T-06: Tests that fail now and then"]
  T07["T-07: Page of rules, and make mutate"]
  T02 --> T07
  T03 --> T07

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Files with the formats on disk](#t-01) | US-01 | none | `13883f10` |
| 🟢 [T-02: Rules for articles and cancels](#t-02) | US-02 | none | `55dc2d5e` |
| 🟢 [T-03: Rules for signatures, logins and queues](#t-03) | US-02 | none | `55dc2d5e` |
| 🟢 [T-04: Start the newsreader in a test](#t-04) | US-03 | none | `0d7f61bd` |
| 🟢 [T-05: Storage tests that decide the order](#t-05) | US-04 | none | `610e886c` |
| 🟢 [T-06: Tests that fail now and then](#t-06) | US-04 | none | `4d9ec1bf` |
| 🟢 [T-07: Page of rules, and make mutate](#t-07) | US-05 | [T-02](#t-02), [T-03](#t-03) | `b22a324a` |

Status: approved in advance by the operator on 2026-12-30. The operator approved the work on all tickets on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- **T-01 goes before the [refactoring epic](../2026-12-30-refactoring-review/tickets.md),** so that no move can change a format unseen. **T-06 comes right after the security epic,** since tests that fail now and then cost time in every check of the epics that follow. The rest starts after the other three epics, from a branch `work/tests` cut from `work/monitoring`. It does not wait for `main`. Changed on the way: T-02 to T-05 start at `1d2547d1` of `work/refactoring`, since they change tests only and need nothing of the monitoring epic.
- T-02 and T-03 touch files that the security epic changes too (`article`, `withdrawal`, `loginguard`), so they come after it.
- **Side by side:** all but T-07. T-05 and T-06 both change `tests/`, but not the same files.
- These tickets change tests only, apart from T-07 (`Makefile`, `AGENTS.md`), a sentence in the handbook in T-01, and a module moved out of `main.tsx` in T-04. If a new test finds a fault, the ticket stops there and reports it.
- A ticket is done when its criteria hold and `make check` passes on the merged result, with `make web-test` for T-04. The time of `make test` before and after is in the report.
- The epic ends with the code review and `CHANGELOG.md`. There is no `demo.md`: an operator sees nothing of it.

<a id="t-01"></a>

### T-01: Files with the formats on disk

- Made with the released v0.10.0 and kept in `testdata/`: a cycbuff of 64 KiB, a small `articles.pebble`, one queue segment. A note says with which commands.
- A test opens a copy of each and compares articles, rows and entries with values written by hand.
- The message of a failure says: the format has changed; stores in use need a version number and a way to update.
- Chapter 16 of the handbook says which stores hold a version.

Evidence: the three changes of the cross-check (magic strings, key prefixes, order of fields), each tried and taken back, fail.

<a id="t-02"></a>

### T-02: Rules for articles and cancels

- Tables for `ValidMessageID`, `ValidMailboxList`, `CompletePost`, `BeforeRelay`, and the site names that can stand in a Message-ID. One post with folded fields that are dropped.
- Tables for `ValidLocks`, `ValidKeys` and `CancelTarget`. The test of nested comments has a real key inside the nested one.
- Start from [`reports/trial-tests/`](reports/trial-tests/). Its names and messages need work. Expected values come from RFC 5536, 5537 and 8315.

Evidence: gremlins on both packages; each survivor that is left is explained in the report.

<a id="t-03"></a>

### T-03: Rules for signatures, logins and queues

- `TestHashesAndVersions` lists the good hashes and versions by hand, with the RFC.
- `TestLogFailureQuotesTheNameAndCutsItTo64Bytes` gets a name of exactly 64 bytes and one of only continuation bytes. The default lockout and the end of a lockout that never was get a case each.
- `peerqueue`: a settled segment that cannot be deleted, a lone deferred entry that has expired, an error of `Take`, a foreign file in the directory. `peerflow`: a legacy session in transfer while its peer changes to a login and back, and `Remove`.
- `TestInitAndSavesWriteVersion2` gets a name that says what it checks.

Evidence: SHA-384 taken out of the table, and hash 12 added, both fail. gremlins as in T-02 for `loginguard`, `peerqueue` and `peerflow`.

<a id="t-04"></a>

### T-04: Start the newsreader in a test

- `web/readers/src/main.test.ts`, built like `web/peers/src/main.test.ts`, with the five cases of US-03.
- The rules for focus and keys may move from `main.tsx` to a module of their own if that makes the test simpler. What happy-dom cannot do (real scrolling, `:hover`) is named in the file.

Evidence: each of the five, taken out and put back, fails a test.

<a id="t-05"></a>

### T-05: Storage tests that decide the order

- The cases of the wrap sweep move from `tests/ring_horizon_test.go` to `internal/storage`, where the test calls the sweep. One daemon test stays for the way through all layers. The skip is gone.
- The case of `tests/storage_retire_test.go` that waits for names in the stack dump moves to `internal/storage` and waits for the shut gate, as `gate_test.go` does. `waitForGoroutine` is gone.

Evidence: refactoring S3 of the [report](reports/trials.md#trial-1-do-the-tests-stay-valid), applied and taken back, breaks nothing. The flaky test leaves `future-work.md`.

<a id="t-06"></a>

### T-06: Tests that fail now and then

- `TestWebStorage` waits for `running` before it offers the article.
- `TestCommandsGiveUpWhileAFilingIsHeld` (`tests/full_disk_test.go:234`) gets a limit that only guards against a hang, or a condition to wait for.

Evidence: each passes 50 times in a row while a full `make test` runs beside it. The cause of the first is only suspected: the report says whether it was found.

**Done, in tests only.** The first was found and shown: a sync round had seen the low space, and only a later one lets articles in. Three more that failed under load were repaired: the crosspost from a reader (a deadline of 30 s for the whole session of the fake peer), the wait of a web login (real timeouts of 100 ms), and the delivery beside a bad article (a guard of 10 s; its cause is only suspected). Each passed 52 to 60 times in a row under load. **Open:** `internal/weblogin` hung once, which nobody could repeat; and `wrap_sweep` of [future work](../../future-work.md) was not looked at.

<a id="t-07"></a>

### T-07: Page of rules, and make mutate

- `developer/testing.md` from the [proposal](reports/reading.md#proposed-page-rules-for-new-tests), at most one page, with the lessons of T-02 to T-06. `AGENTS.md` links it.
- `make mutate PKG=...` with the settings of the [report](reports/trials.md#trial-2-do-the-tests-fail). It says how to install gremlins if it is missing, and stops after 20 minutes. `make help` lists it.
- The entry on mutation testing leaves `future-work.md`.

Evidence: `make mutate PKG=./internal/article` gives a score close to that of T-02.
