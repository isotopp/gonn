# Posting on \<site name>

*Operator: fill in the values in angle brackets and send this to readers with [Getting started](getting-started.md). See [chapter 10 of the handbook](../../handbook/10-readers.md#posting).*

---

## Where you can post

You can post to a group when all of these are true:

- you can read it (your account allows it, and the server carries it);
- your post names at most `<5>` groups in total.

If any group in your post breaks a rule, the whole post is refused. Your newsreader shows a message starting `441 Posting failed:` with the reason:

| Message | Meaning |
|---|---|
| `posting is prohibited in one or more destinations` | One of the groups is not available to you. |
| `post exceeds the crosspost limit` | Too many groups. Post to fewer. |
| `article exceeds the size limit` | The post is larger than `<128 KiB>`. |
| `post date is too far in the future` | Your computer's clock is wrong. |
| `Message-ID is already known` | You sent the same post twice. The first one arrived. |
| `Approved is only allowed ...`, `you do not moderate ...` | Your post has an `Approved` header, which only moderators may use. Remove it. |

## Moderated groups

In a moderated group, a moderator reads each post before it appears. You post as usual, and the server mails your post to the moderator. The answer is then:

```text
240 Article sent to the moderator for approval <message-id of your post>
```

**This means sent, not published.** Your newsreader may just say that the post was sent. The article appears when the moderator has approved it. That can take hours or days, because moderators are people with other things to do. They can also decline a post, and may or may not tell you why. Use a `From` address that you read if you want an answer.

- Do not post it again because you do not see it. The moderator would get it twice.
- If you post to several groups and one is moderated, the post appears in none of them until it is approved.
- To withdraw a post in a moderated group, [cancel](cancel-and-supersede.md) it as usual. The request goes to the moderator too.

If the post could not be mailed, the server refuses it, and it went nowhere:

| Message | Meaning |
|---|---|
| `... try again later` | The mail server has a problem. Keep your text and post it again later. |
| `the mail server did not confirm the post; the moderator may have got it` | Nobody knows whether it arrived. Wait a few days before you post it again. |
| `this site does not send mail to moderators`, `this site has no moderator address for ...` | You cannot post to this group here. Ask `<contact>`. |
| Any other message about mail | Tell `<contact>`. |

Some newsreaders show a moderated group as read-only if this server cannot send posts to its moderator.

## How much you can post

You can make `<60>` posts in an hour, and `<10>` of them to moderated groups. After that, the server answers `441 Posting failed: posts per hour are limited to <60>; the next is possible at` with a date and time in UTC. Wait until then. If you see this without having posted much, somebody else may know your password: tell `<contact>` at once.

## Your post goes everywhere

Once accepted, your post is sent to other news servers around the world within minutes. It is stored on many of them, and some keep archives. You cannot reliably take it back (see [Cancel and supersede](cancel-and-supersede.md)). Write as if it were public and permanent, because it is.

## What your post reveals

The server adds these headers to every post it publishes:

| Header | Contains |
|---|---|
| `Path` | The server's name and your computer's host name or IP address |
| `Injection-Info` | The server's name, your computer's host name and IP address, and the abuse address `<abuse address>` |
| `Message-ID` | A unique identifier ending in `@<site name>`, unless your newsreader supplied one |
| `Cancel-Lock` | A code that lets you, and only you, cancel the post later |

Your **IP address is published** with every post. If that is a concern, use a connection whose address you are comfortable sharing. A post to a moderated group is different: the mail to the moderator does not contain your IP address, and the approved article shows the moderator's.

Your `From` header shows whatever name and email address you set in your newsreader. Many people use an address that does not receive mail, or one that only receives newsgroup replies, to avoid spam.

## Etiquette

- Read a group for a while before posting, and look for its FAQ.
- Post in plain text. Quote only what you reply to, and put your reply below the quote.
- Crosspost only when a topic really belongs in several groups, and set `Followup-To` to one of them.
- Do not post binaries to discussion groups.
- `<Your site's own rules, if any.>`

## Complaints

To report abuse from this site, write to `<abuse address>` and include the full headers of the post.
