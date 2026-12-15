# Protocol conformance: gonn against the RFCs and INN

Draft for approval, 2026-12-14. Revision 5, 2026-12-14: US-10 adds `LIST COUNTS` and `LIST MOTD` with an operator interface for the message of the day; moderation by mail is a later epic. Revision 4: US-05 adds the Path update and the loop refusal on acceptance (operator decision during ticket planning). Revision 3: the operator's answers to the remaining open questions. Revision 2: checked against the RFC texts (RFC 3977, 2980, 4643, 4644, 5536, 5537, 6048, 8054, fetched from rfc-editor.org on 2026-12-14), with the operator's answers to the first open questions.

## Problem statement

gonn claims to be a Usenet server that INN sites can peer with and that ordinary newsreaders can use. The [conformance review](conformance-review.md) of 2026-12-13 found that some of its claims are not true. It advertises `READER` but answers `500` to `DATE`, `NEXT`, `LAST` and `NEWGROUPS`, although RFC 3977 section 3.4 requires a server to support every command of a capability it advertises. It has no `HELP`, and its transit service has no `HEAD` or `STAT`, though all three are mandatory (RFC 3977 Appendix B). A full server drops connections without a greeting. Its loop check compares peer names where RFC 5537 means Path identities, and it adds no Path diagnostics. It keeps no group descriptions, so `LIST NEWSGROUPS` is always empty. Other differences from INN are deliberate but not written down, such as TLS before anything else. Nobody has yet measured gonn against INN on the same articles and the same reader sessions.

Operators need gonn to peer with stock INN in both directions without surprises. Readers need the commands that clients like tin and slrn rely on, with replies that match what the capability list promises. Every remaining difference from INN should be either fixed or documented, with evidence from runs against a real INN.

The test INN is the scratch instance on `server.local`, set up and smoke-checked on 2026-12-14 ([`inn-setup.md`](inn-setup.md)). [Glossary](../done/2026-11-29-gonn/GLOSSARY.md) · Earlier ADRs: [login throttling and control review](../done/2026-12-13-security-review/adr/0001-login-throttling-and-control-review.md).

## Out of scope

- TLS for `innd` or `innfeed`. INN 2.8 has none for feeds; the setup uses stunnel, and the handbook documents that (US-09).
- Plain-text NNTP in gonn. TLS before anything else stays a deliberate difference (C6); RFC 3977 section 3.2.1 provides `483` for it.
- These extensions, which are documented as not provided (US-09), not built: `NEWNEWS` (RFC 3977 section 7.4), `XPAT` (RFC 2980 section 2.9), `COMPRESS DEFLATE` (RFC 8054), `LIST DISTRIB.PATS` (RFC 3977 section 7.6.5), and `LIST DISTRIBUTIONS`, `MODERATORS` and `SUBSCRIPTIONS` (RFC 6048). `LIST COUNTS` and `LIST MOTD` are built (US-10).
- Moderated groups by mail: forwarding reader posts to the moderator (RFC 5537 section 3.5.1), accepting `Approved` posts from moderators, and `LIST MODERATORS`. gonn refuses reader posts to moderated groups, which section 3.5 step 7 allows when forwarding is not possible. This is a later epic in the improvement plan. US-09 documents what readers see meanwhile.
- AUTHINFO SASL (RFC 4643 section 2.4). gonn offers `AUTHINFO USER` over TLS only, which section 2.1 allows.
- UUCP, `IHAVE` batching tools, and anything else beyond NNTP transit and reading.
- Changes to `server.local` outside `~/inn` and `/var/spool/news`, and running anything there as a user other than `kris`.
- Fixes for deviations that the comparison runs find. US-08 records them as findings C20 onwards; each one that needs code becomes a new story through a revision of this set.
- Performance and load. The harness checks behaviour only.

## US-01 · The comparison harness runs against the test INN

As the developer, I can run one command that compares gonn with the test INN on the same articles and the same reader sessions, and get a list of differences.

- The harness is a Go test package, `tests/conformance`, behind the build tag `conformance`. It is skipped unless `GONN_CONFORMANCE_DIR` names the directory of [`inn-setup.md`](inn-setup.md)'s secrets and certificates (`~/gonn-conformance`). `make test` and `make test-race` do not run it.
- It covers the five parts of the review's comparison plan: transit gonn → INN, transit INN → gonn, the article corpus, reader output, and authentication.
- The authentication part checks RFC 4643 sections 2.2 and 2.3 at both sites: `381` after `AUTHINFO USER`, `482` for `AUTHINFO PASS` without a user, `481` for a wrong password, `502` for any `AUTHINFO` after a successful login, never `480` in reply to `AUTHINFO`, and no `AUTHINFO` capability after login.
- The streaming part checks RFC 4644: `MODE STREAM` answers `203`, or `501` with an argument, and changes nothing; `CHECK` and `TAKETHIS` work without it; `TAKETHIS` answers only `239`, `439`, or `400` with the connection closed.
- Each run uses Message-IDs unique to the run, so no reset is needed between runs.
- It normalises what is expected to differ (article numbers, `Xref`, `Path` heads, greeting text, response text after the code) and reports the rest as a diff per command or per article. It reads INN's decisions from the NNTP replies and, over ssh as `kris`, from `grephistory`; it never changes INN's configuration.
- The corpus is in `tests/conformance/testdata`, one file per article, with a line saying what each case tests and which RFC section it comes from.
- `inn-setup.md` stays accurate: the setup can be rebuilt from it, and the smoke check is part of the harness.

**Completion evidence.** A run against the test INN at the epic's head, with its report committed in this directory. A deliberate fault (one corpus article changed so the two sites disagree) shows up as one difference.

## US-02 · Every command `READER` promises works

As a newsreader user, every command that the `READER` capability promises does what RFC 3977 says. (C1)

- `DATE` answers `111 yyyymmddhhmmss` in UTC, from the clock used for arrival and creation times (section 7.1).
- `NEXT` and `LAST` (sections 6.1.3 and 6.1.4) set the current article to the next higher or lower existing article and answer `223 n message-id`. At the end they answer `421` (`NEXT`) or `422` (`LAST`); without a group `412`; with an invalid current article `420`. On every error the selected group and current article stay as they were.
- `NEWGROUPS date time [GMT]` (section 7.3) takes a date of 6 or 8 digits and a time of 6 digits, as UTC with `GMT` and as the server's local time without it, and answers `231` with the groups created since then, in `LIST ACTIVE` format. An empty list is a valid answer.
- `LIST ACTIVE.TIMES [wildmat]` (section 7.6.4) answers `215` with name, creation time in seconds since 1970, and creator, and the keyword is added to the `LIST` capability.
- Groups get a creation time and a creator when they are added: the operator's command, an approved `newgroup` (its sender), or a `checkgroups` script. Times and creators are stored in `metadata.sqlite`, and every carried group has them. There is no installed base, so the schema change is a forced upgrade with no compatibility path: a site from before gets the time of the upgrade and the creator `gonn` for each carried group.
- Each command keeps to the account's group patterns, as `LIST ACTIVE` does.

**Completion evidence.** Package tests in `internal/nntp` for each command and each of its reply codes, including the unchanged state after an error, the 6-digit date, and local time without `GMT`. A daemon test: a group added after start appears in `NEWGROUPS` and `LIST ACTIVE.TIMES` and keeps its time across a restart, and a site from before the change starts with every group timed at the upgrade. The harness's reader comparison agrees with INN for these commands, apart from normalised fields.

## US-03 · The mandatory commands work on both services

As a peer or reader client, `HELP`, `HEAD` and `STAT` work on every service, as RFC 3977 requires of every server. (C2)

- The mandatory commands are `CAPABILITIES`, `HEAD`, `HELP`, `QUIT` and `STAT` (RFC 3977 section 3.4 and Appendix B). No service answers `500` to any of them (section 3.2.1).
- `HELP` answers `100` with a multi-line text in UTF-8 listing the commands valid on that service, before and after login (section 7.2).
- On the transit service, `HEAD` and `STAT` work by Message-ID with the same replies as on the reader service (`221` or `223` with article number `0`, `430` if unknown). The number and no-argument forms answer `412`, since transit has no selected group (section 3.4: a command whose prerequisite command is missing still gives its specific code).
- `CAPABILITIES` on transit does not change, since mandatory commands need no capability.

**Completion evidence.** Package tests for `HELP` on both services, before and after login, and for every form of `HEAD` and `STAT` on transit. The harness's transit check sends `HELP`, `HEAD` and `STAT` to both sites and compares the codes.

## US-04 · A full server says so before closing

As a peer, when gonn is full I get a `400` greeting, so `innfeed` backs off as it would with INN. (C3)

- A connection beyond `concurrency.max-sessions` gets the greeting `400 Too many connections`, written with a short deadline, and is then closed at once (RFC 3977 section 5.1: `400` for a temporary condition, followed by an immediate close). The same holds on implicit-TLS and STARTTLS listeners; on implicit TLS the greeting follows the handshake.
- A connection refused this way does not count against the session limit. Refusals are logged at `INFO` with the address, at most once per address per minute.

**Completion evidence.** A daemon test with `max-sessions` 1: the second connection reads `400` and then EOF, and the first session still works. `make test-race`.

## US-05 · Path identities: loop checks and the Path update on acceptance

As an operator, gonn never offers a peer an article whose `Path` already names that peer, even when the peer's Path identity differs from the name I gave it, and gonn records in `Path` whether an article came from the peer it claims. (C4, C11, C12)

- Each peer has an optional list of Path identities, set with `gonn peer inbound set …` and `gonn peer outbound set …` with `--path-identity <name>` (repeatable; an empty value clears the list) and stored in the peer file. Without it, the peer's name is its only identity, as today.
- The outbound queue skips a peer when any of its identities appears as a Path identity of the article, compared without case (RFC 5537 section 3.2). As section 3.6 says, the tail entry and identities after a `.POSTED` diagnostic do not count.
- gonn adds itself to `Path` when it accepts an article, and stores the article that way, so readers and downstream peers see the same `Path` (RFC 5537 section 3.2.1; C12). It prepends a Path diagnostic before its own identity (step 3): `!` (giving `!!`) when the leftmost Path identity is one of the sending peer's identities, otherwise `!.MISMATCH.` followed by the peer's first identity. Locally posted articles keep `.POSTED` as today.
- Before accepting an article by `IHAVE` or `TAKETHIS`, gonn refuses it when its `Path` already names gonn's own identity (compared without case, not counting the tail): `437` or `439`. This breaks loops.
- `gonn peer status` and `peer list --output json` show the identities.

**Completion evidence.** Package tests in `internal/outbound` and `internal/article`: the loop-check match (case, whole entry, several identities, empty list, tail, after `.POSTED`) and the diagnostic (match, mismatch, local post). A daemon test: an article whose `Path` holds the peer's identity but not its name is not queued for it. A daemon test: an article whose `Path` already names gonn is refused with `437` and `439` and not stored, and an accepted one is stored and served with gonn's identity and the diagnostic. A harness run with gonn's INN peer named differently from INN's `pathhost` and `--path-identity server.home.koehntopp.de` shows no articles offered back to INN, and `server.home.koehntopp.de!!` in the `Path` of articles from INN.

## US-06 · `HDR`, `XHDR` and `LIST HEADERS`

As a tin or slrn user, header listings work without fetching whole articles. (C5)

- `HDR field message-id|range` and `HDR field` (RFC 3977 section 8.5) answer `225` with one line per existing article: the number, a space, and the field's contents with CRLF removed and each TAB made a space. The number is `0` in the Message-ID form. Only the first occurrence of a header is used; a missing or empty header gives a line with empty contents. The field name is case-insensitive and may be a header or the metadata items `:bytes` and `:lines`.
- `HDR` works for any header: the overview fields come from the overview data, and other headers from the articles. A large range is streamed article by article, as `OVER` does.
- `HDR` errors: `430` for an unknown Message-ID, `412` for the range or no-argument form without a group, `423` for a range with no articles (also when the second number is lower than the first), and `420` for an invalid current article.
- `LIST HEADERS [MSGID|RANGE]` (section 8.6) answers `215` with `:` (any header), `:bytes` and `:lines`, and no header names. `HDR` is added to `CAPABILITIES` and `HEADERS` to the `LIST` capability.
- `XHDR header [range|message-id]` (RFC 2980 section 2.6) answers `221`. Each line starts with the article number, or with the Message-ID in the Message-ID form. Errors: `430`, `412`, and `420` for a range with no articles.

**Completion evidence.** Package tests for each form, the content transformation, first occurrence, missing headers, and each error code of `HDR` and `XHDR`. The harness's reader comparison agrees with INN for `HDR`, `XHDR` and `LIST HEADERS` on the shared articles, apart from article numbers.

## US-07 · Group descriptions reach `LIST NEWSGROUPS`

As a newsreader user, `LIST NEWSGROUPS` shows each group's description, as INN does. (Handed over from the security-review epic.)

- A carried group's description is stored in `groups.yaml` next to its moderation flag. It comes from the operator (`gonn group add <name> --description <text>` and a new `gonn group describe <name> <text>`), from an approved `newgroup`, or from a `checkgroups` script, whose `group apply` lines may carry a description.
- The descriptions in pending `newgroup` and `checkgroups` messages are stored in `metadata.sqlite` with the pending entry, until the operator applies or dismisses it.
- The description of a `newgroup` comes from its `application/news-groupinfo` entity, as the whole body or inside `multipart/mixed`. Without one, gonn takes the line after `For your newsgroups file:` in the body (RFC 5537 section 5.2.1 and 4.2). The line is the group name, one or more TABs, the description, and ` (Moderated)` for a moderated group. A description whose group name differs from the Control header's, or whose ` (Moderated)` flag disagrees with it, is not used; the control message itself is handled as today.
- An applied `newgroup` sets the description even when nothing else changes (section 5.2.1). A `checkgroups` script sets the description of each group it lists, and lists a description change as a change.
- A description is a run of visible characters, 8-bit bytes allowed, separated by spaces or TABs (section 4.2 `eightbit-utext`), at most 512 bytes, and must not contain `(Moderated)`. Other descriptions are refused from the operator with a message naming the group, and are not used from control messages. Bytes beyond ASCII are passed on unchanged (RFC 3977 section 7.6.6).
- `LIST NEWSGROUPS [wildmat]` (RFC 3977 section 7.6.6) answers `215` with the name, a TAB and the description, for the groups the account may see. ` (Moderated)` is added to the description of a moderated group on output and never stored. A group without a description is omitted, as section 7.6.6 allows.

**Completion evidence.** Package tests for the description from each `newgroup` body form (whole body, inside multipart, the legacy line, none, mismatched name or flag) and from `checkgroups` lines, for the character rules, and for the ` (Moderated)` output rule. A daemon test: a description set by command and one from an approved `newgroup` both appear in `LIST NEWSGROUPS` after a restart. The harness compares `LIST NEWSGROUPS` with INN for the test groups.

## US-08 · Every difference from INN is triaged

As the developer, every difference the harness finds is recorded as a fix or a documented difference, so nothing is left unexplained. (C7, C8, C9, C10, and the comparison plan)

- After US-01 to US-07 have merged, the harness runs against the test INN, and each difference not explained by normalisation is added to [`conformance-review.md`](conformance-review.md) as a finding from C20 onwards, marked deviation or difference, with the RFC section and the evidence.
- The checks named in C7 to C10 are among them:
  - `innfeed`'s view of the `201` transit greeting.
  - `MODE READER`'s `200` or `201`. Since gonn is not mode-switching, RFC 3977 section 5.3 requires the same meaning as the greeting and no change to the session state.
  - Which articles INN accepts that gonn refuses. RFC 5536 Appendix B requires only `GMT` and the unquoted phrase to be accepted, and gonn does accept both (checked 2026-12-14). Further leniency at INN is a difference, not a deviation.
  - INN's reply to a `TAKETHIS` whose article Message-ID differs.
  - `checkgroups` serial numbers (C10).
  - `LIST` with an unknown keyword (`501`) and with a known keyword whose data gonn does not keep (`503`), per RFC 3977 section 7.6.1.
- Each deviation that needs code is proposed as a new story with acceptance criteria, through a revision of this set. Each difference goes to US-09.

**Completion evidence.** The run's report committed in this directory and the new findings in `conformance-review.md`. No difference in the report is left without a finding.

## US-09 · The deliberate differences are documented

As an operator connecting gonn to INN, the handbook tells me what gonn does differently and how to peer anyway. (C5, C6, C7, C9, and US-08's differences)

- `docs/reference/nntp-responses.md` lists, per command, where gonn's codes differ from INN's and why. It also lists the extensions gonn does not provide (see "Out of scope"), each with its RFC.
- The readers chapter of the handbook says what a reader sees when posting to a moderated group: gonn refuses with `441` and does not forward the post, so the poster has to mail the moderator. It also says how to find the submission address, and that a moderator's approved post is refused too.
- Chapter 8 of the handbook (peers) has the stunnel recipe for stock INN in both directions, taken from `inn-setup.md`, with the naming rule for Path identities and peer names (US-05).
- The handbook says that a malformed `TAKETHIS` command ends the session, and why (C9).
- `CAPABILITIES` output and the reference agree. A test checks that each capability and `LIST` keyword gonn advertises is described in the reference.

**Completion evidence.** Review of the changed pages against the code and the harness report. The capability test passes. Documentation needs no other test.

## US-10 · `LIST COUNTS` and a message of the day

As a newsreader user, I can see how many articles each group has without selecting each one, and read the operator's message of the day. As an operator, I can set that message without editing files by hand.

- `LIST COUNTS [wildmat]` (RFC 6048 section 2.2) answers `215` with one line per visible group: name, high water mark, low water mark, estimated count, and status, separated by single spaces. The numbers are those `GROUP` reports and the status is that of `LIST ACTIVE`. `COUNTS` is added to the `LIST` capability.
- `LIST MOTD` (RFC 6048 section 2.5) answers `215` with the message as a dot-stuffed multi-line block, `503` when no message is set, and `501` with any argument. An empty message is a valid `215` with no lines. `MOTD` is added to the `LIST` capability, and like the other reader commands it needs a login.
- The message is kept in `motd.txt` in the site directory. It must be UTF-8 (RFC 6048 section 2.5) with no control characters other than TAB and line ends, and at most 64 KiB. Lines end in LF in the file and CRLF on the wire.
- `gonn motd show` prints the message, or says that none is set. `gonn motd set [--file <file>]` replaces it from the file or from standard input, and `gonn motd clear` removes it. Each takes effect at once in the running daemon, and new sessions see it. `gonn reload` also re-reads `motd.txt`, so an operator may edit the file and reload. An invalid message is refused with the reason, and the running message is kept.

**Completion evidence.** Package tests for the `LIST COUNTS` line format, visibility, wildmat and status; for `LIST MOTD` with a message, an empty message, no message, and an argument; and for the message rules (UTF-8, control characters, size, line ends). A daemon test: `gonn motd set` changes what a new reader session gets, `clear` makes it `503`, and an edited file takes effect on `reload`. `go test ./cmd/gonn` for the cli reference. The harness compares `LIST COUNTS` with INN; for `LIST MOTD` it checks the codes only.

## US-11 · Transit refuses articles dated more than a day ahead

As a peer operator, gonn refuses a relayed article whose date is more than 24 hours in the future, as RFC 5537 requires of a relaying agent, so I do not pass such articles on to my other peers. (C20)

- An article offered by `IHAVE` or `TAKETHIS` whose `Injection-Date`, or `Date` without it, is more than 24 hours after its arrival time is refused before it is filed: `437` for `IHAVE`, `439` for `TAKETHIS` (RFC 5537 section 3.6 step 2). An article exactly 24 hours ahead is accepted.
- The arrival time comes from the clock admission already uses for arrival and the posting cutoff.
- The refusal is counted as rejected and logged at `DEBUG` with the Message-ID, like the other article checks. `CHECK` cannot see the date and is answered as today.
- Reader posts keep their own check (`internal/article/injection.go`), unchanged.
- `docs/reference/nntp-responses.md` names the reason for `437` and `439`.

**Completion evidence.** Package tests in `internal/admission` with an injected clock: 24 hours ahead accepted, 24 hours and one second refused, with `Injection-Date` deciding over `Date` in both directions. Package tests in `internal/nntp` for the `437` and `439` replies. The harness row `gonn → INN: date-future-48h` is `same`.

## US-12 · Streaming and `IHAVE` refuse a Message-ID without `@` instead of answering `501`

As a peer, every `CHECK` and `TAKETHIS` gets one of the replies RFC 4644 allows, so a feed never meets a reply it does not expect. (C21)

- The argument of `CHECK`, `TAKETHIS` and `IHAVE` is checked against the NNTP message-id syntax (RFC 3977 section 9.8: `<`, 1 to 248 octets from `%x21-3D` and `%x3F-7E`, `>`). An argument that fails it keeps today's `501`. For `TAKETHIS` the article is read and discarded first, as today, and the malformed-command handling of C9 is unchanged.
- An argument that passes that check but is not a valid RFC 5536 Message-ID (section 3.1.3) is refused as not wanted, with the client's Message-ID as the first parameter: `CHECK` `438` (RFC 4644 section 2.4), `TAKETHIS` `439` after reading and discarding the article (section 2.5.2), `IHAVE` `435` (RFC 3977 section 6.3.2).
- These refusals are counted as refused, as `438`, `439` and `435` for a known article are.
- `docs/reference/nntp-responses.md` says which arguments get `501` and which get a refusal.

**Completion evidence.** Package tests in `internal/nntp` for each command with `<x.y>` (refused), `x.y` without brackets (`501`), and a valid ID (as today), including that the session goes on after `TAKETHIS <x.y>` and that the next command is answered in order when pipelined. The harness rows `TAKETHIS replies to the corpus are 239 or 439` and `transit: CHECK of a Message-ID without @` are `same`.

## US-13 · A checkgroups serial is remembered after it is applied

As an operator, gonn does not list a `checkgroups` older than one I have already applied for the same scope, as RFC 5537 asks, so a replayed or delayed message cannot undo my last change. (C35)

- When the script of a `checkgroups` with a serial has applied it and calls `gonn group control approve --applied`, its scope and serial are recorded in `metadata.sqlite` (the schema version rises by one).
- A later `checkgroups` for the same scope with a smaller serial, or with none, is not listed (RFC 5537 section 5.2.3). It is logged at `INFO` with the scope and both serials. One with an equal or larger serial is handled as today.
- Serials are compared as numbers of any length, as T-13 does for pending entries.
- Scopes are compared as T-13 compares pending entries' scopes. Sub-hierarchies are not matched against their parent's serial.
- `gonn group control list` (or `--output json`) shows the remembered serial per scope.
- Only `approve --applied` records the serial; `ignore` does not (operator decision of 2026-12-15). A plain `approve` of a `checkgroups` stays refused, since it changes no group.

**Completion evidence.** Package tests in `internal/metadata` for the migration and for recording and reading serials. Package tests for the decision: smaller serial, no serial, equal serial and larger serial, after an approve and after an ignore. A daemon test: a `checkgroups` is approved, and a replay with a smaller serial is not listed after a restart. `go test ./cmd/gonn` for the cli reference.

## US-15 · `XOVER` of an empty range answers `420`

As a newsreader user, `XOVER` reports an empty range the way RFC 2980 and gonn's own `XHDR` do. (C24)

- `XOVER` with a range or number that holds no articles answers `420` (RFC 2980 section 2.8). `OVER` keeps `423` (RFC 3977 section 8.3.2).
- `docs/reference/nntp-responses.md` gives both codes.

**Completion evidence.** A package test in `internal/nntp` for `XOVER` and `OVER` of an empty range and of a number not in the group.

## Notes

- Decisions of 2026-12-14, by the operator:
  - The harness is in Go.
  - `HDR` supports any header.
  - Descriptions of carried groups stay in `groups.yaml` for now; moving groups into SQLite is a possible later change. Creation times, creators, and the descriptions in pending control messages are in `metadata.sqlite`.
  - There is no installed base, so the creation-time schema change is a forced upgrade.
  - Path diagnostics are part of US-05.
  - MIME `checkgroups` bodies are left to the US-08 triage (C10).
  - US-08 may add stories through a whole-set revision.
  - `LIST COUNTS` and `LIST MOTD` are built, with an operator interface for the message (US-10). Handling moderated groups by mail is a later epic.
- The RFC check corrected the first draft in four places. The mandatory-command list is in RFC 3977 section 3.4 and Appendix B, not 3.2. An empty `HDR` range is `423`, not `420`. `LIST HEADERS` with `:` must not list header names. And RFC 5536 does not ask relays to accept obsolete forms in general (the review's C8 said it did).
- RFC 4644 section 2.5.2 requires a temporary `TAKETHIS` failure to be answered `400` with the connection closed. gonn already does this (`internal/nntp/pipeline.go`).
- The setup ([`inn-setup.md`](inn-setup.md)) is done and smoke-checked. INN's spool is on `/var/spool/news`, which you confirmed is available for this. A backup of the configuration from before the setup is in `~/inn/backup/2026-12-14/` on the server.
- INN's article log `log/news` was not updated during the smoke check. The harness uses `grephistory` and the NNTP replies instead. Worth a look if INN's refusal reasons are wanted (US-08).
- Decisions of 2026-12-15, by the operator, on the T-14 triage ([report](reports/T-14.md)): US-11, US-12, US-13 and US-15 are added. The draft US-14 (transit refuses unapproved articles to moderated groups, C30) is deferred to the "Moderated groups and mail" epic in `developer/improvement-plan.md`; its ID is retired here. `XOVER` follows RFC 2980 with `420` (C24). The `newgroup` check against INN (C36) is not added.
- Two gonn test daemons from a test run about three hours earlier were still running on the Mac with parent PID 1 (`/tmp/gonn-control-*`). Some daemon test leaks its child when it fails or is interrupted. This belongs to test hygiene, not to this epic.
