# Code review of the append-queue epic

Reviewed on 2026-12-17: `9f2969a..790794d`, by two reviewers who had not worked on the code. One compared it with the standards of the repository, the other with the stories, the ADR and the tickets. Both checked their findings against the code, and the second with throwaway tests.

## Spec

| # | Finding | Weight | Resolution |
|---|---|---|---|
| 1 | **An article that breaks the session stops the delivery of all behind it in its segment.** When the peer drops the connection at one article, or its body cannot be read, the article is deferred for two seconds, and the worker waits as long. The article is then due, and `Take` returns due entries before unread ones. So it goes first and breaks the next session too. In a test, 0 of 21 other articles arrived in 30 sessions, where `9f2969a` delivered all 21. US-02: a deferred article "does not hold up others". | high | Fixed. Deferred articles come after all others, and what a broken session left without an answer is offered alone. |
| 2 | **Entries past the queue window count as waiting for up to a day,** and not for an hour as US-05 allows: only the daily expiry removes them if the peer is paused, or down with a long backlog. The documents repeat the hour. | medium | Fixed. Segments that are past the window no longer count, also for a paused peer. If the clock goes back, the hour can become up to two. |
| 3 | **A segment that cannot be read blocks the whole queue after a restart,** and `peer purge` and `peer remove` fail too. While gonn runs, expiry never deletes such a segment. US-04: "I can always empty one". Chapter 17 is wrong for this case. | medium | Fixed. Such a segment is logged once and left out. Purge deletes it, expiry does so by its age, and a restart tries it again. |
| 4 | **After the clock went back, no new segment starts** until it has caught up or 4 MiB are reached, so new articles queue behind the backlog. ADR 0001: a new segment starts when the current one "is an hour old". | low | Fixed. The time of the segment's first entry counts, in both directions. |
| 5 | US-03 names a Linux power-loss trace, and there is no automated one. | gap | Accepted. [T-07](reports/T-07.md) has a trace made by hand. A test would need `strace` and much time for little. |

No scope creep was found. The second reviewer found the concurrency of the queue, its crash windows, the full disk, the life of an attempt, the removal of peers, and the start and stop of the daemon right.

## Standards

| # | Finding | Resolution |
|---|---|---|
| 6 | The documents changed in T-08, and not in the commits that changed the behavior (`docs/README.md`). | Accepted: the approved plan has them as a ticket of their own, and all is merged at once. |
| 7 | Some facts are stated in several places: the hour of finding 2, the size of a segment, the space of a queue. | Fixed, but for the space of a queue: chapter 6 keeps it, as readers plan their disk there. |
| 8 | Comments that are not true: the order of locks in `internal/outbound/doc.go`, and what `retry` holds in `delivery.go`. | Fixed. |
| 9 | `offered` in `delivery.go` is also called for articles that were not offered. | Fixed: it is `retryLater`. |
| 10 | `writebatch` keeps a split of `Do` that only tests use. | Fixed. |
| 11 | `Queue.Waiting` only subtracts the number that its caller gives it. | Fixed: the caller subtracts. |
## After the fixes

The fixes were merged in `101a778`; [their report](reports/review-fixes.md) has the details. For findings 1 to 4, the new tests failed before the fix.

- `make check` passes on a Mac. The tests of the queue, the delivery, the write batches and the faults pass on Linux (x86_64, XFS).
- The relay load of [T-07](reports/T-07.md), three runs in turns on the same server, medians: accepted with one peer 20,413 articles/s at `9f2969a` and 51,553 now; until the peer has all 4.91 s and 2.73 s; CPU time 23 s and 18 s. The limits of US-01 hold.
- The image of `790794d` passed `TestImage` on Linux. The release builds and tests it again.
