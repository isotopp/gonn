# Code review

The whole epic, from `f953472b`, reviewed on 2026-12-29 after `main` was merged in, on two axes: the repository's standards and errors in the code, and the approved [stories](user-stories.md) with an eye on privacy and load. `/readers/api/v1/` only gains two calls and an error code.

## Fixed

| # | Axis | Finding | Resolution |
|---|---|---|---|
| F1 | Spec | Four accounts could block searching for the site. `XPAT` and the web shared four places, and an `XPAT` whose client reads slowly kept one for up to 30 s. | Each has four of its own, and `XPAT` gives its place back while it writes ([R-02](reports/R-02.md)). |
| F2 | Spec | The time of a search told whether hidden articles have a word. | Rows that the account may not see are passed over before the search (R-02). How much is filed in hidden groups can still be estimated; chapter 15 says so. |
| F3 | Spec | An article that the disk did not give was left out of the header file for good, and only the first was logged. | gonn tries for a minute, then counts it and shows the count. A rebuild does not replace a complete file with one that lacks more ([T-03](reports/T-03.md)). |
| F4 | Spec | One such article made a page of hits or a thread fail. | It is left out, as the reference says (R-02). |
| F5 | Spec | Threads whose articles arrived backwards were cut without a word. | gonn looks until nothing is new, or for 10 s, and then says that there may be more (R-02). |
| F6 | Standards | `gonn search rebuild` could not rescue a file with a lasting error such as EIO. | It can (T-03). |
| F7 | Standards | An old segment that could not be deleted kept new articles out of the file. | Housekeeping is logged and tried again; following goes on (T-03). |
| F8 | Standards | A failed removal of the old file after a swap took the new one out of use for a minute, and was not tried again. | The new file stays in use, and the removal is tried again (T-03). |
| F9 | Standards | A file of another version was logged as damaged. | It has a message of its own (T-03). |
| F10 | Spec | A panic in a goroutine of `XPAT` would have ended the daemon. No input was found that causes one. | It ends the command and is logged (R-02). |
| F11 | Standards | Eight fields that depended on each other described the state of the file. F6 to F8 came from that. | One value for the condition of the file, and names of their own for the rest (T-03). |
| F12 | Standards | `searchRow` repeats `newRow` and promises the same row. | A test compares them over awkward headers. They are equal (R-02). |
| F13 | Standards | The glossary knew "segment" only as a file of an outbound queue. | It has both meanings. |
| F14 | Spec | The reference did not say that searches are counted for each pass over the file. | It does. |

The first header file could also stop the feed on a disk that is nearly full. The work on the documentation found that before the review; it is the third part of T-03.

## Kept

| # | Axis | Finding | Reason |
|---|---|---|---|
| K1 | Spec | A search needs a word, although the story calls each field optional. | Groups and days alone are what the menu of a group shows. |
| K2 | Spec | If most rows are for articles that are gone and there is no room for two files, gonn deletes the old file first, without being asked. | Otherwise the space would never come back. It does so only if the new file then fits. |
| K3 | Standards | Conditionals for search and menu in `web/readers/src/logic/app.ts`, and a long `searchOptions`. | Judgement calls. They read well enough where they are. |

## Known limits

- `XPAT` over a range and the menu of a group still fail if the disk does not give one of the articles.
- A thread that arrived backwards needs a pass for each article in a row, so a very long one can keep a web place for 10 s.
- Disk errors were simulated. No test ran on a failing disk or after a real power loss.

`make check` and `make web-test` pass on the merged result, `452837b5`.

## Load against main

`tests/load-compare.sh` on 2026-12-29, three runs of each by turns on a machine at least 90 % idle, `0eae273f` (main) against `7c18b1c4` (this branch with main merged in). Medians:

| Load | main | This branch |
|---|---|---|
| Ingest, empty history, articles/s | 79,865 | 80,415 |
| Ingest, 10 million entries of history | 81,029 | 82,169 |
| Relayed, articles/s | 40,409 | 40,376 |
| Accepted while relaying, articles/s | 57,037 | 54,564 |
| CPU time while relaying | 13.8 s | 14.5 s |
| Articles of 64 KB, articles/s | 8,266 | 8,278 |

Writing the header file costs about 5 % of CPU time and slows nothing down that a site would notice.
