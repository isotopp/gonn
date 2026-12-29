```mermaid
flowchart TB
  T01["T-01: Measure the header file"]
  T02["T-02: The header file"]
  T03["T-03: The file follows the article store"]
  T04["T-04: Commands and metrics"]
  T05["T-05: Search in the reader API"]
  T06["T-06: Search in the newsreader"]
  T07["T-07: XPAT"]
  T08["T-08: Documentation"]
  T01 --> T02
  T02 --> T03
  T03 --> T04
  T03 --> T05
  T05 --> T06
  T04 --> T08
  T06 --> T08
  T07 --> T08

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Measure the header file](#t-01) | US-05 | none | `1059d94f` |
| 🟢 [T-02: The header file](#t-02) | US-01, US-05 | [T-01](#t-01) | `b131044b` |
| 🟢 [T-03: The file follows the article store](#t-03) | US-05 | [T-02](#t-02) | `272799eb`, `6516e6fa`, `bf654c1f` |
| 🟢 [T-04: Commands and metrics](#t-04) | US-04 | [T-03](#t-03) | `5ff897c4` |
| 🟢 [T-05: Search in the reader API](#t-05) | US-01, US-02 | [T-03](#t-03) | `de1a377e` |
| 🟢 [T-06: Search in the newsreader](#t-06) | US-01, US-02 | [T-05](#t-05) | `3e30286f` |
| 🟢 [T-07: XPAT](#t-07) | US-03 | none | `d293bdf3` |
| 🟢 [T-08: Documentation](#t-08) | all | [T-04](#t-04), [T-06](#t-06), [T-07](#t-07) | `507f949b` |

Status: approved by the operator on 2026-12-29. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `epic/header-search`, started from `f953472b`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass and `make check` passes on the merged result. Tests are package tests where possible, and fast.
- Each ticket leaves a report in `reports/`, committed on its branch.

<a id="t-01"></a>

### T-01: Measure the header file

Settle the form of a row, and measure it, before anything depends on it.

- A row has what a search needs: subject, author's name and address in lower case and without accents, date, groups with numbers, the hashes of the article's own Message-ID and of its parent's.
- Measured with the articles of `make menu-load`, and if the operator provides some, with real ones: bytes per row; the time of a search over 1, 5 and 10 million rows, cached and uncached; and the time to build the file from the buffers.

**If a search over 5 million cached rows takes more than a second, work stops here and the plan goes back to the operator.**

Evidence: a benchmark in the repository, and the numbers in `measurements.md`.

<a id="t-02"></a>

### T-02: The header file

A package `internal/headerfile`, which knows nothing of users or HTTP.

- It appends rows in order of arrival, in segments, and deletes a segment when no article in it is left.
- A search runs from the newest row back, with several readers, and stops at its limit, at the oldest day or when its context ends. It can go on from where a page ended.
- After a crash it drops a torn end; a damaged segment is reported.

Evidence: package tests, also with a torn end and a damaged segment; the benchmark of T-01 on it.

<a id="t-03"></a>

### T-03: The file follows the article store

- A worker in the daemon reads new arrivals from the article store in order, decodes their headers and appends rows. Filing does not know about it.
- It goes on where it stopped, so a start after a crash and a rebuild are the same work from another place. It slows down when the feed is busy, and stops when space is low.
- A rebuild makes a new file while searches use the old one, and then puts it in its place (the operator, 2026-12-29).
- A setting switches it, on by default. A failure of the file never fails filing or the start of gonn.

Evidence: daemon tests for following, restart and a deleted file; `make load` and `make relay-load` against the baseline.

<a id="t-04"></a>

### T-04: Commands and metrics

`gonn search status`, `enable`, `disable` and `rebuild`, with JSON for `status`, and the same numbers in the metrics, as US-04 lists them.

Evidence: command tests; the metrics table test.

<a id="t-05"></a>

### T-05: Search in the reader API

- `GET /readers/api/v1/search` with the options of US-01, a page at a time; and a call that gives the thread of an article, read parts included.
- Each hit is looked up in the article store before it is shown, so cancelled and expired articles do not appear. Groups are filtered by the account's view.
- Without the header file, a search needs one group and reads its articles.
- A limit of searches at a time, for each reader and for all.
- Both calls are entered in `internal/apirecord/readers-v1.txt` as additions, and described in the reference.

Evidence: API tests, with hidden groups in results and in the number of pages, crossposts, encoded headers, and a cancelled article; `TestTheCodeKeepsTheRecord`.

<a id="t-06"></a>

### T-06: Search in the newsreader

A view for the search and its results, by keyboard, mouse and touch. From a hit the reader opens the article or its thread, and comes back to the results. The keys and texts follow those of the app, and it works on a phone and with a screen reader's landmarks and labels.

Evidence: `make web-test`; the flow tried in the browser against a real gonn, with screenshots in the report.

<a id="t-07"></a>

### T-07: XPAT

- `XPAT` as RFC 2980 section 2.9 and INN have it: several patterns are joined with blanks into one, matching minds the case, and an empty result is a normal one.
- It covers the fields of the overview, decoded or raw, by range or Message-ID, and is in `HELP`.
- It streams, ends when the client goes, and has a limit of commands at a time.

Evidence: session tests with the patterns of Thunderbird and slrn; the time over 100,000 articles in the report.

<a id="t-08"></a>

### T-08: Documentation

The handbooks for operators and readers, the references for CLI, settings, metrics, NNTP and the reader API, an alert for the lag, and `developer/future-work.md`, where full text moves to "Accepted or dropped".

Evidence: the docs tests; every command shown was run.

## Notes

- **In parallel:** T-07 does not depend on the others. T-04 and T-05 can run beside each other.
- **Privacy:** the header file holds who wrote what and when, as the buffers do. It is private to gonn and holds nothing the articles do not have. It need not be in a backup.
- **Search terms** are not logged.
