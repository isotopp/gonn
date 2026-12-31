# Code review: tests

Reviewed on 2026-12-31: `b22a324a` against `work/refactoring`, by somebody who had written none of it. **No wrong expected value, no flaky test, one medium finding.** All were fixed in `0198b439`, except as noted.

| Finding | Result |
|---|---|
| Medium: the page of rules said that each format on disk has a file made by a release. The databases and the header files have none | **Fixed:** the page says which have one. The rest is a gap that stays |
| The test of injection held the order and the folding of the fields that gonn adds | **Fixed:** it compares them by name |
| Two tests wait for a short real time to show that nothing happens | **Kept,** with a comment. A slow machine can hide a fault there, but reports no false one |
| Three messages did not say what was wanted | **Fixed** |
| The file of a queue could not show which number in the progress is which | **Fixed:** one more test |
| No test noticed if the sweep of overwritten articles never ran in the daemon | **Fixed:** a new test with a clock of its own |
| Comments and one name in the storage tests promised more than the tests did | **Fixed** |
| A wait without an end | **Fixed:** it gives up after a minute, with a message |
| No test noticed if the Back key did nothing | **Fixed.** What happens when another window changes the draft, or the page closes, still has none, and the file says so |

Each new test was seen to fail with the code broken.

## Found right

- Expected values against RFC 5536, 5537, 8315 and 9580.
- No case was lost when tests moved or became tables.
- The new and moved tests ran 30 times, most also with the race detector, on two processors beside four busy loops: no failure.
- 10 of 12 renamed private names broke no test, nor did a rewritten parser.
- The suite takes as long as before: 71 to 82 seconds, and 68 to 87 on `work/refactoring`.

## Not checked

Linux. Mutations of packages other than article, withdrawal, loginguard and peerqueue.
