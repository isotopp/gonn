# Code review of stage 1

Reviewed on 2026-12-30: all of the epic since its start, up to `06fbf18f`, by two reviewers who did not write it. One went by the standards of the project, the other by the [stories](user-stories.md) and [tickets](tickets.md). The [security review](security-review.md) was before that.

## Standards

| Finding | What became of it |
|---|---|
| **A stranger who guesses at the name of an admin keeps that admin out.** gonn makes each login for the name wait up to 30 seconds, and the app gave up after 30. The readers' app had the same fault. | Mended. All three apps wait 60 seconds for a login, as the one for peers did. |
| The overview gives up after 5 seconds, while gonn could take 6 if all its disks hang. | Mended: gonn takes 4 at most. |
| ADR 0001 says that a session ends when the account changes. Another access leaves it, and counts at once. | The ADR says so now. |
| ADR 0002 says that each call is an action, and that replies pass as they are. Some data has no command, and read-only accounts get less. | The ADR says so now. |
| `Fact` was there twice. | One is left. |
| The texts of some charts, the names of series and the reserve of 10 MB are in several places. | Left. A test compares the names of series with those of the metrics. |
| The type of the function that reads the history is written out nine times. | Left. |
| The schema of `metadata.sqlite` is migrated, though there are no old sites to care for. | Left: T-02 asks for it. |
| Only tests use the dialog `Confirm`. | Left: stage 2 uses it. |
| A failed answer with statistics for a peer is logged as `manage peer subscription`. | Left. The reference explains it. |

No violation of the rule on versions of interfaces was found.

## Spec

| Finding | What became of it |
|---|---|
| **With more than about a hundred peers, those that take nothing are the first to lose their warning,** since the history leaves out the peers with the least traffic. | Mended. Every peer keeps the four series that the warnings look at. |
| Chapter 20 says that read-only accounts see all of `gonn stats`. | Mended. They see less since the security review. |
| No `demo.md` and no entry in the changelog. | They come after this review. |
| A peer's change of its own subscription is not in the journal. US-03 says "each action that changes something". | Left. The journal is for what the operators of the site do, and the handbook says what is not in it. |
| The lockout is asked for again after a wait, for all logins on the web. | Left. It is the mend of S-2, and in the changelog. |
| Planning documents of the spam filter come along. | They are the same commits as on its own branch, so nothing is there twice. |
