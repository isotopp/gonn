# Your statistics

The app shows how your feed is doing. [Sign in](03-using-the-app.md#sign-in) and choose **Statistics** at the top. What you typed under **Subscription** stays there.

Choose **Hour**, **Day**, **Week** or **90 days** for the time that the charts show. The page does not renew itself: choose **Refresh** for the present numbers. The line above the numbers says how old they are.

The page has two parts. **Your feed** has your own numbers, which no other peer sees. **The whole site** has sums over all peers, since the site does not count separately what each peer sends.

## Your feed

| On the page | What it is |
|---|---|
| **From the site to you** | "On", "Paused", or "No agreement". Only the operator can pause a feed. While it is paused, the articles wait for you. |
| **From you to the site** | The same for the articles that your server sends. |
| **Articles that wait for you** | How many the site has still to send you. It can count some that are too old and will not be sent any more. |
| **Connections to your server** | How many the site has open to you now. 0 is normal if nothing waits: the site closes a connection without work. |

Without an agreement to send you articles, there are no more numbers of your own.

The charts have the same over time, and two more:

- **Answers of your server** are its answers to the articles that the site offers or sends, in a second. *Accepted* articles are new to you. *Refused* are those that your server does not want, mostly because it has them already. *Deferred* are those that it wants to be offered again later.
- **Time until your server answers** is the time from a command to its answer, for each of the three commands that offer or send an article. 99 of 100 answers took less time than the chart shows. `IHAVE` includes the sending of the article, and servers that take `CHECK` and `TAKETHIS` do not get it.

In the week and the 90 days, a value stands for an hour or a day. Short peaks in the number of waiting articles and in the connections can then be missing.

## Many articles wait

A few are normal, and a peak that goes away needs nothing. If the number grows for an hour or more, look at the other values:

| You see | Likely reason | What to do |
|---|---|---|
| "Paused" | The operator has paused the feed. | Ask the operator, if you do not know why. |
| 0 connections | The site cannot reach your server or cannot log in. | Is your server running? Does it accept the site's address and login? Look at its log, and at your firewall and certificate. |
| Connections, and answers that take longer than usual | Your server or the line is slow. | Look at the load and the disks of your server. |
| Connections, usual times, and still a growing number | More arrives than the connections can carry. | Ask the operator for more connections, and allow them at your server. |
| Many *deferred* | Your server puts the articles off. | Look in its log for the reason, such as a full disk. |

**Do not leave it for days.** Articles wait for seven days, unless the operator has chosen another time. Older ones are not sent any more.

If you do not want what is waiting, ask the operator to discard it.

## Many articles are refused

This is mostly no fault. If you have several peers, each offers you the same articles, and you take them from the fastest. The others are refused, and cost hardly anything.

Look closer if your server refuses nearly all and you have no other peer, or if you miss articles. The log of your server has the reason for each one. Often it does not carry the group: then add it there, or [take it out of your request](03-using-the-app.md#change-your-request).

## The whole site

These charts are about what *all* peers send to the site, so they are no measure of your feed. If you send articles there, yours are among them.

- **Articles from all peers**, in a second. *Accepted* are stored. *Refused* are mostly those that the site had already. *Rejected* were sent and not taken, for example because they are too old or in groups that the site does not carry. *Deferred* were sent and could not be stored at that moment; the sender should try again.
- **Size of accepted articles**, in bytes in a second.
- **Time until the site answers**, measured as for your server. If it is much longer than usual, the site is busy, and sending to it is slow for everybody.

If the site accepts nothing at all for a long time, no new articles come to you either. Tell the operator. If you want to know what became of your own articles there, look at the log of your server, which has [the site's answers](../reference/nntp-responses.md).

## Gaps, and no charts

- **An empty place in all charts** is a time when the site has no values, for example because gonn was not running.
- **An empty place only in the time until an answer** means that nothing was sent then.
- **"There is no past for this time yet"**: the site has been running for less than two minutes, or its file with the past cannot be read. If the message stays, write to the operator.
- **"The site has no past of your feed for this time"**: your agreement is new. A site with about a hundred peers or more also keeps no past for those that take the least. The numbers of the present are right all the same.

The site keeps values for each minute for 48 hours, and for each hour for 90 days.

A program can read the same numbers: see the [client guide](client/04-reading-the-statistics.md).
