# Cycbuff metabufs: tickets

Derived from the approved [user stories](user-stories.md) and [ADR 0001](adr/0001-sequential-metabufs.md).

**Integration branch:** `claude/cycbuff-metabuf-design-b4bba5`, starting at `0e3ceed` (the approved ticket plan).

## Status

| Ticket | Branch | Status | Merge commit |
|---|---|---|---|
| T-01 | `metabuf/T-01` | merged, verified | `9fbe3e9` |
| T-02 | `metabuf/T-02` | merged, verified | `69d54f2` |
| T-03 | `metabuf/T-03` | merged, verified; turn rule amended | `adc9070` |
| T-04 | `metabuf/T-04` | merged, verified | `f5b6974` |
| T-05 | `metabuf/T-05` | merged, verified (race suite run on the merged content) | `a7cb2dd` |
| T-06 | `metabuf/T-06` | merged, verified | `cc8c57a` |
| T-07 | `metabuf/T-07` | merged, verified | `7193c3e` |
| T-08 | `metabuf/T-08` | merged; final race check running | `d4f711b` |
| T-09 | `metabuf/T-09` | merged, verified | `8fe91ce` |
| T-10 | `metabuf/T-10` | merged, verified | `5d36b13` |
| T-11 | `metabuf/T-11` | merged; final race check running | `5c7bcc5` |

```mermaid
flowchart TB
  T01["T-01 Metabuf configuration and migration"]
  T02["T-02 Metabuf commands and grouped buffer list"]
  T03["T-03 Sequential writing with a persisted current member"]
  T04["T-04 Add a member at the write point"]
  T05["T-05 Retire a member without touching rules"]
  T06["T-06 Drain clears references immediately"]
  T07["T-07 Track the ring horizon"]
  T08["T-08 Passive drain at the ring horizon"]
  T09["T-09 Automatic and bulk removal"]
  T10["T-10 Per-file storage metrics"]
  T11["T-11 Metabuf rows in storage metrics"]
  T01 --> T02
  T01 --> T03
  T02 --> T04
  T03 --> T04
  T03 --> T05
  T03 --> T07
  T05 --> T08
  T07 --> T08
  T01 --> T09
  T03 --> T11
  T07 --> T11
  T09 --> T11
  T10 --> T11
```

Verification of each merge: `go vet ./...`, `go test -count=1 ./...`, and `GONN_TEST_DAEMON_RACE=1 go test -count=1 -timeout 40m ./...` (the race-built `gonn` package takes about 14 minutes, beyond the default 10-minute limit).

## Shared definition of done

Each code ticket is built test-first with the project's TDD skill. Its tests drive the public surface named in the ticket: the control actions and `gonn` commands through the existing daemon test helpers (`controlTestCommand`), or the exported `metadata.Store` and `spool` APIs. Tests do not reach into private helpers. The ticket is done when:

- every acceptance criterion is shown by a passing test named in the ticket's evidence;
- `go vet ./...` and `go test ./...` pass, and so does the suite with race-built daemons (`GONN_TEST_DAEMON_RACE=1`);
- the README storage section and the `gonn storage` help text describe any behavior the ticket changes;
- the ticket is merged into the integration branch, the merged result passes the same checks, and its report is committed in this directory.

## T-01 · Metabuf configuration and migration

**Stories:** US-01 · **Prerequisites:** none

Introduce metabufs as the destination of storage rules, with a single write target per metabuf for now.

- `storage.yaml` and the proposal file gain `metabufs:` entries: a name and an ordered list of member cycbuffs. Each cycbuff belongs to exactly one metabuf. Metabuf and cycbuff names are separate namespaces.
- A rule's `to:` names a metabuf or `trash`. Sync and `reload` reject an unknown metabuf, a cycbuff name used as a destination, and a metabuf without an active member.
- A configuration without `metabufs:` loads with one same-named single-member metabuf per cycbuff. The next saved configuration writes the section out.
- Admission and reader posting resolve the destination metabuf to a member. Until T-03, that is the first active member.
- Retiring a cycbuff is refused only when it is the last active member of a metabuf that a rule names. This replaces today's check that no rule names the cycbuff.

**Evidence.** Tests that a pre-metabuf site with stored articles opens, retrieves, files, reloads, and writes the migrated section on its next storage change. Tests for each rejected configuration. A test that an article filed through a rule that names a metabuf lands in its first active member.

## T-02 · Metabuf commands and grouped buffer list

**Stories:** US-01 · **Prerequisites:** T-01

- `gonn storage metabuf add <name>` stages an empty metabuf. `gonn storage metabuf remove <name>` stages removal of a metabuf with no members and no rules.
- `gonn storage buffer add <name> --size <capacity> --metabuf <metabuf>` stages a member. Without `--metabuf`, it also stages a same-named metabuf.
- `gonn storage buffer list` groups cycbuffs by metabuf and shows each member's state.

**Evidence.** Command tests for staging and syncing each change, for refusing to remove a metabuf with members or rules, for the same-named default, and for the grouped list output.

## T-03 · Sequential writing with a persisted current member

**Stories:** US-02 · **Prerequisites:** T-01

- A metadata migration adds `metabuf_state(metabuf, member, turn_end, horizon)`. T-07 uses `horizon`.
- Each metabuf writes to its current member. A member that becomes current at write position `s` gets `turn_end = s + capacity`. When the next record would take its write position past `turn_end`, the next active member in list order becomes current and the record goes there. The switch is stored before the first write to the new member. (Amended during T-03; see the ADR.)
- A missing, stale, or invalid row makes the metabuf start a fresh turn in the first active member.
- Retrieval, wrap sweep, expiry, and per-file statistics keep working per cycbuff.

**Evidence.** Tests with several small members of different sizes, covering: each member written in turn; no turn exceeds one capacity, also with member sizes that are not whole multiples of the article size; the oldest articles across the metabuf become unavailable first. Restart tests after a clean shutdown, after a crash in the middle of a turn, and after a crash right after a switch, with a deleted row, and with a row naming a removed member. Each must resume in the right member without losing retrievable articles beyond the documented reservation loss.

## T-04 · Add a member at the write point

**Stories:** US-03 · **Prerequisites:** T-02, T-03

- Syncing a new member of a metabuf inserts it directly after the current member and makes it current as soon as the sync activates it.
- Filing continues during the sync without deferring articles.

**Evidence.** A test that adds a member while articles are being filed. It verifies that no article is deferred, that the next article lands in the new member, and that every article available before the addition stays available until the new member has been filled.

## T-05 · Retire a member without touching rules

**Stories:** US-04 · **Prerequisites:** T-03

- `gonn storage buffer retire <name>` takes the member out of the rotation. Retiring the current member makes the next active member current at once.
- A filing that finds its member retired retries in the new current member instead of deferring.

**Evidence.** Tests that retire a non-current member and the current member while articles are being filed. Both stay readable, new articles land in the remaining members, and no article is deferred. A test that retiring the last active member of a metabuf named by a rule is refused.

## T-06 · Drain clears references immediately

**Stories:** US-05 · **Prerequisites:** none

- `gonn storage buffer drain <name>` force-expires every article in the cycbuff, as today, and also deletes the references it expired. A retired cycbuff is then ready for removal without waiting for expiry.

**Evidence.** A test that drains a retired buffer and removes it immediately afterwards, and that history for the drained articles follows the existing history-window rules.

## T-07 · Track the ring horizon

**Stories:** US-05 · **Prerequisites:** T-03

- When the wrap sweep or expiry clears a reference in an active member because the spool reports its record overwritten, the metabuf's `horizon` rises to that reference's `history_id` if it is higher. The update is stored in `metabuf_state`.
- References cleared because they were withdrawn, drained, or past the posting cutoff do not move the horizon.

**Evidence.** Tests that the horizon follows overwrites in an active member, ignores withdrawals and drains, survives a restart, and starts at zero for a new metabuf.

## T-08 · Passive drain at the ring horizon

**Stories:** US-05 · **Prerequisites:** T-05, T-07

- On every pass, the wrap sweep also visits retired members and clears references filed before their metabuf's horizon.
- Expiry clears a retired member's reference when it was filed before the horizon or has passed the posting cutoff, whichever comes first. The posting cutoff alone applies while the horizon is zero. A stored non-zero horizon keeps applying after the last active member is retired, because it only records overwrites that really happened (decided during T-08, following the ADR).
- `gonn storage buffer list` shows, for each retired member, how many articles it still holds and whether it is ready for removal.

**Evidence.** A test that fills a metabuf, retires a member, and keeps filing. The retired member's articles must become unavailable in filing order as the active members overwrite newer articles, and no retired article older than an overwritten one may stay retrievable after a sweep. A test that a retired last member expires at the posting cutoff.

## T-09 · Automatic and bulk removal

**Stories:** US-07 · **Prerequisites:** T-01

- A cycbuff is ready for removal when it is retired and no article references it.
- `gonn storage buffer remove --automatic <name>` removes a ready cycbuff now. For one that is not ready, it records an `auto-remove` mark in the cycbuff's `storage.yaml` entry. Gonn removes marked cycbuffs once they become ready, checking after each wrap-sweep pass, expiry run, and drain.
- `gonn storage buffer cleanup` removes every ready cycbuff. It reports each removal and each retired cycbuff it left in place, with the reason.
- All removals use the existing crash-safe removal path.

**Evidence.** Tests that `remove` still refuses a member that is not ready, that a marked member is removed after the expiry run that empties it, including across a restart, and that `cleanup` removes exactly the ready members and reports the rest.

## T-10 · Per-file storage metrics

**Stories:** US-08 · **Prerequisites:** none

- `gonn stats` gains a storage section with stable `name: value` lines for each cycbuff: article count, the oldest and newest article's arrival and posting times, capacity, fill level, and retirement state.
- A background refresher recounts each file's references at most once a minute, one file per query, using the `articles_by_buffer` index. `stats` reports the cached count.
- The oldest article is found by the `MIN(history_id)` seek, stepping forward while the spool reports the record missing. The newest article comes from the `MAX(history_id)` seek.
- The section adds no work to filing, no lock that filing needs, and no schema change.

**Evidence.** A test that files, withdraws, and overwrites articles, then checks that `stats` reports the reference count after a refresh, and that the oldest article skips an overwritten record that is still referenced.

## T-11 · Metabuf rows in storage metrics

**Stories:** US-08 · **Prerequisites:** T-03, T-07, T-09, T-10

- The storage section groups files by metabuf and adds, for each metabuf, the sum of its members' articles, the oldest and newest article across them, its current member, and its ring horizon.
- Each file shows whether it is the current member, marked for automatic removal, or ready for removal.

**Evidence.** A test with a multi-member metabuf, one retired member marked for automatic removal, and a ring that has wrapped. It checks the metabuf totals, the current member, the horizon, and each member's state.

## Shared-code conflicts

These tickets touch the same files. Merge them one at a time, even where the dependency graph allows them to run in parallel:

| Area | Tickets |
|---|---|
| `storage.go`, `storage_rules.go` | T-01, T-02, T-03, T-04, T-09 |
| `storage_lifecycle.go`, `storage_commands.go` | T-02, T-05, T-06, T-08, T-09 |
| `article_admission.go`, `reader_post.go` | T-01, T-03, T-05 |
| `wrap_sweep.go`, `expiry.go` | T-07, T-08, T-09 |
| `internal/metadata` schema and migrations | T-03 |
| `internal/metadata` queries | T-06, T-07, T-10 |
| `metrics.go` | T-10, T-11 |
| `README.md` storage section | every ticket |

T-01, T-06, and T-10 can start in parallel. T-06 and T-10 both add metadata queries but in separate functions, so they conflict only at merge time.

## Notes

- Between T-01 and T-03, a multi-member metabuf writes only to its first active member. This is an intermediate state on the integration branch, not a release.
- The demo in `demo.md` is written after the final review, as the workflow requires. It is not a ticket.
