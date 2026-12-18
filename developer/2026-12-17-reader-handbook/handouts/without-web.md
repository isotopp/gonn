# Reading news on the Example Club

You have an account on the news server of the Example Club. With it you read and write Usenet news, in a program on your computer. This page has what is true only here. The handbook for readers explains the rest.

## Your account

| | |
|---|---|
| News server | `news.example.org` |
| Port with TLS | `563`; choose "SSL/TLS" in your program |
| Port with STARTTLS | `119` |
| Username | `bob` |
| Password | sent to you separately |
| Groups you can read | `comp.lang.*`, `club.*` |
| Articles are kept for | about 90 days |
| Groups in one post | at most 3 |
| Size of a post | at most 64 KiB |
| Posts in any hour | 20, of them 5 to moderated groups |
| You can take back a post | for 7 days |
| Questions, a new password | `admin@example.org` |
| Complaints about posts from here | `abuse@example.org` |

## Read on

These pages are the handbook for readers of gonn, the program that runs our server:

| You want to | Read |
|---|---|
| Know what news is, and its customs | [What news is](https://github.com/isotopp/gonn/blob/main/docs/reader/01-what-news-is.md) |
| Set up a program, or find out why it cannot log in | [Reading with a program](https://github.com/isotopp/gonn/blob/main/docs/reader/02-reading-with-a-program.md) |
| Know what a post shows of you, before you write | [Writing, and what others see](https://github.com/isotopp/gonn/blob/main/docs/reader/03-writing.md) |

## What the operator can see

We run the server, so we can see some of what you do here. The chapter on writing says what each of these is. Here is how long we keep it:

- **Which account made which post:** for 7 days, so that you can take it back. Your posts themselves, with the internet address they came from, are public.
- **In our log**, for 30 days: failed logins, with the name and the internet address; the account and Message-ID of each post to a moderated group; and the account when a post was over the limit of the hour.
