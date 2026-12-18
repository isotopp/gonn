# Code review of the handbook for readers

An independent review of `99238ae..c31a026` found 18 faults. Each was checked against the code before it was fixed; none was wrong.

| # | Finding | Result | Commit |
|---|---|---|---|
| 1 | What is kept of a reader's posts: only "which account, 30 days" | Right. Added the Message-IDs of the newest 2,000 posts (`readerapi/rulebook.go`, `userdb`), and the log lines of posts to moderators (`reader/forward.go`) and over the limit (`postlimit.go`), in chapter 3, the handout and both filled-in handouts, as in chapter 15. | `a8adcde` |
| 2 | "Successful logins: No" for the browser | Right: sessions keep when each device logged in and was last used. Corrected. | `a8adcde` |
| 3 | A Message-ID from a program is kept and can name the computer | Right (`article/injection.go`). Said, with the advice to check the first post in a test group. | `a8adcde` |
| 4 | tin and Thunderbird steps do not set the name first | Right. tin's steps set `mail_address`; trying it showed that tin then writes a `Sender` header with the real user and host, which chapters 2 and 3 now say. Thunderbird's steps use its own names. | `a8adcde` |
| 5 | The `.newsauth` recipe leaks the password | Right. Now `umask 077`, `read -rs` and `>>`. | `a8adcde` |
| 6 | "Only what you read is marked read"; closing a page | Right (`reading.ts` `finishVisit`; no leave on close). The newsreader's pages and the chapter on rules say both. | `992c508` |
| 7 | Back after a link in the same tab loses the menu page and the article | Right. Decided by the operator: the history entry keeps them, tests first (`flow.test.ts`), `recall.ts`. Seen in the browser on page 3 of 4 and while reading. T-06's report and the demo were corrected. | `adcb025`, `f691a67` |
| 8 | Evidence for tin with TLS, tin's supersede, Thunderbird | tin `-T` tried again: this tin has no TLS. Supersede tried and works. Thunderbird not tried; its names were checked against its English texts. | `a8adcde`, `f691a67` |
| 9 | The keys test lets malformed rows and twice-used headings pass | Right. Fails on them now, takes the labels from the app, and checks the keys in the tables of the other pages. | `3efee2a` |
| 10 | A plain connection to the TLS port | Right: the site waited 10 s and closed it without a word. Added. | `a8adcde` |
| 11 | "Wait some days" against the app's "ask him, or post it as another article" | Right. The page now says what the app says. | `a8adcde` |
| 12 | Space ends a search only on its last page | Right (`app.ts`). Corrected. | `992c508` |
| 13 | Kept articles stay unread with "Mark all as read" too | Right (`catchup.ts`). Corrected. | `992c508` |
| 14 | A preview marks nothing | Right. Said. | `992c508` |
| 15 | The moderated hourly limit's message; logins slowed by username, count lapses after 10 min | Right (`postlimit.go`, `loginguard.go`). Added. | `a8adcde` |
| 16 | No link to the pages of the site's own version | Added: `blob/<version>` beside `blob/main`. | `09343fb` |
| 17 | The help link has the text's colour and the browser's focus ring | Right. Accent colour and the app's outline; no new class. | `4187e18` |
| 18 | UTC, KiB, binaries; the time zone in `Date` | Explained; `Date` from a program keeps its time zone (`article/injection.go`). | `a8adcde` |
