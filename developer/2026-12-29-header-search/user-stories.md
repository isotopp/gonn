# Header search: user stories

Status: approved by the operator on 2026-12-29.

## Problem statement

Readers cannot search for articles by subject or author. The web newsreader filters only the menu it shows, and newsreaders over NNTP have no `XPAT`, which Thunderbird uses to search on the server.

## Decided with the operator (2026-12-29)

- Search covers subject and author, not the text of articles. A word that is only in a body is not found.
- It matches inside words: `helm` finds `Fahrradhelm`.
- An author is found by name, by address, or by both, so `From` is parsed.
- NNRP gets `XPAT`, which reads the headers of the group directly.
- If brute force is fast enough, there is no index.

## Brute force is fast enough, on a compact file

Reading the articles themselves is fast enough for one group: a menu of 5,000 takes about 30 ms cached and 150 to 200 ms uncached ([numbers](../done/2026-12-16-reader-interface/menu-load.md)). It is not for all groups: millions of articles would be read from the buffers.

A file with only what a search needs closes the gap. A trial on 2026-12-29 on the Mac (M5 Max) read 5 million made-up rows, 136 bytes each and 651 MB in all, from the file cache: 0.21 s with one reader, 0.06 s with four. So search needs no index of words. The file, called the **header file** here, has one row for each article in order of arrival, with subject and author in lower case and without accents.

A date needs no index either: rows are in order of arrival, so a search starts at the newest and stops when it has enough or reaches the oldest day asked for.

## Out of scope

- Full text, and the draft `SEARCH` command for NNTP, which no current client was found to use.
- An index for threads: the menu keeps building its trees from `References`, as today.

## US-01: Search in the web newsreader

As a reader, I want to find articles by subject and author in all my groups.

- A search has words for the subject, words for the author, a group pattern and a range of days, each optional. All given words must match, also inside words, whatever the case and accents.
- Words for the author match the name or the address.
- The newest hits come first, a page at a time. They show group, subject, author and date.
- Only articles in groups the account may see are found, and nothing else shows, not even in a count. Cancelled and expired articles are not found.
- Matching runs on the decoded headers.

Evidence: tests of the JSON call, with hidden groups, encoded headers and cancelled articles; tests of the app. The call is an addition to `/readers/api/v1/`.

## US-02: From a hit to its thread

As a reader, I want to open the whole thread of a hit, also the parts I have read.

- The thread has the articles above the hit and the replies below it, as far as they are here. Each row of the header file names the article's parent, so replies are found by the same scan.

## US-03: XPAT for newsreaders

As a reader with Thunderbird, I want its search on the server to work.

- `XPAT` follows RFC 2980 section 2.9, for the fields of the overview, by range or Message-ID, and is in `HELP`.
- A pattern matches the decoded header or the raw one.
- The work of one command is limited, and other sessions do not suffer from it.

Evidence: tests with the patterns that Thunderbird sends for subject and author, and the one slrn sends for `References`.

## US-04: The operator manages the header file

As an operator, I want to see what search costs, and switch it off or rebuild it.

- `gonn search status` shows whether it is on, its size, rows, the oldest article, how far it lags behind filing, and how many searches ran and how long they took.
- `gonn search enable`, `disable` and `rebuild`. Disabling deletes the file. A rebuild runs beside normal work.
- The metrics have the same numbers, and the handbook an alert for the lag.
- Without the file, a search in the web newsreader covers one group at a time and reads the articles.

## US-05: Filing does not suffer

As an operator, I want search to cost the feed nothing I notice.

- The file is written after filing and may lag. It is data that can be lost: after a crash or damage gonn completes or rebuilds it by itself.
- Its space comes back in pieces as the articles in the buffers are overwritten.
- `make load` and `make relay-load` show no loss against the baseline.

## Definition of done

The criteria hold with the evidence named; `make check` and `make web-test` pass on the merged result; the reader API reference, the handbooks for operators and readers, the CLI and metrics references, `demo.md` and `CHANGELOG.md` are written.

## Notes

- **The first ticket measures** the header file with articles of a realistic feed: bytes per row, the time of a search cached and uncached, and the effect on filing. If a search over the operator's spool takes more than a second, the plan comes back for discussion.
- With one file there are no index types to manage. The commands leave room for more.
- The trial had made-up words and no real headers. Real rows may be longer.
