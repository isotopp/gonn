# Decisions for later review

The operator is away while the epic is finished. These are the instructions, and the decisions made without the operator. Each one says what it would take to change it.

## Instructions (operator, 2026-12-16)

- Run the epic to its end without asking. Record decisions here for later review and patching.
- T-08 is approved whatever it measures. Its result goes into the final summary.
- Merge the finished epic into `main`. Pushing was not mentioned, so nothing is pushed.
- Keep all worktrees and branches for patching. Clean nothing up.

## Decisions

| # | Ticket | Decision | Why | To change it |
|---|---|---|---|---|
| 1 | T-05 | The window of US-04 and its eight extra days count from the arrival of an article | History is kept by week of arrival | Another layout of the history, so a new ADR |
| 2 | T-05 | An ID past the window may be forgotten together with its body, not only at the next expiry | Admission refuses the article by its date anyway | Keep the entry until the next expiry, in the store's expiry |
| 3 | T-03 | Every background error of Pebble sets `failed`, except cancelled compactions and too many open files | Otherwise writers stall while the state says `running` | The event listener in `internal/pebblefs/options.go` |

The worktrees and branches of T-01, T-02 and T-06 had been deleted after their merges, before the instruction to keep them. They were restored from the same commits.
