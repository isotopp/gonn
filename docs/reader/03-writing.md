# Writing, and what others see

Read this before your first post. An article goes to servers all over the world within minutes, and it shows more of you than a mail does.

How to write in a program is in its own help; in the browser, it is in [Writing](browser/08-writing.md). The [customs](01-what-news-is.md#customs) say what people expect.

## Where you can post

You can post to a group when the site carries it and your account may read it. The site also has limits, which the operator chooses. These are those of a new site:

| Limit | Usual value |
|---|---|
| Groups in one post, a crosspost included | 5 |
| Size of a post | 128 KiB, which is 131,072 bytes: about as many letters of English text |
| Posts in any hour | 60, of them 10 to moderated groups |

The operator can tell you the values of the site, and any rules of its own.

If one group of a post breaks a rule, the whole post is refused. The site never posts to the other groups only.

## When a post is refused

A program shows the site's answer, such as `441 Posting failed: post exceeds the crosspost limit`. The newsreader in the browser shows the same reason below the form, as a sentence: "Post exceeds the crosspost limit." Your text stays there.

| Reason | What it means | What to do |
|---|---|---|
| `posting is prohibited in one or more destinations` | You may not use one of the groups, or the site does not carry it. The browser may name the group. | Take it out. |
| `post exceeds the crosspost limit` | Too many groups | Post to fewer. |
| `the post quotes more than 8 levels deep; remove old quotations` | A line begins with more than eight `>`: a quotation of a quotation, and so on. | Take out the oldest quotations. Nobody can follow them any more. |
| `article exceeds the size limit` | The post is too large. | Shorten it. Binaries, that is pictures, programs and other files encoded as text, do not belong in groups for discussion. |
| `posts per hour are limited to 60; the next is possible at …`, or `posts to moderated groups per hour are limited to 10; …` | You reached the limit of the hour, for all posts or for those to moderated groups. The time is in UTC, the time of London in winter. | Wait until then. If you did not post much, somebody else may know your password: tell the operator at once. |
| `the same text was posted too often` | The site has seen this text in several articles in the last hours, from you or from others. | To reach several groups, name them all in one post. Otherwise wait some hours, or change the text. |
| `binaries are not accepted in one or more of the groups` | The post has a picture, a program or another file encoded as text. | Take it out, and give a link to it. |
| `this site does not accept the post` | A rule of the operator is against it. | Ask the operator. |
| `post date is too far in the future` | The clock of your computer is wrong by more than a day. | Correct it. |
| `Message-ID is already known` | The same post went out twice, and the first one arrived. | Nothing. |
| `target has no active ownership for this account` | A cancel or replacement of an article that you cannot take back: [below](#when-taking-back-does-not-work). | |
| `Approved is only allowed …`, `you do not moderate …` | The post has an `Approved` header, which only moderators may use. | Remove it. |
| `Posting temporarily unavailable` | A problem of the site, such as a full disk | Try again later. If it stays, write to the operator. |
| `reader credentials are no longer valid` | Your password was changed, or the account disabled, while you posted. | Log in again, or ask the operator. |

The browser has a few messages of its own:

| Message | Means |
|---|---|
| "You may not post in this group." | The group is closed for posting here, for example a moderated group whose moderator the site cannot reach. |
| "No answer from the server. Your text is kept. Post it again when the connection is back: it goes out only once." | What it says. The site knows the post by a key, so posting it again cannot make two. |
| "The text as it was before your last change has been posted already. …" | You changed the text after a post whose answer got lost. Discard this one, or post it as another article. |

## Moderated groups

A post to a moderated group is not published. The site sends it to the moderator by mail, who decides.

- **A program** gets `240 Article sent to the moderator for approval` with the Message-ID of the post. Many programs only say that it was sent.
- **The browser** says "The text waits for the moderator. It appears when he approves it."

**Sent is not published.** The article appears when the moderator approves it, under the same Message-ID. That can take days, and a moderator can also decline, with or without telling you. So:

- Do not post it again because you do not see it. The moderator would get it twice.
- A crosspost to a moderated and an open group appears in none of them before it is approved.
- Use a `From` address that you read, if you want an answer from the moderator.

If the mail could not be sent, the post is refused, and went nowhere:

| Reason | What to do |
|---|---|
| `… try again later` | The site's mail server has a problem. Keep your text, and post it again later. |
| `the mail server did not confirm the post; the moderator may have got it` | Nobody knows. Ask the moderator, or wait some days. If you post it again, he may get it twice. The browser says the same. |
| `this site does not send mail to moderators`, `this site has no moderator address for …` | You cannot post to this group here. Ask the operator. A program may show such a group as one where you cannot post. |
| Another message about mail | Tell the operator. |

## Taking back

You can **cancel** an article, which asks all servers to delete it, or **supersede** it, which replaces it with a corrected one.

| Where | Cancel | Supersede |
|---|---|---|
| tin | Open your article, press `D`, then `d` twice. tin says "Article cancelled (deleted)." | Open your article, press `D`, then `s`. Correct it in the editor, save, and press `p`. tin says "Superseding article". |
| Thunderbird | Select your article, then **Message**, **Cancel Message** | |
| The browser | **Take it back**, while you read your article: [Writing](browser/08-writing.md#take-it-back) | Not possible |
| Any program | A post with the header `Control: cancel <message-id of the old article>` | A new post with the header `Supersedes: <message-id of the old article>` |

On this site, the old article disappears at once. The cancel itself is an article too, with the subject `cmsg cancel` and the Message-ID. It is not in the group but in `control.cancel`, if you may see that. The request goes on to other servers. Most of them check that it comes from the author, by the `Cancel-Lock` of the article, and delete it too. Some ignore cancels, and archives keep what they have. **So a cancel limits how far an article spreads, but cannot promise that it is gone.** Whoever has read it has read it.

In a moderated group, a cancel or replacement from a program goes to the moderator by mail, like a post. The old article stays until the moderator acts. The browser [cannot](browser/08-writing.md#take-it-back) take back an article in a moderated group.

### When taking back does not work

The site refuses with `target has no active ownership for this account`, and the browser has no **Take it back**, when:

- the article is older than the site allows, 30 days on a new site;
- you are logged in with another account than the one that posted it;
- your account was removed and made again since: the new one cannot take back the posts of the old one.

A new password does not matter. If you need an article removed and cannot do it yourself, write to the operator.

## What a post shows

These are the headers of an article that tin posted to a test site, with the name and the internet address replaced by those of this handbook. The site added the lines from `Path` on:

```text
From: Alice <alice@example.net>
Subject: Posted from tin
Newsgroups: sci.math
User-Agent: tin/2.6.6-20260823 ("Glenlochy") (Darwin/27.2.0 (arm64))
Message-ID: <w5jwe7nbsaviwrjoxmvkom3gcq@news.example.net>
Date: Fri, 18 Dec 2026 04:51:52 +0000
Path: news.example.net!.POSTED.192.0.2.7!not-for-mail
Injection-Info: news.example.net; posting-host="192.0.2.7"; mail-complaints-to="abuse@example.net"
Injection-Date: Fri, 18 Dec 2026 04:51:52 +0000
Cancel-Lock: sha256:apO7uU9KKcYgbbc7maqZ82v3LV5zYYyyWsJBrj6D75M=
```

| Header | Shows | Comes from |
|---|---|---|
| `From` | Your name and mail address | You: the settings of your program, or what you entered in the browser. The site does not check them. |
| `User-Agent`, or `X-Newsreader` | The program, and mostly its version and your system | Your program. For a post from the browser, the site writes only `gonn` and the address of its source code. |
| `Sender` | Your name as a user of your computer, and the name of the computer | Some programs, such as tin, when `From` is another address. The browser writes none. |
| `Message-ID` | A name for the article, unique in the world. Made by the site, it ends with the site's name. Some programs make it themselves; the site keeps theirs, and it may end with the name of your computer. | The site, or your program |
| `Date` | When you posted. Written by the site, it is in UTC (`+0000`). Written by your program, it usually shows your time zone, such as `+0100`. | The site, or your program |
| `Path`, `Injection-Info` | The site, and **the internet address of your connection**, with its name if it has one | The site, always |
| `mail-complaints-to` | Where to complain about posts from this site | The site, if the operator set it |
| `Cancel-Lock` | A lock that only your account can open, to [take the article back](#taking-back) | The site |

**Your internet address is published with every post,** to everybody, for as long as the article exists anywhere. If that matters to you, post from a connection whose address you are willing to share. A post to a moderated group is different: the mail to the moderator has no address of yours, and the approved article shows that of the moderator.

**Check your first post.** A program that was not told your name may take it from your computer. In the test for this handbook, tin wrote the name of the computer's user and the name of the computer into `From`, as the address. With `mail_address` set in `~/.tin/tinrc`, `From` was right, but tin wrote the same into a `Sender` header, and no setting that we tried left it out. If that matters to you, use another program, or the browser. Post to a test group first, such as one with `test` in its name, and look at all its headers: `From`, `Message-ID` and the others that your program wrote. Many people use an address that only collects answers to news, since addresses in articles attract spam.

A post does not show your username, or your password. The site knows which account made it; the next section says for how long.

## What the operator can see

The operator runs the site, so he can see more of you than other readers can. What he can see depends on how you read.

| What | With a program | With the browser |
|---|---|---|
| Which account made which post | Yes, for 30 days on a new site, so that you can take it back | The same |
| The Message-IDs of your newest 2,000 posts, also those from a program | Only once you have used the browser | Yes, until your account is removed |
| In the site's log: the account and Message-ID of each post to a moderated group, and the account when a post was over the limit of the hour | Yes | Yes |
| Posts that the spam filter found or refused: the account, the Message-ID, the time and the reason, for 30 days at most | Yes | Yes |
| Failed logins for your username: when and how often for 90 days, the internet address for 30 days. The site's log has them too. | Yes | Yes |
| Successful logins | No | When you logged in and out, for 90 days, and from which internet address, for 30 days. Also when each device was last used, but not what kind of device it is. |
| When the operator made or changed your account, with the groups that you may read | Yes | Yes |
| Which groups you read, and which articles you read | No: your program keeps that on your computer | **Yes.** The site keeps your groups, and which articles you read, selected or kept for later. |
| What you search for | No: the site does not write it down | Only if the site's web server writes it down. The operator says so. |
| Your rules, the name and address you post with, your settings | No | Yes |
| From which address you read, other than at the login, and which address asked for which article | No | Only if the site's web server writes it down. The operator says so. |
| Your password | No: the site keeps only a check of it | The same |

The operator can set a new password for your account, for example when you forgot yours. With it, they could also use your account; you would notice that your old password no longer works. What the site keeps of the browser, your logins, and the Message-IDs are deleted with your account, and from backups after the time that the operator tells you. That there was an account with your username stays for longer, in the list of what the operator changed.

The operator should look into this only to repair something. The page that you got from your operator says how long the site keeps what.
