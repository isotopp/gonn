# Article store: keep article metadata in Pebble

## Problem statement

gonn files articles only as fast as one SQLite writer can, and that writer gets slower as history grows. Message-IDs are random, so each article changes a different page of the history index, and SQLite writes whole pages. With 10 million history entries gonn writes about 60 KB to disk for an article of 2 KB. Forgetting a week of history takes SQLite 23 seconds of the same writer's time.

Operators need gonn to take a full feed, and to catch up after an outage, at a speed that does not depend on how much history they keep. They need this without giving up what gonn promises today: nothing acknowledged is lost when the process dies, the stores recover from a power loss by themselves, and a full or failing disk is handled predictably and visibly.

The decision is to move article metadata to Pebble: [ADR 0001](adr/0001-article-metadata-in-pebble.md). The prototype and its benchmark are on the branch `prototype/pebble-metadata`. Terms are in the [glossary](../../done/2026-11-29-gonn/GLOSSARY.md).

## Out of scope

- **The peer queues.** They stay in SQLite, although they become the next limit for a relaying site.
- **Moving existing data.** There is no migration and no way back to the old store.
- **Pending control messages, group creations and applied checkgroups.** They stay in `metadata.sqlite`.
- **Filesystem quotas.** A spool has its own volume.
- **Long runs.** Behaviour over days of steady load, and the peak space that compaction needs, are not measured.
- **The article buffers** and the format of the cycbuffs.

## US-01 · Filing speed does not depend on the size of history

As a site operator, I can keep months of history without slowing down my feeds.

- With 10 million history entries, random Message-IDs and 500 groups, the daemon files at least four times as many articles per second as at the epic's starting commit, on the Mac.
- With 10 million entries it files at least 60 % as fast as with an empty history.
- `make relay-load` and articles of 64 KB are no slower than at the starting commit.
- Expiry does not hold up filing noticeably: while it runs, no filing waits longer than 1 second.
- The same loads are measured on the Linux test server, on its NVMe and its SATA volume, as soon as the daemon runs on the new store. The result does not stop the work, but it is reported to the operator at the end of the epic. If the daemon is less than twice as fast there with 10 million entries, the report says so first.

**Completion evidence.** The load tests can use random Message-IDs, many groups and a prefilled history. Results are the medians and ranges of at least three alternating runs against the starting commit, recorded in the epic directory with the machine and revision.

## US-02 · Nothing else changes for readers and peers

As a reader or a peer, I cannot tell which database gonn uses.

- Every reply, article number, watermark, withdrawal and ownership rule is as before, except for what US-04 says about old Message-IDs.
- An article and everything recorded with it (group numbers, ownership) become visible together or not at all, also when a filing fails halfway.
- Article numbers are never given out twice while the store exists, also after expiry and a restart.

**Completion evidence.** A test runs the same long random series of operations against the old and the new store and compares every answer. It is the first ticket, and it goes when the SQLite code goes. What remains is a test of the store's own rules (each number has its article, each article its history, nothing left over) after random operations. The existing daemon tests pass; those that open the database themselves are adapted without weakening what they check.

## US-03 · Duplicates are refused exactly

As a site operator, I never store or relay the same article twice, however late a copy arrives.

- A Message-ID names exactly one article. gonn relies on this and does not guard against one ID naming two articles.
- An article whose ID is in history is refused, however many peers offer it and however close together.
- Filing searches only the weeks in which the article can have arrived, given its date. The result is the same as a search of all history.
- An offer carries no date, so it is checked against all of history.

**Completion evidence.** Package tests: the same article filed at the same moment by many connections is stored once. An article dated up to a day ahead, or almost as old as the history window, is recognized when it returns weeks later. The comparison test of US-02 covers such dates.

## US-04 · History is forgotten by the week

As a site operator, expired history disappears at once and costs nothing, and I know how long an ID is remembered.

- History is kept by week of arrival. Expiry forgets a week when all of it is older than `articles.history-window`.
- A Message-ID is remembered for at least the window and at most eight days longer. An article older than the window is refused because of its date, as today, whether or not its ID is still known.
- If an article's body is still retained, its history is kept, whatever its age.
- Windows up to 52 weeks work, and some groups' articles may be retained that long.
- A shorter or longer window takes effect at the next expiry.

**Completion evidence.** Package tests with a set clock: an ID is known up to the window and gone eight days after it, and an article with a retained body survives its week and stays readable. The three daemon tests that expect an ID to be forgotten at once are changed to the weekly rule.

## US-05 · A crash or a power loss costs no more than today

As a site operator, I can rely on the promises of the [durability epic](../../done/2026-12-13-durability/user-stories.md).

- After `kill -9`, every acknowledged article is there.
- After a power loss, the store opens without a repair command and has everything up to the last sync round. It never opens half an article.
- A reader post answered with `240` survives a power loss.
- The sync round syncs the buffers, then the article store, then `metadata.sqlite`, then the peer queues. A store without changes is skipped.
- Every disagreement in the handbook's recovery table is handled as it says there.

**Completion evidence.** A test kills a process that files at full speed, several times, and finds every acknowledged article. A test simulates a power loss at several hundred random moments and checks the store's rules each time. The existing recovery tests pass, with the new store in the copies they restore.

## US-06 · A full disk stops filing and nothing else

As a site operator, I can let the disk fill up and free space again without restarting gonn.

- Below `GONN_MIN_FREE` (default `1GiB`) admission pauses, as today.
- **Less than 10 MB free counts as full**, also if `GONN_MIN_FREE` is `0`. gonn then stops filing and shows `disk_full`. Offers are deferred (`436`, `431`) and posts get `441`. The rest of the space is for expiry and for the store's own work.
- If a write finds no space at all, it waits. Readers, `gonn stats` and the delivery of queued articles carry on. Articles that were being filed at that moment wait too, and no reply is sent for them until they are stored.
- When there is space again, filing resumes by itself within one sync round.
- gonn can be stopped while writes wait. It does not hang, and the next start recovers as after a crash.
- The start and the end of the state are logged once each.

**Completion evidence.** Package tests fill a simulated disk again and again during filing, and check that everything accepted is there and that reads take less than a second. A daemon test drives the state through a fault hook, including the stop. One test fills a real small volume. It runs only when a volume is named, and its result is recorded for macOS and Linux.

## US-07 · A failing disk stops writes and says so

As a site operator, when the disk fails, gonn stays up, keeps serving what it can, and tells me why.

- An I/O error, a read-only filesystem or a failed sync in the article store sets `failed` until a restart. A failed sync is never tried again.
- Filing, expiry and the sync round return with the error. None of them hangs.
- Readers and the delivery of queued articles carry on.
- The article store and `metadata.sqlite` are separate stores here: `gonn stats` names the one that failed. A failure of either sets `failed`.

**Completion evidence.** Package tests with failing writes and failing syncs: every caller gets the error, reads work, and a reopened store has everything that was synced. The existing daemon tests for failing disks pass for both stores.

## US-08 · gonn checks the article store and refuses a damaged one

As a site operator, I learn about damage from gonn, not from readers.

- `gonn storage check`, and the check at the start (`metadata.check-at-start`), cover both stores: all checksums of the article store, and the pages of `metadata.sqlite` as today.
- A damaged store stops the start, with a message that names the store and the problem, and its files stay as they were.
- A second gonn on the same site, or any other process, cannot open the article store. The message says that it is in use.
- The article store is the directory `storage/articles.pebble`. A site without one gets an empty one.
- gonn refuses to start on a `metadata.sqlite` from before this change. The message says that the old article data cannot be used and what to delete.

**Completion evidence.** Daemon tests damage a file of the article store, with the check at the start on and off, and compare the directory before and after the refused start. Further tests cover an old `metadata.sqlite` and a store that is in use.

## US-09 · The article store is visible in the statistics

As a site operator, I can see how the article store is doing and how large it is.

- The filing series and the sync duration keep their names. `gonn_database_sync_duration_seconds` gets `database="articles"` next to `metadata` and `queue`.
- New series, with lines in `gonn stats`: the size of the article store on disk, the bytes written by its log, flushes and compactions, and the compactions waiting.
- The bytes written make it possible to see the cost per article, the number this epic is about.

**Completion evidence.** Package tests for the rendering, and a daemon test that files articles and sees the series change. The metrics reference documents each.

## US-10 · The documentation fits the new store

As a site operator, I can plan, run, back up and repair a site with the article store.

- **Planning:** size the buffers so that they and the metadata stay **below 80 % of the filesystem**, because compaction needs spare room. Give the expected metadata size per million articles. Include an example alert at 80 %.
- **Full and failing disks:** the states as US-06 and US-07 define them. The notes on quotas go.
- **History:** the weekly rule of US-04.
- **Backup:** a snapshot of the whole site, or a copy while gonn is stopped. The copy with `sqlite3 .backup` no longer covers article metadata, so it goes.
- **Performance:** the measurements of US-01, for macOS and Linux.
- Every place that says that `metadata.sqlite` holds history, numbers or ownership is corrected. The durability ADR gets a note that this epic amends it.
- **For developers:** what must be tested again when Pebble is updated, and why the log format is fixed.

**Completion evidence.** A documentation ticket without tests. Every statement is checked against the merged code, and the examples come from real runs.

## Shared acceptance criteria and definition of done

- **Test first,** with the project's TDD skill, through the public surface: the store's exported API, or the daemon through the `tests/` helpers. The prototype is a source of ideas and tests. Its code is not merged as it is.
- **One store behind one interface.** Only the article store's package knows Pebble. The package layering test covers it.
- **Pure Go.** gonn builds with `CGO_ENABLED=0` for macOS and Linux. Pebble is vendored, and `make vulncheck` passes.
- **Checks.** `make check` on every ticket branch and after every merge, and `make test-race` on tickets that change the writer, the file layer or the sync round. `make test` takes at most 10 seconds longer than at the starting commit.
- **Reference docs** change in the same ticket as the behaviour. US-10 does the handbook.
- **The old code goes.** At the end, no article table and no code for it is left in the SQLite store, including the columns that nothing reads.
- **Done** means: the acceptance criteria hold, the completion evidence exists and passes, the ticket is merged into the integration branch, and the merged result passes the checks. The epic is done after the final code review and after `demo.md` covers filing with a large history, a full volume, `kill -9` and a damaged store.

## Decisions made at approval (2026-12-16)

1. gonn refuses to start on an old `metadata.sqlite` and says what to delete (US-08). It deletes nothing itself.
2. ~~Work stops for the operator's decision if the daemon on Linux is less than twice as fast with 10 million entries (US-01).~~ Changed by the operator on the same day: T-08 is approved whatever it measures. Its result is recorded and presented in the final summary.
3. The setting `concurrency.metadata-readers` (`GONN_METADATA_READERS`) goes. A small fixed pool serves the tables that stay in SQLite.

## Notes

- **A fresh start costs more than history.** Without the old store, the bodies in existing buffers are unreachable, and article numbers start again at 1. Newsreaders that remember higher numbers must reset the group. This affects your own test sites.
- **Load test.** Random Message-IDs, many groups and a prefilled history were set aside earlier. This epic needs them, because sequential IDs and an empty history hide the problem it solves.
- **The file layer is the riskiest part.** It stands between Pebble and the disk, and promises what Pebble itself does not. It deserves its own ticket and its own review.
