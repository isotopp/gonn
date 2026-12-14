# ADR 0001: Sequential metabufs over file-addressed cycbuffs

**Status:** Accepted, 2026-12-10

## Context

A storage rule names one cycbuff, and each cycbuff is one preallocated file (`<name>.cycbuff`, [storage.go](../../../../storage.go)). Operators cannot grow a destination or retire one of its files without rewriting rules ([user stories](../user-stories.md)).

Three properties of the current code shape the design:

- A storage token names a file by its random 16-byte ID, not by a configured name ([spool.go](../../../../internal/spool/spool.go)). Metadata indexes `token_buffer`. Retrieval looks the token up across all open files.
- Expiry, the wrap sweep, per-file statistics, and the retire, drain, and remove commands all work per file.
- The wrap sweep pages through a file's references in `history_id` order and stops at the first one still present ([wrap_sweep.go](../../../../wrap_sweep.go)). This assumes that filing order follows spool position.

INN offers two metabuf modes. `SEQUENTIAL` writes one cycbuff until it wraps, then moves to the next, and marks the current one in its header. `INTERLEAVE` sends each article to the next cycbuff in round-robin order.

## Decision

### A metabuf is a routing layer, not a storage format

A metabuf is a named, ordered list of member cycbuffs in `storage.yaml`. Rules name metabufs. Each member stays an independent spool file with its own ID, cursor, writer lock, and flusher. Tokens, the spool format, and the `articles` table do not change. Retrieval, expiry, the wrap sweep, and statistics keep working per file.

Metabuf and cycbuff names are separate namespaces. A configuration without a `metabufs:` section loads with one single-member metabuf per cycbuff, named after it, so existing rules resolve unchanged.

### Writes are sequential, one capacity per turn

A metabuf writes every article to its current member. When a member becomes current at write position `s`, its turn ends at `turn_end = s + capacity`. Positions in gonn only increase, so this is a single number. Before a record of size `n` is written, if `end + n > turn_end`, the next active member in list order becomes current first and the record goes there. A member therefore only ever overwrites its own previous content, oldest first, and never a record of its current turn.

This replaces the first version of this decision, which ended a turn at the file's physical wrap, as INN does, and kept the record that crossed it in the current member. T-03 found that this crossing record can overwrite the first record of the same turn. That record is about one ring cycle newer than the oldest article in the metabuf, so the ring horizon below would jump forward by a whole cycle.

The result is one ring with the combined capacity of the active members, overwritten oldest first. Only the current member overwrites anything.

### The current member is kept in the metadata database

A `metabuf_state(metabuf, member, turn_end, horizon)` row records the current member, the end of its turn, and the ring horizon described below. The current member and turn end are written once per switch, before the first write to the new member.

A missing, stale, or invalid current member is harmless. A member whose write position has passed `turn_end` hands off on its next write. A row naming a member that has left the rotation hands off to the next active member in list order, as retirement does. With no other usable row, the metabuf starts a fresh turn in the first active member. Either new turn ends one capacity past the member's write position. In the worst case this changes which old articles are overwritten next. It never makes a token resolve to the wrong bytes, because the spool already guarantees that. A lost horizon starts again at zero, so retired members fall back to the posting cutoff until the ring overwrites something new.

The row is not kept in `storage.yaml`, which is operator configuration with draft, sync, and `reload` equality checks. It is not kept in the spool header either, which would mean changing the file format and scanning every member at startup to find the current one.

### Membership changes act at the write point

- **Add:** a new member goes into the list directly after the current member and becomes current as soon as the sync activates it. New capacity is used at once, and no retained article is overwritten until the new member has been filled once. The previous current member's unwritten remainder waits for its next turn. That turn again covers one full capacity, so it overwrites the remainder first, then the part written before the add, still oldest first.
- **Retire:** the member leaves the rotation. If it was current, the next active member becomes current at once. Retiring the last active member still requires redirecting the rules that name the metabuf.
- A filing that loses a race with retirement retries in the new current member instead of deferring.

### Articles never move, and retired members follow the ring horizon

An article stays in the file it was filed in until it is overwritten, ages out, or is force-expired. Nothing copies or moves stored articles.

Each metabuf records a **ring horizon**: the highest `history_id` among the articles its members have overwritten. `history_id` follows filing order across all files. The wrap sweep and expiry advance the horizon whenever they clear a reference because the spool reports its record overwritten, in an active or a retired member: a retired member receives no writes, so it overwrote the record while it was still active. Clears for withdrawals, drains, the posting cutoff, or the horizon itself do not advance it. (Amended in the final review: the first text counted only active members, so a member retired after overwriting a record and before the next sweep lost that overwrite from the horizon.) The horizon is kept in the `metabuf_state` row, so it survives restarts.

In a sequential ring, articles are overwritten in filing order. An article in a retired member filed before the ring horizon would therefore already have been overwritten if its file were still in the rotation. A retired member empties in one of two ways:

1. **Passive:** an article becomes unavailable once it was filed before the ring horizon, or once it passes the posting cutoff, whichever comes first. The wrap sweep applies the horizon on every pass, so retired members shrink at the pace of the ring. The posting cutoff covers a ring that has not wrapped yet and a metabuf with no active member left.
2. **Drain:** force-expires every article now and clears the references. `drain` is the only force-expire command.

Readers therefore never see a retired member keep an article older than one the ring has already dropped. Replacing a file comes down to adding the new member, retiring the old one, and setting it for automatic removal.

### Removal is explicit, scheduled, or bulk

A cycbuff is **ready for removal** when it is retired and no `articles` row references it. `remove` deletes one ready file. `remove --automatic` deletes it now or records an `auto-remove` mark in its `storage.yaml` entry. Gonn then removes it after the wrap sweep, expiry run, or drain that makes it ready. `cleanup` removes every ready file. All three use the existing crash-safe rename-and-manifest removal path.

## Consequences

- No spool, token, or article schema migration is needed. The only schema addition is the `metabuf_state` table.
- Articles stay where they were filed, so the wrap sweep's assumption that filing order follows spool position still holds.
- A metabuf has one writer lock, the same throughput as a single buffer today. Sites that need more parallel writing split their groups across several metabufs with rules.
- Retention is age-ordered across the whole metabuf, retired members included. One exception: after an add, the previous current member's remainder outlives newer articles in the next member until the rotation returns to it.
- Retiring a member shrinks the metabuf's retention by that member's share as soon as the ring moves on. Operators who want to keep retention add a replacement before they retire.
- Operators gain `storage metabuf add|remove`, `buffer add --metabuf`, `buffer remove --automatic`, and `buffer cleanup`. `buffer list` groups files by metabuf.

## Alternatives considered

- **Interleave weighted by capacity.** This spreads write and sync load across files, and every member wraps at about the same time. It was rejected for now. Sequential matches INN's behavior and keeps retention strictly age-ordered. That ordering is what makes the ring horizon meaningful: with interleaving, members overwrite articles of different ages at the same time. Interleave could be added later as a per-metabuf `mode` without changing the format.
- **Plain round-robin by article, as in INN's `INTERLEAVE`.** With members of unequal size, each member would keep articles for a different length of time.
- **One large spool file per metabuf, made of several extents.** This would change the token and the file format, and retiring a single extent would be much harder.
- **Keeping the current member in the spool header, as INN does.** This needs a format change and a scan of every member at startup. The metadata row is simpler and safe when lost.
- **Evacuating a retired member by copying its articles into the active members.** This keeps articles available, but every copied byte displaces the oldest byte of the ring. It needs a token compare-and-swap, a sync before each swap, resumable batches, a capacity check, and a wrap sweep that no longer relies on filing order. Rejected: an article is never copied. It ages out or is force-expired.
- **Expiring retired members only at the posting cutoff, as today.** The posting cutoff is unrelated to the ring's retention, so a retired file would keep articles far longer, or drop them far sooner, than the active members.
- **Letting the current member finish its turn before an added member becomes current.** This keeps strict age order, but the new capacity would stay unused until the current turn ends, which can take a long time on a large file.
