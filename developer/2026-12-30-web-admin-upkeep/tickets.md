```mermaid
flowchart TB
  T01["T-01: Settings"]
  T02["T-02: Moderators, message, mail"]
  T03["T-03: Control keys"]
  T04["T-04: Storage, look"]
  T05["T-05: Storage, change"]
  T06["T-06: Maintenance jobs"]
  T07["T-07: Handbook and final review"]
  T04 --> T05
  T01 --> T07
  T02 --> T07
  T03 --> T07
  T05 --> T07
  T06 --> T07

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T06 done
  class T05 inflight
  class T07 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Settings](#t-01) | US-01 | none | `0a2c2229` |
| 🟢 [T-02: Moderators, message, mail](#t-02) | US-02 | none | `bfa1e9f6` |
| 🟢 [T-03: Control keys](#t-03) | US-03 | none | `743f4ac9` |
| 🟢 [T-04: Storage, look](#t-04) | US-04 | none | `17a10827` |
| 🔶 [T-05: Storage, change](#t-05) | US-04 | [T-04](#t-04) | |
| 🟢 [T-06: Maintenance jobs](#t-06) | US-05 | none | `e927cc04` |
| 🟥 [T-07: Handbook and final review](#t-07) | US-06 | [T-01](#t-01), [T-02](#t-02), [T-03](#t-03), [T-05](#t-05), [T-06](#t-06) | |

Status: approved by the operator on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md). The epic starts when stages [1](../2026-12-30-web-admin/tickets.md), [2](../2026-12-30-web-admin-daily/tickets.md) and [3](../2026-12-30-web-admin-spam/tickets.md) are in `main`. Of stage 3 it needs only the background jobs (T-01), and of stage 2 the pattern field and stale views (T-02).

## Integration

- Branch `epic/web-admin-upkeep`, started from `epic/web-admin-spam` at `d035ad67`, which has the background jobs of stage 3, and T-01 and T-02 of stage 2. The operator wants all stages built in one go, so it does not wait for `main`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass, and `make check` and `make web-test` pass on the merged result. Tests are package tests where possible, and fast.
- All calls need full access. Paths below are after `/admin/api`.
- Tickets with a page follow the rules of [stage 2](../2026-12-30-web-admin-daily/tickets.md#integration) for calls, examples and changes.
- Each ticket leaves a report in `reports/`. It updates the references that the docs tests compare with the code; T-07 writes the handbook.
- **Side by side:** T-01 to T-04. T-06 comes after T-01, since `search enable` and `disable` go through its settings, and T-04 after the metrics pages of stage 1, whose history it reads. They share the menu and `web/dist`, which is built again after a merge.

<a id="t-01"></a>

### T-01: Settings

- The settings table says for each setting whether the web may change it, and if not, why ([ADR 0003](../2026-12-30-web-admin/adr/0003-what-only-the-commands-can-do.md)). A test fails for a setting that does not say. The daemon refuses such a change from the web, whatever the page does.
- `config show --sources` gains `--output json`, with kind, default, source, description, and how a change takes effect. The page is made from it, so a new setting appears by itself.
- `PUT /settings/{key}` through `config.set`, and `POST /reload`.
- The warnings for `nntp.*`, `reader.enabled`, `web.*` and `metrics.*` name how many peers and readers are connected now.
- A reload or a setting can move or close the listener that the page comes from. The page says so before, and afterwards where it is now, if it can know.

Evidence: a table test over all settings; one of each kind through the page; a value that a flag sets; a reload with a broken file.

<a id="t-02"></a>

### T-02: Moderators, message, mail

- Calls for the moderators list (whole text, set, clear, and the address for a group in a given text) and the message of the day (text, set, clear). Errors carry the line.
- The mail check as a job, with the step that failed. It sends to the address that the command would.

Evidence: tests for errors in lines, for a stale text, and for each failing step of the mail check with the present test server.

<a id="t-03"></a>

### T-03: Control keys

- Calls for the list, on, off, pattern, remove, defaults, and import in two steps: look, then take. The second step takes only the key that the first one showed.
- The list gains type and bits, and the page says which keys are weak by today's standards, in the words of the handbook.

Evidence: tests for each change; the refused imports of the command; a signed message before and after its key is on.

<a id="t-04"></a>

### T-04: Storage, look

- `storage rule list` gains `--output json`, with active and staged state. `GET /storage` joins it with the buffers, sizes and rates.
- The estimate of how long a metabuf keeps articles: its size by the bytes written to it in the last day, from the history. Without a day of history there is none.
- For a group: the rule, the metabuf and the estimate.

Evidence: tests for the estimate with a buffer that is not full yet, an idle one and one with `trash`; the page of an empty site.

<a id="t-05"></a>

### T-05: Storage, change

- Calls for all staged changes and for retiring; apply, drain and remove as jobs.
- One action, new also as a command (`gonn storage discard`), drops the staged changes.
- Before applying, the daemon says what will be made and deleted and how much space that takes against what is free. If the staged state is another by then, it refuses.

Evidence: a daemon test from an empty metabuf to an article in it; a disk that is too small, with nothing changed; a drain that is under way when the page is loaded again.

<a id="t-06"></a>

### T-06: Maintenance jobs

- Expiry, the check of the stores and `search rebuild` as jobs, and `search status` on the page. `search enable` and `disable` go through the settings, with the words of the command about what is deleted.
- The last result of each comes from the journal, which has them since stage 1.

Evidence: tests for each job, a second start, and a failed check that shows up on the overview.

<a id="t-07"></a>

### T-07: Handbook and final review

- The places that US-06 names, with the table of commands and its test.
- The review of the whole interface against ADR 0003: every call, and what somebody with a stolen session could reach. A round through all pages as in the stages before.

Evidence: the docs tests; review and round in reports.

## Notes

- **The journal has no entry for `storage check` and `mail check`,** since they change nothing. T-06 needs the last result of the check, and enters it.
- T-01 is the most useful of these, and can go to `main` by itself.
- `gonn storage discard` is the only new command. Today no command drops staged changes.
