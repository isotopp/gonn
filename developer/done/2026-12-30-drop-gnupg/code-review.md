# Code review

Reviewed on 2026-12-30: all of the epic since `8859e827`, by two axes, beside the [security review](security-review.md) of the check itself. Neither axis found a way to have a forged message accepted.

## Spec

| Finding | What became of it |
|---|---|
| **A refresh kept every signature that named the key, genuine or not.** Whoever publishes a copy could fill a key up to its limits, so that no later revocation fitted. | Mended. A refresh adds only what the key has signed, and each signature once, whatever stands in its unsigned part. |
| **A refresh added names that nobody had signed.** | Mended with the same change. |
| Chapter 16 did not say that an older gonn needs GnuPG again. | Mended. |
| The references still had the queue, and replies to messages that could not be checked now. | Mended. |
| `cannot be checked` was said to be the state if no key is on. | Mended: that is so only for a `newgroup` of a group that the site does not carry. |
| Limits for DSA keys, the proxy, and what happens to a `newgroup` with the check off were not in the handbook. | Mended. |
| A new key that was accepted is not refreshed. | Stays, and the handbook says it. |
| No test of a refresh with a revocation. | Stays. The test of `Join` has it with a made key; that of a key that comes with gonn cannot be made. |
| A flood of signed messages beside a feed was not measured. | Stays. A check takes 0.1 ms with the key of the Big 8. |

## Standards

| Finding | What became of it |
|---|---|
| An import, and each change of a key, read the keys again under the mutex of the daemon. A hostile key can take seconds. | Mended. |
| The lock of a refresh was missing from the documentation of the lock order. | Mended. |
| Left over from GnuPG: `Key.SubkeyIDs`. The refusal of a key that is there named only one way out. Two comments were out of date. | Mended. |
| `Set.with` took several keys, and always got one. | Mended. |
| A branch in `control_uncarried.go` for a missing checker cannot be reached today. | Stays, as a guard against a panic in the path of every article. |
| The version of a signature is told by the length of its trailer, and a prefix is built in two places. | Stays. |
