# Review before the first merge

An agent that had not worked on the epic reviewed T-01 to T-13 on 2026-12-16: the first-parent history from `211121b` to `72280e6`, without the article-store merge.

| No. | Severity | Finding | What became of it |
|---|---|---|---|
| 1 | Must fix | Over HTTP/2, a web login that waits 15 s or longer always failed. With 9 wrong passwords anybody could keep a named user out. The peers' login in `main` has the same defect. | Fixed: `internal/weblogin` moves the deadlines before the wait. Test over HTTP/1.1 and HTTP/2. |
| 2 | Should fix | With a full disk, readers were shut out once the hourly time of their session was due. | Fixed: the time is optional; a failure is logged. |
| 3 | Minor | Two devices marking at once could leave a crosspost read in one group and unread in the other. | Fixed: calls of one account to `POST /marks` take turns. |

Each test failed before its fix. Nothing was found in access to hidden groups, sessions, CSRF, proxy addresses, article content, file names, locks, or changed NNTP replies. The moved NNTP code was compared line by line with the version before T-03.

**Not reviewed:** the TypeScript in `web/`, the `menu-load` test, the vendored `golang.org/x/text`, T-14 and later tickets. The tests and reports were only skimmed. Nothing was run on Linux, in a browser or behind a real proxy.
