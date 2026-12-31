# Security advisories: tickets

```mermaid
flowchart TB
  T01["T-01: A size that is too long"]
  T02["T-02: Altered checkgroups wait"]
  T03["T-03: Memory and workers for transfers"]
  T04["T-04: Subscriptions with many patterns"]
  T05["T-05: Large requests of readers"]
  T06["T-06: The spam filter"]
  T07["T-07: Web, metrics and admin views"]
  T08["T-08: Mail and locks"]
  T10["T-10: OpenPGP"]
  T01 --> T07
  T02 --> T10

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T10 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Findings | Prerequisites | Merge commit |
|---|---|---|---|---|
| 🟢 [T-01: A size that is too long](#t-01) | US-03 | F-16.3 | none | `e795a2e5` |
| 🟢 [T-02: Altered checkgroups wait](#t-02) | US-01 | F-01 | none | `e795a2e5` |
| 🟢 [T-03: Memory and workers for transfers](#t-03) | US-02 | F-02.3, F-11 | none | `37ca4c36` |
| 🟢 [T-04: Subscriptions with many patterns](#t-04) | US-02 | F-03 | none | `35930a96` |
| 🟢 [T-05: Large requests of readers](#t-05) | US-02 | F-02.2, F-14.1 | none | `6f30e7f8` |
| 🟢 [T-06: The spam filter](#t-06) | US-04 | F-04, F-13 | none | `f4d6670e` |
| 🟢 [T-07: Web, metrics and admin views](#t-07) | US-03, US-05 | F-14.2, F-15, F-16.1 | [T-01](#t-01) | `ad6b5f98` |
| 🟢 [T-08: Mail and locks](#t-08) | US-05 | F-16.2, F-16.4 | none | `4d0c71e6` |
| 🟢 [T-10: OpenPGP](#t-10) | US-01 | F-09 | [T-02](#t-02) | `bcd9f0d4` |

Status: made on 2026-12-30. **The operator approved T-01 and T-02 on 2026-12-30, for the release of the security epic.** **On 2026-12-31 the operator approved the rest:** T-03 and T-04 for the same release, T-05 to T-10 after it, with the suggested answers to the three [open questions](user-stories.md#open-questions). So T-09 is not done: peers may read headers as before. **All are done on 2026-12-31**, T-01 to T-04 in v0.11.0 and the rest in v0.12.0. T-05 to T-08 and T-10 are on `work/advisories`, which begins at `work/tests` with all other epics.

## Integration

- The code goes to `work/security`, after the last ticket of the [security review](../2026-12-30-security-review/tickets.md) and before its release, if the operator wants one release for both. Starting commit: `e7c5b3e5`. That of `work/advisories` is `46bd9b05`.
- **If the work on the refactoring has begun by then,** `work/refactoring` takes these commits over by a merge. T-02 and T-10 touch `admission` and `pgpcontrol`, T-03 to T-05 `nntp`, T-04 `groups`.
- **Side by side:** T-01, T-02, T-03, T-04, T-06, T-08. **One after the other:** T-03, T-05 and T-09 change `internal/nntp`; T-02 and T-10 change what a verdict on a signature means.
- Every ticket begins with a test that shows the hole and fails.
- A ticket is done when its criteria hold and `make check` passes on the merged result. Load checks before and after T-03, T-04 and T-06.
- The changelog names `go-while` in the section Security. The epic ends with a review by somebody else.

<a id="t-01"></a>

### T-01: A size that is too long

- `ParseCapacity` refuses more than 64 bytes, without quoting the text.
- A result of `big.Rat.SetString` is checked wherever it is used.

Evidence: a daemon test that sends 1,000,001 decimals to the web interface: `422`, and the daemon goes on. Small.

<a id="t-02"></a>

### T-02: Altered checkgroups wait

- For a signed `checkgroups`, there is doubt if `Content-Type` is not signed and the body has parts that no `multipart/mixed` announces, or if `Content-Transfer-Encoding` is not signed and the body gives other names or another moderation when read as quoted-printable.
- It does not matter whether the header is missing or replaced.
- Chapter 15 says what an altered header can do, which is more than a lost description.
- Before the merge, real `checkgroups` of other hierarchies are taken from the archive of the ISC and tried by hand. The operator allowed the download on 2026-12-30. **Done:** of 3,359 signed `checkgroups` from 1993 to 2026, 2,976 take effect, none waits, one lists nothing, and the rest are articles that gonn refuses for other headers.

Evidence: each way to alter such a message; `TestRealSignatures` and `TestRealCheckgroupsTakesEffect` pass unchanged. Small.

<a id="t-03"></a>

### T-03: Memory and workers for transfers

- A session holds at most 1 MiB of articles that are not filed, or one article.
- `IHAVE` takes an ingest worker once the article is read, and gives it back before the reply.

Evidence: 64 sessions with 126 KiB, and with 1 MB at `max-bytes` 1 MiB, need far less memory than before; `make load` no slower with ordinary articles; with one worker, `IHAVE` files one at a time. Small.

**Measured on 2026-12-31,** 64 sessions for 7 seconds, before and after: with 126 KiB a peak of 1,428 and 429 MB; with 1 MB at `max-bytes` 1 MiB 10,559 and 760 to 830 MB. Three runs each in turn: ingest 57,000 to 68,600 and 62,400 to 66,600 articles/s, and no difference when relaying.

<a id="t-04"></a>

### T-04: Subscriptions with many patterns

- `groups.Policy` finds a group by the parts of its name, in a tree. The answers stay the same, and so does `/peers/api/v1/`.

Evidence: a test that compares tree and list on random patterns and names; an article of 125 KiB of `Newsgroups` with 64 KiB of patterns is filed in under 10 ms. Small.

**Measured on 2026-12-31:** 25,000 groups against 64 KiB of patterns take a few milliseconds, and 630 to 760 before. Beside 64 such articles an honest peer waits 0.5 to 0.7 ms.

<a id="t-05"></a>

### T-05: Large requests of readers

- `XPAT` stops reading ahead once 64 KiB of lines wait to be written.
- `LISTGROUP` takes turns above 1,000 articles, as `HDR` and `OVER` do.

Evidence: four accounts with `XPAT` over headers of 128 KB and 1 MB stay below 0.6 GB in all; the feed beside 16 sessions, before and after. Small to medium.

**Measured on 2026-12-31:** four accounts with `XPAT` over 512 long headers reach 338 MB with 128 KB, and 341 MB with 1 MB: 1,058 and 8,112 before. Beside 16 sessions that repeat `LISTGROUP` over 60,000 articles, the feed gets 50,900 to 79,700 articles/s, and 10,900 to 18,900 before.

<a id="t-06"></a>

### T-06: The spam filter

- `body` counts a text whose first 8 KiB have too few letters by those 8 KiB and its length.
- After the limit of work, exact rules and those that still fit are tried.
- `binary` ignores blanks at the end of a line and counts short lines in long runs.
- Rules see the address of a `From` with a long name, and the parameters of a long `Injection-Info`.
- Chapter 19 names what still gets past, with quoted-printable and the limits of 8 and 64 KiB.

Evidence: the trials as tests; `make load RULES=…` no slower; a day of real articles, if the operator can give one. Medium.

**Done, with a choice:** if an `accept` rule takes too much work to be tried and no other one fits, rules with `drop` only report the article. `make load` with 0 and 1,000 rules is as fast as before (three runs each: 67,400 to 71,700 and 67,400 to 68,100 articles/s without rules, 63,800 to 65,300 and 63,300 to 65,200 with them). **Not done:** a day of real articles.

<a id="t-07"></a>

### T-07: Web, metrics and admin views

- The views of an article stop when they have as much as they show.
- `/metrics` looks at the header `Authorization` first. Wrong tokens and a file that cannot be used are logged at most once a minute, with their number. **No lockout.**
- A warning at the start for a token of fewer than 32 characters, by open question 3.
- The JSON interfaces send a content security policy and `Cross-Origin-Resource-Policy`, pages send `Referrer-Policy: same-origin`.

Evidence: tests for each; the apps work in a browser. Small.

**Done.** The views of an article needed no change: the refactoring had fixed them. **Not done:** a look at the three apps in a browser, which refuses the certificate that a site makes for itself. `curl` and the tests see the headers.

<a id="t-08"></a>

### T-08: Mail and locks

- Addresses in mail to moderators are written with their quotation marks.
- Each `Cancel-Lock` and `Cancel-Key` header is read by itself.
- By open question 2: plain mail leaves out the fields that only mail needs, with an amendment of [ADR 0002](../2026-12-19-moderator-mail-headers/adr/0002-plain-submissions-from-the-site.md).

Evidence: the trials as tests. Small.

<a id="t-09"></a>

### T-09: Headers for peers, if wanted

**Not done.** The operator answered open question 1 on 2026-12-31: a peer may read the header, as with INN. It would have been:

- `HEAD` in transit mode answers `430` for an article that is in no group of the peer's subscription. `STAT` stays.
- Chapter 15 and `nntp-responses.md` say so.

Evidence: a peer without an outbound agreement gets no header. Small.

<a id="t-10"></a>

### T-10: OpenPGP

- The ID of a signer is taken from subpacket 33 if there is no 16.
- `refresh` has a result of its own for a key that may be revoked, with what to do. gonn does not switch it off.
- MD5 counts only for keys of version 2 and 3.

Evidence: the trials as tests; all six keys and six messages that come with gonn work as before. Small.

**Done, with an exception:** a revocation counts with any hash, also MD5, since else a genuine one would no longer work.

## Review of T-01 and T-02

By somebody who had not written them, on 2026-12-30. One finding, low: a blank added to the empty line below the header of a part, which the signature does not cover, made a part of the list disappear if `Content-Type` was signed; an ordinary list was lost as a whole. **Fixed** in `7fca0aaa`, with a test for each. After that, 400,000 random messages whose unsigned headers and line ends were changed gave no other list, the slowest hostile body took 45 ms, and the archive of the ISC gave the same result as before.

The reviews of the other tickets are in [`code-review.md`](code-review.md).
