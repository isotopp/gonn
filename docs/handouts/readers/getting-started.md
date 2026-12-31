# Reading news on \<site name>

*Operator: fill in the values in angle brackets, delete the rows and paragraphs that do not apply, and send this to new readers. Send the password separately. Under [Read on](#read-on), keep the first table if you offer the newsreader in the browser, and the second if not. See [chapter 10 of the handbook](../../handbook/10-readers.md#what-to-send-a-new-reader).*

---

You have an account on the news server of `<site name>`. With it you read and write Usenet news, in a program on your computer `<or in your browser>`. This page has what is true only here. The handbook for readers explains the rest.

## Your account

| | |
|---|---|
| News server | `<host name>` |
| Port with TLS | `<563>`; choose "SSL/TLS" in your program |
| Port with STARTTLS | `<119>` |
| Your program | must send `MODE READER` before it logs in, as Thunderbird, tin, slrn and Pan do on their own. Without it, the right password gets `481`. |
| Username | `<username>` |
| Password | sent to you separately |
| Newsreader in the browser | `<https://news.example.net:8443/readers/>` |
| Groups you can read | `<for example: comp.*, sci.*, local.*>` |
| Articles are kept for | about `<30 days in groups for text>` |
| Groups in one post | at most `<5>` |
| Size of a post | at most `<128 KiB>` |
| Posts in any hour | `<60>`, of them `<10>` to moderated groups |
| You can take back a post | for `<30 days>` |
| Questions, a lost device, a new password | `<contact>` |
| Complaints about posts from here | `<abuse address>` |

## Our rules

`<Your site's own rules, if any. Delete this section otherwise.>`

## Read on

*Operator: keep this table if you offer the newsreader in the browser. Put in the address of its host, the same as above.*

These pages are on our server, and need no login. In the newsreader, **Keys** leads there too.

| You want to | Read |
|---|---|
| Know what news is, and its customs | `<https://news.example.net:8443>/handbooks/reader/01-what-news-is` |
| Set up a program, or find out why it cannot log in | `<https://news.example.net:8443>/handbooks/reader/02-reading-with-a-program` |
| Know what a post shows of you, before you write | `<https://news.example.net:8443>/handbooks/reader/03-writing` |
| Read in your browser | `<https://news.example.net:8443>/handbooks/reader/browser/` |

*Operator: keep this table if you do not offer the newsreader in the browser. The links lead to the newest pages. For those of the version that you run, replace `blob/main` by `blob/<version>`, with the version that `gonn version` prints. Versions before this handbook have none of these pages.*

These pages are the handbook for readers of gonn, the program that runs our server:

| You want to | Read |
|---|---|
| Know what news is, and its customs | [What news is](https://github.com/isotopp/gonn/blob/main/docs/reader/01-what-news-is.md) |
| Set up a program, or find out why it cannot log in | [Reading with a program](https://github.com/isotopp/gonn/blob/main/docs/reader/02-reading-with-a-program.md) |
| Know what a post shows of you, before you write | [Writing, and what others see](https://github.com/isotopp/gonn/blob/main/docs/reader/03-writing.md) |

## What the operator can see

We run the server, so we can see some of what you do here. The chapter on writing says what each of these is. Here is how long we keep it:

- **Which account made which post:** for `<30 days>`, so that you can take it back. Your posts themselves, with the internet address they came from, are public.
- **What our spam filter found:** for 30 days at most, the account, the Message-ID and the reason of a post that it noticed or refused.
- **Failed logins:** when and how often for 90 days, with your username if it was typed right, and the internet address for 30 days. If your program does not send `MODE READER`, we keep the address for 90 days, but without your name.
- **Changes to your account,** such as the groups that you may read: among the last 10,000 changes of our site, also after we have removed the account.
- **In our log**, for `<14 days>`: failed logins, with the name and the internet address; the account and Message-ID of each post to a moderated group; and the account when a post was over the limit of the hour.

*Operator: keep the next paragraph only if you offer the newsreader in the browser.*

If you use the **newsreader in the browser**, the server keeps your groups, what you have read, selected or kept for later, your rules and your settings, so that all your devices show the same; when each of your devices logged in and was last used; your logins and logouts for 90 days, with the internet address for 30 days; and the Message-IDs of your newest 2,000 posts, also those from a program, to find the answers to them. We look at it only when we have to repair something. It is deleted with your account, and from our backups after `<30 days>`. `<Our web server also writes down which address asked for which page, and keeps that for 7 days.>`
