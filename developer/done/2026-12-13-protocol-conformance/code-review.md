# Final code review

Reviewed on 2026-12-15: `d2911a5..c6bfd80`, without `96a7c57` (from `main`) and T-15, which was still being written. Two reviewers worked apart: one on the code's standards and bugs, one on the approved stories. Neither ran the long test suites.

## Standards

| # | Finding | Resolution |
|---|---|---|
| S1 | A `checkgroups` with a malformed `Content-Type` parameter is neither listed nor logged. Before the epic it was listed. | Fixed in `a70af6c` |
| S2 | `group apply`: `describe <name> #...` clears the description without a word. | Fixed in `3accd9e`: refuse the line |
| S3 | `STAT <x.y>` and other commands that take a Message-ID answer `501` (same as P1). | Fixed in `f31d6ff` |
| S4 | The package comments of `outbound`, `nntp` and `admission`, and a comment in `counters`, no longer match the code. | Fixed in `48d9951` |
| S5 | A failed read of the applied serial is logged as a failed save. | Fixed in `a70af6c` |
| S6 | `(Moderated)` is a constant with a leading blank that three callers trim. | Fixed in `f714bbe` |
| S7 | Duplicated code: the serial order in Go and SQL, the range setup of `OVER` and `HDR`, the group loops of three `LIST` keywords. | Left: each copy is short and tested |
| S8 | A serial is a plain string in four packages, and `admission/control_message.go` has several concerns. | Left: no defect, better done with the next change there |

No races, missing locks, lost errors or unbounded memory were found. Migrations 11 to 14 run in one transaction with the version number.

## Spec

| # | Finding | Resolution |
|---|---|---|
| P1 | `HEAD`, `STAT`, `ARTICLE`, `BODY`, `HDR` and `XHDR` answer `501` to `<x.y>`, where RFC 3977 wants `430` (US-03, US-06). | Fixed in `f31d6ff` |
| P2 | `HDR` and `XHDR` squeeze the blanks at a fold into one and trim the contents (US-06, RFC 3977 section 8.5.2). `OVER` did so before the epic. | Fixed in `d94cb60`, `OVER` included |
| P3 | A `checkgroups` script leaves out descriptions that are not UTF-8 or start with `#` (US-07 says every description). | Accepted: control requests are JSON, and the script names the groups it leaves out |
| P4 | `HELP` after login lists `STARTTLS` and `AUTHINFO`, which then answer `502` (US-03). | Fixed in `6b06e40` |
| P5 | `HDR` reads each article, where US-06 says overview fields come from overview data. | Accepted: gonn stores no overview data, and `OVER` does the same |
| P6 | `LIST NEWSGROUPS` after the same `newgroup` was not compared with INN (US-07). | Accepted by the operator (C36) |
| P7 | No harness row shows that gonn offers INN none of its own articles back (US-05). | Accepted: T-14 read it from gonn's outbound counters, and package tests cover it |
| P8 | `NEXT` and `LAST` can stop at an article whose spool slot was overwritten but not yet expired. From the code, not reproduced. | Accepted: T-04's decision, and `LISTGROUP` does the same |
| P9 | US-13 says `approve` applies a `checkgroups`. | Story text corrected |
| P10 | A refused address is logged once a minute per service, not once in all (US-04). | Accepted: each line names its service |
| P11 | Nothing forgets an applied `checkgroups` serial. If a wrong, high serial is recorded, later messages for the scope are not listed. | Not a deviation: RFC 5537 section 5.2.3 says serials never decrease. Built after the epic, on the operator's decision: `gonn group control forget <scope>` |
| P12 | `MODE READER` on transit answers `500` and the session goes on. RFC 3977 section 5.3.2 wants `502` and a closed connection. Found by T-15. | Fixed in `1de59f6` |

## After the fixes

`make check` and `make test-race` pass. The comparison with INN at `966bdad` gives 235 passed, 0 failed, 194 same, 25 differ ([report](reports/final-run.md)), and thirteen runs in a row agreed. Two faults in the harness itself were fixed first (`966bdad`): two tests offered the same Message-ID at once, and the reader test assumed that INN relays in order.

Load check, since the epic changes transit admission: `966bdad` against `main` at `96a7c57`, three alternating rounds on a quiet machine, articles/s, median and range.

| Test | Epic | `main` | Change |
|---|---|---|---|
| `load CONNS=1` | 22,383 (22,310–22,676) | 22,645 (22,538–22,821) | −1.2 % |
| `load CONNS=4` | 27,757 (27,713–27,851) | 27,857 (27,692–27,940) | −0.4 % |
| `relay-load` | 10,615 (10,606–10,624) | 10,730 (10,696–10,761) | −1.1 % |

The relay ranges do not overlap, so about 1 % there is probably real: the cost of rewriting `Path` on acceptance.
