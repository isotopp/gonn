# Code review of the data-out-of-etc epic

Reviewed on 2026-12-17: `3c06ebb..902d419`, T-01 to T-04. Two reviewers read it independently: against the project's standards, and against the stories and for bugs. Neither found a bug in the new code.

| # | Finding | Resolution |
|---|---|---|
| R1 | Both: the example for `--storage` in chapter 3 does not work with the systemd unit of the same chapter. `ProtectSystem=strict` makes the storage directory read-only | Fixed in chapters 3 and 15 and in the unit's comment. Not run under systemd |
| R2 | Both: chapters 1, 14 and 15, the glossary and the reference of the site directory still describe the old layout in places | Fixed. The glossary has an entry for the storage directory |
| R3 | Chapter 18 gives a missing volume as the cause of a message that only a wrong path can give | Fixed, with the message that a container without the volume printed |
| R4 | Tests write out `editSiteConfig` and a search for databases that exist as helpers | Fixed |
| R5 | The test of mismatched credentials takes its key from another subtest, so alone it passes for the wrong reason | Fixed |
| R6 | The report of T-03 lists two points as open that were settled before the merge | Fixed |
| R7 | Chapter 13: the new section stands between the two methods that the text announces together | Fixed |
| R8 | "file system" in the new messages, where gonn says "filesystem" | Fixed. Chapter 18 keeps its own spelling in its text |
| R9 | `outbound.QueueFiles` returns a map that both callers sort | Kept: a matter of taste, and both callers need only a line for it |
| R10 | Older than this epic: `Enqueue` reads `slot.store` after it has given back the slot's lock. If `peer remove` discards the queue at that moment, the daemon could panic | **Left alone** (operator, 2026-12-17): another session reworks the queues and will likely cover it. Confirmed by reading; 300 rounds against 8 writers did not trigger it |

The narrow race between a sync round and a discarded queue, in the [report of T-01](reports/T-01.md#open), was looked at again and is no worse than described there.
