# Code review of the article-store epic

Reviewed on 2026-12-17: `6f5e521..a38288d`, all tickets up to T-12. Three reviewers read it independently: against the project's documented standards, against the user stories and tickets, and for faults that lose data or block gonn. The handbook (T-13) was written at the same time and is not covered.

No lost or wrong data was found in the store. The power-loss tests were repeated with 8,000 losses and 4 kills, and passed.

## Faults

| # | Severity | Finding | Resolution |
|---|---|---|---|
| F1 | high | On a full disk, `gonn storage buffer drain` (also `retire`, `remove`, `auto-remove`) waits for a held filing while it holds the lock that readers, `gonn stats`, offers and the sync round need. gonn then answers nobody until there is space. Proven by a daemon test | T-14 |
| F2 | medium | One "too many open files" while Pebble creates or opens a file sets `failed` until a restart. Decision 3 made an exception only for reading. Proven by a test | T-14 |
| F3 | low | `sync_round.go` promises that after a power loss every article in the store has its body. Pebble syncs its log also when it changes to a new one, so up to one sync interval of articles can lack it. The durability ADR accepts that | T-14, comment |
| F4 | low | The wrap sweep swallows a read error and moves on. Older than the epic | T-14 |
| F5 | low | A stop during the check at the start ends with an error code | T-14 |

All of T-14 is merged (`569053c`), with one more fault of the same kind as F1 that it found, in the lock for reader posts. The demo and repeated runs of the tests then found two more:

| # | Severity | Finding | Resolution |
|---|---|---|---|
| F6 | medium | On APFS a full disk can show only at the sync of the article store's log. gonn then went to `failed` until a restart, against US-06. T-09 had named the limit without seeing it | T-15, `bacdab4` |
| F7 | medium | On a quiet site, gonn could start on a damaged log and drop without a message the articles behind the damage, if the end of a block cut its only note of the last sync in two. A test that failed once showed it | T-15, `912e4bc` |

## Standards

| # | Finding | Resolution |
|---|---|---|
| S1 | The files of `articles.pebble` get the mode of the umask. The reference says `0600`. The directory is `0700` | T-14, in the code |
| S2 | `site-yaml.md`: `paths.storage` also holds `articles.pebble` | T-13 |
| S3 | `internal/admission/doc.go`: the state is no longer one atomic load | T-14 |
| S4 | Stale comments in `pebblefs/files.go`, `control.go`, `storage/metrics.go`, `storage.go`, `admission.go` | T-14 |
| S5 | The rules for an available article and for its owner are there twice (`filing.go`, `read.go`); `buffers.go` cuts keys that `keys.go` owns; `SyncStats.Time` is unused | T-14 |
| S6 | Names: `History ArticleStore` in several options; `sqlbatch` also batches Pebble commits | Kept. Renaming touches many files, also of the reader interface, and changes nothing for the operator |

## Stories

| # | Finding | Resolution |
|---|---|---|
| P1 | US-06: delivery of queued articles on a full disk has no test, and may repeat the same offers when nothing at all is free | T-14 |
| P2 | US-08: with `metadata.check-at-start: false`, opening a store with a damaged table can write files before it refuses | Accepted and documented: without the check only Pebble can find the damage, while it works |
| P3 | US-08: `gonn storage check` on a running daemon reads the tables, not the log and the manifest | Accepted and documented: these two are checked at every start |
| P4 | US-06: the test that fills the disk does so once and sets no limit for reads | T-14 |
| P5 | US-09: no test sees the compaction bytes rise in a daemon | Accepted: `TestArticleStoreStatistics` covers the path with log and flush, and the count itself has a unit test |
| P6 | US-05: the test after `kill -9` checks history, not bodies, once the ring has wrapped | T-14 |
| P7 | US-01: the numbers were older than T-09 to T-12 | Measured again on `a38288d`, see T-13 |
| P8 | `make test` at most 10 s longer: +7 s in the median, but two of seven pairs were over | Measured again after T-15: about +13 s. Accepted, decision 41 |
