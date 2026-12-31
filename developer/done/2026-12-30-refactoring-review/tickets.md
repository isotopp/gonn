```mermaid
flowchart TB
  T01["T-01: Same addresses and names on both sides"]
  T02["T-02: Remove dead code"]
  T03["T-03: One way to show an article"]
  T04["T-04: One frame for JSON calls"]
  T05["T-05: One table of actions"]
  T06["T-06: Spam desk: questions about hits"]
  T07["T-07: Spam desk: rules"]
  T03 --> T06
  T05 --> T06
  T06 --> T07

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Same addresses and names on both sides](#t-01) | US-01 | none | `9cbdfc9e` |
| 🟢 [T-02: Remove dead code](#t-02) | US-06 | none | `f0ce606d` |
| 🟢 [T-03: One way to show an article](#t-03) | US-02 | none | `5de61736` |
| 🟢 [T-04: One frame for JSON calls](#t-04) | US-04 | none | `09420c27` |
| 🟢 [T-05: One table of actions](#t-05) | US-03 | none | `5de61736` |
| 🟢 [T-06: Spam desk: questions about hits](#t-06) | US-05 | [T-03](#t-03), [T-05](#t-05) | `5de61736` |
| 🟢 [T-07: Spam desk: rules](#t-07) | US-05 | [T-06](#t-06) | `5de61736` |

Status: approved in advance by the operator on 2026-12-30. The operator approved the work on all seven tickets on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- The epic starts when all tickets of the security epic are merged and checked, from a branch `work/refactoring` cut from `work/security`. It does not wait for `main`, since nothing can be pushed on 2026-12-30. The security fixes can go out without it. Starting commit: `e2ffc9d1`; the first merge, `13883f10`, are the files with the formats on disk.
- From the [test epic](../2026-12-30-test-review/plan.md), the files that hold the formats on disk come first (Q-01, its [T-01](../2026-12-30-test-review/tickets.md#t-01)), so that no move can change a format unseen. It is started at once, on a branch of its own, since it touches no other file.
- **Side by side:** T-01, T-02, T-03, T-04. **One after the other:** T-03, T-05, T-06 and T-07 all change `cmd/gonn`; T-02 and T-05 both change `daemon.go`.
- A ticket is done when its criteria hold and `make check` passes on the merged result, with `make web-test` if `web/` changed. Moved tests are moved and not rewritten: the report lists each test that had to change in more than its package or receiver, with the reason.
- No ticket is on the path of an article, so no load check is needed. If one turns out to be, it is.
- The epic ends with the code review and `CHANGELOG.md`. There is a `demo.md` for US-01 and US-02, which one can see.

<a id="t-01"></a>

### T-01: Same addresses and names on both sides

- The rule for a poster's address in `web/readers/src/logic/write.ts` becomes that of `internal/readerapi/settings.go`.
- Example files, as `testdata/visible.json` is one, for addresses and for the names of peers, readers, groups and buffers. Go tests and web tests read the same files. The reserved name `trash` for buffers is among them.
- No code is generated.

Evidence: `joe@intranet` posts from the browser in a test; each file fails on both sides if a rule is changed on one.

<a id="t-02"></a>

### T-02: Remove dead code

- `printable`, `ControlMessage` as far as it is only for `groups.yaml`, `Pending`, `validateGroupControlMessages` and `MovePendingControls` go, with their tests.
- The functions that only tests use (list in the [report](reports/review.md), R-14) go to `export_test.go` where one package needs them, and stay where several do.
- Unused helpers in tests that `staticcheck` names go too.

Evidence: `deadcode` with and without the build tags, and `staticcheck`, before and after, in the report.

<a id="t-03"></a>

### T-03: One way to show an article

- One function in `internal/articletext` joins the parts of an article to a text, with a callback for attachments. `writeParts` and `collect` use it. Header fields in `spam_hits.go` go through `Visible`.
- Limits stay as they are for each caller.
- `docs/handbook/19-spam-filter.md` and the reference of the commands say it.

Evidence: test first, with one article through `spam show`, `spam list`, `group control show` and the call of the admin interface.

<a id="t-04"></a>

### T-04: One frame for JSON calls

- A leaf package `internal/webapi` with `readJSON`, `checkContentType`, `sendJSON`, the probe and the headers. `tests/layering_test.go` gets it.
- `adminapi`, `readerapi` and, for the body only, the peers' interface use it.

Evidence: `readerapi/promises_test.go`, `record_test.go`, `TestTheCodeKeepsTheRecord` and `TestEachCallIsGuarded` unchanged; a test for the two headers.

<a id="t-05"></a>

### T-05: One table of actions

- First a test that says for each action its lock and whether it holds posts, against the present code. Then the map from name to lock, holds posts and function, one family at a time. Then the switches go.
- `cmd/gonn/journal_test.go` reads the table and no longer the source (Q-07 of the test review).
- Input stays `[]string`.

Evidence: the first test passes before and after; the daemon tests unchanged.

<a id="t-06"></a>

### T-06: Spam desk: questions about hits

- `internal/spamdesk` with the query for hits and the view of an article. `spam.list` and `spam.find`, `spam.show` and `spam.view` become two texts of one answer each. `storedArticle` is there once.

Evidence: `tests/spam_*_test.go` and `tests/web_admin_spam_*_test.go` unchanged; the tests of `cmd/gonn/spam_*_test.go` that belong to it move along.

<a id="t-07"></a>

### T-07: Spam desk: rules

- Trying and checking a rule, and the change of the rules with file and lock, move to `internal/spamdesk`. `cmd/gonn` keeps the commands.

Evidence: as for T-06. The size of `cmd/gonn` before and after is in the report.
