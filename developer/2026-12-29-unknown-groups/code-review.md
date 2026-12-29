# Code review

The whole epic against `main`, reviewed on 2026-12-29 on two axes: the repository's standards, and the approved [stories](user-stories.md) with an eye on what strangers can do. [review-fixes.md](reports/review-fixes.md) has the details and the evidence. No JSON interface changed.

No way was found by which a reader, the web, a search, a peer or a feed sees `junk`, but for an account whose pattern names it.

## Fixed

| # | Axis | Finding | Resolution |
|---|---|---|---|
| F1 | Spec | A stranger's `newgroup` could name a group of 100 KB, and 10,000 of them could fill `metadata.sqlite`. | Names have at most 497 bytes, senders are cut to 512, and the scope and serial of a `checkgroups` count towards its limit. |
| F2 | Spec | 1,500 small articles could fill the table with proposals, and no new group was counted for 90 days. | At most 9,000 of the 10,000 places hold proposals. The one with the fewest articles goes first. |
| F3 | Both | A pattern added to the junk list by hand, or a crash at the wrong moment, left a `newgroup` on the review list. | The start and `reload` dismiss it too. |
| F4 | Spec | The exclusions for a peer could ask for a group. | A carried group is named only if an exclusion covers it. |
| F5 | Spec | One key in the review put a whole hierarchy such as `alt.*` on the junk list. | gonn asks first if that is not the default. |
| F6 | Standards | `gonn stats` and `/metrics` waited for the groups lock, to count the proposals. | They count from a copy. |
| F7 | Standards | With a full review list, each invented `newgroup` began a write. | gonn reads first. |
| F8 | Both | Creating groups computed all proposals under the lock that every article takes. | It computes before, and looks again only at the chosen groups under the lock. |
| F9 | Standards | Comments on locks and on the junk list did not fit the code. Two ways to ask on a terminal, four ways to limit a warning. Tests that depended on the clock or took any error. | Corrected. |

## Kept

| # | Axis | Finding | Reason |
|---|---|---|---|
| K1 | Spec | A cancel for an article in `junk` is rejected once its groups are on the junk list. | US-04 says that such articles are rejected. The article goes when the buffer wraps. |
| K2 | Standards | The junk list matches patterns with code of its own. | It must be fast with 10,000 patterns, and a test compares it with the other one. |

## Known limits

- Writing `groups.yaml` still holds the groups lock: about 0.5 s with 50,000 groups. So does `gonn group add`, and did before.
- `gonn stats` and `/metrics` wait for a `reload` that runs, as before.
- The exclusions for peers were compared with a model of INN's rules, not with a real INN.

## Load

`tests/load-compare.sh` on 2026-12-29, three runs of each by turns on a machine about 90 % idle: `0c5b6d39` (main), `86784a8f` (legacy feeds) and `e594608f` (unknown groups with legacy feeds). Medians:

| | main | legacy feeds | and unknown groups |
|---|---|---|---|
| Ingest, 2 KB, articles/s | 85,857 | 86,001 | 85,133 |
| The same with 10 million entries of history | 81,565 | 82,501 | 81,354 |
| Relayed, articles/s | 40,850 | 40,763 | 40,100 |
| Accepted while relaying | 59,579 | 58,643 | 58,713 |
| CPU time while relaying | 14.5 s | 14.5 s | 14.6 s |
| Ingest, 64 KB, articles/s | 8,438 | 8,255 | 8,364 |

All within 2 %, which is what single runs differ by.
