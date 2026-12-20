# Code review

The whole epic, from `3bd120bf`, reviewed on 2026-12-20 on two axes: the repository's standards and the approved [stories](user-stories.md), [tickets](tickets.md) and [ADR](adr/0001-one-service-that-switches-modes.md). Neither review found a hard violation or a missing requirement. `internal/apirecord` is unchanged.

| # | Axis | Finding | Resolution |
|---|---|---|---|
| F1 | Spec | The hashing slots for NNTP logins (4) and the greeting slots for refused connections (16) were per service, so a site had 8 and 32. With one service it has 4 and 16, and no report said so. | **Kept.** Each password check takes 64 MiB, and the 4 slots are there to bound that memory. Peers log in rarely and stay connected. Chapter 15 already says that NNTP logins share four slots. The changelog says so too. |
| F2 | Standards | Duplicated code: `siteFile.decode` checked for a second YAML document, which `loadSiteFile` had already refused. | Removed from `decode`. |
| F3 | Standards | Duplicated code: the loop over the old keys appears three times in `toVersion2`. | Left alone. The three loops do different things, and the function reads top to bottom as the US-07 table. |
| F4 | Standards | Divergent change: `version.go` mixes the migration steps, the YAML comment handling and the refusal of removed variables. | Left alone. All three serve the change of format, and splitting a 500-line file isn't worth a round of churn now. |
| F5 | Standards | `modeReaderCommand` is a table entry without a `run`, which HELP prints where the mode's table has its `MODE` row. | Left alone. Both tables have a `MODE` row, and the tests of HELP cover both modes. |
| F6 | Standards | Three names for one flag: `readersOn`, `readerEnabled()`, `readerModeSessions()`. | Left alone. Naming only. |
| F7 | Spec | When both version 1 addresses are set and differ, the reader's wins even if `reader.enabled` was off, so the peers of a transit-only site with reader addresses set move to an address nothing used to serve. | **Kept as approved.** The operator chose the rule on 2026-12-20. Chapter 16 says to check the four old addresses before upgrading, and the migration logs the address it dropped. |
| F8 | Spec | `GONN_MAX_SESSIONS` isn't doubled, because variables can't be migrated. | Kept. Chapter 16 says so. |
| F9 | Spec | A version 1 file that already has an `nntp` key next to the old keys is refused. | Kept. It's the case US-07 describes as one where the migration can't decide something. |
| F10 | Standards | Outbound delivery now follows `nntp.enabled`, so a version 1 site with readers only starts its outbound queues. | Kept. A site without peer accounts has no outbound peers, as US-01 says. |

After F2, `make check` passes.
