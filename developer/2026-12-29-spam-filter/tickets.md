```mermaid
flowchart TB
  T01["T-01: The filter and its place"]
  T02["T-02: The group spam"]
  T03["T-03: Counters"]
  T04["T-04: Rules"]
  T05["T-05: The list of hits"]
  T06["T-06: Posts of our readers"]
  T07["T-07: Try a rule"]
  T08["T-08: Floods, metrics, stats"]
  T09["T-09: Handbook and load"]
  T01 --> T02
  T01 --> T03
  T01 --> T04
  T02 --> T05
  T03 --> T05
  T04 --> T05
  T03 --> T06
  T04 --> T06
  T05 --> T07
  T05 --> T08
  T06 --> T09
  T07 --> T09
  T08 --> T09

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T08 done
  class T07 inflight
  class T09 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: The filter and its place](#t-01) | US-02, US-04 | none | `111f9772` |
| 🟢 [T-02: The group spam](#t-02) | US-06 | [T-01](#t-01) | `f167e445` |
| 🟢 [T-03: Counters](#t-03) | US-01 | [T-01](#t-01) | `3ee8b198` |
| 🟢 [T-04: Rules](#t-04) | US-03 | [T-01](#t-01) | `0b94693e` |
| 🟢 [T-05: The list of hits](#t-05) | US-06 | [T-02](#t-02), [T-03](#t-03), [T-04](#t-04) | `83832787` |
| 🟢 [T-06: Posts of our readers](#t-06) | US-05 | [T-03](#t-03), [T-04](#t-04) | `a9bce18c` |
| 🔶 [T-07: Try a rule](#t-07) | US-03 | [T-05](#t-05) | |
| 🟢 [T-08: Floods, metrics, stats](#t-08) | US-07 | [T-05](#t-05) | `a79fc8cd` |
| 🟥 [T-09: Handbook and load](#t-09) | US-08 | [T-06](#t-06), [T-07](#t-07), [T-08](#t-08) | |

Status: approved in advance by the operator on 2026-12-30, with the merge into `main`, the push and a release. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `epic/spam-filter`. Started from `c2bacebf` (`v0.7.0`). One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass and `make check` passes on the merged result. Tests are package tests where possible, and fast.
- Each ticket leaves a report in `reports/`, committed on its branch. It updates the references that the docs tests compare with the code; T-09 writes the handbook.
- T-02, T-03 and T-04 run side by side, then T-05 and T-06, then T-07 and T-08. All touch admission and the settings in different places, so conflicts are small and are resolved at the merge.
- The filter is a package of its own, `internal/spamfilter`. It decides about a parsed article, and knows nothing of sessions, stores or commands.

<a id="t-01"></a>

### T-01: The filter and its place

- `internal/spamfilter` takes an article and the settings, runs all checks, and returns every hit with its check, count, limit and action, and the decision. T-03 and T-04 add checks without changing its callers.
- **Settings**, all live, in the section `spam`:

| Key | Default |
|---|---|
| `spam.exempt-moderated` | `true` |
| `spam.crosspost`, `spam.crosspost-limit` | `report`, 14 |
| `spam.binary`, `spam.binary-groups` | `report`, empty (a group pattern) |

- **Place:** in admission, for an article of a peer, after all checks that reject it today and before it is stored. It comes before `junk`. A control message with a good signature is never dropped.
- **Decision:** a dropped article gets `235` or `239`, enters history, is not stored in its groups nor passed on, applies no control message or `Supersedes`, and does not count for unknown groups. It has the disposition `spam` in the counters, in `gonn_articles_total`, `gonn stats` and the JSON output.
- **Exemption:** with `spam.exempt-moderated`, an article whose carried groups are all moderated skips the filter.
- **Peers:** a setting of a peer makes the filter only report its articles. `gonn peer` can set and show it.
- `crosspost` and `binary` work as in US-02. The decoding of bodies has a limit in time and size, so that no article is expensive.
- An error or a panic in the filter accepts the article, counts it and logs it, at most once a minute.
- `gonn spam mode <check> <off|report|drop>` sets the mode. `gonn spam status` shows the modes and limits.

Evidence: package tests for each form of binary, for signatures and text in base64, and at the limits; session tests for `IHAVE` and `TAKETHIS` in all three modes; tests for the exemption with moderated, mixed and unmoderated groups, for the peer setting, for two peers with the same article, and for a failure; a fuzz test of the check for binaries.

<a id="t-02"></a>

### T-02: The group spam

- gonn has a group `spam` by itself, like `junk`, with a metabuf and buffer of its own. A dropped article of a peer is filed there only. Accounts see it only if their pattern names it. That holds for every way in, as with `junk`. Nobody can post there, and it is not passed on.
- `gonn init` makes the buffer of 64 MiB. On an existing site, the first command that sets a check or a rule to `drop` says how much space it takes, asks, and makes the buffer at once; `--yes` answers for scripts. On a no, nothing changes. `config set` refuses `drop` without the buffer and names the command.
- Without a buffer, or if it does not take the copy, the article is dropped all the same, and gonn logs it at most once a minute. A site that carries a group `spam` keeps it, and has no copies.
- What `junk` and `spam` have in common is written once.

Evidence: one test for each way in, with the patterns `*`, `*,!spam` and `*,spam`; a buffer that wraps and leaves the others alone; command tests with a yes, a no, too little space and staged changes; a relay test.

<a id="t-03"></a>

### T-03: Counters

- The checks `body`, `sender` and `host` as in US-01, with these settings:

| Key | Default |
|---|---|
| `spam.body`, `spam.body-limit`, `spam.body-followup-limit` | `report`, 5, 10 |
| `spam.sender`, `spam.sender-limit` | `report`, 20 |
| `spam.host`, `spam.host-limit` | `report`, 20 |

- A count starts again when its key was quiet for the time in US-01: by arrival for `body`, by the date of the article for the others, also if articles come out of order.
- A text of less than 40 letters and digits after normalising is not counted.
- **The author** for `host` is the injecting site with its `posting-account`, or else its `posting-host`, from `Injection-Info`; or `NNTP-Posting-Host` with the last site of the `Path` for old servers. A posting host that is the injecting site itself says nothing.
- An article that is deferred does not count; it counts when it comes again.
- Each check has at most 100,000 keys. When its table is full, a new key takes the place of one with a low count that was quiet for long, and a running flood keeps its place. Adding a key takes the same time with a full table as with an empty one.
- Keys are keyed hashes with a random secret of the site. The tables are written to `metadata.sqlite` once a minute and at the stop, and read at the start.

Evidence: package tests for every criterion of US-01 with a clock of their own; a flood of a million invented keys while another runs; a restart; a benchmark of the filter.

<a id="t-04"></a>

### T-04: Rules

- `spam-rules.yaml` in the site directory. A rule has `name`, `field`, `pattern` and `action`, and may have `groups`, `comment` and `until`. Fields: `from`, `subject`, `body`, `url`, `host`, `path`. Values are matched as decoded text, `body` up to a limit in size.
- `accept` wins over all other rules and all checks. Rules have no mode of their own, since each has its action. A new rule is `report` if not said otherwise.
- At most 1,000 rules, and a limit for the size of a pattern after compiling. Rules past `until` do nothing and are marked in the list.
- `gonn spam rule add`, `set`, `remove` and `list`, with `--output json` for the list. They keep the comments of the file, take effect at once, and refuse if the file has edits that are not loaded.
- `gonn reload` reads the file. With an error in it, the old rules stay, and gonn names the rule and the reason.
- How often and when a rule last hit survives a restart.

Evidence: a test for each field and action; a pattern that stalls other engines, on a large body; a broken file at the start and at a reload; a refused command after an edit by hand; the time that 1,000 rules take, in the report.

<a id="t-05"></a>

### T-05: The list of hits

- gonn remembers hits: time, Message-ID, check or rule, count, limit, action, and peer or account. At most 10,000, and none older than 30 days. A flood of one key takes at most 100 places, and gonn counts the rest. They are written once a minute and at the stop.
- `gonn spam list [--check] [--rule] [--peer] [--account] [--limit] [--output json]`, the latest first, with sender and subject from the article if it is still here.
- `gonn spam show <message-id>` shows the article, all its hits and what was done.
- `gonn spam test <file|message-id>` says what the filter would do now, for an article of a peer, and counts nothing.
- What comes from articles is made safe for a terminal, like in the other lists.

Evidence: a hit of each check and rule from the article to the list; a flood that leaves older hits of others in place; a test that `test` changes no count; an article that is gone.

<a id="t-06"></a>

### T-06: Posts of our readers

- `body`, `binary` and the rules apply to posts by NNTP and by the web interface, and to posts that go to a moderator, before the mail. `spam.exempt-moderated` holds here too.
- `drop` refuses the post with `441` and a reason: that the same text was posted too often, that the group takes no binaries, or that the site does not accept the post. The web interface shows the same reason. Its JSON interface only gets what AGENTS.md allows without a new version.
- A refused post is not counted, not kept and not in history. `report` lets it out and names the account in the hit.
- An accepted post of a reader counts for `body` together with those of peers.

Evidence: tests over a session, the web interface and with a moderator, in `report` and `drop`; a corrected post with the same Message-ID; an `accept` rule for a bot.

<a id="t-07"></a>

### T-07: Try a rule

- `gonn spam rule try --field <field> --pattern <pattern> [--groups] [--days 7] [--limit]`, or with the name of a rule, lists the stored articles that it would hit, and says how many articles it looked at. It changes nothing.
- It reads one article after the other and gives way to the feed: `make load` with a try running loses at most 5 %. Ctrl-C ends it.

Evidence: a daemon test with known hits in several groups; the load numbers in the report.

<a id="t-08"></a>

### T-08: Floods, metrics, stats

- Metrics: `gonn_spam_hits_total{check,action}`, `gonn_spam_peer_hits_total{peer,action}`, `gonn_spam_rule_hits_total{rule}`, `gonn_spam_check_seconds`, `gonn_spam_keys{check}`, `gonn_spam_keys_dropped_total{check}`, `gonn_spam_errors_total`.
- `gonn stats` has the reported and dropped articles; `gonn spam status` has the hits of the last day and week for each check.
- One log line when a flood of a key begins and one when it ends, with check, peer and number, and a limit for the number of lines in a minute.

Evidence: tests for each metric; 10,000 articles of one flood and 10,000 of different ones, each with a handful of lines.

<a id="t-09"></a>

### T-09: Handbook and load

- All places that US-08 names, with a chapter of its own for the filter. Every command shown was run.
- `make load` and `make relay-load` against `v0.7.0`, with all checks on and 100 rules, lose at most 5 %.

Evidence: the docs tests; the numbers in the report.

## Notes

- **Limits chosen here:** 100,000 keys for each counter, 10,000 hits, 100 of one flood, 1,000 rules, 40 letters for the shortest text.
- **Mixed crossposts:** the exemption of moderated groups holds only if all carried groups of an article are moderated. Otherwise one moderated group and a forged `Approved` would open all others.
