# Final review

Two agents that had not worked on the epic reviewed it on 2026-12-17, from `211121b` to `epic/reader-interface` after the merge of T-18, without what came from `main`. An [earlier review](review-first-merge.md) had covered T-01 to T-13. Neither found anything that had to be fixed before the merge into `main`.

## Standards

| No. | Finding | What became of it |
|---|---|---|
| 1 | The lock order in `cmd/gonn/daemon.go` lacked the locks of `readerapi`. No deadlock was found. | Fixed |
| 2 | The handbook described `503` `busy` without the rule of the second half of the places | Fixed |
| 3 | A line of the handbook and several comments described the parts as before their tickets were joined, or before the new article store | Fixed |
| 4 | Two functions cut the newest numbers from ranges | Fixed: one is left |
| 5 | `inRanges`, `unreadRanges` and `toRanges` in `readerapi` resemble functions in `userdb` | Left. An exported range type would join them. |
| 6 | `threads.Article.Context` and `threads.Thread.Subject` are used only by tests | Left. The app may show read articles for context. |
| 7 | Small repetitions: the extension of deadlines in `weblogin` and `webserver`, the check for control characters, `turns` and `attempts`, two equal test fixtures | Left |
| 8 | The glossary lacks web session, menu, rule and subscription of a reader, and says "management listener" where newer pages say "web listener" | Left, for the app's epic, which needs these words in its own texts |
| 9 | ADR 0001 does not name `readerapi` as a layer | Left |

## Specification

| No. | Severity | Finding | What became of it |
|---|---|---|---|
| 1 | Should fix | While a disk does not answer, posts sent again held all places of their user, also for reading, until it recovered | Fixed: the question whether a post was filed ends after a minute, and the wait for another attempt after two |
| 2 | Should fix | With a full disk, a rule that had expired more than 30 days ago made each menu fail, because reading the rules deleted it | Fixed: reading deletes nothing |
| 3 | Should fix | A thread rule misses a reply that names only the article it answers, if that one is no longer in the menu | Documented in the [reference](../../../docs/reference/reader-api.md#post-rules), see D-50 |
| 4 | Minor | A post stayed `unconfirmed` after its moderator had published it. The advice to use a new key would then have made a second one. | Fixed |
| 5 | Minor | Posts that gonn could not file or mail counted as refused, so the alert for web readers stayed silent | Fixed: they count as failed |

Each fix in this table has a test that failed before it.

**Read without a finding:** header injection, posting under another account or into hidden groups, cancels of others' articles, keys across accounts, CSRF, the order of stopping, removing an account during a post, notes of posts, session renewal, and what the interface expects of the new article store.

**Not looked at closely:** the load tests, `web/`, the handbook and the demo. Not run by the reviewers: whole suites, a daemon, a browser, a real proxy, Linux, a really full disk.

## Measured on the new store

The load of T-18 was measured again after the reviews. One greedy user still took most of the processors from the feed. Repaired with a limit for all menus together; the test failed without it. See [`load.md`](load.md#on-the-article-store).

## Final checks

At `70c5157`, with `main` at `7d9b035`: `make check` and `make test-race` pass, the INN comparison has 241 passed and none failed with the same 20 known differences, and the [demo](demo.md) gives the output it shows.

One `make check` before that had failed. The name of the test was lost. Under overload `TestWebPostReachesReadersAndPeersAndIsCancelled` failed in 5 of 12 runs, because it restarted gonn before it had noted the peer's answer. The test now waits, and failed in none of 12. Older tests with fixed time limits still fail when three suites run at once.

Not verified: Linux, a real browser or phone, a public certificate, a reverse proxy other than Apache, a quiet machine.
