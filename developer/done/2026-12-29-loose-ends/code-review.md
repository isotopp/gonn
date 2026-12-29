# Code review

The four code tickets, T-01 to T-04, reviewed on 2026-12-29 on two axes: the repository's standards, and the approved [stories](user-stories.md), on a branch that has all other epics of that day. The review compared the 156 rows of the [log messages page](../../../docs/reference/log-messages.md) with the code, and read the code around those with `WARN` and `ERROR`. T-05 changes documents only; its [report](reports/T-05.md) lists what went where.

## Fixed

| # | Axis | Finding | Resolution |
|---|---|---|---|
| F1 | Spec | A row told the operator to set up a peer again, to keep a queue that was left. That deletes the queue. | It says how to keep it, and warns. |
| F2 | Spec | A row told the operator to decide on a control message. If the reason was an edited `groups.yaml`, that would undo the edits. | It says to run `gonn reload` first. |
| F3 | Spec | A row sent the operator to repair a user database that may only lack disk space. | It says to read the error first. |
| F4 | Spec | Seven more rows were incomplete: too many open files, a revoked key, a missing `MODE READER`, and others. | Corrected. |
| F5 | Spec | `streaming article transfer deferred` said `error=<nil>` when gonn had put the offer off. | It names the cause. |
| F6 | Standards | The test that finds log calls and replies in the source left some forms out in silence, and was large. | It has a strict rule now, and all else is an error. See [review-fixes.md](reports/review-fixes.md). |
| F7 | Standards | A test of the order of fresh articles failed under load. | gonn was right. The test looks at one connection at a time now. |
| F8 | Spec | Found by the last run with a real GnuPG: since the unknown-groups epic, a signed message with an unknown key, for a group that is not carried, was not counted. | It counts again, as [Metrics](../../../docs/reference/metrics.md#control-messages) says, and a test shows it without GnuPG. |

## Kept

| # | Axis | Finding | Reason |
|---|---|---|---|
| K1 | Spec | A `TAKETHIS` without a valid Message-ID counts nowhere, also if its article is too large. | It is a syntax error, not a transfer. [Metrics](../../../docs/reference/metrics.md#deferred-offers) says so. |
| K2 | Spec | Commands overwrite edits of `groups.yaml` that are not loaded. | That was so before, for every such command. It is on the [list of future work](../../future-work.md). |

## Known limits

- The test that reads log calls has a list of six calls that it does not follow. A new field there must be added to the list by hand.
- No test checks that the meanings on the log messages page are right.
