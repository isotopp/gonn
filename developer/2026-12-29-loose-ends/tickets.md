```mermaid
flowchart TB
  T01["T-01: Counters for refused and deferred transfers"]
  T02["T-02: A pause ends with its agreement"]
  T03["T-03: Remove the old command paths"]
  T04["T-04: A page with the log messages"]
  T05["T-05: One home for each explanation"]
  T01 --> T04
  T02 --> T04
  T03 --> T04
  T04 --> T05

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03 done
  class T04 inflight
  class T05 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Counters for refused and deferred transfers](#t-01) | US-01 | none | `b5008a07` |
| 🟢 [T-02: A pause ends with its agreement](#t-02) | US-02 | none | `ab284503` |
| 🟢 [T-03: Remove the old command paths](#t-03) | US-03 | none | `0d44f2eb` |
| 🔶 [T-04: A page with the log messages](#t-04) | US-04 | [T-01](#t-01), [T-02](#t-02), [T-03](#t-03) | |
| 🟥 [T-05: One home for each explanation](#t-05) | US-05 | [T-04](#t-04) | |

Status: approved by the operator on 2026-12-29. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `epic/loose-ends`, started from `15c65609`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass and `make check` passes on the merged result. Tests are package tests where possible, and fast.
- Each ticket leaves a report in `reports/`, committed on its branch.

<a id="t-01"></a>

### T-01: Counters for refused and deferred transfers

- An oversized or badly framed article counts once as `rejected`, with `IHAVE` and `TAKETHIS`. One whose Message-ID gonn already knows, or gets from another peer at that moment, counts once too.
- Deferred offers have a series of their own with the reason, in the metrics and in `gonn stats`, text and JSON. `CHECK`, `IHAVE` and `TAKETHIS` count alike.
- `metrics.md` describes both, and the alerts in `docs/examples` still fit.

Evidence: a session test for each command and case that reads the counters.

<a id="t-02"></a>

### T-02: A pause ends with its agreement

- The rule is in the peers registry, in one place, so that every command that removes an agreement follows it.
- Handbook and command reference say it. The steps of the depeering handout are run once as written.

Evidence: registry tests for both directions, and a daemon test that pauses, removes, sets up again and transfers an article.

<a id="t-03"></a>

### T-03: Remove the old command paths

- The aliases, their helpers and their tests go. A test shows that `operator` and `user` are refused.
- Docs, examples, scripts and the text that gonn itself prints have no old path.
- Chapter 16 keeps the part on the one NNTP listener pair. For each rule in the other parts, the report says in which chapter it is now, or that it no longer applies.

Evidence: the test, the docs tests, and the search for old paths in the report.

<a id="t-04"></a>

### T-04: A page with the log messages

- `reference/log-messages.md` as US-04 describes it, linked from the index, chapter 11 and chapter 17.
- The tests read the log calls, metrics and replies from the source or the running code, whichever is simpler. A message that is put together at run time is on the page with its fixed part.

Evidence: each test fails when an entry is missing on either side.

<a id="t-05"></a>

### T-05: One home for each explanation

- The four explanations, the split of `cli.md` and the shorter chapter 14, as US-05 says.
- Tests that read `cli.md` follow the split.

Evidence: the docs tests, and the table of where each removed paragraph is now.

## Notes

- **T-01 to T-03 can start now** and run beside each other. They touch different code: sessions and counters, the peers registry, the commands.
- **T-04 and T-05 wait** until signed control messages, header search and legacy feeds are in `main`. The branch takes in `main` first.
- The epic can go to `main` in two parts, T-01 to T-03 first, if the operator wants that. Legacy feeds changes the peers registry too, so T-02 should be in `main` before it starts.
