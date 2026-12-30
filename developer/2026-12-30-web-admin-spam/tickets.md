```mermaid
flowchart TB
  T01["T-01: Background jobs"]
  T02["T-02: Overview of the filter"]
  T03["T-03: Hits and articles"]
  T04["T-04: Checks and limits"]
  T05["T-05: Rule editor"]
  T06["T-06: Try a rule"]
  T07["T-07: Handbook, load, security review"]
  T02 --> T03
  T02 --> T04
  T02 --> T05
  T01 --> T06
  T05 --> T06
  T03 --> T07
  T04 --> T07
  T06 --> T07

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05 done
  class T06 inflight
  class T07 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Background jobs](#t-01) | US-04 | none | `b8b3dcb3` |
| 🟢 [T-02: Overview of the filter](#t-02) | US-01 | none | `b9f1dc1e` |
| 🟢 [T-03: Hits and articles](#t-03) | US-02 | [T-02](#t-02) | `8d470777` |
| 🟢 [T-04: Checks and limits](#t-04) | US-03 | [T-02](#t-02) | `3175ef1f` |
| 🟢 [T-05: Rule editor](#t-05) | US-04 | [T-02](#t-02) | `8271e842` |
| 🔶 [T-06: Try a rule](#t-06) | US-04 | [T-01](#t-01), [T-05](#t-05) | |
| 🟥 [T-07: Handbook, load, security review](#t-07) | US-05 | [T-03](#t-03), [T-04](#t-04), [T-06](#t-06) | |

Status: approved by the operator on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md). The epic starts when [stage 1](../2026-12-30-web-admin/tickets.md) of the web admin interface and the [spam filter](../done/2026-12-29-spam-filter/tickets.md) are in `main`. T-01 needs only the former.

## Integration

- Branch `epic/web-admin-spam`, started from `epic/web-admin-daily` with T-01 of stage 2 and the calls of stage 1. T-01 runs beside them, the others after the spam filter is in `main`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass, and `make check` and `make web-test` pass on the merged result. Tests are package tests where possible, and fast.
- All calls need full access but that of T-02. Paths below are after `/admin/api`.
- Tickets with a page follow the rules of [stage 2](../2026-12-30-web-admin-daily/tickets.md#integration) for calls, examples and changes. If stage 2 is not in `main` yet, the refusal of stale views and the pattern field (its T-02) are taken from there first.
- Each ticket leaves a report in `reports/`. It updates the references that the docs tests compare with the code; T-07 writes the handbook.
- **Side by side:** T-01 and T-02; then T-03, T-04 and T-05. They share the menu and `web/dist`, which is built again after a merge.

<a id="t-01"></a>

### T-01: Background jobs

- An action that takes long runs as a job: the call answers at once with a number, and `GET /jobs/{id}` has the state, the progress, the results so far and at last the end or the error. `DELETE` stops a job whose action can be stopped, and says so if it cannot.
- A job goes on when the browser goes away, and ends with the daemon. Each admin with full access finds the jobs of all, with who started them. At most 4 run at once, and of one kind only one. A finished one is kept for an hour, with at most 1,000 results.
- Its entry in the journal comes at its end, with the result.
- The app shows running jobs on every page, and announces the end.

Evidence: tests with an action made for them: progress, end, error, stop, a stop of the daemon, too many at once.

<a id="t-02"></a>

### T-02: Overview of the filter

- `GET /spam`, open to read-only accounts, has what `gonn spam status` has. The page of US-01, with the charts from the history, which takes up the `gonn_spam_…` series.
- The items for the overview of the site: a running flood, failures of the filter, rules past their date.
- Without a hit yet, the page says what the filter waits for.

Evidence: tests for each item, and for a site with all checks off.

<a id="t-03"></a>

### T-03: Hits and articles

- Calls for the list with all its filters, in pages, and for one article with its hits, from its groups or from `spam`. Hits of one flood are put together by the daemon.
- The article is decoded with `internal/articletext`, and sent as text. The page shows it as text: no HTML, no links that lead anywhere, no pictures. The answer has at most 256 KiB of text and says if there is more.
- "Make a rule" fills in sender, subject, linked address or posting host, escaped so that the pattern means exactly that text.
- The search for a Message-ID, with its answer also for one that gonn does not know.

Evidence: tests with hostile articles, in the interface and in the page; escaping of each character that means something in a pattern; an article that is gone; 10,000 hits.

<a id="t-04"></a>

### T-04: Checks and limits

- Calls for modes and all `spam.…` settings, and for the setting of a peer, through the actions of `gonn spam mode`, `config set` and `gonn peer`.
- `GET /spam/{check}/limit?value=…` counts the remembered hits above a limit. For a flood it uses its number, and not the places it has in the list.
- The first `drop` without a buffer gets the space needed and the question from the daemon, in the words of the command. The buffer is made as in the command, as a job if T-01 is there.

Evidence: tests for each setting and the way back to its default; a yes and a no to the buffer; the count for limits above, at and below the present one.

<a id="t-05"></a>

### T-05: Rule editor

- Calls for the list, add, change and remove. A changed rule keeps its place, its counts and the comments of the file.
- `POST /spam/rules/check` says whether a rule is valid, with the place of an error, and whether it matches a given article, and where. The daemon does this, since expressions in a browser are not the same.
- Edits by hand that are not loaded are kept, as with the command.

Evidence: tests for each field and action, for errors in each part of a rule, and for a pattern of the largest size allowed.

<a id="t-06"></a>

### T-06: Try a rule

- The try of `gonn spam rule try` as a job, with progress, hits as they come, and stop.
- The editor remembers which form of a rule was tried. Saving another one as `drop` or `accept` asks.

Evidence: a daemon test with known hits; a try that is stopped after its first hit; the load numbers.

<a id="t-07"></a>

### T-07: Handbook, load, security review

- The places that US-05 names. Every command shown was run.
- `make load` with and without a try from the browser.
- The security review of T-03, and a round through the pages in the three browsers, on a phone, by keyboard and with VoiceOver.

Evidence: the docs tests; numbers, review and round in reports.

## Notes

- **Chosen here:** 4 jobs, 1,000 results, 256 KiB of text.
- Stage 4 uses T-01 for storage and maintenance.
