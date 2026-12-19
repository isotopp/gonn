# Fixes after the code review

The numbers are those of [code-review.md](../code-review.md). For findings 1 to 4, the new tests failed on `9eea703`. Code without tests grew by 87 lines.

## 1. An article that breaks the session

- `Take` returns deferred entries after all others, the one that has been due longest first. `Release` puts an entry back where it was, so a deferred one keeps its place.
- **What a broken streaming session left without an answer is offered alone the next time.** The peer may break at the `CHECK` already, so any of the open offers can be the cause. If they went out together again, the bad one would take the others with it each time. The delivery marks them (`Entry.Alone`), and `Take` returns a marked entry only if there is nothing before it, and nothing with it. With `IHAVE` the order is enough.
- An article whose body cannot be read, or that the article store cannot look up, waits for its retry. The session goes on.
- The limit of 10,000 counts all deferred entries, also due ones and those in delivery. At the limit, `Take` returns due ones only.

`TestABadArticleDoesNotHoldUpOthers` has the bad article first in the only segment, or in the newest with older ones behind it, while new articles arrive. It breaks at the offer or at the body, or cannot be read; with `IHAVE` and streaming; with one and four connections. All others arrive. With one connection, at most one session in this test ends without bringing any forward: the first, if the bad article comes first in it. If all that waits fits into one window and nothing new arrives, it is two, as in section 3 of the [demo](../demo.md): all were deferred at the same time, and the bad one is the oldest. After that it is behind the others. That costs two seconds, so it stays. With four, the test checks only that all arrive, because another connection may have taken the rest.

**The cost:** after any broken streaming connection, up to a window of articles (256) goes out one at a time on each connection. New articles still go before each of them.

## 2 and 11. Waiting articles past the window

A segment knows the time of its newest entry. `Waiting` takes the cutoff and leaves out segments that are past it. `internal/outbound` subtracts what is in transfer. `TestWaitingCountsTooManyInTwoCases` has both differences of US-05, for a paused peer. If the clock goes back, the hour can become up to two.

## 3. A segment that cannot be read

It is logged once as an error with its path, and the rest goes on, at a start, in `Take` and in expiry. `Purge` deletes it. Expiry deletes it an hour after the time in its name is past the window. The next append starts a new segment if it was the last. A restart tries to read it again. A lack of file descriptors still fails the call, which is tried again.

This holds for any error, also a wrong file mode, so after correcting the mode gonn needs a restart now. A directory that cannot be read, or a last segment that can be read but not written, fails as before and is tried again.

## 4. The clock goes back

The time of the segment's first entry counts, in both directions, and not its number.

## 7. Facts in several places

The hour and the size of a segment are in `peer-files.md`, and other pages link to it. The space of a queue is there and in chapter 6, where readers plan their disk. The handouts keep "batches of up to an hour", because their readers are other sites.

## 8, 9 and 10. Comments, a name, and a split

The order of locks is right in `internal/outbound/doc.go`. `offered` is `retryLater`, in the commit for finding 1. `writebatch.Do` is one function, and its tests call it.

## Results

| Run | Result |
|---|---|
| `make check PARALLEL=8` | passes |
| `go vet`, also for Linux and with `gonnfaults,gonnnosync` | passes |
| `internal/outbound` with `-race`, 6 times | passes |
| `TestABadArticleDoesNotHoldUpOthers`, 15 times | passes |
| Random series, 2 × 200,000 calls with `-race`, and as many without | pass |
| Opening a queue of a million entries | 0.24 s, as before |

The first long random run failed. The cause was the model in the test: after the clock went back, a new segment can get the name of a deleted one, and the model took the old one's time for it. The model is corrected, and it now lets the clock go back by up to two hours.

The tests did not run on Linux, and the relay was not measured again.
