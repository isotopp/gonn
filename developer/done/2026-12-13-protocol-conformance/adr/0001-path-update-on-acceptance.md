# ADR 0001: Add the site to Path when an article is accepted, and refuse articles that already name it

Status: accepted (2026-12-14)

## Context

gonn added its Path identity only when it sent an article to a peer (`outboundArticleBytes` in `internal/outbound/article.go`). An article accepted from a peer was stored, and served to readers, with the `Path` it arrived with (C12 in the [conformance review](../conformance-review.md)). On the test setup gonn's reader served an article relayed by INN without `gonn-conformance.test` in its `Path`.

RFC 5537 section 3.2.1 says every relaying or serving agent that accepts an article MUST update `Path`, and a relaying agent SHOULD add a Path diagnostic before its identity: `!` (giving `!!`) when the leftmost identity matches the one expected of the source, otherwise `.MISMATCH.` and the expected identity (C11). Section 3.2 lets an agent refuse an article whose `Path` already holds its own identity. gonn did neither: the only loop check was the outbound one, which skips a peer named in `Path` (C4, fixed in T-09).

The operator decided on 2026-12-14: gonn adds itself on acceptance and stores the article that way, refuses before acceptance any article whose `Path` already names it, and does not store the source. The diagnostic is computed at acceptance from the inbound session's peer.

## Explainer: why at acceptance

**What a reader sees should be what a peer sees.** With the identity added on the way out, a reader on gonn and a reader on the next site saw different `Path`s for the same article, and gonn's own reader showed a `Path` that gonn had not signed. Adding it when the article is accepted makes the stored bytes the article as gonn passed it on.

**The diagnostic needs the source, which is known only at acceptance.** The inbound session knows which peer logged in, and so which Path identities that peer is expected to use (`Peer.Identities()`, T-09). Delivery later knows only the Message-ID and the stored bytes. Computing the diagnostic on the way out would mean storing the source with each article.

**A loop is cheapest to break before filing.** An article whose `Path` names gonn has been here, or someone claims so. Refusing it before it is stored costs nothing; accepting it would store an article that names the site twice and send it on around the loop.

## Decision

1. **Refusal before acceptance.** An article transferred by `IHAVE` or `TAKETHIS` whose `Path` holds the site's `path-identity` as a Path identity is refused before it is filed: `437 Article rejected: Path already names this site` and `439`. The comparison ignores case; the tail entry and the identities after a `.POSTED` diagnostic do not count (`Parsed.PathNames`, RFC 5537 section 3.6). The refusal counts as `refused`, is logged at `DEBUG` with the Message-ID, and leaves no history entry, so a corrected copy can be offered again. `CHECK` cannot see `Path` and is answered as before.
2. **Path update on acceptance.** Admission stores an accepted article with `Path: <path-identity>!<diagnostic>!<original Path>` (`article.RelayPath`). The diagnostic is empty, giving `!!`, when the original leftmost Path identity is one of the sending peer's identities, compared without case; otherwise it is `.MISMATCH.` and the peer's first identity. The session reads the peer's identities and the site's identity from the settings it files under. Only the start of the `Path` value changes; its folding and every other byte stay.
3. **Local posts unchanged.** A reader post keeps the `Path` injection gives it, `<path-identity>!.POSTED[.<host>]!...`.
4. **Stored bytes go out unchanged.** The reader serves the stored `Path`. Delivery sends the stored article, dropping only `Xref` as before; the rewrite that added the identity on the way out is removed, and with it the site's path identity from the outbound settings.
5. **No migration.** Articles stored before this change are not rewritten and will go out without gonn's identity until they expire. There is no installed base with articles stored the old way, as for T-05's forced upgrade.

## Alternative considered: store the source, rewrite on output

gonn could have stored the source peer with each article (in history or the overview) and kept the stored bytes as received, adding `<identity>!<diagnostic>!` when serving a reader and when sending to a peer. That keeps the bytes as received, which some operators value for audit, and lets a change of `path-identity` apply to articles already stored.

It was not chosen: it needs a schema change and a lookup on every read and every send, both the reader and outbound must rewrite in the same way, and the article in the spool is not the article gonn passed on. RFC 5537 describes updating `Path` as part of accepting an article, and INN stores it that way.

## Consequences

- Stored articles grow by the identity, the diagnostic and two `!`, about 20 to 40 bytes. `:bytes` in the overview counts the stored size. Tests that compute the record size of stored articles add the prefix (`relayedArticle` in `tests`).
- A change of `path-identity` applies only to articles accepted after it. The handbook already says not to change it.
- A peer whose `--path-identity` is not set to the name it puts in `Path` shows as `.MISMATCH.<peer name>` in every article it sends. That is the RFC's intent: the diagnostic tells later sites the source was not confirmed.
- A peer that offers back an article gonn sent it gets `437` or `439` and drops it; with T-09's outbound check, gonn does not offer it such articles in the first place.
- Nothing else reads `Path` from stored articles: overview, withdrawal (cancels and `Supersedes`) and expiry work from the metadata store and the Message-ID.
