# Security: tickets

```mermaid
flowchart TB
  T01["T-01: A full table of files does not end gonn"]
  T02["T-02: Limits for web connections"]
  T03["T-03: No slow article, and fuzz tests"]
  T04["T-04: A review list that opens"]
  T05["T-05: No slow text in the newsreader"]
  T06["T-06: Guessing with an account"]
  T07["T-07: Password checks in turn"]
  T08["T-08: Shares of the NNTP sessions"]
  T09["T-09: Limits for HDR, OVER and NEWNEWS"]
  T10["T-10: Limits for the log"]
  T11["T-11: Transfers"]
  T12["T-12: Changed and stray secrets"]
  T13["T-13: Handbook and examples"]
  T14["T-14: Workflow and control keys"]
  T15["T-15: Very long lines in a quotation"]
  T16["T-16: A full review list costs little"]
  T01 --> T02
  T03 --> T04
  T06 --> T07
  T08 --> T09
  T06 --> T10
  T03 --> T10
  T12 --> T13
  T05 --> T15
  T04 --> T16

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T09,T10,T11,T12,T13,T14,T15,T16 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Findings | Prerequisites | Merge commit |
|---|---|---|---|---|
| 🟢 [T-01: A full table of files does not end gonn](#t-01) | US-01 | S-10 | none | `e3a7f163` |
| 🟢 [T-02: Limits for web connections](#t-02) | US-01 | S-10 | [T-01](#t-01) | `e3a7f163` |
| 🟢 [T-03: No slow article, and fuzz tests](#t-03) | US-02 | S-01, S-02, S-03, S-06, S-07, S-33 | none | `9487d476` |
| 🟢 [T-04: A review list that opens](#t-04) | US-03 | S-04, S-05, S-09 | [T-03](#t-03) | `9487d476`, `7c63c15f` |
| 🟢 [T-05: No slow text in the newsreader](#t-05) | US-04 | S-12 | none | `110dcc7e` |
| 🟢 [T-06: Guessing with an account](#t-06) | US-05 | S-11 | none | `85402522` |
| 🟢 [T-07: Password checks in turn](#t-07) | US-06 | S-13 | [T-06](#t-06) | `85402522` |
| 🟢 [T-08: Shares of the NNTP sessions](#t-08) | US-06 | S-14, S-15 | none | `81384aaa` |
| 🟢 [T-09: Limits for HDR, OVER and NEWNEWS](#t-09) | US-06 | S-16 | [T-08](#t-08) | `81384aaa` |
| 🟢 [T-10: Limits for the log](#t-10) | US-07 | S-08, S-17 | [T-03](#t-03), [T-06](#t-06) | `85402522` |
| 🟢 [T-11: Transfers](#t-11) | US-08 | S-20, S-21, S-22 | none | `81384aaa` |
| 🟢 [T-12: Changed and stray secrets](#t-12) | US-09 | S-23, S-24, S-29 | none | `55e2cfc5` |
| 🟢 [T-13: Handbook and examples](#t-13) | US-10 | S-18, S-27, S-31, S-32 | [T-12](#t-12) | `55e2cfc5` |
| 🟢 [T-14: Workflow and control keys](#t-14) | US-11 | S-19, S-25, S-28 | none | `42706b17` |
| 🟢 [T-15: Very long lines in a quotation](#t-15) | US-04 | S-35 | [T-05](#t-05) | `b57c9001` |
| 🟢 [T-16: A full review list costs little](#t-16) | US-03 | S-34 | [T-04](#t-04) | `8a28cf92` |

Status: approved in advance by the operator on 2026-12-30. The operator approved the work on the same day, also on T-15 and T-16, which came up on the way. All are in v0.11.0: see the [review](code-review.md). The stories are in [`user-stories.md`](user-stories.md).

## Integration

- The epic is the first of the four, on a branch `work/security` cut from `main` at `e597fcd7`.
- **Side by side:** T-01, T-03, T-05, T-06, T-08, T-12 and T-14. **One after the other:** T-06, T-07 and T-10 change `loginguard` and `weblogin`; T-08, T-09, T-10 and T-11 change `internal/nntp`; T-03, T-04 and T-10 change `admission` and `checkgroups`; T-12 and T-13 change chapter 15.
- Every ticket begins with a test that shows the hole and fails.
- A ticket is done when its criteria hold and `make check` passes on the merged result, with `make web-test` for T-05.
- **Load checks** (`make load`, `make relay-load`) before and after T-03, T-09 and T-11, which are on the path of each article or read many of them.
- New settings and messages have their line in `docs/reference/`. T-02 and T-08 leave a place for the numbers that the [monitoring epic](../2026-12-30-monitoring-review/tickets.md) adds (M-05, M-06).
- The epic ends with the code review and `CHANGELOG.md` with a section Security.

<a id="t-01"></a>

### T-01: A full table of files does not end gonn

- The accept loop of the control socket (`cmd/gonn/control.go`) waits a moment after a temporary error and goes on, as `internal/nntp/service.go` does. It ends only when the socket is closed on purpose.
- The error is logged, at most once a minute.

Evidence: a daemon test with few files allowed: they are used up, `gonn stats` fails, they are given back, `gonn stats` works.

<a id="t-02"></a>

### T-02: Limits for web connections

- A limit in all, derived from the number of files that the process may open, so that NNTP, the queues and the stores keep theirs. One for each address (IPv6 by /64), as a setting, 100 by default. Loopback and `web.trusted-proxies` are exempt from the second.
- A connection over the limit is closed at once, before TLS. One line a minute in the log says how many.
- Chapters 5 and 15 of the handbook say it, also for a proxy that is not in the setting.

Evidence: with the web port full, a peer sends an article and a reader logs in over NNTP; a second address still gets a page; the same behind a proxy.

<a id="t-03"></a>

### T-03: No slow article, and fuzz tests

- `checkgroups`: the scope and what is taken out of it are sets; a name and its parents are looked up. `Policy.SelectsBelow` the same. More than 1,000 hierarchies in a scope: not read, one line in the log.
- `articles/filing.go`: a set for `Newsgroups` and for `FiledGroups`.
- `article/parse_error.go`: lines are joined once. `moderators/mail.go`: a builder. `readerapi/compose.go` and `post.go`: only the IDs that can stay, and a set.
- Five new fuzz files go to their packages (Q-09 of the [test review](../2026-12-30-test-review/findings.md)).

Evidence: one test through `File` like `TestHostileArticlesTakeLittleTime`, with many *different* names too, at 128 KiB and 1 MiB; one each for the mail and the answer. In the trial over NNTP, the other peer waits under 1 s. Load checks.

<a id="t-04"></a>

### T-04: A review list that opens

- The list has the first 20 new hierarchies and their number, and a scope cut the same way. `gonn group control show` has them all.
- An unsigned `checkgroups` that covers no carried group gives way, as a `newgroup` does.
- A description with a character that cannot be seen cannot be used, and the script shows the sender with `SafeLine`.

Evidence: 10,000 entries with 1,000 hierarchies each open in under a second; a full list takes a message about a carried group.

<a id="t-05"></a>

### T-05: No slow text in the newsreader

- `withoutTail`, the trimming in `article.ts` and `write.ts`, and `addressOf` in `rules.ts` go through a text once.
- The patterns of the admin app that see text of strangers are measured too, `visible()` among them.

Evidence: a web test with 1 MiB of `)`, blanks, line ends and `<@@@`; the look of ordinary articles unchanged. Tried once in Chrome, Firefox and Safari, as far as they are there.

<a id="t-06"></a>

### T-06: Guessing with an account

- For an address, at most 5 failures of one name count towards the lockout. A login clears only its own name, for readers, peers and admins alike.
- Attempts for one name from one address wait one after the other.
- `TestSuccessClearsTheAddressAndTheNameCounts` changes, and its new name says how. ADR 0001 of the last review and chapter 15 say what holds now.
- A test counts the hash for an unknown admin.

Evidence, in fake time: guessing with own logins in between is locked out at the 20th failure for different names; one wrong device behind a NAT for four hours locks out nobody; guesses at one name from one address come at the speed of its delay; the owner gets in from elsewhere.

**Decided while building:** failed logins of admins all count, not only 5. Guessing at one name from one address no longer ends in a lockout, but goes at the speed of its delay, one attempt per 30 s (before: 20 per 15 minutes). fail2ban sees each attempt.

**Added on 2026-12-30, by the operator:** a reader, a peer and an admin of one name count apart (`abb755c8`), found while checking the advisories. In the same way came `articles.strict-cancels` (`e2ffc9d1`).

<a id="t-07"></a>

### T-07: Password checks in turn

- Whoever waits for one of the four places on the web is served in turn by network (IPv4 address, IPv6 /48), and within one network by arrival. Nobody is refused who would have waited today.
- The same for NNTP if it is the same code. If not, the report says why.

Evidence: 600 good logins of one account at once, and an honest one waits for less than three hashes; the same with 3,000 from one /48; the peers' app with several requests at once works.

<a id="t-08"></a>

### T-08: Shares of the NNTP sessions

- With the places before login full, the oldest session of the network with the most (IPv4 /24, IPv6 /48) is closed for a newcomer from elsewhere. Within that network, the newcomer is refused.
- A limit for each reader account, as a setting, 16 by default. A quarter of all sessions for each peer with a login, as for legacy peers. Readers get at most three quarters of all.
- Who is over the limit gets a reply that says so, after the login.

Evidence: the trials of the review turned round; a site with `GONN_MAX_SESSIONS=1` still works.

<a id="t-09"></a>

### T-09: Limits for HDR, OVER and NEWNEWS

- Ranges of more than 1,000 articles in `HDR`, `XHDR`, `OVER` and `XOVER`, and `NEWNEWS` after its first page, take a place in `searchlimit`. One for each account, as for `XPAT`.

Evidence: with 32 sessions, the feed keeps at least two thirds of its speed. An ordinary newsreader that opens a group of 1,000 articles never waits. Load checks, and `make reader-load`.

**Decided while building:** two long ranges run at a time over the site, and not four, which left the feed too little of its speed. `LISTGROUP` came with T-05 of the [advisories](../2026-12-30-advisories-review/tickets.md#t-05).

<a id="t-10"></a>

### T-10: Limits for the log

- Each value from an article is cut to 200 bytes before it is logged, also inside errors.
- Attempts of an address that is locked out: one line a minute with their number, for NNTP and the web. What the client gets does not change.

Evidence: the messages in `docs/reference` and the filter for fail2ban still fit; tests with a value of 120 KiB and with 1,000 attempts.

<a id="t-11"></a>

### T-11: Transfers

- `.CRLF` after a line that ended in a bare LF: `439` (or `437`), then the session ends. The three cases in `nntpwire_test.go` that fix today's behaviour change, with the reason.
- An oversized article enters history only if its header, read before the limit, has the ID that was offered.
- `outboundLoginTimeout` is a minute, and a comment at `authenticate` says why the wait goes on without the client.

Evidence: in the trial with gonn as the relay, the inner article is nowhere, and the honest peer goes on after a reconnect and does not send the article again. Load checks.

<a id="t-12"></a>

### T-12: Changed and stray secrets

- `peerflow` ends the inbound sessions of a peer when its name or verifier for logins changes. Chapters 8, 12 and 15 say it.
- A command refuses a control socket or address file that belongs neither to the caller, nor to root, nor to the owner of `site.yaml`.
- The value of an unknown setting is left out of the journal. This has to be done before the audit log (M-11).
- A warning at start if others can write to the site directory. The table of secrets names `peers/.removed/`.

Evidence: a test for each, the second as far as it goes without a second user.

**Changed while building:** only root accepts the owner of `site.yaml`. For everybody else that owner counts for nothing, since in a directory that somebody prepared `site.yaml` is theirs too, and the check would protect nobody. No documented use needs it: the directory of the socket is `0700`.

<a id="t-13"></a>

### T-13: Handbook and examples

- The certificate hooks: root reads the two files and pipes them to a shell of the user gonn, which writes them. Chapters 3, 4 and 18.
- The container example and chapter 18 have the version of the release, set by the release step, with a test that compares it with `CHANGELOG.md`. The unit has `NoNewPrivileges=true` and `DropCapability=all`.
- One line for `Strict-Transport-Security` in the example for Apache, one sentence in chapter 5.
- The first table of chapter 15 says that peers can use `HEAD` and `STAT`.

Evidence: the hook tried on Linux in the virtual machine, with `tls` as a link to a directory of root: nothing in it changes. `make image-test`.

<a id="t-14"></a>

### T-14: Workflow and control keys

- `release.yml`: the publish job loads each image by name into a directory outside the checkout, and compares the digest that the job which built it gave. All actions by commit, with the version as a comment.
- `make control-keys` joins the published key with the one in the repository, as `gonn group control key refresh` does.

Evidence: `actionlint` if Homebrew has it; the next release is the trial of the workflow. A test in which an older copy of a key takes nothing away.

<a id="t-15"></a>

### T-15: Very long lines in a quotation

- An answer in the newsreader cuts a quoted line that has a very long run without a blank, and shows that something is left out. The limit is far above addresses, Message-IDs and paths that people send, and no ordinary quotation changes.
- The article itself is shown whole, as before.
- Answering 64 KiB of `)` no longer stops the page in Safari's engine.

Evidence: a web test for the cut and for lines at the limit; the time to answer in WebKit before and after. The operator approved on 2026-12-30 that this changes what is quoted.

<a id="t-16"></a>

### T-16: A full review list costs little

- Measured first: where the time goes when a list fills, and when a genuine message arrives beside a full one. The cause in S-34 is only suspected.
- An entry then costs about the same with 10 and with 10,000 waiting messages, and the lock of the groups is not held while the whole list is read.
- Which messages are kept, and which give way, stays the same.

Evidence: times before and after for a list of 10,000, and a comparison with the old rules on random messages.

**Measured:** the cause was right, but incomplete. The size of an entry is stored behind its long columns, so SQLite read nearly the whole table for each message. A list of 10,000 with long scopes fills in 5 to 7 s, and took about 200 s. A genuine message beside it takes 8 to 11 ms, and took about 110 ms. `metadata.sqlite` gets schema version 21.
