# Protocol conformance review

Review date: 2026-12-13, at commit `524d0e6`. Scope comes from the "Protocol conformance"
section of
the improvement plan (`developer/improvement-plan.md`, last at `ba87992`):
RFC 3977 (NNTP), RFC 4644 (streaming), RFC 4643 (AUTHINFO), RFC 5536
(article format) and RFC 5537 (netnews architecture), with INN as the
reference peer.

This is the planning input for the epic. The operator picks which
findings to act on, and those become `user-stories.md`. Each finding is
either a **deviation** to fix or a **difference** to document.

The review has two parts:

1. **Static findings**, below, from reading the code.
2. **Comparison against the operator's test INN** (INN 2.8.0, 20261127
   prerelease, at `192.168.1.10:1119`). [`inn-setup.md`](inn-setup.md)
   describes how that INN and a local gonn are connected. The T-14 run
   of 2026-12-14 added findings C20 to C37, under "Comparison findings".

## Static findings

### C1. `READER` is advertised, but four of its commands are missing (deviation)

The reader service advertises `READER` (`internal/nntp/session.go:245`).
`DATE`, `NEXT`, `LAST` and `NEWGROUPS` reach the command switch
(`internal/nntp/reader.go:38-39`) and then fall through to
`500 Command unavailable` (`:69-70`). RFC 3977 section 3.3.2 ties these
commands to the `READER` capability, so a client that trusts the
capability list breaks. Fix: implement all four. `DATE` and
`NEXT`/`LAST` are small. `NEWGROUPS` needs group creation times, which
`groups.yaml` may not record yet.

**Fixed** by T-04 (`DATE`, `NEXT`, `LAST`) and T-06 (`NEWGROUPS`, `LIST ACTIVE.TIMES`), using T-05's creation times. In the T-14 run all four agree with INN after normalisation (report rows `reader 004`, `reader 023` to `026`, the `NEXT` and `LAST` rows, and the `NEWGROUPS` and `LIST ACTIVE.TIMES` checks). The one remaining difference in those rows is the status of moderated groups, C22.

### C2. `HELP` is not implemented (deviation)

`HELP` gets `500` on both services. RFC 3977 section 7.2 says every
server implements it. Fix: a `100` reply with the command list for the
service and session state. RFC 3977 section 3.4 and Appendix B make
`CAPABILITIES`, `HEAD`, `HELP`, `QUIT` and `STAT` mandatory (checked
2026-12-14), so the transit service's `500` for `HEAD` and `STAT`
(`session.go:268-286`) is also a deviation.

**Fixed** by T-07. `HELP` answers `100` on both services (rows `reader 003` and `transit: HELP`), and transit answers `HEAD` and `STAT` by Message-ID, and `412` for the other forms, as INN's `innd` does (the `transit:` rows, added in T-14).

### C3. A full server closes the connection without a greeting (deviation)

When `GONN_MAX_SESSIONS` is reached, `accept` closes the connection
silently (`internal/nntp/service.go:241-243`). RFC 3977 section 5.1 has
the server send `400` when it is temporarily unavailable. INN sends
`400`. Fix: write `400 Too many connections` with a short write
deadline, then close.

**Fixed** by T-08, with daemon tests. The harness does not check it against INN; see C36.

### C4. The Path loop check compares peer names, not Path identities (deviation)

`Enqueue` skips a peer whose configured *name* appears in `Path`
(`internal/outbound/queue.go:101-122`). When a peer's Path identity
differs from the name the operator gave it, gonn offers the peer its
own articles back. They are refused, so no harm is done, but it costs a
round trip per article and doesn't match RFC 5537 section 3.3. INN keys
this on the newsfeeds site name plus `/exclude` aliases. Fix: an
optional `path-identities` list per peer, defaulting to the peer name.
Until then, the setup names gonn's INN peer after INN's `pathhost`.

**Fixed** by T-09 (`--path-identity`). In the T-14 runs gonn's outbound counters for INN show only the refusals of the two corpus cases INN rejects (C20, C30), so gonn offered INN none of its own articles back.

### C5. Optional reader extensions that INN has and gonn does not (difference or deviation)

INN advertises `HDR`, `NEWNEWS`, `XPAT`, `COMPRESS DEFLATE`, `STARTTLS`
and `LIST ACTIVE ACTIVE.TIMES COUNTS DISTRIB.PATS DISTRIBUTIONS HEADERS
MODERATORS MOTD NEWSGROUPS OVERVIEW.FMT SUBSCRIPTIONS` (probed
2026-12-13). Gonn advertises `OVER` and `LIST ACTIVE NEWSGROUPS
OVERVIEW.FMT`. `HDR` and `NEWNEWS` appear in gonn's switch at
`reader.go:38-39` but answer `500`. Decide per extension:

- `HDR` and `XHDR` (with `LIST HEADERS`): tin and slrn use them. Propose
  implementing them from the overview data.
- `LIST ACTIVE.TIMES`: needed for `NEWGROUPS` (C1) anyway.
- `LIST COUNTS`, `DISTRIBUTIONS`, `MODERATORS`, `MOTD` and
  `SUBSCRIPTIONS` are RFC 6048 extensions, `LIST DISTRIB.PATS` is RFC
  3977 section 7.6.5, `COMPRESS` is RFC 8054 and `XPAT` is RFC 2980
  section 2.9.
- `NEWNEWS`: often disabled on INN (`allownewnews`). Propose
  documenting it as not provided.
- `XPAT`, `COMPRESS`, `LIST COUNTS`, `DISTRIB.PATS`, `MODERATORS`,
  `MOTD`, `SUBSCRIPTIONS`: propose documenting them as not provided.

**Partly fixed.** `HDR`, `XHDR` and `LIST HEADERS` by T-11, `LIST ACTIVE.TIMES` by T-06, `LIST COUNTS` by T-16 and `LIST MOTD` by T-17. The rest is out of scope and documented in T-15 (C28, C29).

### C6. Encryption is required before anything else (difference)

Every command apart from `CAPABILITIES`, `QUIT` and `STARTTLS` gets
`483` on a plain connection (`session.go:162-164`), on both services.
RFC 4642 and RFC 8143 allow this, but INN accepts plain feeds, so
stock `innfeed` needs a TLS tunnel to reach gonn. Document it as a
deliberate difference in `docs/reference/nntp-responses.md`, with the
tunnel recipe.

Unchanged, as the story set decided. Documented in T-15.

### C7. Greeting and `MODE READER` details (check)

- Transit greets with `201` (`session.go:64`); INN's `innd` greets
  peers with `200`. Both are allowed. Check that `innfeed` doesn't care.
- `MODE READER` on the reader service answers `200` or `201` depending
  on the account's posting rights (`reader.go:28-35`). RFC 3977 section
  5.3 allows that. The `200` versus `201` choice should match the
  `POST` capability shown after the same login. Check this against INN.

**Checked** in T-14: C23.

### C8. Article format: what INN accepts that gonn refuses, and the reverse (check)

`article.Parse` (`internal/article/article.go:29-87`) requires exactly
one each of `Date`, `From`, `Message-ID`, `Newsgroups`, `Path` and
`Subject`, and parses `Date` strictly. Correction of 2026-12-14, from
the RFC text: RFC 5536 sections 2.1 and 3.1.1 and Appendix B let a
parser reject obsolete syntax, except that the `GMT` zone and the
unquoted `obs-phrase` must be accepted. gonn accepts both (checked with
`article.Parse`). INN may accept more, such as two-digit years. That is
a difference to measure with the corpus and document, not a deviation.
See "Comparison plan" below.

**Checked** in T-14. Of the 34 corpus cases, the only article INN accepts and gonn refuses is a `Path` whose tail entry has dots (C32). The other way, gonn accepts two that INN refuses: a date 48 hours ahead (C20) and an unapproved article in a moderated group (C30).

### C9. Streaming details (check)

- `CHECK` and `TAKETHIS` are accepted without `MODE STREAM` once
  `STREAMING` is advertised. RFC 4644 section 2.2 allows that.
- A `TAKETHIS` whose article's Message-ID differs from the command gets
  `439` (`internal/admission/admission.go:181-183`). Check that INN
  does the same.
- A malformed `TAKETHIS` command closes the session (`session.go:114-124`),
  since the article that follows can't be skipped. That is correct. Make
  sure the handbook says so.

**Checked** in T-14: C33 for the mismatched Message-ID, and C21 for `CHECK` and `TAKETHIS` of a Message-ID without `@`. The malformed `TAKETHIS` is documented in T-15.

### C10. `checkgroups` serial numbers (check)

Found in the RFC check of 2026-12-14. RFC 5537 section 5.2.3 sets no
upper limit on a `<chksernr>`, and suggests comparing serials as
zero-padded strings. gonn parses them as 64-bit integers with a digit
limit (`internal/checkgroups/checkgroups.go:146`). The section also says
a server SHOULD decline a later `checkgroups` for the same scope with a
smaller serial or with none. gonn lets a later `Date` replace an entry
when either has no serial. It also does not decode an
`application/news-checkgroups` body (section 4.3). Triage in US-08.

**Fixed** by T-13: serials of any length compared as numbers, a later `checkgroups` without a serial no longer replaces one with a serial, and `application/news-checkgroups` bodies are decoded. What is left, remembering the serial of a `checkgroups` already applied, is C35.

### C11. No Path diagnostics when relaying (deviation)

Found in the RFC check of 2026-12-14. RFC 5537 section 3.2.1 says a
relaying agent SHOULD prepend a diagnostic before its identity: `!`
(giving `!!`) when the leftmost identity matches the expected identity
of the source, otherwise `.MISMATCH.` followed by the expected identity.
gonn prepends only `identity!` on transit (`internal/outbound/article.go`).
Section 3.6 also excludes identities after `.POSTED` from the loop
check, which `Enqueue` still counts (`internal/outbound/queue.go:157`).
Both need the per-peer Path identities of C4.

**Fixed** by T-09 and T-10. In the T-14 run an article from INN is served at gonn with `gonn-conformance.test!!server.home.koehntopp.de!` in front (row `path: an article from INN …`).

### C12. Relayed articles are served without gonn's Path identity (deviation)

Found while planning T-10, 2026-12-14. gonn adds its identity to `Path`
only when it sends an article out (`internal/outbound/article.go`). An
article it accepts from a peer is stored, and served by the reader,
with the `Path` it arrived with. On the test setup, gonn's reader
served `Path: server.home.koehntopp.de!.POSTED.kk-monitor.home.koehntopp.de!not-for-mail`
for an article relayed by INN, without `gonn-conformance.test`. RFC 5537
section 3.2.1 says every relaying or serving agent that accepts an
article MUST update `Path`. T-10 addresses this.

**Fixed** by T-10 (ADR 0001): gonn updates `Path` on acceptance and stores the article that way.

### C13. Moderated groups: reader posts are refused, including approved ones (difference)

Recorded 2026-12-14. gonn refuses any reader post to a moderated group
(`internal/admission/post.go:75`). RFC 5537 section 3.5 step 7 requires
an injecting agent to forward a post without `Approved` to the
moderator, or to reject it if forwarding is not possible. So refusing
conforms. But gonn also refuses posts that carry `Approved`, which step
7 does not cover, so moderators cannot post through gonn. Forwarding by
mail, approved posts and `LIST MODERATORS` are a later epic in the
improvement plan. This epic documents the current behaviour (US-09).

Unchanged, as the story set decided; T-15 documents it. The T-14 run shows it as row `reader 121` (INN `240`, gonn `441`).

### Group descriptions (handed over from the security-review epic, 2026-12-14)

gonn keeps no group descriptions: `LIST NEWSGROUPS` answers with an empty list (`internal/nntp/reader.go:171`). This epic owns the whole path: descriptions from `newgroup` and `checkgroups` bodies, storing them, and serving `LIST NEWSGROUPS`. The security-review epic's `checkgroups` handling reads only the group names and the ` (Moderated)` suffix.

**Fixed** by T-12 and T-13. With the conformance gonn given INN's descriptions by `group describe`, `LIST NEWSGROUPS` agrees with INN apart from INN's test data (C37).

## Comparison findings

From the T-14 runs of 2026-12-14 at the epic's head (`9381fb9`, harness `2e8a8ba`): runs `0ba7ea60c4` and `9bd14b9879`, the second committed as [`reports/T-14-run.md`](reports/T-14-run.md). Both runs gave 235 passed, 0 failed, 191 same and 28 differ, with the same 28 differences. The report rows named below are in that file. [`reports/T-14.md`](reports/T-14.md) maps every difference to a finding.

### C20. Transit accepts an article dated more than 24 hours ahead (deviation)

RFC 5537 section 3.6 step 2: a relaying agent MUST reject an article whose `Injection-Date`, else `Date`, is more than 24 hours in the future. gonn takes such an article by `TAKETHIS` (`239`) and relays it; INN refuses it (row `gonn → INN: date-future-48h`, history `/dev/null`). Reader posts are checked (`internal/article/injection.go:102`), but transit admission checks only the posting cutoff in the past (`validateArticle`, `internal/admission/admission.go:306`). Proposed story US-11.

### C21. `CHECK`, `TAKETHIS` and `IHAVE` answer `501` to a Message-ID without `@` (deviation)

`<x.y>` is a valid NNTP message-id (RFC 3977 section 9.8: `"<" 1*248A-NOTGT ">"`), but not a valid article Message-ID (RFC 5536 section 3.1.3: `id-left "@" id-right`). gonn checks the command's argument with the RFC 5536 rule and answers `501 Expected a Message-ID` (`internal/nntp/pipeline.go:131`, `:158`; `internal/nntp/ihave.go:17`). RFC 4644 sections 2.4 and 2.5.2 say the server MUST answer `CHECK` with `238`, `431` or `438`, and `TAKETHIS` with `239` or `439` (or `400` and close). INN answers `438` and `439`. Rows `TAKETHIS replies to the corpus are 239 or 439` and `transit: CHECK of a Message-ID without @`. `IHAVE` follows the same code (RFC 3977 section 6.3.2 gives `435` for an unwanted article); it was not run against INN, since `nnrpd` refuses `IHAVE` and `innd`'s answer would have meant sending it an article. gonn reads and discards the article after the `TAKETHIS`, so the session goes on. Proposed story US-12.

### C22. Moderated groups have status `n` where INN shows `m` (difference)

`LIST`, `LIST ACTIVE`, `LIST COUNTS` and `NEWGROUPS` show `local.moderated` as `n` at gonn and `m` at INN (rows `reader 005`, `006`, `015`, `023`, `024`). RFC 3977 section 7.6.3 defines `m` as "postings will be forwarded to the newsgroup moderator", and says a server MUST NOT use the values with any other meaning. gonn refuses reader posts to moderated groups and forwards nothing (C13), so `n` is the conforming value today. A client cannot tell a moderated group from a closed one, though. Document in T-15, and use `m` once the later moderation epic forwards posts.

### C23. Greetings and `MODE READER` (difference; C7)

gonn's reader greets with `201` and INN's `nnrpd` with `200`; before a login gonn answers `MODE READER` with `201` and INN with `200` (rows `reader: greeting`, `auth: MODE READER before login`). After a login both answer `200` (row `reader 002`). gonn's transit greets `201`, `innd` `200`. RFC 3977 section 5.1.2 allows `201` when the client may not post yet, and its note says clients should rely on `CAPABILITIES` instead; section 5.3.2 asks a server that is not mode-switching for the same meaning as the greeting, which gonn gives before a login. RFC 4643 section 2.2 forbids `MODE READER` after a login. `innfeed` does not mind the `201`: every corpus article INN accepts reaches gonn and is stored there, except the one gonn refuses on its own grounds (C32). Document in T-15.

### C24. `XOVER` of a range with no articles: `423` (difference)

gonn answers `423`, the code of `OVER` (RFC 3977 section 8.3.1); INN answers `224` with no lines; RFC 2980 section 2.8 gives `420` (row `reader 089`). RFC 2980 is informational and states no requirement. gonn's own `XHDR` gives `420` here (C25), so the two legacy commands disagree. Document in T-15; changing `XOVER` to `420` would be a one-line change if the operator wants the two to agree.

**Changed** by T-21: `XOVER` answers `420`, as `XHDR` does, and `OVER` keeps `423`. INN's `224` with no lines remains a difference.

### C25. `XHDR` of a range with no articles: `420` (difference)

gonn answers `420`, as RFC 2980 section 2.6 and US-06 say; INN answers `221` with an empty block (row `reader 105`). RFC 2980 notes that both kinds of reply exist. Document in T-15.

### C26. `LIST HEADERS` lists `:bytes` and `:lines` for every argument (difference)

gonn lists `:`, `:bytes` and `:lines` for each form; INN lists only `:` without an argument and with `MSGID`, since its `HDR :lines <id>` answers `503` (rows `reader 012`, `013`; `014` is the same). RFC 3977 section 8.6.2 requires exactly this split for a server whose forms differ, and the same list for one whose forms do not, so both conform. Document in T-15.

### C27. `LIST OVERVIEW.FMT` without `Xref:full` (difference)

INN lists an eighth field, `Xref:full`; gonn lists the seven RFC 3977 section 8.4.2 requires (row `reader 011`). Extra fields are allowed. gonn drops `Xref` from transit articles and builds none, so it has no `Xref` to offer. Document in T-15.

### C28. `LIST` keywords gonn does not keep: `501` (difference; US-08's `501` and `503` check)

`LIST DISTRIB.PATS`, `DISTRIBUTIONS`, `MODERATORS` and `SUBSCRIPTIONS` answer `501` at gonn and `215` at INN (rows `reader 016` to `019`). gonn neither advertises nor recognises them, and RFC 3977 section 7.6.1 gives `501` for a keyword that is not recognised. Where gonn recognises the keyword but has no data, it answers `503`: `LIST MOTD` without a message (row `reader 020`, the same at INN). An unknown keyword and an extra argument give `501` at both (rows `021`, `022`). So gonn conforms to section 7.6.1. Document the keywords as not provided in T-15.

### C29. Extensions INN has in `CAPABILITIES` and `HELP` (difference)

INN advertises `COMPRESS DEFLATE` and `XPAT` and four more `LIST` keywords (rows `reader 001`, `115`), and its `HELP` also names `IHAVE`, `NEWNEWS` and `XGTITLE` (row `reader 003`). All but two are out of scope in the story set. Not in that list yet: `XGTITLE` (RFC 2980 section 2.4), and `IHAVE` on the reader service, which RFC 3977 section 3.4.1 lets a server leave to its transit service. Document all of them as not provided in T-15.

### C30. Transit accepts an unapproved article to a moderated group (difference)

gonn accepts a `TAKETHIS` article to `local.moderated` without `Approved` and relays it; INN refuses it (row `gonn → INN: moderated-unapproved`). RFC 5537 section 3.6 step 6 says a relaying agent MAY reject such an article, and "strongly encouraged". gonn knows which groups are moderated (`groups.yaml`), so it could. Its readers then see unapproved articles in a moderated group. Document in T-15; optional story US-14 if the operator wants the refusal.

**Corrected 2026-12-15: this is a deviation.** Section 3.6 is for relaying agents. gonn also serves readers, and section 3.7 step 5 says a serving agent MUST reject an article without `Approved` posted to a group listed as moderated. Planned as US-01 of the moderated-groups epic (`developer/2026-12-15-moderated-groups/`).

### C31. gonn refuses an article whose `Path` already names it; INN accepts one naming INN (difference)

gonn answers `439` (row `gonn → INN: path-own-identity`), as T-10 and ADR 0001 decided. INN accepts an article whose `Path` already holds `server.home.koehntopp.de` and relays it. RFC 5537 section 3.6 asks only not to relay to a site already in `Path`; refusing such an article is a local policy both may choose. T-10 documented the refusal in `nntp-responses.md`; T-15 adds it to the peers chapter.

### C32. gonn refuses a `Path` tail entry with dots; INN accepts it (difference; C8)

RFC 5536 section 3.1.5 makes the tail entry a `path-nodot`, and RFC 5537 section 3.6 step 4 lets a relaying agent reject header fields without valid contents. gonn refuses; INN accepts and relays the article, which gonn then refuses too (row `INN → gonn: path-tail-with-dots`). This is the only INN leniency the corpus found. Historically the tail named the sender, so an old injector may still put a dotted user or host name there, and gonn would drop such articles from an INN feed without a trace (it keeps no history of rejected articles). Document in T-15.

### C33. `TAKETHIS` whose article has another Message-ID (difference; C9)

gonn answers `439` and stores neither ID; INN answers `239` for the offered ID and files the article under the ID inside it (row `streaming: TAKETHIS whose article has another Message-ID`). RFC 4644 section 2.5 sets no rule for this, and section 2.5.2 lets a server reject an article after examining it. gonn's answer keeps the history consistent with the offer. Document in T-15.

### C34. INN adds no Path diagnostic to gonn's articles (difference, at INN)

An article gonn relays reaches INN as `server.home.koehntopp.de!gonn-conformance.test!…`, without `!!` (row `path: an article from gonn reaches INN …`, a pass row with the `Path` in its detail). RFC 5537 section 3.2.1 step 3 says a relaying agent SHOULD add one, so this is INN 2.8's, not gonn's. gonn gives `!!` the other way (C11). Worth one sentence in the peers chapter (T-15), so an operator does not read the missing `!!` as a problem in gonn.

### C35. A checkgroups serial is forgotten once applied or ignored (deviation)

From T-13's report; the harness does not send `checkgroups`. RFC 5537 section 5.2.3 says a server SHOULD remember the serial of the last `checkgroups` it honoured for a scope, and decline a later one with a smaller serial or none. gonn compares serials only among pending entries; after `group control approve` or `ignore` the serial is gone, so a replayed older `checkgroups` is listed again. The operator still reviews every one before anything changes, which limits the harm. Proposed story US-13.

### C36. Checks the harness cannot make on the shared INN (gap)

- **`400` when full (T-08, C3).** It needs both servers at their session limit. Filling the shared INN would disturb it, and lowering gonn's `max-sessions` needs a restart of the conformance gonn. Covered by T-08's daemon tests only.
- **`LIST NEWSGROUPS` after the same `newgroup` (T-13).** INN would have to honour the `newgroup`, which depends on its `control.ctl`, which the harness may not read, and each run would leave a new group in INN's `active`, which changes the server. gonn's side also needs `group control approve` through the control socket, which the harness does not drive. What is missing: a scratch hierarchy INN honours newgroups for (a server change the operator would have to make), and a harness step that runs `gonn group control approve`.
- The other checks earlier tickets left are now in the harness: `HELP`, `HEAD` and `STAT` on transit (T-07), the `Path` after relay (T-10), `LIST MOTD` codes (T-17, in the reader rows), and `UTC` and the creator form for `NEWGROUPS` and `LIST ACTIVE.TIMES` (T-06; INN's creator is a bare address, as gonn's).

### C37. `LIST NEWSGROUPS` differs only in INN's test data (difference, test data)

With the conformance gonn given INN's descriptions (T-14, by `group describe`), `LIST NEWSGROUPS` and `LIST NEWSGROUPS local.one` agree, except for `local.moderated` (row `reader 009`): INN's `newsgroups` file has `Moderated conformance test group (Moderated).`, with a full stop after the flag, and gonn prints `… (Moderated)`. RFC 5537 section 4.2 wants ` (Moderated)` at the end, so the test data is wrong, not either server. `inn-setup.md` could drop the full stop the next time INN's `newsgroups` file is reset.

## Comparison plan

Run once the setup in [`inn-setup.md`](inn-setup.md) is in place. A
harness in this directory (`compare.py`, a planned ticket) does the
following:

1. **Transit, gonn to INN.** Feed a corpus into gonn's transit
   listener. Gonn relays it to INN. Record INN's reply per article
   (`238`/`431`/`438`, `239`/`439`) and its log reason, and compare
   them with gonn's own decision for the same article.
2. **Transit, INN to gonn.** Post the corpus into INN through `nnrpd`.
   `innfeed` relays it to gonn. Compare as above, the other way round.
3. **Article corpus.** Valid articles; RFC 5536 edge cases (folded
   headers, obsolete dates, 8-bit headers, long lines, a missing
   `Path`, duplicate headers, a bad Message-ID, a huge `Newsgroups`
   line); RFC 5537 cases (own identity in `Path`, a `Path` with
   diagnostics `!!` and `!.POSTED`, `Xref` in a transit article);
   control messages and `Supersedes`. Each article gets a run-specific
   Message-ID, so no reset is needed between runs.
4. **Reader output.** With the same articles on both sites, run the
   same reader session against INN's `nnrpd` and gonn's reader:
   `CAPABILITIES`, `MODE READER`, `LIST` variants, `GROUP`, `LISTGROUP`
   with ranges, `OVER` and `XOVER`, `ARTICLE`, `HEAD`, `BODY` and `STAT`
   by number and by Message-ID, `NEXT`, `LAST`, `DATE`, `HELP`, `POST`
   accepted and refused, and every error path (no group selected, bad
   range, unknown Message-ID). Normalise what is expected to differ
   (article numbers, `Xref`, `Path` heads, greeting text, response text
   after the code), and diff the rest. Each difference becomes a finding.
5. **Authentication** (RFC 4643): `AUTHINFO` order errors (`482`),
   wrong password (`481`), already authenticated (`502`), and `480` on
   protected commands. Compare against INN.

Findings from these runs are added here as C20 onwards. Each one is a
deviation to fix or a difference to document.

## Proposed order

1. Setup (`inn-setup.md`) and the harness. Everything else depends on
   them.
2. C1, C2, C3: small, clear deviations, with package tests in
   `internal/nntp` (see test review T5).
3. C4: Path identities per peer.
4. The comparison runs, then triage of what they find.
5. C5: whichever extensions are approved.
6. C6–C9: documentation and checks.
