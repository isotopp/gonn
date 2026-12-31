# Review of T-03 and T-04

On 2026-12-31, by somebody who had not written them: `26ce96ba` to `998d86aa` on `work/security`. T-01 and T-02 are in the [`tickets.md`](tickets.md#review-of-t-01-and-t-02).

| Finding | Result |
|---|---|
| Medium: an article above the size limit with a long header did not count towards the 1 MiB of a session, since gonn keeps the header | **Fixed** in `8c505a28`: 4,611 MiB before, 360 after |
| Low: a broken `IHAVE` waited for a worker, and kept its Message-ID so long | **Fixed** in `8c505a28` |
| Low: "at most 1 MiB" was not exact | **Fixed** in the changelog, chapter 14 and the reference |

**Found right:** the tree gives the same answers as the list in 1.5 billion comparisons.

# Review of T-05 to T-08 and T-10

On 2026-12-31, by somebody who had written none of it: `work/tests` to `cd0f0e88` on `work/advisories`. **Nothing high.**

| Finding | Result |
|---|---|
| `NEWNEWS` over more than one page keeps its turn while it writes to a client that does not read. Two accounts could hold up all long ranges, 30 s at a time. Older, from the security epic | **Fixed** in `ea64b8c1` on `work/security` |
| A web search without the header file holds up to 512 long headers: 500 MB with 1 MB each. Older | **Fixed** in `e1478f66`, for menus too |
| `body` misses a flood if each copy has its own boundary, as mail programs make them | **Fixed** in `6e50f664` |
| `binary` took lists of addresses or names of one length for base64 | **Fixed** in `6e50f664`: such lines need a length that base64 has, and a `+` or `/` among them. Lists of words with 20 or 24 letters no longer count |
| A message signed with MD5 by a revoked key was "cannot be checked", and could go to the review list without a word on the revocation | **Fixed** in `153dca97` |
| An `accept` rule left out since the article names thousands of groups does not hold back `drop` rules. Older | **Left**, and said in the reference |

**Found right:** the answers of `XPAT` over 1,500 articles with random lengths; places come back from 30 clients that go away; no key of an existing spam count changed over 6,086 articles, but where `binary` hits now; 405 judgements of keys and messages the same as before; 172,000 odd addresses give no line of their own in mail to moderators; rotation and removal of the metrics token beside 500 reloads.

# Checks on the merged result

- **`work/security` at `ea64b8c1`:** `gofmt`, `go vet`, all packages and the daemon tests pass; the race detector is clean for `nntp`, `nntpwire`, `groups` and `searchlimit`. After it came only a change of one test (`3bdae541`), which passes with `-race`.
- **`work/advisories` at `75f94c40`:** `gofmt`, `go vet`, all packages, the daemon tests and 1,319 web tests pass, but for one test of `nntp`, which opened more connections than one account may have. Fixed in `3bdae541`; at `6db38661`, `nntp` passes as a whole.
- **The race detector over everything** on `work/advisories`: no data race. The first half ran at `75f94c40` with the same failure, `nntp` and the daemon tests again at `6db38661`. The small package `internal/faults` with its tag did not run again.
- **Load,** in turn with `work/tests`: ingest and relaying as fast as before, with and without 1,000 spam rules.

# Not checked

- The apps in a browser, with the new headers.
- A day of real articles for the spam filter.
- Linux and amd64, a real proxy, and the upgrade from the published image.
