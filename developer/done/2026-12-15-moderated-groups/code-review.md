# Code review: moderated groups

Two independent reviews of `main...63bef97` on 2026-12-15, one against the repository's standards and one against the stories and tickets, both also looking for bugs. Neither found a security problem, a race or a lock held during the mail.

## Fixed

| Finding | Change |
|---|---|
| `Approved: (Moderator) mod@example.net` was refused: Go's parser does not take a comment in front of an address | `ValidMailboxList` takes comments out first |
| After a change of the wall clock, the `441` of a post limit named a wrong time, though the counting was right | The time comes from the same monotonic difference as the count. No test: a test clock cannot step apart from the monotonic one. |
| A post that cannot be mailed at all takes no slot of a limit, so one account could fill the log | Such posts are logged at most once a minute; the counter has them all |
| `Proto.Inject` changed the header of the post it was called on | It works on a copy |
| `Reservation.Release` took kinds, and `Counter.Accounts` existed, only for tests | Removed, and moved to a test file |
| The list of what holds the daemon's mutex left out `mail check`; some comments were not wrapped | Corrected |
| Handbook: an old error text in chapter 7, post limits not mentioned | T-10 |

## Left as it is

- **A cancel forwarded to a moderator** can be posted back only by the account that posted the target, within the withdrawal window. In a moderated group that is the moderator who approved the article, so the normal case works. The user decided on 2026-12-15 to leave the rest, such as a second moderator's account.
- **A peer's cancel of an article in a moderated group** that names only unmoderated groups needs no `Approved`. RFC 5537 section 5.3 looks only at the cancel's own `Newsgroups`, and this is older than the epic. Articles posted at gonn have a `Cancel-Lock`, which such a cancel would have to match.
- **`LIST MODERATORS` shows the patterns of groups an account may not see.** RFC 6048 wants the list as it is. An operator can use a general pattern for private groups.
- **Smells:** the four results of `commitReaderPost`, two places that write the header of a mail, and the positional arguments of `user.add` and `group.add`. None causes a fault, and each fix would touch more than it improves.
- **Test clocks:** no test mixes a fixed clock with real dates. The reviewer read every use of `time.Now` beside a fixed clock; no run with a shifted clock was made, as agreed.

## Checks

`make test-race` passed on `63bef97`, in 5 minutes. The checks after the fixes are in [`tickets.md`](tickets.md).
