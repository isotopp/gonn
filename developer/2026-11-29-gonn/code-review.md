# Scoped gonn release review

The review compared the release candidate `d944508` with the recorded epic starting point `c5818c3`. The scope covers authenticated transit, reader access, and ordinary posting. Post ownership and generated withdrawal locks remain deferred. Tin and the direct NNRP transcript cover the approved reader gate. Clean Express and Thunderbird remain deferred.

## Standards

The repository has no separate coding standard. This review used the implementation plan and README for documented behavior and treated code-structure findings as judgement calls.

| Finding | Resolution |
|---|---|
| An invalid hand edit to a subscription source could stop startup even when the peer had a complete effective subscription. | `51ab221` restores the last committed effective policy when a source is invalid. Explicit reload still validates the sources. A restart and HTTPS save test covers the recovery path. |
| Reload could persist new effective files before discovering that a replacement listener or certificate was invalid. | `51ab221` prepares the listeners and certificate and stages the peer documents before replacing any peer files. Publication remains atomic per file. Tests cover failed certificate and transit, reader, and management preparation. |
| Retrieval and outbound relay used different rules for recognizing a foreign Xref field. Accepted articles with whitespace before the colon could leave that field on outbound relay. | `2fd4a83` shares raw header classification. The wire regression verifies that outbound relay removes the foreign field and folded continuation while preserving unrelated bytes. *Reversed 2026-12-14 in the security-review epic (T-10B):* RFC 5536 §2.1 makes an article that uses RFC 5322's obsolete syntax non-conformant, and a blank before the colon is that syntax (RFC 5322 §4.5.8). Accepting it let a transit article carry `Path : x` or `Control : x`, which other servers may read as those fields. gonn now refuses any field with a blank before the colon on transit and on posts, so there is no legacy `Xref :` to strip, and outbound relay no longer forwards a stored article that has one. |
| Ordinary reader posting held the daemon-wide mutex while waiting on storage. | `509316c` holds a posting policy lock through filing and uses the daemon mutex only to take its snapshot. A wire test holds a SQLite write lock and verifies that local status stays responsive while the post waits. Existing tests still verify in-flight authorization changes. |

## Spec

| Finding | Resolution |
|---|---|
| An overview request could retrieve headers by Message-ID after the visible filing was removed and the same ID was filed in a hidden group. | `72b44cc` binds the spool token to the numbered filing in one metadata snapshot. A deterministic regression changes the filing while the overview response is in progress. |
| The legacy index backfill and live filing could order the same arrivals differently. | `d1c4ba2` uses the durable order in which the site successfully filed articles for both paths. Receipt timestamps remain available for transfer and withdrawal handling, and existing numbers stay fixed. Tests cover migration with distinct receipt and filing order and delayed replacement promotion. |
| A rejected listener reload could alter which effective subscriptions a restart would pick up. | `51ab221` validates and prepares endpoints before publication. The regression checks the prior ETag, disk snapshot, and routing after a rejected reload. |

The Standards review raised four findings. The most consequential was publication of routing policy during a rejected reload. The Spec review raised three findings. The most consequential was disclosure of headers through a stale overview entry. Both reviews included the reload publication issue.

## Verification

All four correction branches were integrated separately and the offline vendored Go suite passed after each merge. The final code at `b62fa31` also passed the Go race suite, `go vet`, Vitest, and an offline Vite build that reproduced the embedded assets.

The CGO-free Linux arm64 build passed the stock INN and Chromium transit gate, the tin and direct NNRP reader gate, and the tin-to-INN posting gate. The separate 15-second restart smoke acknowledged 2,264 articles at 150 articles/s. The control socket responded 5.1 ms after restart. The restored peer received all 2,264 available backlog articles plus the fresh arrival in newest-first order, with zero acknowledged loss. One transfer was interrupted before acknowledgment.

The review findings are resolved for the approved release scope.
