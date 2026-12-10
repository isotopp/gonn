# Posting on <site name>

*Operator: fill in the values in angle brackets and send this to readers with [Getting started](getting-started.md). See [chapter 10 of the handbook](../../handbook/10-readers.md#posting).*

---

## Where you can post

You can post to a group when all of these are true:

- you can read it (your account allows it, and the server carries it);
- it is not moderated;
- your post names at most `<5>` groups in total.

If any group in your post breaks a rule, the whole post is refused. Your newsreader shows a message starting `441 Posting failed:` with the reason:

| Message | Meaning |
|---|---|
| `posting is prohibited in one or more destinations` | One of the groups is not available to you, or is moderated. |
| `post exceeds the crosspost limit` | Too many groups. Post to fewer. |
| `article exceeds the size limit` | The post is larger than `<128 KiB>`. |
| `post date is too far in the future` | Your computer's clock is wrong. |
| `Message-ID is already known` | You sent the same post twice. The first one arrived. |

**Moderated groups.** Posts to moderated groups must be approved by the group's moderator. This server cannot forward posts to moderators, so you cannot post to moderated groups from here. Your newsreader shows moderated groups as read-only ("no posting"). Most moderated groups explain in their FAQ how to submit by email.

## Your post goes everywhere

Once accepted, your post is sent to other news servers around the world within minutes. It is stored on many of them, and some keep archives. You cannot reliably take it back (see [Cancel and supersede](cancel-and-supersede.md)). Write as if it were public and permanent, because it is.

## What your post reveals

The server adds these headers to every post:

| Header | Contains |
|---|---|
| `Path` | The server's name and your computer's host name or IP address |
| `Injection-Info` | The server's name, your computer's host name and IP address, and the abuse address `<abuse address>` |
| `Message-ID` | A unique identifier ending in `@<site name>`, unless your newsreader supplied one |
| `Cancel-Lock` | A code that lets you, and only you, cancel the post later |

Your **IP address is published** with every post. If that is a concern, use a connection whose address you are comfortable sharing.

Your `From` header shows whatever name and email address you set in your newsreader. Many people use an address that does not receive mail, or one that only receives newsgroup replies, to avoid spam.

## Etiquette

- Read a group for a while before posting, and look for its FAQ.
- Post in plain text. Quote only what you reply to, and put your reply below the quote.
- Crosspost only when a topic really belongs in several groups, and set `Followup-To` to one of them.
- Do not post binaries to discussion groups.
- `<Your site's own rules, if any.>`

## Complaints

To report abuse from this site, write to `<abuse address>` and include the full headers of the post.
