# How fast a search of the header file is

Measured on 2026-12-29 for T-01, on the Apple M5 Max (18 cores, 128 GB, internal SSD) with macOS and Go 1.27.5.

## Result

- **Go.** A search of 5 million cached rows that finds nothing takes 25 ms with four goroutines and 93 ms with one. The slowest kind takes 45 ms and 170 ms. The limit was one second.
- **Not cached,** the same search takes 0.10 s with four goroutines and 0.44 s with one.
- **A row has 133 bytes:** 0.66 GB for 5 million articles, 1.33 GB for 10 million.
- **A search needs a buffer of 256 KiB for each goroutine,** and little else.
- **The file is built with 100,000 rows a second** by one goroutine, and 170,000 by four: 5 million articles in 50 or 30 seconds, on this disk.

## The rows, and why they are like this

A file is a sequence of blocks of 256 KiB, each with about 2,000 rows. The code is in `internal/headerfile/block.go`.

| Part of a block | Holds | Bytes per row |
|---|---|---|
| Header | Magic, CRC-32C of the rest, number of rows, ends of the parts; since T-02 also the number of rows before the block in its segment | 0.01 |
| Columns | For each row: history ID (8), hash of the Message-ID (8) and of the parent's (8), arrival (4) and date (4) in seconds, and where its groups, subject and author begin (4 each) | 44 |
| Names | Each group that the rows name, once | 2.6 |
| Groups | For each row and group: the place of the name, and the number, as varints | 3.9 |
| Subjects | Folded, each with a zero byte behind it | 47.9 |
| Authors | Folded name, a byte 1, folded address, a zero byte | 34.1 |

- **Blocks of one size, written once.** Block n begins at n times 256 KiB, so a search can start at the end, and several goroutines can each take the next block. A file whose length is no multiple of that has a torn end. Rows that do not fill a block yet stay in memory. A crash loses those 2,000 at most, and they are read again from the articles in about 20 ms.
- **A checksum for each block, checked at each read.** It takes 62 ms for 5 million rows, two thirds of the time of a search that finds nothing. That is still cheap, and no search reads damaged data without noticing.
- **All subjects side by side.** One `bytes.Index` runs over the subjects of a block. Only for a hit is the row looked up. A search row by row took 134 ms where this one took 99 ms, and 151 ms against 140 ms for a word that many subjects nearly have.
- **Names once for each block.** In each row they would take 19 bytes in place of 2.6. A group pattern is also matched once for each name in a block and not for each row, and a block without a wanted group is skipped.
- **Hashes of 8 bytes,** the first of the SHA-256. Among 10 million articles, two with the same hash are as good as impossible by chance. Somebody could make two on purpose, so what is found by a hash is to be compared with the article.
- **One row has a limit.** Folded, a subject has at most 1,000 bytes, a name 200 and an address 254. Of the groups the first 100 count, and none with a name of more than 497 bytes. So a hostile article has a row too, and it always fits in an empty block.
- **The size of a block.** With 64 KiB a search was up to a third slower, 1 MiB was no faster, and a frequent word took longer because at least one block is read whole.

**The folding** (`Fold`) is the same for the rows and for the words of a search:

| What | Becomes |
|---|---|
| Letters with accents | Decomposed (NFKD), without the accents: `Grüße` is `grusse`, `Ёлка` is `елка`. Not `gruesse`: who searches for that finds only that |
| ß, æ, œ, þ | ss, ae, oe, th |
| ø, đ, ð, ħ, ł, ŧ, ı | o, d, d, h, l, t, i |
| Ligatures, full-width letters | Plain ones: `ﬁ` is `fi`, `ＡＢＣ` is `abc` |
| Chinese, Japanese, Korean | As they are, composed (NFC). Voiced sounds stay: が is not か |
| Marks that are part of a letter, as in Thai or Hindi | Stay |
| Soft hyphens, zero-width and direction characters | Nothing |
| Blanks and control characters | One blank for a run, none at the ends. So the bytes 0 and 1 are free as separators |
| Invalid bytes | One U+FFFD for a run. The decoder leaves none |
| Long texts | At most four times the limit is read, and the result is cut at a whole character |

Folding a subject takes 0.1 µs if it is ASCII, and 1 to 1.5 µs if not.

## Method

- **The articles** are made up. Their headers have the shape of those of `make menu-load`: a third of the subjects and a fifth of the names have umlauts, six in seven articles answer an earlier one, one in twenty is in two groups. There are 300 groups, not three, and a few of them get most articles. `TestBenchmarksHaveTheSameRows` checks that the headers, once decoded, give the rows of the search benchmark.
- **A search** reads blocks from the end with `pread`, one buffer for each goroutine, until the newest blocks together have 50 hits. "Replies" and "all in one group" have no limit.
- **Uncached:** before each search the file is dropped from the file cache, as in `tests/file_cache_test.go`, and `mincore` confirms it.
- Each number is the median of 20 searches (uncached: 5). The slowest was at most 13% above it for all cached searches that took more than 10 ms.

## Cached

Milliseconds with 1 / 4 / 8 goroutines. Load average 3.7 to 4.6.

| Search | 1 million rows | 5 million | 10 million |
|---|---|---|---|
| Nothing found | 18 / 4.9 / 3.0 | 93 / 25 / 14 | 190 / 51 / 28 |
| Nothing found, but one subject in eight begins like it | 25 / 6.9 / 3.9 | 131 / 35 / 19 | 272 / 71 / 37 |
| Nothing found, but one subject in eight has the first word; the second is for the author | 33 / 8.8 / 5.0 | 170 / 45 / 24 | 353 / 90 / 49 |
| Rare: one thread | 26 / 7.2 / 4.1 | 90 / 24 / 13 | 274 / 72 / 39 |
| Frequent: one in eight, the first 50 | 0.06 / 0.2 / 0.3 | 0.09 / 0.2 / 0.3 | 0.06 / 0.2 / 0.3 |
| Subject and author, one in 3,200, the first 50 | 3.0 / 0.9 / 0.8 | 3.1 / 0.9 / 0.8 | 4.5 / 1.5 / 1.0 |
| A frequent word in one small group, all hits | 31 / 8.3 / 4.7 | 164 / 43 / 23 | 330 / 85 / 45 |
| Nothing found in one small group | 19 / 5.3 / 3.2 | 104 / 28 / 15 | 205 / 54 / 30 |
| The replies to one article | 16 / 4.6 / 2.7 | 90 / 24 / 14 | 180 / 47 / 28 |
| A whole thread, in one pass from the oldest row on | 24 | 139 | 232 |

The thread of "rare" has 214 articles in the file of 5 million, so that search has its 50 hits before it has read all. In the other two files it reads all.

A small group is in most blocks, so few are skipped. A group pattern saves time only if its groups are in few blocks.

The whole thread also has the answers to answers: a pass from the oldest row on collects the hashes of all it has found. It runs in one goroutine.

## Not cached

Load average 5.8 to 9.3.

| Search | 1 million rows | 5 million | 10 million |
|---|---|---|---|
| Nothing found | 86 / 20 / 13 | 436 / 104 / 65 | 883 / 208 / 129 |
| Rare: one thread | 95 / 23 / 14 | 325 / 77 / 47 | 969 / 227 / 137 |
| Frequent, the first 50 | 0.3 / 0.4 / 0.5 | 0.4 / 0.5 / 0.6 | 0.3 / 0.4 / 0.6 |
| Nothing found in one small group | 86 / 20 / 13 | 449 / 106 / 65 | 919 / 211 / 130 |
| The replies to one article | 83 / 20 / 13 | 435 / 103 / 64 | 897 / 207 / 130 |

The disk gives about 1.5 GB a second to one goroutine and 6 GB to four.

## On a busy machine

The first runs met load averages of 20 to 33. Nothing found in 10 million cached rows then took 488 / 147 / 79 ms, and uncached 1,031 / 226 / 235 ms. The slowest single search of all took 1.7 s: 10 million uncached rows with one goroutine.

## Memory

A search of 5 million rows allocated 0.8 MB with one goroutine, 1.5 MB with four and 2.6 MB with eight. Most of it is the buffers; the rest is small slices for each block, which can be saved. The most was 8.4 MB, for one small group, 10 million rows and eight goroutines: `search` makes a new list of the wanted groups for each block.

## Building the file

A site of 300,000 articles in one buffer, 1 GB, at a load average of 4.4 to 5.1.

| | One goroutine | Four | Eight |
|---|---|---|---|
| Rows a second | 104,000 | 172,000 | 169,000 |
| Rows a second, the buffer not cached | 102,000 | 170,000 | |

For each row, one goroutine needs 2.7 µs to find the article in the store, 6.2 µs to read it from the buffer and decode its header, and 0.8 µs to fold it and put it into a block. Only reading and decoding ran in parallel. Finding includes a second lookup of each article, since `ArrivalsSince` gives no numbers, history ID or arrival. A call that gives all of it would save that. At a load of 25 to 29 the rates were 31,000, 72,000 and 99,000.

## What this does not show

- **Real articles.** Real subjects and names may be longer, and time and size grow with them. The subjects come from only eight texts. No real ones were at hand.
- **A slow disk.** With 200 MB a second, 5 million uncached rows take 3 s, and the build waits for the articles.
- **A search beside a busy feed,** and what following the feed costs it. That is for T-03, with `make load`.
- **Many searches at once.** Each reads all by itself.
- **The build on an old site.** This one was filled a minute before, in one buffer, and the article store was in memory.
- **Linux.** The code compiles there, but has not run.

## How to repeat it

```sh
# 20 searches of each kind in 200,000 rows: a few seconds
go test -mod=vendor -run '^$' -bench 'Search|Thread' -benchtime 20x ./internal/headerfile

# the tables above: a minute each, and 2.2 GB in GONN_BENCH_DIR
export GONN_BENCH_DIR=/var/tmp/headers GONN_BENCH_ROWS=1000000,5000000,10000000
mkdir -p $GONN_BENCH_DIR
go test -mod=vendor -run '^$' -bench 'Search|Thread' -benchtime 20x ./internal/headerfile
GONN_BENCH_COLD=1 go test -mod=vendor -run '^$' -bench Search -benchtime 5x ./internal/headerfile

# the build: half a minute, and 2 GB in $TMPDIR
GONN_BENCH_ARTICLES=300000 GONN_BENCH_READERS=1,4,8 \
	go test -mod=vendor -run '^$' -bench Build -benchtime 3x ./internal/headerfile
```

Since T-02 the benchmark runs the real search, which always has four goroutines; the columns for one and eight are from the sketch of T-01. `GONN_BENCH_DIR` keeps the files between runs. Delete them after a change of the format. The trials of searching row by row, of the checksum alone and of other block sizes are not in the repository; they ran at load averages of 12 to 20.
