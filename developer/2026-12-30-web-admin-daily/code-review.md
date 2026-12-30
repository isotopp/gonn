# Code review of stage 2

Reviewed on 2026-12-30: all of the epic since its start, up to `7ad2fe6d`, by two axes: the standards of the project, and the [stories](user-stories.md) and [tickets](tickets.md). Each finding was checked against the code before it was mended. All of them were right.

## Bugs

| Finding | What became of it |
|---|---|
| **The journal does not say which groups a `checkgroups` in the browser changed.** Its entry had the Message-ID and numbers, so `gonn admin log --about` never found a removal, and after a break-in nobody could tell which groups to add again. | Mended. The action names the chosen groups, removed ones first. `group apply` has them in that order too: its script adds before it removes, so 20 additions hid the removals. An entry still holds 20 names. All removed groups are in the log, as `groups removed`, for both. |
| Before a removal by a control message, the page said that new articles in the group are not kept. They go to the group junk or are rejected. | Mended. Both pages have the text of the daemon, and a test compares them. |
| `gonn peer outbound set X --paused=false` reports success and does nothing. | Mended, also for legacy feeds. The daemon refuses it and names `gonn peer resume`. |
| On the pages for a new reader and a new peer, "There is one already" stays while another name is tried. | Mended. |
| After an edit of `storage.yaml` was undone, the next one that holds up a removal gets no warning. | Mended. |

## Spec

| Finding | What became of it |
|---|---|
| Two chapters say that a command sets the queue window of a peer. | Mended. It is an edit of `identity.yaml` and a reload. |
| US-01: an unsigned message looks like one whose signature cannot be checked. | Mended. It has a mark of its own and no frame. |
| US-01: the list lacks what `gonn group control list` has: the reason or key of a signature, the proposed description, the warning about a new hierarchy, and the `checkgroups` applied last. | Mended. At 375 pixels the page does not scroll sideways, only the table in its frame, as before. |
| US-06: removing a login of a peer's staff does not name the peer, and does not want its name typed. | Mended. |

## Standards

| Finding | What became of it |
|---|---|
| `Fact`, the plural of a noun, two sentences about forms, and the copying of a text are in several places. | Mended. Copying a new password now selects it if the browser refuses. |
| The command of a change in a `checkgroups` is a plain string. | Mended: a type with four constants. The parser of `group apply` keeps its own words, since it reads what people type. |
| ADR 0002, point 1: `adminapi` knows something about peers and accounts, in `setPathIdentities` and `findReaders`. | Left. The ADR has both as exceptions, with the reasons. |
| `Part` and `Edit.save` with `SaveButton` are two ways to save a form. | Left. They differ in where an error stands, in who tries again when gonn is busy, and in whether other forms of the page wait. One routine for both would change both kinds of page. |

No violation of the rule on versions of interfaces was found.

## Known, and left

- **Junking a hierarchy** compares the names that the page showed just before the action, not under its lock (T-06). A proposal that comes in between is junked with the others.
- **`gonn admin log --about` finds only the 20 names of an entry.** For a larger change, search the log for `groups removed`.
