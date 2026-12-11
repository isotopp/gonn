# Cycbuff metabufs

## Problem statement

Each storage rule sends articles to exactly one cycbuff, and one cycbuff is one file. To add capacity, an operator must create a new buffer under a new name, rewrite every rule that pointed at the old one, sync, retire the old buffer, and wait for expiry before removing it. A retired buffer keeps its articles until the posting cutoff. That date has nothing to do with how long the buffer that replaced it keeps articles, so readers see retention jump when a file is retired.

INN solves this with metabufs: a rule names a metabuf, and the metabuf writes to one or more cycbuff files. Operators need the same in gonn. They want to grow a metabuf by adding files without touching rules or restarting the server. They want to retire a file so that its articles age out in step with the rest of the metabuf, or are force-expired at once. They want to delete empty files by hand, automatically, or all at once. An article is never copied or moved between files. [Design decision](adr/0001-sequential-metabufs.md) · [Glossary](../2026-11-29-gonn/GLOSSARY.md)

## Out of scope

- Interleaved writing across members. Metabufs write sequentially, as INN's `SEQUENTIAL` mode does. The ADR records why.
- Changing the spool file format, storage tokens, or the article metadata schema beyond the small state table the ADR describes.
- Resizing a cycbuff, moving a cycbuff from one metabuf to another, or returning a retired cycbuff to service.
- Copying or moving articles between cycbuffs. A stored article stays in the file it was filed in until it ages out, is overwritten, or is force-expired.
- Age-based expiry for active members ([future work item 6](../2026-11-29-gonn/future-work.md)).
- Importing INN `cycbuff.conf` files.

## US-01 · Group cycbuffs into a metabuf

As a site operator, I can point storage rules at a metabuf that holds one or more cycbuff files, and existing sites keep working unchanged.

- `storage.yaml` gains a `metabufs:` list. Each entry has a name and an ordered list of member cycbuffs. A cycbuff belongs to exactly one metabuf.
- A storage rule's `to:` names a metabuf or `trash`. Metabuf and cycbuff names are separate namespaces, as in INN, so a metabuf may share a name with one of its members.
- `gonn storage metabuf add <name>` stages an empty metabuf. `gonn storage buffer add <name> --size <capacity> --metabuf <metabuf>` stages a cycbuff as a member. Without `--metabuf`, `buffer add` also stages a metabuf of the same name, so today's one-step workflow still works. `gonn storage metabuf remove <name>` stages removal of a metabuf that has no members and no rules. These changes take effect on `storage sync`, like every other storage change.
- A configuration may use a metabuf as a rule destination only while the metabuf has at least one active member.
- A site whose `storage.yaml` has no `metabufs:` section loads as if each cycbuff were the only member of a metabuf with the same name. Its rules, files, and stored articles keep working, and the next saved configuration writes the section out.
- `gonn storage buffer list` groups cycbuffs by metabuf and shows each member's state.

**Completion evidence.** Start a site with a pre-metabuf `storage.yaml` and existing articles. Verify that retrieval, filing, and `reload` still work, and that the next storage change writes the migrated `metabufs:` section. Configure rules that point at metabufs, and verify that sync rejects an unknown metabuf, a cycbuff name used as a destination, and a metabuf with no active member.

## US-02 · Write sequentially across members

As a site operator, I get the combined capacity of all of a metabuf's active members, with the oldest articles overwritten first.

- The metabuf writes every article to its **current member**. A member's **turn** covers one capacity of writes, counted from its write position when it became current. An article that would take the turn past that point goes to the next active member in the list, which becomes current and continues from its own write position. The first member follows the last.
- A member therefore only ever overwrites its own previous content, oldest first, and never an article of its current turn. (Amended during T-03: the approved text ended a turn at the file's physical wrap and kept the crossing record in the current member. That record could overwrite the first article of the same turn, about one ring cycle newer than the oldest article, and would make the ring horizon jump.)
- The current member survives a restart or a crash. If the recorded state is missing, stale, or names a member that is no longer active, the metabuf picks a safe current member and carries on. Retrievable articles are never lost.
- Retrieval, wrap sweeping, expiry, and per-file statistics keep working per cycbuff.

**Completion evidence.** Fill a metabuf of several small members of different sizes. Verify that each member is written in turn, that a member's turn ends before it would exceed one capacity, including with member sizes that are not whole multiples of the article size, and that the oldest articles across the metabuf become unavailable first. Restart cleanly and after a simulated crash in the middle of a turn and right after a switch. In each case, verify that writing resumes in the right member and that no retrievable article becomes unavailable apart from the documented reservation loss.

## US-03 · Add a member to a running metabuf

As a site operator, I can add capacity to a metabuf without changing rules, restarting the server, or losing articles.

- `gonn storage buffer add <name> --size <capacity> --metabuf <metabuf>` followed by `gonn storage sync` preallocates the file and adds it to the metabuf while the server runs.
- The new member goes into the rotation directly after the current member and becomes current as soon as the sync activates it. No retained article is overwritten until the new member has been filled once.
- Filing continues during the sync without deferring articles.

**Completion evidence.** While a feed is filing into a metabuf, add a member and sync. Verify that no article is deferred because of the change, that the next article is filed in the new member, and that every article available before the addition stays available until the new member has been filled.

## US-04 · Retire a member without touching rules

As a site operator, I can stop writes to one file of a metabuf without redirecting the rules that use the metabuf.

- `gonn storage buffer retire <name>` takes the cycbuff out of its metabuf's rotation. Its articles stay readable.
- Retiring the current member ends its turn at once, and the next active member becomes current.
- Retiring the last active member of a metabuf still requires every rule that names the metabuf to be redirected first, as retiring a buffer does today.
- An article being filed when the member is retired is filed in another active member, not deferred.

**Completion evidence.** Retire a non-current member and the current member while a feed is filing. Verify that both stay readable, that new articles go to the remaining members, and that no article is deferred. Verify that retiring the last active member is refused while a rule names the metabuf.

## US-05 · Let a retired member drain

As a site operator, I can let a retired file empty in step with the rest of its metabuf, or force-expire its articles at once. Articles are never copied to another file.

- **Ring horizon.** Each metabuf durably records its ring horizon: the newest article, in filing order, that its members have overwritten. Wrap sweeping and expiry advance it whenever they clear references to overwritten articles, in active and retired members alike, since a retired member only overwrote articles while it was active. Withdrawals, drains, the posting cutoff, and the horizon itself do not advance it. (Amended in the final review: the approved text said "its active members", which lost an overwrite made just before the member was retired.)
- **Passive drain.** A retired member's article becomes unavailable as soon as it was filed before the ring horizon, or when its posting timestamp passes the posting cutoff, whichever comes first. The ring horizon is the age at which the article would have been overwritten if its file were still in the rotation. The posting cutoff still applies when the ring has not yet wrapped, and when the metabuf has no active member left. The wrap sweep applies the ring horizon on every pass, so a retired member shrinks at the same pace as the ring moves.
- **Immediate drain.** `gonn storage buffer drain <name>` keeps its current meaning: it force-expires every article in the cycbuff. It now also clears the references it expired, so a retired cycbuff is ready for removal when the command finishes.
- When no article references a retired cycbuff any longer, it is **ready for removal**.
- `gonn storage buffer list` shows, for each retired member, how many articles it still holds and whether it is ready for removal.

**Completion evidence.** Fill a metabuf, retire one member, and keep filing. Verify that the retired member's articles become unavailable in filing order, as the active members overwrite newer articles, and that a reader never finds an article in the retired member that is older than one the ring has already overwritten. Restart the daemon and verify that the horizon survives. Retire the last active member of a metabuf after redirecting its rules, and verify that its articles expire at the posting cutoff. Drain another retired member and verify that it is ready for removal immediately afterwards.

## US-07 · Remove empty files by hand, automatically, or in bulk

As a site operator, I can delete files that are ready for removal one at a time, have gonn delete a file as soon as it is ready, or delete every ready file in one command.

- `gonn storage buffer remove <name>` keeps its current behavior: it deletes a retired cycbuff that is ready for removal and refuses otherwise.
- `gonn storage buffer remove --automatic <name>` deletes the cycbuff now if it is ready for removal. Otherwise it marks the cycbuff for automatic removal, and gonn deletes it once it becomes ready: after a wrap sweep or expiry run, or a drain. The mark survives restarts, and `buffer list` shows it.
- `gonn storage buffer cleanup` deletes every retired cycbuff that is ready for removal. It reports each one it deleted and each retired cycbuff it left in place, with the reason.
- Every removal uses the existing crash-safe removal path. A metabuf left without members stays configured until `metabuf remove` removes it.

**Completion evidence.** Verify that `remove` refuses a member that is not ready, that `remove --automatic` deletes a member after the wrap sweep or expiry run that empties it, including across a restart, and that `cleanup` removes exactly the ready members and lists the rest.

## US-08 · See storage metrics

As a site operator, I can see in `gonn stats` how full each metabuf and cycbuff is and how old its articles are.

- `gonn stats` gains a storage section. It lists every metabuf with its member cycbuffs. For each cycbuff, it shows the number of articles, the oldest and newest article's arrival and posting times, capacity, write position as a fill level, whether it is the current member, and its retirement state (retired, marked for automatic removal, ready for removal). For each metabuf, it shows the sum of its members' articles, the oldest and newest article across its members, and its ring horizon.
- The figures are approximate. The article count is the number of references to the file, including withdrawn articles until daily expiry and overwritten articles until the wrap sweep clears them. A background refresher recounts each file at most once a minute, one file per query. The oldest article is the oldest reference whose record is still present. The newest is the newest reference.
- Producing the section takes no lock that filing needs, adds no work to filing, and adds no schema change.
- Lines keep the stable `name: value` form of the existing counters.

**Completion evidence.** File articles into a metabuf with several members, retire one, withdraw an article, and let the ring overwrite part of a member. Verify that `gonn stats` reports each file's count, oldest and newest article, and state, and the metabuf totals. Verify that the oldest article skips an overwritten article that is still referenced.

## Definition of done

For every story, the acceptance criteria are shown by behavior-level tests written test-first, the full test suite passes, including the race-built daemons, and the work is merged and verified on the epic's integration branch. The README storage section and `gonn storage --help` text describe the new behavior. `demo.md` covers adding, retiring, draining, and removing members of a live metabuf, and the storage metrics at each step.

## Notes

- `--automatic` belongs to `buffer remove`, not to `retire`, so there is only one way to set the mark. Hands-off replacement of a file: add the new member, retire the old one, and run `remove --automatic` on it.
- Grouping, sequential writing, and removal need no change to the spool format, because storage tokens already name a file by its 16-byte ID, and retrieval, expiry, and the wrap sweep already work per file.
- Articles stay in the file they were filed in, so the wrap sweep's assumption that filing order follows spool position still holds.
- US-06 (evacuate by copying articles) was dropped in review. Its ID is retired. Force-expiry is `drain`, and passive drain follows the ring horizon.
- The project glossary lives in the first epic's directory. This epic adds its terms there rather than starting a second glossary.
