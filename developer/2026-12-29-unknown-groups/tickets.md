```mermaid
flowchart TB
  T01["T-01: The group junk"]
  T02["T-02: Switch junk on and off"]
  T03["T-03: Count the unknown groups"]
  T04["T-04: The junk list"]
  T05["T-05: The list of proposals"]
  T06["T-06: Decide"]
  T07["T-07: Documentation"]
  T01 --> T02
  T01 --> T03
  T03 --> T04
  T04 --> T05
  T05 --> T06
  T02 --> T07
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
| 🟢 [T-01: The group junk](#t-01) | US-01 | none | `f1e508a6` |
| 🟢 [T-02: Switch junk on and off](#t-02) | US-01 | [T-01](#t-01) | `c98149ad` |
| 🟢 [T-03: Count the unknown groups](#t-03) | US-02 | [T-01](#t-01) | `bbfe25f1` |
| 🟢 [T-04: The junk list](#t-04) | US-04 | [T-03](#t-03) | `418e2927` |
| 🟢 [T-05: The list of proposals](#t-05) | US-02, US-03 | [T-04](#t-04) | `103c2a47` |
| 🔶 [T-06: Decide](#t-06) | US-03 | [T-05](#t-05) | |
| 🟥 [T-07: Documentation](#t-07) | US-05 | [T-02](#t-02), [T-06](#t-06) | |

Status: approved by the operator on 2026-12-29, with the merge into `main`. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `epic/unknown-groups`. Started from `37d32656`, with signed control messages and header search in it. Legacy feeds is built beside it, and reaches this branch through `main`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass and `make check` passes on the merged result. Tests are package tests where possible, and fast.
- Each ticket leaves a report in `reports/`, committed on its branch.
- All tickets work on the way an article is admitted, or on the same commands, so they run one after the other. Only T-02 can run beside T-03 to T-06.

<a id="t-01"></a>

### T-01: The group junk

Where the site has a metabuf for `junk` and it is switched on:

- An article from a peer that names no carried group is filed in `junk` only, after all other checks. The peer gets `235` or `239`. It is not relayed, whatever the peers subscribe to, and no storage rule applies to it.
- Accounts see `junk` only if their pattern names it. That holds for every way in: the lists of groups, `GROUP`, `NEWNEWS`, access by Message-ID, the web newsreader, its search and its threads. Nobody can post there.
- The name is reserved like those of the control groups. A site that carries a group called `junk` is told so, and keeps it; the new group cannot be switched on there.
- A cancel or `Supersedes` that names only unknown groups works on articles in `junk`, by the rules for all others. It is filed there too, and is not counted as an article for its groups.
- The counters of articles have a state of their own for articles in `junk`.
- If the buffer cannot take an article, it is rejected as today. That never stops the feed.

Evidence: session tests for `IHAVE` and `TAKETHIS`; one test for each way in, with the patterns `*`, `*,!junk` and `*,junk`; a test that a `junk` buffer that wraps leaves the others alone; a relay test.

<a id="t-02"></a>

### T-02: Switch junk on and off

- `gonn init` makes the buffer of 256 MiB and switches `junk` on.
- `gonn group junk enable [--size]` does the same on an existing site: it says how much space it takes, asks, and makes the buffer at once. It stops if other changes to the storage are staged, so that it does not carry them out too. `gonn group junk disable` switches it off and keeps the buffer, which can then be retired as any other.
- Without the setting, `junk` is off, so an upgrade changes nothing.

Evidence: command tests, with too little space and with staged changes; a daemon test that switches it on and off without a restart.

<a id="t-03"></a>

### T-03: Count the unknown groups

gonn remembers unknown groups, with `junk` on or off.

- For each: number of articles, number of authors, first and last time, peers, articles with `Approved`, and subject and Message-ID of the last one.
- Authors are kept as short hashes with a random key of the site, at most 16 for each group. More are shown as "16 or more". No name or address is stored.
- An article with a carried group, a control message and a post of a reader do not count. A Message-ID counts once.
- The table has at most 10,000 groups. The order in which they go is that of US-02. Of one article, only the first 20 unknown groups count.
- Admission only changes the table in memory. It is written once a minute and at the stop, so a crash can lose the last minute.
- `metadata.sqlite` gets a new schema version.

Evidence: package tests for the counting and the limits, with 100,000 invented names; a test over a restart; `make load` with articles for unknown groups, against the baseline.

<a id="t-04"></a>

### T-04: The junk list

- A file of the site has the patterns, with the syntax of other group patterns, and `reload` reads it. If it is damaged, the old list stays in use.
- An article whose unknown groups all match is rejected as today. So is an unsigned `newgroup` for a group that matches. A genuine one, and `gonn group add`, create the group in spite of it. The list never matches a carried group.
- `gonn group junk add`, `list` and `remove` change it. `add` takes the matching groups out of the table of T-03. `list --as-subscription` prints the patterns as exclusions.

Evidence: tests with patterns that match some or all of the groups; a test that a removed pattern lets a group come back; a test with a genuine `newgroup`.

<a id="t-05"></a>

### T-05: The list of proposals

- An unsigned `newgroup`, or one whose key is not known, for a group that is not carried goes on the review list. It is a proposal at once. Its place in the list is after all messages for carried groups: when the list is full, it goes first. The article itself is filed in `junk`, or rejected if that is off. One with a bad signature is only logged, as today.
- `gonn group unknown list` shows the proposals with all that US-02 names, the default answer of US-03 and its reason. `--all` shows every group in the table. `--output json` works.
- A group that comes to be carried in any way leaves the table.
- `gonn stats` and the metrics have the number of proposals.

Evidence: a table test with one row for each default, similar names and `Approved` included; a test with a full review list; a test that a group added by hand is gone from the list.

<a id="t-06"></a>

### T-06: Decide

- `gonn group unknown review` goes through the proposals on a terminal and asks for each: create, create all like it, junk, or later. Enter takes the default. Ending it early keeps what was decided.
- `gonn group unknown create <group>…`, `create --like <group>` and `junk <group>… [--hierarchy]` do the same for scripts.
- **Create** uses the description and moderation of the `newgroup` that waits, and resolves it. **Create all like it** takes all proposals and waiting `newgroup` messages of the hierarchy, shows the names, asks once, and creates all or none. It is refused in a hierarchy whose key is on. **Junk** dismisses the `newgroup`.
- Each decision looks again at what is true at that moment. If a control message created the group meanwhile, gonn says so and goes on.
- New articles arrive in a created group. Those in `junk` stay there.

Evidence: a test for each decision, with and without a `newgroup`; a test of "all or none" with a write that fails; a daemon test from the first article to each decision.

<a id="t-07"></a>

### T-07: Documentation

All places US-05 names. Every command shown was run.

- `make load` and `make relay-load` against the baseline, with `junk` on.

Evidence: the docs tests; the numbers in the report.

## Notes

- **Not before signed control messages is in `main`.** It has the control groups and the review list that this builds on. By the agreed order, legacy feeds come first. The plan is then checked against the changed code.
- **Two lists, two commands:** `gonn group unknown` has the groups that wait for a decision, and `gonn group junk` those decided against, and the group `junk` itself.
- **Limits chosen here:** 10,000 groups in the table, 16 authors for each, 20 groups of one article. They keep the table at a few MB.
- **Spam** counts like any article until the spam filter epic decides otherwise.
