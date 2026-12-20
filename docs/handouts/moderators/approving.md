# Approving posts for \<site name>

*Operator: fill in the values in angle brackets and send this to the moderators of your moderated groups. Delete "Posting the approved article" for moderators without an account at your site. See [chapter 7](../../handbook/07-groups.md#moderated-groups) and [chapter 10](../../handbook/10-readers.md#accounts-that-moderate) of the handbook.*

---

You moderate one or more newsgroups. When a reader of `<site name>` posts to one of them, our news server sends you the post by mail. You decide whether it appears. This page explains how to read these mails and how to publish a post.

| | |
|---|---|
| The mails come from | `<news@example.net>` |
| News server | `<host name>` |
| Port, secure (TLS) | `<563>` |
| Your username | `<username>` |
| Your password | sent to you separately |
| Groups you moderate | `<local.review>` |
| Help | `<contact>` |

## What you receive

The whole post is packed inside the mail, so that nothing on the way can change it:

```text
From: news@example.net
To: operator@example.net
Subject: Post to local.review: How long should green tea steep?
Date: Tue, 15 Dec 2026 18:37:14 +0000
Message-ID: <QESGALCLBRTRB6YSBBR4RIEKAB@example.net>
Reply-To: "Alice Example" <alice@example.org>
MIME-Version: 1.0
Content-Type: application/news-transmission; usage=moderate
Content-Transfer-Encoding: base64

RnJvbTogQWxpY2UgRXhhbXBsZSA8YWxpY2VAZXhhbXBsZS5vcmc+DQpOZXdzZ3JvdXBzOiBsb2Nh
bC5yZXZpZXcNClN1YmplY3Q6IEhvdyBsb25nIHNob3VsZCBncmVlbiB0ZWEgc3RlZXA/DQpNSU1F
LVZlcnNpb246IDEuMA0KQ29udGVudC1UeXBlOiB0ZXh0L3BsYWluOyBjaGFyc2V0PXVzLWFzY2lp
DQpNZXNzYWdlLUlEOiA8cmtucW15Z3RtN21peTNqMnRvMjNpaXZybGVAbmV3cy5leGFtcGxlLm5l
dD4NCkRhdGU6IFR1ZSwgMTUgRGVjIDIwMjYgMTg6Mzc6MTQgKzAwMDANCg0KVGhlIHBhY2tldCBz
YXlzIHR3byBtaW51dGVzLiBUaGF0IHRhc3RlcyBvZiBub3RoaW5nLg0KV2hhdCBkbyB5b3UgZG8/
DQo=
```

The subject names the group and the subject of the post. `Reply-To` is the author, so your mail program's Reply answers the author, not our server. The block of letters is the post, in an encoding called base64. Your mail program may show it as an attachment, which you can save and open with a text editor.

If it does not, save the mail in its original form, often called "Save as" or "Show original", as `mail.eml`. On Linux or macOS, this command unpacks it:

```sh
tr -d '\r' < mail.eml | sed '1,/^$/d' | base64 -d > post.txt
```

`post.txt` is then the post as the reader wrote it:

```text
From: Alice Example <alice@example.org>
Newsgroups: local.review
Subject: How long should green tea steep?
MIME-Version: 1.0
Content-Type: text/plain; charset=us-ascii
Message-ID: <rknqmygtm7miy3j2to23iivrle@news.example.net>
Date: Tue, 15 Dec 2026 18:37:14 +0000

The packet says two minutes. That tastes of nothing.
What do you do?
```

If you cannot work with these mails, or your moderation software expects another form, tell `<contact>`. We can send you the posts of your group as plain mail instead.

**If you get plain mail,** the mail is the post: its text, and headers such as `Subject`, `Newsgroups` and `Message-ID`. It comes from our address, so that mail servers deliver it whatever the author's mail provider asks of them. Three headers therefore differ from the post:

```text
From: "Alice Example via news.example.net" <news@example.net>
Reply-To: "Alice Example" <alice@example.org>
X-Original-From: "Alice Example" <alice@example.org>
```

Reply answers the author. `X-Original-From` is the `From` the author wrote. **Before you publish the post, make that line its `From` again:** delete the `From` line and rename `X-Original-From` to `From`. Otherwise the article shows our address as its author, and replies by mail come to us. `Reply-To` is the author's own, or the same address as `From`; you may leave it. The mail servers on the way add headers of their own, such as `To`, `Received`, `Return-Path` and `DKIM-Signature`. Remove those too.

## What to check

- **Does it fit the group?** That is your decision, by the group's rules.
- **The `Newsgroups` line.** If the post goes to several groups, approving it publishes it in all of them. If another one of them is moderated too, agree with its moderator first. You get the post because your group comes first; the other moderator has not seen it.
- **A `Control: cancel ...` or `Supersedes: ...` line.** This is no ordinary post. The author asks to delete an article or to replace it. Check that the request comes from the author of that article.
- **Have you had it before?** The same post can arrive twice if a connection broke on the way and the reader sent it again. The `Message-ID` may then differ. Approve only one.
- **The sender.** Our server does not check that the author's address, in the post's `From`, belongs to the writer.

## Posting the approved article

Change as little as possible. The article needs one more line at the top, with your own mail address:

```text
Approved: <your address>
```

**Keep the `Message-ID` line as it is.** It is the name of the article everywhere on Usenet:

- If you or another moderator posts the article a second time, news servers recognise it and refuse the copy.
- The author's newsreader may know the post by this name, and can show replies to it.

If you use a newsreader, it must let you set `Approved` and `Message-ID` yourself, and leave `From` and `Date` as the author wrote them. Many do not.

This small program posts a file unchanged. It needs Python 3. Save it as `post-article.py`, and fill in the three values in the third line:

```python
import getpass, socket, ssl, sys

HOST, PORT, USER = "<host name>", <563>, "<username>"

with open(sys.argv[1], "rb") as file:
    article = file.read().splitlines()

tls = ssl.create_default_context().wrap_socket(
    socket.create_connection((HOST, PORT)), server_hostname=HOST)
stream = tls.makefile("rwb")

def talk(expected, *lines):
    for line in lines:
        stream.write(line + b"\r\n")
    stream.flush()
    reply = stream.readline().decode("utf-8", "replace").strip()
    if not reply.startswith(expected):
        sys.exit("The server refused: " + reply)
    return reply

talk("20")
talk("20", b"MODE READER")
talk("381", b"AUTHINFO USER " + USER.encode())
talk("281", b"AUTHINFO PASS " + getpass.getpass().encode())
talk("340", b"POST")
print(talk("240", *(b"." + line if line.startswith(b".") else line
                    for line in article), b"."))
```

Put the `Approved` line at the top of `post.txt` with a text editor, save it, and run:

```sh
python3 post-article.py post.txt
```

It asks for your password. When the article is published, it prints the server's answer, with the Message-ID:

```text
240 Article received <rknqmygtm7miy3j2to23iivrle@news.example.net>
```

Good to know:

- **Your internet address is published,** not the author's, because you post the article. It is in the headers `Path` and `Injection-Info`.
- **Old posts.** Many servers refuse articles that are more than some days old. If the post waited longer than three days, you may set `Date` to the current time.
- **Deleting an article later.** Only the account that posted the approved article can cancel it on our server. If an author sends you a cancel that you agree with, add the `Approved` line and post it from the same account.

If the server refuses the article, its answer gives the reason:

| Answer | Meaning |
|---|---|
| `240 Article sent to the moderator for approval` | The `Approved` line is missing. The post was mailed to the moderator again. |
| `441 ... you do not moderate <group>` | Your account may not approve posts for this group, perhaps one of several in `Newsgroups`. Write to `<contact>`. |
| `441 ... Approved is only allowed in a post to a moderated group` | None of the groups is moderated on our server. Write to `<contact>`. |
| `441 ... invalid Approved header` | The `Approved` line must hold a full mail address. |
| `441 ... Message-ID is already known` | The article is already published. |
| `441 ... posts per hour are limited to ...` | You approved many posts in one hour. Wait until the time given, which is in UTC, or ask `<contact>` for a higher limit. |
| `481 Authentication rejected` | The username or password is wrong. |

## Declining a post

Do not post it. Nothing else is needed: our server does not wait for an answer.

It is kind to tell the author why. **Do not just reply to the mail:** the reply would go to our server's address. Write to the address in the `From` line of the post. Some people use an address there that does not receive mail.
