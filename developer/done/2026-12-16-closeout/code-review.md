# Code review: closeout

Two independent reviews of the code in `29e0c1c..e1cb7be` on 2026-12-16, one against the repository's standards and one against the stories and tickets, both also looking for bugs. Neither found an article lost, offered twice at once or held for ever, nor a race. The documentation has its own review, [`docs-review.md`](docs-review.md).

## Fixed

| Finding | Change |
|---|---|
| A connection that broke within a minute after the peer had refused a further one shortened that minute to two seconds, so the refused one was tried again early | The two waits are separate. A broken connection is replaced after two seconds, up to the number that were open when the peer refused; more wait for the minute. `TestBrokenConnectionIsReplacedAfterRefusal` |
| An article too large for the buffer whose turn it is went into history for good, though another buffer of the same metabuf could hold it | It is rejected, but not remembered. It is remembered if no active buffer of the metabuf can hold it. `TestFileForgetsArticlesAnotherBufferCouldHold` |
| The log said `additional outbound connection refused` also for timeouts and TLS errors, which points at the wrong cause | `additional outbound connection failed`, also in the handbook |
| `settle` in the outbound tests slept, so on a loaded machine a check that nothing happens could pass before delivery had looked | It waits until delivery has taken ten ticks |
| The rule for small `IHAVE` batches was written three times | `smallBatches` |
| Comments: who owns the fields of `peerDelivery`, when `waitingSince` is zero, which decisions are final, what `TestFencesHoldForAllConnections` covers, and "cycbuff" for a buffer | Corrected |
| `PeerStatus.Text` hid a line inside the value of another | A value of its own |

## Left as it is

- **`CAPABILITIES` lists `NEWNEWS` before the login.** US-02 says after it. gonn lists `HDR`, `OVER` and the other reading commands on the encrypted connection before the login too, and an exception for one of them would be odd. The command itself answers `480` until then.
- **A `NEWNEWS` reply that takes longer than 30 seconds is cut off**, as T-04 decided and the handbook says. Every long reply to a reader has this limit.
- **More than the stories asked for:** open connections in `gonn stats`, the alert `GonnAdmissionStopped`, the two bugs fixed by T-06, and the TLS options and path identities in the short form of `peer outbound set`. All are small and wanted.
- **Smells:** `serve`, `connect` and `deliverBatch` work mostly on the connection but are methods of `peerDelivery`; the short form of `peer outbound set` sends empty arguments for what stays; `article.Fault` has four values, of which the code outside tests asks for one. None causes a fault, and each fix would touch more than it improves.

## Checks

The refusal tests ran 40 times and the outbound package 5 times with `-race`. The checks of the merged result are in [`tickets.md`](tickets.md).
