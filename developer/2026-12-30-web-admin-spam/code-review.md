# Code review of stage 3

Reviewed on 2026-12-30, by somebody else than the authors: T-01 to T-05 of the epic, up to `53e938e0`, by two axes: the standards of the project, and the [stories](user-stories.md) and [tickets](tickets.md). T-06 was still being built and is not covered. Each finding was checked against the code before it was mended. All of them were right.

## Bugs

| Finding | What became of it |
|---|---|
| **The number of hits above another limit counts too many as sure.** Hits that were pushed out of the list were all taken as above the lowest limit seen, also those from a time with a lower one: 1,100 above 20, where 100 is right. | Mended. For a check without a key they are unsure. For one with a key, only what the count of the oldest hit explains is sure. |
| **A check or a rule on `drop` without a buffer for `spam`, as after an edit by hand, goes unnoticed in the web** and cannot be mended there. | Mended. `spam.status` and `spam.settings` have `without_copies`. The page of the checks says it and makes the buffer, after a question. `/spam` and the attention list point there. |
| The count of an accept rule links to an empty list. | Mended: no link, and "gonn does not list what a rule accepts". |
| A flood that is counted over all sources links to the hits of its first sender only, or to none. | Mended: the link is by the check alone for `body`, `sender` and `host`. It does not lead to the row of the flood, since the statistics do not know which hits are its own. |
| After a drop that failed, the form still shows `drop`. | Mended. |
| Hidden characters are not marked in the question before a check drops. | Mended: it has the hits of the page. |
| Blank letters such as U+3164, U+115F and U+034F, U+2800 and variation selectors are not marked, neither in articles nor in patterns. | Mended, also for the details of control messages. In a pattern all are written out. What stays unmarked in running text is in the [security review](security-review.md) (N-6). The apps for readers and peers do not use this code. |
| **The place of an error in a pattern takes a try of the parser for each place with the same text,** up to 0.8 s and 1.3 GB, at each pause in typing. | Mended: about eleven tries. An example fell from 21 ms and 109 MB to 0.3 ms and 1.2 MB. Two checks run at once. Others wait up to 10 seconds, then get `busy`, and one whose browser gave up while it waited never begins. A check at work is not stopped, since the actions of the web go on without their request. |

Found on the way and mended: a `[` at the end of a range in a character class shifted the place of an unpaired parenthesis. At 375 pixels the new notice on copies had one letter in a line.

## Spec

| Finding | What became of it |
|---|---|
| The question before a rule drops does not say that peers and authors are not told, nor that a site with its own group `spam` keeps no copies. | Mended. Both questions have the same sentences, from `views/drop.tsx`. Only those that look at posts of readers say what a reader gets. |
| "The latest 100 of one flood" is wrong for rules, `crosspost` and `binary`. | Mended. |
| "N earlier" counts others too under a filter by peer or action. | Mended: it says so. |
| The attention list says "found by the check rule". | Mended: "found by a rule". |

## Standards

| Finding | What became of it |
|---|---|
| **Checks and rules drop in two ways, and the size of the buffer that somebody agreed to is checked before the lock.** | Mended. `spam.drop` takes the bytes agreed to, and refuses under its lock if the buffer has another size. The command passes what it asked, or `any` with `--yes`. A refusal is in the journal. Older commands and daemons make no buffer without a yes. |
| The drop of a check is a job, that of a rule is not. | Mended: both run at once. A buffer of 64 MiB took 19 to 26 ms on a Mac, and ADR 0002 has nothing against it. |
| The words for a source and a sender, `Trial`, `DropPlan`, the types of a hit, and two forms of a hit in the daemon are there twice. | Mended. |
| The list of checks is in Go and twice in the browser. A sixth check would be left out silently. | Mended: tests compare them. |
| `registerSpamChecks` is not beside the others. | Mended. |

No violation of the rule on versions of interfaces was found.

## Known, and left

- **A rule that was tried on the stored articles, and needs no buffer, is saved as `drop` without a question.** T-06 wants it so. Then nobody reads there that peers and authors are not told.
- **The field for a pattern does not mark hidden characters.** The list of the rules does.
- **The time for a buffer was measured on one Mac only.** On a slow disk the request takes longer, and the page waits.
