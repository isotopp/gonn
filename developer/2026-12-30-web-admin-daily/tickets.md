```mermaid
flowchart TB
  T01["T-01: Unloaded edits are safe"]
  T02["T-02: Pattern field and stale views"]
  T03["T-03: Groups"]
  T04["T-04: Control messages"]
  T05["T-05: Checkgroups"]
  T06["T-06: Unknown groups"]
  T07["T-07: Readers"]
  T08["T-08: Peers, look and control"]
  T09["T-09: Peers, set up and change"]
  T10["T-10: Handbook and round"]
  T01 --> T03
  T02 --> T03
  T02 --> T04
  T02 --> T07
  T02 --> T08
  T03 --> T06
  T04 --> T05
  T08 --> T09
  T05 --> T10
  T06 --> T10
  T07 --> T10
  T09 --> T10

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08 done
  class T09 inflight
  class T10 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Unloaded edits are safe](#t-01) | US-04 | none | `53a6b1f4` |
| 🟢 [T-02: Pattern field and stale views](#t-02) | US-01, US-05, US-06 | none | `060f2456` |
| 🟢 [T-03: Groups](#t-03) | US-04 | [T-01](#t-01), [T-02](#t-02) | `1c73ede1` |
| 🟢 [T-04: Control messages](#t-04) | US-01 | [T-02](#t-02) | `89f34143` |
| 🟢 [T-05: Checkgroups](#t-05) | US-02 | [T-04](#t-04) | `62847ef2` |
| 🟢 [T-06: Unknown groups](#t-06) | US-03 | [T-03](#t-03) | `f291d1ba` |
| 🟢 [T-07: Readers](#t-07) | US-05 | [T-02](#t-02) | `480dc93b` |
| 🟢 [T-08: Peers, look and control](#t-08) | US-06 | [T-02](#t-02) | `3da03a52` |
| 🔶 [T-09: Peers, set up and change](#t-09) | US-06 | [T-08](#t-08) | |
| 🟥 [T-10: Handbook and round](#t-10) | US-07 | [T-05](#t-05), [T-06](#t-06), [T-07](#t-07), [T-09](#t-09) | |

Status: approved by the operator on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md). The epic starts when [stage 1](../2026-12-30-web-admin/tickets.md) is in `main`.

## Integration

- Branch `epic/web-admin-daily`, started from `epic/web-admin` with T-01 and T-11 of stage 1. T-01 runs beside stage 1, the others after it. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass, and `make check` and `make web-test` pass on the merged result. Tests are package tests where possible, and fast.
- **Every ticket with a page** adds its calls to `internal/adminapi`, their example answers, the page, and tests on both sides. Where an action still answers with text that the page needs as data, it becomes structured, the command gains `--output json`, and `json-output.md` gets its section.
- **All calls of this epic need full access**, also those that only read. The test over all calls from stage 1 covers that. Paths below are after `/admin/api`.
- **Every changing call** is tested once through the daemon's real action, for its effect and its entry in the journal. The checks of the action itself have their tests already.
- Each ticket leaves a report in `reports/`. It updates the references that the docs tests compare with the code; T-10 writes the handbook.
- **Side by side:** T-01 and T-02; then T-03, T-04, T-07 and T-08. They share the menu and `web/dist`, which is built again after a merge, never merged by hand.

<a id="t-01"></a>

### T-01: Unloaded edits are safe

- Every action that writes `groups.yaml` first checks whether the file is still what gonn last read or wrote, with the check that genuine control messages have already. If not, it changes nothing and says to run `gonn reload` or to undo the edit.
- The report says how `site.yaml`, `readers.yaml`, `junk-groups.txt` and the peer files behave today. Those that lose edits without a word get the same check.
- The point leaves `future-work.md`.

Evidence: a test for each such file: edit by hand, a command that is refused, a reload, the command that works.

<a id="t-02"></a>

### T-02: Pattern field and stale views

- `POST /patterns/try` says for a group pattern whether it is valid, how many carried groups it matches, and the first 50. It changes nothing.
- A part of the app for pattern fields, which asks while one types and shows an older answer never after a newer one.
- Each thing that can be changed comes with a mark of its state. A changing call sends it back, and gets `409` `changed` with the present state if it is another. Changes through the web run one after the other.
- The app shows then what is different, and keeps what was typed.
- The dialog for what cannot be undone, which wants the name typed.

Evidence: tests for two browsers that change the same thing, and for a command between loading and saving; patterns with exclusions and errors; the time with 50,000 groups.

<a id="t-03"></a>

### T-03: Groups

- Calls for the list, one group, add, describe, moderation with submission form, and remove. The list can be filtered and comes in pages from the daemon.
- A group's page has its storage rule and metabuf, the moderator address, and the peers whose subscription has it.
- Removing shows the text that the command shows. That text moves to the daemon if it is in the command only.

Evidence: tests for each change and for a control group, which is refused; the list with 50,000 groups: time and size of the answer in the report.

<a id="t-04"></a>

### T-04: Control messages

- Calls for the list, one message with its decoded text and what approving it would change, approve, and ignore. Several decisions are one call with a result for each.
- States of signatures in words, with the explanation of the reference.
- Approving a `checkgroups` leads to T-05.

Evidence: a daemon test from a peer's `newgroup` to the group; three decisions of which one fails; a hostile sender and description.

<a id="t-05"></a>

### T-05: Checkgroups

- The comparison that the script is made from becomes data of its own, and both the script and the page use it. The script stays as it is, byte for byte.
- One action applies the chosen changes with one write of `groups.yaml`, and records the serial in the same step. If the catalogue is not the one that was compared, it refuses.
- The page of US-02. It can filter, tick all of a part, and copes with 10,000 lines.

Evidence: the same catalogue from script and page; a partial choice; a change in between; a failure to save, after which neither the groups nor the serial have changed.

<a id="t-06"></a>

### T-06: Unknown groups

- Calls for the list, one proposal, create, create all like it, junk, and the junk list. They pass on the choice that was shown, as the review command does.
- The page goes from one proposal to the next with the keys of the command (`c`, `a`, `j`, `h`, `l`), all of them also buttons. Single keys can be switched off, since they get in the way of speech input.
- `gonn group junk enable` makes a buffer. The page names the command, until stage 4 has storage.

Evidence: the cases of `unknown_test.go` through the calls; a proposal with a key that is on, without the choices for a hierarchy; a round by keyboard only.

<a id="t-07"></a>

### T-07: Readers

- Calls for the list, add, password, groups, moderated groups, limits, enable, disable, and remove.
- The password is made up in the browser, from its secure random numbers. It goes to gonn once and is in no address, log or journal.
- The list has no verifiers, and a test looks for them.

Evidence: a daemon test with a new account and a login over NNTP; disabling with an open web session; limits as with the command.

<a id="t-08"></a>

### T-08: Peers, look and control

- Calls for the list with status in one answer, one peer, pause, resume, empty the queue, and remove. The peer's page has the charts of stage 1.
- The answer has names and whether there is a password, never one.
- Removing and emptying say how many articles wait, as the commands do.

Evidence: tests for each change; a peer that is removed while it is shown; the search for passwords in all answers.

<a id="t-09"></a>

### T-09: Peers, set up and change

- Calls and forms for feeds in and out, legacy feeds, Path identities, subscription limits and requests, and the logins of the peer's staff.
- **A change of host, port, TLS mode or TLS name of an outgoing feed needs its password.** The daemon's side of the call checks that, not the page. The CA file is shown with its command.
- A new outgoing feed offers to begin paused.
- Going from a normal feed to a legacy one repeats what the handbook says it costs, and asks.

Evidence: tests for each form and each refused change; a feed between two daemons that is set up through the calls and carries an article.

<a id="t-10"></a>

### T-10: Handbook and round

- All places that US-07 names. Every command shown was run.
- A round through all pages in the three browsers, on a phone, by keyboard and with VoiceOver, written down.

Evidence: the docs tests; the report of the round.

## Notes

- T-01 can go to `main` before the rest, since it helps the commands too.
- T-05 is the only new way to change groups in this epic. All other calls use actions that exist.
