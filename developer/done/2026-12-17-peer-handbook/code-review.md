# A handbook for peers: code review

Reviewed on 2026-12-17: `9f2969a..be7ab7f`, against the approved [user stories](user-stories.md) and [tickets](tickets.md). The coordinating session reviewed it, not the author. It read the example program, the changes to the app, `internal/handbooks` and `docs/embed.go`, the handout, and all pages but [How your feed is chosen](../../../docs/peer/01-how-your-feed-is-chosen.md). It looked at the start page, the client guide and the app's login page in the built-in browser.

| Finding | Result |
|---|---|
| `gonn-feed.py` ended with 5, "try again later", after a redirect or another answer that it does not expect. The systemd unit in the guide counts 5 as a success, so nobody would have noticed. The [guide](../../../docs/peer/client/03-errors.md) says to stop and tell a person. | Fixed in `3c4378f`: it ends with 4. Checked by a script for 204, 302, 400, 401, 500 and 502. There is no lasting test for it. |

`make check` passes after the fix.

## Not checked

- Help in a new tab while a draft is in the app, in a normal browser. The built-in browser opens it in the same tab.
- US-02 with somebody who does not know gonn.
- The guide on Linux, with the systemd units and the cron line.
- A real INN.
