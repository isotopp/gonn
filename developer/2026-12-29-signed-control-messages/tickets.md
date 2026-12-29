```mermaid
flowchart TB
  T01["T-01: GnuPG 1.4 in the image"]
  T02["T-02: Check a signature"]
  T03["T-03: Keys and their patterns"]
  T04["T-04: Control groups"]
  T05["T-05: The review list knows signatures"]
  T06["T-06: Genuine messages take effect"]
  T07["T-07: Messages for groups nobody carries yet"]
  T08["T-08: Documentation"]
  T01 --> T02
  T02 --> T03
  T02 --> T05
  T03 --> T05
  T05 --> T06
  T04 --> T07
  T06 --> T07
  T07 --> T08

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06 done
  class T07 inflight
  class T08 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: GnuPG 1.4 in the image](#t-01) | US-05 | none | `31aaf527` |
| 🟢 [T-02: Check a signature](#t-02) | US-01 | [T-01](#t-01) | `54577749` |
| 🟢 [T-03: Keys and their patterns](#t-03) | US-04, US-05 | [T-02](#t-02) | `63175111` |
| 🟢 [T-04: Control groups](#t-04) | US-03 | none | `3f8bb235` |
| 🟢 [T-05: The review list knows signatures](#t-05) | US-01 | [T-02](#t-02), [T-03](#t-03) | `2fc505eb` |
| 🟢 [T-06: Genuine messages take effect](#t-06) | US-02 | [T-05](#t-05) | `926561b1` |
| 🔶 [T-07: Messages for groups nobody carries yet](#t-07) | US-03 | [T-04](#t-04), [T-06](#t-06) | |
| 🟥 [T-08: Documentation](#t-08) | US-06 | [T-07](#t-07) | |

Status: approved by the operator on 2026-12-29. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `epic/signed-control-messages`, started from `9f81537a`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass and `make check` passes on the merged result. Tests are package tests where possible, and fast.
- Each ticket leaves a report in `reports/`, committed on its branch.

<a id="t-01"></a>

### T-01: GnuPG 1.4 in the image

Build GnuPG 1.4.23 and find out whether it does the job, before anything depends on it.

- A stage of the image build compiles it from the source at gnupg.org, pinned by its SHA-256 after a check of the release signature, for amd64 and arm64. The image gets only the one program and what it needs to run.
- It checks a real `newgroup`, `rmgroup` and `checkgroups` of `de.*`, and a `newgroup` of the Big 8 with the new key, each with the text rebuilt as `pgpverify` does. The messages come from the ISC archive and become test data.
- `make image-test` runs one of these checks in the image.

**If it cannot check both hierarchies, work stops here and the plan goes back to the operator.**

Evidence: `make image` and `make image-test`; the commands and their output in the report.

<a id="t-02"></a>

### T-02: Check a signature

A package `internal/pgpcontrol` that says of an article: good with this key, bad, unknown key, unsigned, or cannot be checked.

- It rebuilds the signed text from the header list in `X-PGP-Sig`, whose order and content vary, and refuses a message that repeats a signed header or does not sign `Control`.
- It runs the program without a shell, with a keyring of its own, a time limit and bounded output, and reads the result from `--status-fd`. The files it needs are private and removed afterwards.

Evidence: tests compare the rebuilt text of the real messages byte for byte; tests with a stand-in program for each outcome, the time limit and a missing program; one test with the real program, skipped where there is none. Altered header, body and signature are refused.

<a id="t-03"></a>

### T-03: Keys and their patterns

- `gonn group control key` with `list`, `import`, `pattern`, `enable`, `disable`, `remove`, and `defaults`, which installs the keys of the Big 8 and `de.*` on a site that exists.
- `import` shows fingerprint and user ID and asks before it installs, unless `--yes`.
- `gonn init` installs the default keys, switched on. Their fingerprints are compared with those the hierarchies publish, and a test holds them.
- Keyring and patterns are in the site directory, private, and read again on `reload`. A setting in `site.yaml` and an environment variable name the program.

Evidence: command and settings tests; a test that a new site has both keys on.

<a id="t-04"></a>

### T-04: Control groups

- `newgroup`, `rmgroup`, `checkgroups` and `cancel` messages are filed in `control.newgroup` and so on, and not in the groups they name. This holds for transit and for cancels that readers post here.
- The four groups are always there, without an entry in `groups.yaml`. They cannot be removed by a command or a control message, readers cannot post to them, and accounts see them only if their pattern selects them.
- Peers are offered the same articles as before. Withdrawal by a cancel works as before.

Evidence: tests of filing, of the offers to a peer, of visibility and of a reader's cancel.

<a id="t-05"></a>

### T-05: The review list knows signatures

- Admission checks each group control message that would be listed. A key counts if it is on and its pattern matches all the message names.
- The list and its JSON say `unsigned`, `unknown key`, `wrong hierarchy` or `cannot be checked`; a bad signature is logged and not listed.
- `gonn stats` and the start of the log say if nothing can be checked. The metrics count the outcomes.

Evidence: admission tests for each outcome; the metrics table test.

<a id="t-06"></a>

### T-06: Genuine messages take effect

- A good `newgroup`, `rmgroup` or `checkgroups` changes the catalogue with the same code as an approval or the script, in one write of `groups.yaml`, and never becomes pending. An entry for the same group or scope that waits is dropped if it is older.
- gonn remembers the signed date of the last message applied for each group, and the serial or date for each scope. An older one is not applied, and is logged.
- One log line for each message, with the groups added, changed and removed, the Message-ID and the key. Numbers in place of names when there are very many.

Evidence: tests that compare the catalogue with that after an approval by hand; replay tests; a real `checkgroups` of `de.*`.

<a id="t-07"></a>

### T-07: Messages for groups nobody carries yet

- An article that names no carried group, but is a group control message, is checked before it is rejected. With a good signature it is filed, applied and relayed. Without one it is rejected as today.
- At most two checks run at a time, with a short queue. When it is full, the peer is told to try again later. Checks do not hold up other sessions.

Evidence: a feed test with the real `newgroup` of `comp.lang.go`; a test with a flood of such messages; `make load` and `make relay-load` against the baseline.

<a id="t-08"></a>

### T-08: Documentation

All places US-06 names, and `developer/future-work.md`. The handbook says how to get GnuPG 1.4 on Debian and Enterprise Linux, what the keys that are on by default do to the catalogue of a small site, how to narrow a pattern, and what a signature of `de.*` is worth.

Evidence: the docs tests; every command shown was run.

## Notes

- **Shared code:** T-04 and T-05 both change `internal/admission`, so they run one after the other.
- **Existing sites:** after the upgrade nothing is checked until the operator runs `key defaults`. The changelog says so under "Action required", with the new control groups.
- A new site with an empty catalogue gets all of `de.*` with the first genuine `checkgroups`, and likewise the Big 8. That follows from the keys being on.
- **`/readers/api/v1/` keeps its version** (operator, 2026-12-29). With T-04 a cancel is no longer in the menu of the group it was posted to, only in `control.cancel`, and `closed` now also covers the control groups, where nobody can post. Both are wanted. T-08 corrects the two sentences in `reader-api.md`.
