# A handbook for readers: tickets

Derived from the [user stories](user-stories.md) that the operator approved on 2026-12-18. The operator chose "approve, and build", so these tickets were not shown before the work.

```mermaid
flowchart TB
  T01["T-01 The handbook's frame"] --> T02["T-02 News, and programs"]
  T01 --> T03["T-03 The newsreader"]
  T03 --> T04["T-04 Keys that match the app"]
  T01 --> T05["T-05 Writing and privacy"]
  T01 --> T06["T-06 Help leads here"]
  T02 --> T07["T-07 Short handouts, and demo"]
  T03 --> T07
  T04 --> T07
  T05 --> T07
  T06 --> T07

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Commit |
|---|---|---|---|
| 🟢 [T-01: The handbook's frame](#t-01) | US-06 | none | `7cef363` |
| 🟢 [T-02: News, and programs](#t-02) | US-01, US-02 | [T-01](#t-01) | `5c5e212` |
| 🟢 [T-03: The newsreader](#t-03) | US-03 | [T-01](#t-01) | `1315de8` |
| 🟢 [T-04: Keys that match the app](#t-04) | US-04 | [T-03](#t-03) | `a75a6f4` |
| 🟢 [T-05: Writing and privacy](#t-05) | US-05 | [T-01](#t-01) | `d87b2ec` |
| 🟢 [T-06: Help leads here](#t-06) | US-06 | [T-01](#t-01) | `82f1b67` |
| 🟢 [T-07: Short handouts, and demo](#t-07) | US-07 | [T-02](#t-02) to [T-06](#t-06) | `c31a026` |

## Integration

- Branch `epic/reader-handbook`, started from `5d5589d` (`main` with the approved stories, 2026-12-18).
- Merged into `main` and released as v0.5.0 on 2026-12-18, after the [code review](code-review.md).
- One agent works on the tickets in order, on this branch. Each ticket is at least one commit, with a report in `reports/`. T-06 is the only one that changes the app, so the others touch no file of `web/`, except the test of T-04.

## For every ticket

- The pages follow the [handbook for peers](../../../docs/peer/README.md) in form: a start page that says who it is for and what to read, then short chapters with tables of tasks.
- Every statement about the newsreader was seen in the app, at the version on the branch. Every statement about gonn was checked in the code.
- Plain words. No term of server administration without an explanation, and the [glossary](../../../docs/reference/glossary.md) where one helps.
- `make check` passes, and `make web-test` as well where a ticket touches `web/`. No benchmarks, no race tests (operator, 2026-12-17).

<a id="t-01"></a>

### T-01: The handbook's frame

- `docs/reader/` with a start page, embedded like `docs/peer/`, and an entry in `Published`. `/handbooks/reader/` is served. The test in `internal/management` that uses that address as an example of a missing handbook takes another.
- `/`, `/handbooks/`, [chapter 10](../../../docs/handbook/10-readers.md) and `docs/README.md` name the handbook.

**Done when** the handbook is listed and served by a running daemon, and the tests for handbooks pass.

<a id="t-02"></a>

### T-02: News, and programs

- US-01 and US-02 complete: one chapter on what news is and its customs, and one on Thunderbird, tin and other programs, with the problems and their remedies.

**Done when** Thunderbird and tin were set up by these steps against a daemon, if they can be run here, with their versions in the report. Otherwise the steps are marked as awaiting the operator.

<a id="t-03"></a>

### T-03: The newsreader

- US-03 complete: the idea, a chapter for each task, the way without single keys, several devices, drafts.
- The section of the handout on the browser is the source. Its explanation moves here; T-07 takes it out of the handout.

**Done when** each chapter was gone through in the app at 1024 and at 390 pixels against a daemon.

<a id="t-04"></a>

### T-04: Keys that match the app

- US-04 complete: one page with the keys by screen, and a Vitest test that reads the page and the app's list of commands (`web/readers/src/logic/commands.ts`) and fails on any difference, naming the page.
- The test needs no change to the app's code. If the page is easier to check in a fixed form, such as one table for each screen, choose that form.

**Done when** the test fails after a key is changed in a copy of the app, and `make web-test` passes.

<a id="t-05"></a>

### T-05: Writing and privacy

- US-05 complete, for programs and for the browser.
- The messages are compared with the code, and the statements on privacy with [chapter 15](../../../docs/handbook/15-security.md#what-you-can-see-of-a-reader) and with the headers of a real post from a program and from the browser.

**Done when** the comparison is in the report.

<a id="t-06"></a>

### T-06: Help leads here

- The newsreader's help (`?`, and **More** on a phone) has a link to `/handbooks/reader/` that opens a new tab, with the same ARIA and theme rules as the rest of the app. `THEMING.md` lists any new class.
- Neither the place in a group nor a draft is lost, also if the browser opens the link in the same tab: going back restores both.
- `web/dist` is rebuilt and committed.

**Done when** a test covers the link, `make web-test` passes, and the link was followed in a browser in the middle of a group and with a half-written post, there and back.

<a id="t-07"></a>

### T-07: Short handouts, and demo

- US-07 complete: the handout for readers with the values of the site and links to the handbook; the handouts on posting and cancelling gone or reduced; links that led to them corrected.
- For a site without the web listener, the handout links to the source on GitHub.
- `demo.md` leads the operator through the handbook from the app and from a handout, and was run.

**Done when** one filled-in handout for each kind of site is in the epic, a search finds no explanation in two places, and `make check` and `make web-test` pass.

## Not checked by the builder

A person new to news (US-01), Firefox, Safari and real phones need the operator, unless a report says otherwise.
