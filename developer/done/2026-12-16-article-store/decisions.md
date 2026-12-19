# Decisions for later review

The operator is away while the epic is finished. These are the instructions, and the decisions made without the operator. Each one says what it would take to change it.

## Instructions (operator, 2026-12-16)

- Run the epic to its end without asking. Record decisions here for later review and patching.
- T-08 is approved whatever it measures. Its result goes into the final summary.
- Merge the finished epic into `main`. Pushing was not mentioned, so nothing is pushed.
- Keep all worktrees and branches for patching. Clean nothing up.
- Merge into `main` after T-07 already. The epic `reader-interface` adjusts to this one, not the other way round.

## Decisions

| # | Ticket | Decision | Why | To change it |
|---|---|---|---|---|
| 1 | T-05 | The window of US-04 and its eight extra days count from the arrival of an article | History is kept by week of arrival | Another layout of the history, so a new ADR |
| 2 | T-05 | ~~An ID past the window may be forgotten together with its body.~~ Not needed: the store keeps the ID until the next expiry, as before | | |
| 3 | T-03 | Every background error of Pebble sets `failed`, except cancelled compactions and too many open files | Otherwise writers stall while the state says `running` | The event listener in `internal/pebblefs/options.go` |
| 4 | T-04 | Memory: a cache of 16 MiB for each processor, at least 256 MiB and at most 1 GiB, and write buffers of up to 128 MiB. There is no setting for it yet. **The operator is fine with this;** a setting is optional in T-12 | A smaller cache cost a tenth of the speed on 18 processors | `defaultCacheSize` and `DefaultMemTableSize` in `internal/articles/store.go`, or a new setting in `gonn.yaml` |
| 5 | T-04 | Bloom filters use 16 bits for each ID instead of 10, and up to two compactions run at once | 66,000 to 87,000 articles/s in the store alone. The second compaction was not measured by itself | `pebbleOptions` in `internal/articles/store.go`. Old tables keep their filters until they are rewritten |
| 6 | T-04 | A damaged block that gonn meets while running stops filing until a restart. Reading and syncing go on | More filing could bury the damage | `State` in `internal/articles/store.go` |
| 7 | T-04 | An article that was refused because it is dated too far ahead is found again by an offer, but not by filing alone | Filing searches only the weeks in which the article can have arrived, for speed. Admission always makes the offer check first | Let filing search all weeks, at the cost of speed with a long history |
| 8 | T-04 | Everything that uses the shared article types links Pebble, as the store is in the same package | The ticket puts the store there | Move the types into a package of their own |
| 9 | T-07 | After the first merge, T-08 to T-13 go into `main` one by one as they finish, not all at the end | `main` then lacks the checks for damage, the statistics and the new handbook only for a short time | Nothing to undo; later merges can be held back |
| 10 | T-05 | Expiry reports how many weeks of history it forgot, not how many entries | Entries of a week go together and are not counted | Counting would mean reading each week first |
| 11 | T-05 | While a full disk holds writes, expiry and changes to metabufs return an error instead of waiting as filings do. The change may still be made later | The operator gets an answer, and all of them can be repeated | `maintain` in `internal/articles/expiry.go` |
| 12 | T-05 | If the clock is so wrong that articles keep arriving in a week being forgotten, that expiry goes on for as long as they do | Filing is not affected, and a limit would leave the week half done | A limit on the rounds in `forget` |
| 13 | T-07 | The article store has 30 seconds to close. After that the daemon logs the error and stops as if killed | Long enough for a slow disk, short enough for a service manager | `articleCloseLimit` in `cmd/gonn/daemon.go` |
| 14 | T-07 | A reader post whose sync round finds the disk full gets `441`, although the article is filed | `240` promises that the post is on disk. A failed sync is answered the same way | `articleRound` in `cmd/gonn/sync_round.go` |
| 15 | T-07 | Filing waits while the store syncs its log. With SQLite it went on | Pebble has one writer for its log, which also syncs. The speed goal is met with it | Nothing in gonn. Less frequent rounds, with `GONN_SYNC_INTERVAL`, make it rarer |
| 16 | T-07 | Two checks are gone from the tests: the arrival time of a rejected article, and that a long `NEWNEWS` does not hold back the checkpoint of SQLite's log | The new store does not tell the first and has nothing like the second | — |
| 17 | T-11 | `gonn_article_store_compaction_debt_bytes` stands for the compactions that wait: an estimate of the bytes to rewrite | Pebble has no count of waiting compactions | `CompactionDebt` in `internal/pebblefs/stats.go` |
| 18 | T-11 | A statistic that cannot be read within half a second is `unknown` in `gonn stats` and absent from the metrics | Pebble does not answer while a write of its list of tables is held | `debtLimit` in the same file |
| 19 | T-10 | **gonn writes a note of about 60 bytes into the store's log after each sync round,** which says how far the log is synced | Pebble takes a damaged log record for the end of the log, drops the rest without a message and deletes the log. The note tells damage from the torn end that a crash leaves | `Disk.Sync` and `damage.go` in `internal/pebblefs` |
| 20 | T-10 | The log and the manifest are checked at every start, also with `metadata.check-at-start: false` | Opening a damaged log would lose articles without a message. **A disk that reports syncs it has not made can therefore stop the start after a power loss.** The way out is to restore a backup, or to move the log away and lose what was filed last | `openChecked` in `internal/pebblefs/pebblefs.go` |
| 21 | T-10 | Articles that arrived after the last sync round can still be lost without a message if the end of the log is damaged after a crash | That damage looks the same as a torn end. It is at most one sync interval (1 s), which a crash may lose anyway | — |
| 22 | T-09 | `disk_full` starts below 10 MB free and ends at 20 MB | Otherwise the state changes with every megabyte | `enough` in `internal/pebblefs/pebblefs.go` |
| 23 | T-09 | `failed` hides `disk_full`, and that hides `low_space` | `gonn stats` shows the worst that applies | `Tracker.change` in `internal/admissionstate/state.go` |
| 24 | T-09 | On a full disk compactions give up, and try again after 1 s to 1 minute or once there are 10 MB more | Their partial output would keep the disk full. No article depends on them | `internal/pebblefs/compactions.go` |
| 25 | T-09 | A new table whose sync finds no space is written again. Every other failed sync stays final | On macOS the lack of space can show only there. The table's content is still in memory and in the log, and the failed file is deleted | `Disk.retryFlush` |
| 26 | T-09 | If gonn stops while a filing waits for space, the sender gets a deferral or no reply. The article may be stored all the same, and is then not queued for peers | The same as after `kill -9`. Waiting would hang the stop | `Store.StopWaiting` |
| 27 | T-09 | With not one free block gonn does not start, because SQLite cannot open `metadata.sqlite` | Seen on macOS. A little free space is enough. `metrics.md` says what to do | Open `metadata.sqlite` with the same patience as the article store |
| 28 | T-12 | gonn refuses a `metadata.sqlite` from before this epic, changes nothing, and lists the files to delete: that file and every peer's queue. The buffers stay | Their old articles cannot be converted. The queues name articles that only the old file could find. gonn does not start without its buffers | `cmd/gonn/old_metadata.go` |
| 29 | T-12 | `GONN_METADATA_READERS` is ignored without a message. In `site.yaml` and as a flag the setting gets the usual error | gonn ignores every variable it does not know. The ticket expected an error | `internal/site/table.go` |
| 30 | T-12 | There is a setting for the article store's cache, `metadata.article-cache` | It fitted in easily. The default is unchanged | The same |
| 31 | T-12 | `make test` takes about 7 s more than before the epic (median of 7 pairs), but two of the pairs were over the limit of 10 s | The Mac was busy with other sessions | Measure again on an idle Mac |
| 32 | T-13 | The handbook tells operators to plan 100 MB of article store for each million articles, and 1 GB more | Measured: 42 MB for history alone, 87 MB with bodies in one group | `docs/handbook/02-planning.md`, `06-storage.md` |
| 33 | T-13 | The example alert for compaction fires at 1 GB of debt that is still growing | A guess. No site has run long enough to know | `docs/examples/prometheus/alerts.yml` |
| 34 | Final review | `gonn storage check` on a running daemon reads the tables of the article store, not its log and manifest. With `metadata.check-at-start: false`, opening a damaged store may write files before it refuses | The log and the manifest change all the time, and are checked at every start. Without the check only Pebble can find a damaged table, while it works. Both differ from the wording of US-08 and are in the handbook | `internal/articles/check.go` |
| 35 | T-14 | While an article waits for space, `buffer drain`, `buffer retire`, `reload` and the commands that change groups, readers or moderators give up and change nothing | Before, they waited with a lock that everybody needs, and gonn answered nobody | `internal/gate` |
| 36 | T-14 | "Too many open files" pauses filing and ends by itself. It shows as `disk_full`, with the true reason | A state of its own would change the metrics and the dashboards | `Tracker.Update` in `internal/admissionstate/state.go` |
| 37 | T-14 | If a peer's queue cannot be written, gonn remembers up to about 10,000 delivered articles for each peer in memory | Otherwise the peer gets the same newest articles offered again and again, and never the older ones. That was so before this epic too | `maxUnwritten` in `internal/outbound/unwritten.go` |
| 38 | T-14 | A queue that has failed for good still offers its newest articles again and again until a restart | As before this epic. It needs a restart anyway | `unwritten.settle` |
| 39 | T-15 | If a sync of the store's log or manifest finds no space, gonn keeps what was not synced in memory, writes it again and syncs again | APFS reports a full disk this way, and gonn then needed a restart. Writing again makes it safe, whatever the kernel dropped | `syncAgain` in `internal/pebblefs/files.go` |
| 40 | T-15 | gonn writes its note of how far the log is synced twice in a row | The end of a block can cut one copy in two, and on a quiet site there may be no other note | `claim.record` in `internal/pebblefs/damage.go` |
| 41 | all | `make test` may take about 13 s longer than before the epic, not 10 s | Median of 11 runs before: 24 s (20 to 31); of 8 runs now: 37 s (34 to 42), on a Mac that was not idle. The costliest new tests are those of a full and a failing disk | To shorten it, begin with `TestAHeldArticleIsDeferredWhenTheDiskFails` (4.5 s) and `TestAStopDuringTheStartIsNoFailure` (3.3 s) |

The worktrees and branches of T-01, T-02 and T-06 had been deleted after their merges, before the instruction to keep them. They were restored from the same commits.
