# Protocol conformance: tickets

Draft for approval, 2026-12-14. Derived from the [approved user stories](user-stories.md) (commit `0ec2fca`) and the [conformance review](conformance-review.md).

```mermaid
flowchart TB
    T01["T-01 Harness core and smoke check"]
    T02["T-02 Harness: transit and corpus"]
    T03["T-03 Harness: reader, auth, streaming"]
    T04["T-04 DATE, NEXT, LAST"]
    T05["T-05 Group creation times"]
    T06["T-06 NEWGROUPS, LIST ACTIVE.TIMES"]
    T07["T-07 HELP; HEAD and STAT on transit"]
    T08["T-08 400 greeting when full"]
    T09["T-09 Peer Path identities and loop check"]
    T10["T-10 Path update and loop refusal at acceptance"]
    T11["T-11 HDR, XHDR, LIST HEADERS"]
    T12["T-12 Descriptions: storage, commands, LIST NEWSGROUPS"]
    T13["T-13 Descriptions from control messages"]
    T14["T-14 Comparison run and triage"]
    T15["T-15 Documentation of differences"]
    T16["T-16 LIST COUNTS"]
    T17["T-17 Message of the day"]
    T18["T-18 Refuse articles dated a day ahead"]
    T19["T-19 Refuse RFC 5536-invalid Message-IDs on transit"]
    T20["T-20 Remember applied checkgroups serials"]
    T21["T-21 XOVER of an empty range answers 420"]
    T01 --> T02
    T01 --> T03
    T05 --> T06
    T09 --> T10
    T12 --> T13
    T05 --> T13
    T02 --> T14
    T03 --> T14
    T04 --> T14
    T06 --> T14
    T07 --> T14
    T08 --> T14
    T10 --> T14
    T11 --> T14
    T13 --> T14
    T16 --> T14
    T17 --> T14
    T14 --> T18
    T14 --> T19
    T14 --> T20
    T14 --> T21
    T18 --> T15
    T19 --> T15
    T20 --> T15
    T21 --> T15
```

## Shared requirements

These apply to every ticket; each ticket adds only its own evidence.

- **Definition of done.** The acceptance criteria hold, shown by the evidence named in the ticket. Code tickets follow the TDD skill: a failing test for each behaviour first, then the code. `make test` passes on the ticket branch. Tickets marked *race* also pass `make test-race`. The ticket merges into the integration branch, and `make test` passes on the merged result before dependents start.
- **Report.** Each ticket commits `reports/T-NN.md` in this directory on its own branch: what changed, the evidence, and anything left for triage.
- **Docs.** A ticket that changes a command, flag, reply or file format updates its reference page in the same ticket (`docs/reference/cli.md`, `nntp-responses.md`, `site-directory.md`, `peer-files.md`). `go test ./cmd/gonn` checks the cli reference. T-15 adds the cross-cutting pages only.
- **Harness checks.** Where a ticket names a harness check, it is added to `tests/conformance` in that ticket once T-01 has merged. If T-01 has not merged yet, the check is listed in the report and T-14 adds it.
- **RFC references.** Tests name the RFC section they check in the test name or a comment.

## Shared-code conflicts

These tickets do not depend on each other but edit the same code. Merge them one at a time, in the order given, and rebase the next on the merged result.

| Code | Tickets, in merge order | Why |
|---|---|---|
| `internal/nntp/reader.go` (reader dispatch, `LIST`) | T-07, T-04, T-06, T-11, T-12, T-16, T-17 | All add reader commands or `LIST` keywords. T-07 goes first because it adds the command table that `HELP` lists, and the others add to it. |
| `internal/nntp/session.go`, `service.go` | T-07, T-08 | Transit dispatch and the accept path. |
| `internal/metadata` schema (`schemaVersion`) | T-05, T-13 | Each adds a migration. |
| `internal/outbound`, `internal/article` Path code | T-09, T-10 | Already a dependency. |
| `cmd/gonn` group commands, `groups.yaml` | T-05, T-12, T-13 | T-05 records times when groups are added; T-12 and T-13 add descriptions. |
| `cmd/gonn` peer commands, peer files | T-09 | Alone. |
| `internal/control`, reload (`cmd/gonn/reload.go`) | T-12, T-17 | Both add files that `reload` re-reads. |
| `tests/conformance` | T-01, then T-02 and T-03 one at a time | Shared client and report helpers. |
| `internal/nntp` transit commands, `nntp-responses.md` | T-18, T-19, T-21 | T-18 and T-19 both change transit replies; T-21 changes `XOVER`. Conflicts are resolved at merge. |
| `internal/metadata` schema (`schemaVersion`) | T-20 | Alone in this revision (schema 14). |

## Tickets

### T-01 · Harness core and smoke check

Stories: US-01. Prerequisites: none. Code (test-only).

The `tests/conformance` package behind the build tag `conformance`, with the parts every comparison needs.

- The package is skipped unless `GONN_CONFORMANCE_DIR` is set. It reads the secrets and certificates named in [`inn-setup.md`](inn-setup.md) from there, and fails with a message naming any missing file.
- An NNTP client over implicit TLS and STARTTLS, built on `internal/nntpwire`, with `AUTHINFO`, multi-line replies, and dot-stuffing.
- An INN helper that runs read-only commands on `server.local` over ssh as `kris` (`grephistory`), and refuses any other command.
- Run-unique Message-IDs, and a report writer: one Markdown file per run with the revision, the run id, and one row per check.
- The four smoke checks of `inn-setup.md` as tests, replacing the scratch Python client.

**Evidence.** The smoke tests pass against the test INN. Unit tests (without INN) for the dot-stuffing, multi-line reading, and the ssh command allowlist. `make test` does not build the package.

### T-02 · Harness: transit both ways and the article corpus

Stories: US-01. Prerequisites: T-01. Code (test-only).

- A corpus in `tests/conformance/testdata`, one file per article, each with a header comment naming the case and its RFC section. It holds valid articles, the RFC 5536 cases of the review's comparison plan (folded headers, `GMT` and numeric zones, 8-bit headers, long lines, a missing `Path`, duplicate headers, a bad Message-ID, a long `Newsgroups`), the RFC 5537 cases (own identity in `Path`, `!!` and `!.POSTED` diagnostics, `Xref` in transit, a date more than 24 hours ahead), control messages, and `Supersedes`.
- Transit gonn → INN: each corpus article is offered to gonn's transit listener, then gonn's decision is compared with INN's after relay. INN's decision comes from `grephistory` and `STAT` through `nnrpd`.
- Transit INN → gonn: each article is posted or injected at INN, and gonn's decision after `innfeed` relays it is compared the other way.
- The streaming checks of US-01 (RFC 4644): `MODE STREAM` with and without an argument, `CHECK` and `TAKETHIS` without it, and the `TAKETHIS` reply codes.

**Evidence.** A run against the test INN whose report lists one row per corpus article and direction. A test that changes one corpus article on the fly so that the sites disagree, and expects exactly one difference.

### T-03 · Harness: reader output and authentication

Stories: US-01. Prerequisites: T-01. Code (test-only).

- The same reader session against INN's `nnrpd` and gonn's reader, both logged in as `compare` over the shared articles: `CAPABILITIES`, `MODE READER`, `HELP`, `DATE`, the `LIST` variants, `GROUP`, `LISTGROUP` with ranges, `OVER` and `XOVER`, `ARTICLE`, `HEAD`, `BODY` and `STAT` by number and by Message-ID, `NEXT`, `LAST`, `HDR`, `XHDR`, `NEWGROUPS`, `POST` accepted and refused, and every error path in the review's plan.
- Normalisation of what may differ (article numbers, `Xref`, `Path` heads, greeting and reply text after the code, the order of `LIST` output, the `IMPLEMENTATION` line). Everything else is diffed per command.
- The RFC 4643 checks of US-01: `381`, `482` without a user, `481`, `502` after login, never `480` to `AUTHINFO`, no `AUTHINFO` capability after login.
- Commands gonn does not have yet are recorded as differences, not failures, so the harness runs before the gonn tickets merge.

**Evidence.** A run against the test INN, with the report committed. A unit test for each normalisation rule.

### T-04 · `DATE`, `NEXT` and `LAST`

Stories: US-02. Prerequisites: none (merge after T-07; see conflicts). Code.

- `DATE` answers `111 yyyymmddhhmmss` in UTC, from the same clock as arrival times.
- `NEXT` and `LAST` move to the next higher or lower existing article that the account may see in the selected group, answering `223 n message-id`. At the end they answer `421` or `422`; without a group `412`; with no valid current article `420`. On an error the group and current article do not change.

**Evidence.** Package tests in `internal/nntp` through the session's public command interface: `DATE`'s format, using an injected clock; `NEXT` and `LAST` across a gap in the numbers, at each end, before any article is selected, without a group, and the unchanged state after each error (checked with a following `STAT`).

### T-05 · Group creation times

Stories: US-02. Prerequisites: none. Code, *race*.

- `metadata.sqlite` records a creation time and creator for each carried group. The schema version rises by one. The migration gives every group already carried the time of the migration and the creator `gonn`, with no other compatibility path (forced upgrade, approved 2026-12-14).
- `group add`, `group apply` and the checkgroups script record the time and the creator `operator`. An approved `newgroup` records its `Sender`, else its `From`. Removing a group deletes its row, and adding it again records a new time.
- `groups.yaml` reload keeps the times of groups that stay, and records new times for groups the file adds.

**Evidence.** Package tests in `internal/metadata` for the migration from the previous schema version (every group timed, creator `gonn`), and for add, re-add and remove. Daemon tests: a group added by command, one by an approved `newgroup`, and one by a reload each have the right creator, and keep their times across a restart.

### T-06 · `NEWGROUPS` and `LIST ACTIVE.TIMES`

Stories: US-02. Prerequisites: T-05. Code.

- `NEWGROUPS date time [GMT]` accepts 6- and 8-digit dates (RFC 3977 section 7.3 century rule), a 6-digit time, UTC with `GMT` and the server's local zone without it, and answers `231` with the visible groups created at or after that time, in `LIST ACTIVE` format. Bad arguments get `501`.
- `LIST ACTIVE.TIMES [wildmat]` answers `215` with name, seconds since 1970 and creator for visible groups, and `ACTIVE.TIMES` is added to the `LIST` capability.

**Evidence.** Package tests for the date and time parsing (both lengths, the century rule at its boundary, `GMT` and local zone, invalid values), the visibility filter, the wildmat, and an empty answer. A daemon test that a group added after start shows in both, and one from before the cut-off does not. Harness check: `NEWGROUPS` and `LIST ACTIVE.TIMES` codes and formats against INN.

### T-07 · `HELP` on both services; `HEAD` and `STAT` on transit

Stories: US-03. Prerequisites: none. Code.

- A table of the commands each service and session state accepts, used both for dispatch and for `HELP`, so `HELP` cannot drift from what works.
- `HELP` answers `100` with that list in UTF-8, on transit and reader, before and after login.
- On transit, `HEAD message-id` and `STAT message-id` answer as on the reader service, with article number `0`, and `430` if unknown. The number and no-argument forms answer `412`. Neither changes the transit capabilities.

**Evidence.** Package tests: `HELP` in each service and state; a test that every command the dispatch table accepts is in `HELP`, and that no mandatory command (`CAPABILITIES`, `HEAD`, `HELP`, `QUIT`, `STAT`) answers `500` on any service; `HEAD` and `STAT` on transit in all forms.

### T-08 · `400` greeting when the server is full

Stories: US-04. Prerequisites: none (merge after T-07). Code, *race*.

- A connection beyond `concurrency.max-sessions` gets `400 Too many connections` with a short write deadline and is closed. On implicit TLS the reply follows the handshake, under the handshake deadline. The refused connection does not hold a session slot.
- Refusals are logged at `INFO` with the address, at most once per address per minute.

**Evidence.** A daemon test with `max-sessions` 1 on both services and both listener kinds: the second connection reads `400` and then EOF, and the first session still works. A package test for the log rate limit with an injected clock.

### T-09 · Peer Path identities and the loop check

Stories: US-05. Prerequisites: none. Code.

- `peer inbound set` and `peer outbound set` take `--path-identity <name>`, repeatable. An empty value clears the list, and leaving the flag out keeps it. The list is stored in the peer file, validated with `article.ValidPathIdentity`, and lowercased. Without a list, the peer's name is its only identity.
- `Enqueue` skips a peer when any of its identities is among the article's Path identities, compared without case. The tail entry and the identities after a `.POSTED` diagnostic do not count (RFC 5537 section 3.6).
- `peer status` and `peer list --output json` show the identities.

**Evidence.** Package tests in `internal/article` for the Path identities that count (tail, `.POSTED`, `.POSTED.host`, case), and in `internal/outbound` for the skip with several, one or no identities. A peer-file round-trip test. A daemon test: an article whose `Path` names the peer's identity but not its name is not queued for it. `go test ./cmd/gonn` for the cli reference.

### T-10 · gonn adds itself to `Path` on acceptance, and refuses its own articles

Stories: US-05. Prerequisites: T-09. Code, *race*. Records ADR 0001 in this directory.

gonn adds its identity to `Path` only when it sends an article out (`internal/outbound/article.go`), so relayed articles are stored, and served to readers, without it (C12). RFC 5537 section 3.2.1 says a relaying or serving agent MUST update `Path` when it accepts an article. Operator decision of 2026-12-14: gonn adds itself on acceptance, refuses articles that already name it, and stores the article with its identity added.

- **Loop refusal before acceptance.** An article arriving by `IHAVE` or `TAKETHIS` whose `Path` already holds gonn's own `path-identity` as a Path identity (compared without case; the tail entry does not count) is refused before it is filed: `437` for `IHAVE`, `439` for `TAKETHIS`. It is counted as refused and logged at `DEBUG` with the Message-ID. A `CHECK` cannot see `Path` and is answered as today.
- **Path update on acceptance.** An accepted article is stored with `Path: <own identity>!<diagnostic>!<original Path>`. The diagnostic is computed from the inbound session's peer while the article is accepted, and is not stored: empty (giving `!!`) when the original leftmost identity is one of that peer's identities, otherwise `.MISMATCH.<peer's first identity>`. Local posts keep their `.POSTED` path from injection, as today.
- **Stored bytes are served and sent unchanged.** The reader serves the stored `Path`, and outbound sends the stored article as it is. The rewrite in `outboundArticleBytes` that adds gonn's identity on the way out is removed: there is no installed base with articles stored the old way (as for T-05's forced upgrade).
- **Nothing else depends on the old `Path`.** Overview, withdrawal, expiry, cancels and `Supersedes` are checked to read `Path` only where the change is correct, with a test for each that reads it.
- The ADR records the decision, the alternative of storing the source peer and rewriting on output, and the effect on stored bytes.

**Evidence.** Package tests in `internal/article` for building the new `Path` (match, mismatch, a folded `Path`) and for finding the own identity (leftmost, inside, in the tail only, different case). Package tests in `internal/nntp` for the `437` and `439` refusals. Daemon tests: an article from a peer is served by the reader and offered downstream with `<gonn identity>!!<peer identity>!…`, and one with a different leftmost identity with `.MISMATCH.`; an article already naming gonn is refused on both commands and not stored; a local post is sent with its injection `Path` and gonn's identity only once. Harness check: articles from INN carry `gonn-conformance.test!!server.home.koehntopp.de!` at gonn, and INN accepts gonn's articles.

### T-11 · `HDR`, `XHDR` and `LIST HEADERS`

Stories: US-06. Prerequisites: none (merge after T-06). Code.

- `HDR` in its three forms, `XHDR` in its three forms, and `LIST HEADERS [MSGID|RANGE]` as written in US-06, including the reply codes, the content transformation, first occurrence only, and empty lines for missing headers.
- Overview fields come from the overview data. Other headers come from reading each article in the range, streamed as `OVER` streams.
- `HDR` is added to `CAPABILITIES` and `HEADERS` to the `LIST` capability.

**Evidence.** Package tests for each form of both commands, each error code (`HDR`'s `423` and `XHDR`'s `420` for an empty range, `430`, `412`, `420`), `:bytes` and `:lines`, a header not in the overview, a repeated header, a missing header, a folded header with a TAB, and `LIST HEADERS` with each argument. Harness check: `HDR`, `XHDR` and `LIST HEADERS` against INN.

### T-12 · Group descriptions: storage, commands and `LIST NEWSGROUPS`

Stories: US-07. Prerequisites: none (merge after T-11). Code.

- `groups.yaml` gets an optional `description` per group. Reload validates it with the US-07 character rules (visible characters and 8-bit bytes, spaces or TABs between words, at most 512 bytes, no `(Moderated)`).
- `group add <name> --description <text>`, a new `group describe <name> <text>` (an empty text clears it), and an optional description at the end of a `group apply` line, so a checkgroups script can carry one.
- `LIST NEWSGROUPS [wildmat]` answers with name, TAB and description for the visible groups that have one, adding ` (Moderated)` for moderated groups. Groups without a description are omitted.

**Evidence.** Package tests for the character rules, the `groups.yaml` round trip, the `group apply` line grammar with and without a description, and the ` (Moderated)` output rule. A daemon test: a description set by `group add` and one by `group describe` appear in `LIST NEWSGROUPS` after a restart and a reload. `go test ./cmd/gonn` for the cli reference.

### T-13 · Descriptions from `newgroup` and `checkgroups`

Stories: US-07. Prerequisites: T-12, T-05. Code, *race*.

- A `newgroup`'s description comes from an `application/news-groupinfo` entity, as the whole body or inside `multipart/mixed`, else from the line after `For your newsgroups file:`. It is used only when the name matches the Control header and the ` (Moderated)` flag agrees with it, and when it passes the character rules.
- The pending entry in `metadata.sqlite` stores the description (schema version rises by one), and `group control list` shows it. Approving the `newgroup` sets the description, even when the group already exists with the same moderation.
- A pending `checkgroups` stores each group's description. Its script adds the description to each `add` line, and writes a `describe` line for each group whose description differs.

**Evidence.** Package tests for the description in each body form: whole body, inside multipart, the legacy line, none, a mismatched name, a mismatched flag, invalid characters. The checkgroups script output for new, changed and unchanged descriptions. A migration test. A daemon test: an approved `newgroup` sets a description that `LIST NEWSGROUPS` shows after a restart. Harness check: `LIST NEWSGROUPS` against INN after the same `newgroup` reaches both.

### T-14 · Comparison run and triage

Stories: US-08. Prerequisites: T-02, T-03, T-04, T-06, T-07, T-08, T-10, T-11, T-13, T-16, T-17. Research.

- Run the whole harness against the test INN on the integration branch, and commit the report.
- Add each difference not explained by normalisation to `conformance-review.md` as C20 onwards, marked deviation or difference, with the RFC section and the evidence. Among them are the checks of C7 to C10: `innfeed` and the `201` greeting, `MODE READER`, INN's extra article leniency, `TAKETHIS` with a mismatched Message-ID, `checkgroups` serials and MIME bodies, and the `LIST` `501` and `503` codes.
- Propose a story for each deviation that needs code. These come back as a revision of the story set and this plan, for approval.

**Verification (no tests).** The report is committed, and every difference in it maps to a finding. The proposed stories are presented for approval.

### T-15 · Documentation of the differences

Stories: US-09. Prerequisites: T-14, T-18, T-19, T-20, T-21. Documentation, with one test.

- `docs/reference/nntp-responses.md`: per command, where gonn's codes differ from INN's and why. Also the extensions gonn does not provide, each with its RFC (from the story set's out of scope).
- Handbook chapter 8: the stunnel recipe for stock INN in both directions, from `inn-setup.md`, and the naming rule for Path identities and peer names.
- The handbook says that a malformed `TAKETHIS` command ends the session, and why.
- Every difference [T-14's report](reports/T-14.md) marks for T-15 (C22 to C34), on the page it names.
- The readers chapter says what a reader sees when posting to a moderated group (`441`, no forwarding), how to find the moderator's submission address, and that approved posts are refused too (C13).
- A test that each capability and `LIST` keyword gonn advertises, on each service, is described in `nntp-responses.md`.

**Verification.** The capability test passes. The changed pages are reviewed against the code and the T-14 report.

### T-16 · `LIST COUNTS`

Stories: US-10. Prerequisites: none (merge after T-12). Code.

- `LIST COUNTS [wildmat]` answers `215` with `name high low count status` for each visible group, with the numbers that `GROUP` reports and the status of `LIST ACTIVE`, single spaces, no TABs. `COUNTS` is added to the `LIST` capability.

**Evidence.** Package tests for the line format, an empty group, the visibility filter, the wildmat, and agreement with `GROUP` for the same group. Harness check: `LIST COUNTS` against INN.

### T-17 · Message of the day

Stories: US-10. Prerequisites: none (merge after T-16 for `reader.go`, after T-12 for reload). Code.

- `motd.txt` in the site directory, validated as US-10 says (UTF-8, no control characters but TAB and line ends, at most 64 KiB), loaded at start and on `reload`. An invalid file fails the `reload` with the reason, all or nothing, and keeps the running message.
- `gonn motd show`, `gonn motd set [--file <file>]` (standard input without `--file`) and `gonn motd clear`, through the control socket. `set` and `clear` write `motd.txt` atomically and apply it at once.
- `LIST MOTD` answers `215` with the message dot-stuffed and in CRLF lines, `503` without a message, `501` with an argument. `MOTD` is added to the `LIST` capability.
- `docs/reference/cli.md` and `site-directory.md` describe the commands and the file.

**Evidence.** Package tests for the validation rules and for the `LIST MOTD` replies (a message with a line starting with a dot, an empty message, none, an argument). Daemon tests: `motd set` from a file and from standard input changes what a new session gets; `clear` gives `503`; an edited file applies on `reload`, and an invalid one fails the reload and keeps the message. `go test ./cmd/gonn` for the cli reference.

## Implementation

The integration branch `epic/protocol-conformance` starts at `d2911a5` (the approved plan `5b0f915` with `main` at `254d5a0` merged in), made 2026-12-14. Ready at the start: T-01, T-04, T-05, T-07, T-08, T-09, T-12, T-16, T-17. Of these, T-07 and T-04 share `reader.go` and merge in that order, and so do T-07 and T-08.

## Notes

- Decisions of 2026-12-14, by the operator:
  - gonn adds itself to `Path` on acceptance and stores the article that way. It refuses, before acceptance, any article whose `Path` already names it. The source is not stored (T-10).
  - The creator is `operator` for groups added by command or checkgroups script, and the `Sender`, else `From`, of an approved `newgroup` (T-05).
  - The article's source is not stored. The `!!` or `.MISMATCH.` diagnostic is still added, computed at acceptance from the inbound session's peer (confirmed by the operator).
- T-10 is the largest ticket.
- Moderated groups by mail are a later epic in the improvement plan. In this epic, T-15 documents what readers see, and C13 in the review records that `Approved` posts are refused too.
- The harness tickets (T-01 to T-03) can run beside the gonn tickets. T-03 records missing gonn commands as differences, so its report before T-14 is expected to show them.
- C12 in the review records that relayed articles are served without gonn's identity in `Path`. It was found while planning T-10 and checked on the test setup.

### T-18 · Transit refuses articles dated more than a day ahead

Stories: US-11. Prerequisites: T-14. Code.

- Admission refuses an article offered by `IHAVE` or `TAKETHIS` whose `Injection-Date`, or else `Date`, is more than 24 hours after its arrival time, before it is filed: `437` and `439`, counted as rejected, logged at `DEBUG` with the Message-ID. Exactly 24 hours ahead is accepted. The clock is the one admission uses for arrival times. Reader posts keep their own check.
- `docs/reference/nntp-responses.md` names the reason.

**Evidence.** Package tests in `internal/admission` with an injected clock: 24 hours accepted, 24 hours and one second refused, `Injection-Date` deciding over `Date` both ways. Package tests in `internal/nntp` for `437` and `439`. The harness row `gonn → INN: date-future-48h` is `same` after a rebuild of the conformance gonn.

### T-19 · Transit refuses Message-IDs RFC 5536 does not allow

Stories: US-12. Prerequisites: T-14. Code.

- `CHECK`, `TAKETHIS` and `IHAVE` check their argument against RFC 3977 section 9.8. An argument that fails it keeps `501`; for `TAKETHIS` the article is read and discarded first, as today.
- An argument that passes section 9.8 but is not a valid RFC 5536 Message-ID (section 3.1.3) is refused as not wanted: `CHECK` `438`, `TAKETHIS` `439` after reading the article, `IHAVE` `435`, each with the client's Message-ID, counted as refused.
- `docs/reference/nntp-responses.md` says which arguments get `501` and which a refusal.

**Evidence.** Package tests for each command with `<x.y>`, `x.y` and a valid ID, including that the session continues after `TAKETHIS <x.y>` and pipelined replies stay in order. The harness rows for `TAKETHIS <x.y>` and `CHECK <x.y>` are `same`.

### T-20 · Remember the serial of an applied checkgroups

Stories: US-13. Prerequisites: T-14. Code, *race*.

- `gonn group control approve` of a `checkgroups` with a serial records its scope and serial in `metadata.sqlite` (schema 14). `ignore` records nothing.
- A later `checkgroups` for the same scope with a smaller serial or none is not listed, and is logged at `INFO` with the scope and both serials. Equal or larger is handled as today. Serials compare as numbers of any length; scopes as T-13 compares them.
- `gonn group control list` (and `--output json`) shows the remembered serial per scope; `docs/reference/cli.md` is updated.

**Evidence.** Package tests for the migration, for recording and reading, and for the decision (smaller, none, equal, larger; after approve and after ignore). A daemon test: an approved `checkgroups` and a replay with a smaller serial, not listed after a restart. `go test ./cmd/gonn`.

### T-21 · `XOVER` of an empty range answers `420`

Stories: US-15. Prerequisites: T-14. Code.

- `XOVER` of a range or number with no articles answers `420` (RFC 2980 section 2.8); `OVER` keeps `423`. `docs/reference/nntp-responses.md` gives both.

**Evidence.** Package tests for `XOVER` and `OVER` of an empty range and of a number not in the group.

## Status

Decision of 2026-12-14 during implementation: since T-07's command table makes each new reader command and `LIST` keyword a one-line entry, the tickets that share `reader.go` run in parallel, and the conflicts in the tables are resolved at merge, in the order given above. `main` was merged into the epic at `7e53683` (one commit, outbound not-queued counts; one comment conflict in `internal/outbound/queue.go`).

Wave 2 merges, 2026-12-14. The harness tickets' reports name the differences T-14 triages; decisions taken while merging:

- T-02 sends its corpus to innd through the existing tunnel, logged in as gonn's peer, because nnrpd refuses IHAVE and POST would inject rather than relay. Nothing on the server changes; accepted for the scratch INN.
- T-02 and T-03 each widened the report row from pass/fail to a result. The merge keeps T-03's results (`pass`, `FAIL`, `same`, `DIFF`, `DEVIATES`) and T-02's `compared` helper, which now records `same` or `DIFF`. T-06's harness helpers were renamed `isActiveLine` and `isActiveTimesLine` where they clashed with T-03's normalisers.
- T-10 changed `admission.File` to take a `Transfer`; T-04's and T-11's test helpers were moved to it after the merge (`a25167b`). T-16's harness helper was renamed `isCountsLine`, as T-06's were.
- T-13 also fixes finding C10 (checkgroups serials of any length compared as numbers, a later checkgroups without a serial no longer replaces one with a serial, MIME bodies decoded), which no ticket named. It shares T-13's code and its schema 13 migration, so it was done there rather than in a ticket of its own. T-13 also lets one `group apply` batch name a group on one `moderate` and one `describe` line.
- Differences found so far that no ticket covers, for T-14: the `201` greeting and `MODE READER` answer (C7), status `n` instead of `m` for moderated groups in `LIST ACTIVE`, `XOVER` of a missing number (INN 224 empty, gonn 423), `TAKETHIS` with a Message-ID without `@` (gonn 501, RFC 4644 allows only 239/439/400), an article dated 48 hours ahead (gonn accepts, RFC 5537 §3.6 says reject), a moderated group without `Approved` on transit (gonn accepts, a MAY), and `501` instead of `503` for known but unkept `LIST` keywords (US-08).

Revision of 2026-12-15, approved by the operator: T-18 to T-21 from the T-14 triage (US-11, US-12, US-13, US-15). T-15 now waits for them and documents the differences T-14 lists.

The comparison was run again on 2026-12-15 at `3a29176`, with T-18 to T-21 merged ([report](reports/T-21-run.md)): 235 passed, 0 failed, 194 same, 25 differ. The rows for C20 and C21 are now `same`; `XOVER` of an empty range reads INN 224, gonn 420 (C24). The other differences are those T-14 triaged.

T-20 was changed at integration: a plain `group control approve` of a `checkgroups` stays refused, and its script records the serial with `approve --applied`. As first built, a plain `approve` dismissed the entry without changing any group and looked like a success.

| Ticket | Status | Branch | Merge commit |
|---|---|---|---|
| T-01 | merged | ticket/T-01 (deleted) | 5d83779 |
| T-02 | merged | ticket/T-02 (deleted) | 4155fe6 |
| T-03 | merged | ticket/T-03 (deleted) | 71ee678 |
| T-04 | merged | ticket/T-04 (deleted) | 2ea3684 |
| T-05 | merged | ticket/T-05 (deleted) | 0c2095b |
| T-06 | merged | ticket/T-06 (deleted) | 0b3bbd8 |
| T-07 | merged | ticket/T-07 (deleted) | 52997b6 |
| T-08 | merged | ticket/T-08 (deleted) | 6be517f |
| T-09 | merged | ticket/T-09 (deleted) | 2962145 |
| T-10 | merged | ticket/T-10 (deleted) | 2149c91 |
| T-11 | merged | ticket/T-11 (deleted) | 7970aab |
| T-12 | merged | ticket/T-12 (deleted) | d73a1e3 |
| T-13 | merged | ticket/T-13 (deleted) | 5e0fc9d |
| T-14 | merged | ticket/T-14 (deleted) | 81f9c42 |
| T-15 | merged | ticket/T-15 (deleted) | 29d1fc8 |
| T-16 | merged | ticket/T-16 (deleted) | ea166d0 |
| T-17 | merged | ticket/T-17 (deleted) | 0202dff |
| T-18 | merged | ticket/T-18 (deleted) | 357081e |
| T-19 | merged | ticket/T-19 (deleted) | 78454e1 |
| T-20 | merged | ticket/T-20 (deleted) | fe20ec4, 1fc45d9 |
| T-21 | merged | ticket/T-21 (deleted) | b819504 |
