# Cancelling and replacing your posts on \<site name>

*Operator: fill in the values in angle brackets and send this to readers with [Getting started](getting-started.md). See [chapter 10 of the handbook](../../handbook/10-readers.md#cancel-and-supersede).*

---

You can withdraw (**cancel**) a post, or replace it with a corrected version (**supersede**), for `<30 days>` after you posted it. Only the account that wrote the post can do this.

## How to cancel

Most newsreaders have a command for it:

- **Thunderbird**: select your post, then **Message**, **Cancel Message**.
- **The newsreader in the browser**: open your post and click **Take it back**.
- **tin**: select your post and press `D`.
- Others: look for "cancel", "delete article", or "withdraw".

The newsreader posts a cancel message, a short article with a `Control: cancel <message-id>` header. You can also write one by hand.

## How to supersede

Some newsreaders offer "supersede" or "replace": you edit the post and send it again. If yours does not, post the corrected version with this header added:

```text
Supersedes: <message-id of the old post>
```

The new post gets its own Message-ID and must follow the usual [posting rules](posting.md).

## What happens

- On this server, the old post disappears at once.
- The cancel or replacement is sent to other servers. Those that check `Cancel-Lock`, which most current servers do, remove the old post too. Some servers ignore cancels, and archives may keep the old post.

So a cancel limits how far a post spreads, but cannot guarantee it is gone everywhere. Think before you post.

In a **moderated group**, your cancel or replacement goes to the moderator by mail, like any post there ([Posting](posting.md#moderated-groups)). The old post stays until the moderator has acted on it.

## When it does not work

If the server answers `441 Posting failed: target has no active ownership for this account`:

- the post is older than `<30 days>`;
- you are logged in with a different account from the one that posted it; or
- your account was deleted and created again since; a new account cannot cancel the old one's posts.

A changed password does not matter: you can still cancel posts made before the change.

If you need a post removed and cannot do it yourself, write to `<contact>`.
