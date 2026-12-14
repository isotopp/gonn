# Protocol conformance review

Review date: 2026-12-13, at commit `524d0e6`. Scope comes from the "Protocol conformance"
section of
[the improvement plan](../improvement-plan.md#protocol-conformance):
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
   describes how that INN and a local gonn are connected. Its results
   will be added here as findings C20 onwards once the setup is in place.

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

### C2. `HELP` is not implemented (deviation)

`HELP` gets `500` on both services. RFC 3977 section 7.2 says every
server implements it. Fix: a `100` reply with the command list for the
service and session state. RFC 3977 section 3.4 and Appendix B make
`CAPABILITIES`, `HEAD`, `HELP`, `QUIT` and `STAT` mandatory (checked
2026-12-14), so the transit service's `500` for `HEAD` and `STAT`
(`session.go:268-286`) is also a deviation.

### C3. A full server closes the connection without a greeting (deviation)

When `GONN_MAX_SESSIONS` is reached, `accept` closes the connection
silently (`internal/nntp/service.go:241-243`). RFC 3977 section 5.1 has
the server send `400` when it is temporarily unavailable. INN sends
`400`. Fix: write `400 Too many connections` with a short write
deadline, then close.

### C4. The Path loop check compares peer names, not Path identities (deviation)

`Enqueue` skips a peer whose configured *name* appears in `Path`
(`internal/outbound/queue.go:101-122`). When a peer's Path identity
differs from the name the operator gave it, gonn offers the peer its
own articles back. They are refused, so no harm is done, but it costs a
round trip per article and doesn't match RFC 5537 section 3.3. INN keys
this on the newsfeeds site name plus `/exclude` aliases. Fix: an
optional `path-identities` list per peer, defaulting to the peer name.
Until then, the setup names gonn's INN peer after INN's `pathhost`.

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

### C6. Encryption is required before anything else (difference)

Every command apart from `CAPABILITIES`, `QUIT` and `STARTTLS` gets
`483` on a plain connection (`session.go:162-164`), on both services.
RFC 4642 and RFC 8143 allow this, but INN accepts plain feeds, so
stock `innfeed` needs a TLS tunnel to reach gonn. Document it as a
deliberate difference in `docs/reference/nntp-responses.md`, with the
tunnel recipe.

### C7. Greeting and `MODE READER` details (check)

- Transit greets with `201` (`session.go:64`); INN's `innd` greets
  peers with `200`. Both are allowed. Check that `innfeed` doesn't care.
- `MODE READER` on the reader service answers `200` or `201` depending
  on the account's posting rights (`reader.go:28-35`). RFC 3977 section
  5.3 allows that. The `200` versus `201` choice should match the
  `POST` capability shown after the same login. Check this against INN.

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

### C9. Streaming details (check)

- `CHECK` and `TAKETHIS` are accepted without `MODE STREAM` once
  `STREAMING` is advertised. RFC 4644 section 2.2 allows that.
- A `TAKETHIS` whose article's Message-ID differs from the command gets
  `439` (`internal/admission/admission.go:181-183`). Check that INN
  does the same.
- A malformed `TAKETHIS` command closes the session (`session.go:114-124`),
  since the article that follows can't be skipped. That is correct. Make
  sure the handbook says so.

### C10. `checkgroups` serial numbers (check)

Found in the RFC check of 2026-12-14. RFC 5537 section 5.2.3 sets no
upper limit on a `<chksernr>`, and suggests comparing serials as
zero-padded strings. gonn parses them as 64-bit integers with a digit
limit (`internal/checkgroups/checkgroups.go:146`). The section also says
a server SHOULD decline a later `checkgroups` for the same scope with a
smaller serial or with none. gonn lets a later `Date` replace an entry
when either has no serial. It also does not decode an
`application/news-checkgroups` body (section 4.3). Triage in US-08.

### C11. No Path diagnostics when relaying (deviation)

Found in the RFC check of 2026-12-14. RFC 5537 section 3.2.1 says a
relaying agent SHOULD prepend a diagnostic before its identity: `!`
(giving `!!`) when the leftmost identity matches the expected identity
of the source, otherwise `.MISMATCH.` followed by the expected identity.
gonn prepends only `identity!` on transit (`internal/outbound/article.go`).
Section 3.6 also excludes identities after `.POSTED` from the loop
check, which `Enqueue` still counts (`internal/outbound/queue.go:157`).
Both need the per-peer Path identities of C4.

### C12. Relayed articles are served without gonn's Path identity (deviation)

Found while planning T-10, 2026-12-14. gonn adds its identity to `Path`
only when it sends an article out (`internal/outbound/article.go`). An
article it accepts from a peer is stored, and served by the reader,
with the `Path` it arrived with. On the test setup, gonn's reader
served `Path: server.home.koehntopp.de!.POSTED.kk-monitor.home.koehntopp.de!not-for-mail`
for an article relayed by INN, without `gonn-conformance.test`. RFC 5537
section 3.2.1 says every relaying or serving agent that accepts an
article MUST update `Path`. T-10 addresses this.

### C13. Moderated groups: reader posts are refused, including approved ones (difference)

Recorded 2026-12-14. gonn refuses any reader post to a moderated group
(`internal/admission/post.go:75`). RFC 5537 section 3.5 step 7 requires
an injecting agent to forward a post without `Approved` to the
moderator, or to reject it if forwarding is not possible. So refusing
conforms. But gonn also refuses posts that carry `Approved`, which step
7 does not cover, so moderators cannot post through gonn. Forwarding by
mail, approved posts and `LIST MODERATORS` are a later epic in the
improvement plan. This epic documents the current behaviour (US-09).

### Group descriptions (handed over from the security-review epic, 2026-12-14)

gonn keeps no group descriptions: `LIST NEWSGROUPS` answers with an empty list (`internal/nntp/reader.go:171`). This epic owns the whole path: descriptions from `newgroup` and `checkgroups` bodies, storing them, and serving `LIST NEWSGROUPS`. The security-review epic's `checkgroups` handling reads only the group names and the ` (Moderated)` suffix.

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
