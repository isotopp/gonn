# 20. The admin interface

gonn has web pages for the people who run the site. They show in the browser whether the site is well, how the feed, the peers and the disk did over the last hour, day, week and 90 days, and who changed what. They also do the daily work: decide on control messages and new groups, and set up groups, readers, peers, the spam filter and storage, and they change most settings. This chapter says how to switch them on, who gets in, how to use them, and what to do if somebody got in who should not.

**A few things need the `gonn` commands,** such as admin accounts and the settings that name a file. [A table below](#which-commands-the-browser-has) goes through all commands.

You do not need the interface to run a site. There is a command for all that it does, and what it shows can also be had from [`gonn stats`](11-monitoring.md#gonn-stats), [Prometheus](11-monitoring.md#prometheus) and [`gonn admin log`](#the-journal). It helps if you have no Prometheus, or if somebody without a shell on the server should see how the site does. It raises no alarm by itself: nobody learns of a problem who does not look. For that, use the [alerts](11-monitoring.md#alerts).

## Before you switch it on

The interface is on the same port as the newsreader and the peers' app, at `/admin/`. Whoever reaches that port reaches the login page, and then a password is all that keeps them out. There is no second factor. So:

- **Give each person an account of their own,** with a long password that is used nowhere else. gonn does not refuse a short one.
- **[Limit `/admin/` to some addresses](#limit-it-to-some-addresses)** if your admins come from known ones.
- **Have a certificate that browsers accept** ([chapter 4](04-tls.md)). Who is used to clicking warnings away also clicks away the one that matters.
- **Let [fail2ban](15-security.md#fail2ban) read the log,** with a filter that has `admin` among its services.

## Switch it on

The interface is off by default. It needs the web port, `web.enabled`, and its own switch, `web.admin`:

```sh
gonn config set --site /var/lib/gonn web.enabled true
gonn config set --site /var/lib/gonn web.admin true
```

Both take effect at once. The web port is `127.0.0.1:8443` unless you have [changed `web.address`](05-configuration.md#listeners), so at first only the server itself reaches it. In a container, the port also has to be [published](18-containers.md#ports).

Then make the first account:

```sh
gonn admin add --site /var/lib/gonn kris
```

gonn asks for the password once and does not show it. If you mistyped it, set it again with `gonn admin rotate`. To take it from a file or a password manager, use `--password-file <file>`, or `--password-file -` for standard input.

Open `https://<your server>:8443/admin/` and log in. The welcome page at `/` has a link to it too. While there is no account, the login page says so and names the command.

**To switch it off,** set `web.admin` to `false`. All sessions end, and every path below `/admin/` answers `404`, as if the interface did not exist. The accounts stay.

## Who gets in

Only admin accounts do. The login of a reader or a peer does not work here, not even with the same name and password, and an admin account does not work anywhere else.

| | Full access | Read-only |
|---|---|---|
| Made with | `gonn admin add <name>` | `gonn admin add <name> --read-only` |
| Overview, feed, peers, storage, readers, searches | yes | yes |
| Spam filter: its numbers | yes | yes |
| Settings of the peers, and changes to them | yes | no |
| Groups, control messages, unknown groups, junk list | yes | no |
| Spam hits with their articles, spam rules, checks and limits | yes | no |
| Reader accounts, moderators, message of the day | yes | no |
| Control keys | yes | no |
| Settings of the site | yes | no |
| Changes to the storage, maintenance, jobs | yes | no |
| Journal | yes | no |

**Give read-only access to those who only want to know how the site does,** such as a colleague on call. It covers the statistics, with the names of your peers and buffers and whether a feed is paused. It has no address, login or setting of a peer, no names of readers, groups or spam rules, and no errors with paths, so it shows less than `gonn stats` prints. It can change nothing. gonn checks the access at every request, not only in the menu.

```console
$ gonn admin add --site /var/lib/gonn guest --read-only --password-file guest.pw
$ gonn admin list --site /var/lib/gonn
guest	enabled	read-only
kris	enabled	full
```

| To | Run | Open sessions |
|---|---|---|
| Set a new password | `gonn admin rotate <name>` | End at once |
| Change the access | `gonn admin access <name> full`, or `read-only` | Go on with the new access |
| Lock an account | `gonn admin disable <name>` | End at once, and do not come back with `enable` |
| Unlock it | `gonn admin enable <name>` | |
| Delete it | `gonn admin remove <name>` | End at once |

**Accounts can only be managed with commands,** so nobody who gets into the interface can make an account to come back with, or lock you out. They are in [`admins.yaml`](../reference/site-directory.md#files), with verifiers and not the passwords themselves. Use the commands and not an editor.

## Limit it to some addresses

gonn has no list of addresses for `/admin/`. If your admins come from a known network or a VPN, let something before gonn refuse all others. Then nobody else can even try a password, and a fault in the login would not help them.

### With a reverse proxy

[Chapter 5](05-configuration.md#behind-a-reverse-proxy) says how to put Apache before gonn. The [example](../examples/proxy/apache.conf) has these lines, commented out. Remove the `#` and enter your own networks:

```apache
<Location "/admin">
    Require ip 192.0.2.0/24 2001:db8:5::/64
</Location>
```

Then reload Apache. Everybody else gets `403` from it. That holds for the page and for its calls below `/admin/api/`, which matters more: with the page alone closed, a program could still try passwords. Enter your IPv6 network too, or Apache refuses you when your browser takes that way.

Three things have to be right:

- **Apache must see the address of the browser.** If a load balancer or another proxy stands before it, Apache sees only that one, and lets all in or none. Then it needs `mod_remoteip`.
- **gonn itself must not be reachable past the proxy.** Leave `web.address` on `127.0.0.1`, or close its port in the firewall.
- **The proxy must pass on `Host` and the client's address,** as for the other apps ([table](05-configuration.md#behind-a-reverse-proxy)). gonn compares `Host` with the page that a login comes from. If they differ, some browsers get `403` `other_site`. From `X-Forwarded-For` it takes the address for the log and for the [lockout](15-security.md#failed-logins-and-the-lockout), if [`web.trusted-proxies`](../reference/site-yaml.md#behind-a-reverse-proxy) names the proxy. gonn reads no other `X-Forwarded-` header. It does not use the address to decide who may see `/admin/`: that is up to the proxy.

Test it from both sides:

```console
$ curl -s -o /dev/null -w '%{http_code}\n' https://news.example.net/admin/v1/
200
```

From an allowed address this prints `200`, and from any other `403`.

**Keep `/admin/` in the access log of the proxy.** gonn logs each login, failed or not, with its address. Only the log of the proxy tells what was looked at after that. The example leaves only `/readers/` out.

### Without a proxy

A firewall can only close the whole port, for readers and peers too. If nobody else needs the web port, leave it on `127.0.0.1` and use a tunnel:

```sh
ssh -L 8443:127.0.0.1:8443 news.example.net
```

While that runs, the interface is at `https://localhost:8443/admin/` on your own computer. The browser warns if the certificate does not name `localhost`.

## Sessions

After the login, the browser has a cookie in place of the password. It goes only over HTTPS and only to `/admin/`, and scripts cannot read it. A session ends:

- after one hour in which you did nothing. The page renews itself while you look at it, and that does not count.
- twelve hours after the login, in any case.
- when you log out, and when the account gets a new password, is disabled or is removed.
- when gonn restarts, or `web.admin` is switched off.

After the next login you are back on the same page. An account can have 20 sessions, for example in several browsers. One more ends the oldest. No command lists them: to end all sessions of an account, give it a new password, or disable it and enable it again.

## What the pages can change

Nearly all that a command can. What is left out has one of three reasons:

- **A stolen session must not get further than your news.** So the browser cannot manage admin accounts, name a file or a program that gonn uses, or send a password that gonn stores to another server. [Chapter 15](15-security.md#what-an-admin-session-cannot-do) has the list.
- **It needs a restart,** and so an editor and somebody at the server. The page **Settings** shows these settings too.
- **It is rare, or comes from a file on the server,** such as a list with a thousand groups.

[The table below](#which-commands-the-browser-has) says it for each command.

**A change takes effect at once, as with the command.** Only what you do to the storage is [collected first](#storage-does-the-disk-keep-up-and-is-there-room), as with the commands too. Each change is in the [journal](#the-journal) with your name. Before something that cannot be undone, the page says what will happen. For the worst, such as removing a peer, you also type the name.

**You never overwrite what somebody else did.** Each page sends along what it showed you. If that has changed since, by another admin or a command, gonn changes nothing. The page then says "This was changed meanwhile", shows the difference, and keeps what you typed. Look, and send it again if it is still right.

If a file has an edit that is not loaded, gonn refuses the change in the browser as it does [with a command](05-configuration.md#editing-files-by-hand), and names the file. The page **Settings** has the button **Reload the files…** for that, which does the same as `gonn reload`.

**What takes long is a job.** It goes on if you close the page, and a line at the top says when it has ended. See [Jobs](#jobs-what-runs-in-the-background).

### Which commands the browser has

| Command | In the browser | If not, or not all: why |
|---|---|---|
| `gonn init`, `gonn serve` | No | They make and start the site, on the server. |
| `gonn version` | **Overview** | |
| `gonn stats` | **Overview**, **Feed**, **Peers**, **Storage**, **Readers**, **Searches** | They have what matters and its past, not each line. |
| `gonn admin list`, `gonn admin add`, `gonn admin access`, `gonn admin rotate`, `gonn admin enable`, `gonn admin disable`, `gonn admin remove` | No | A stolen session could lock you out, or make an account to come back with. |
| `gonn admin log` | **Journal** | |
| `gonn config show`, `gonn config set` | **Settings** | Some settings can [only be looked at](#settings-what-is-in-use-and-from-where). |
| `gonn reload` | **Settings** | |
| `gonn group list`, `gonn group show`, `gonn group add`, `gonn group describe`, `gonn group moderate`, `gonn group remove` | **Groups** | |
| `gonn group apply` | No | It takes many changes from a list, which is quicker in a file. |
| `gonn group control list`, `gonn group control show`, `gonn group control approve`, `gonn group control ignore` | **Control messages** | |
| `gonn group control checkgroups` | **Control messages** | In place of a script, the page has the changes to choose from. |
| `gonn group control forget` | No | It is rare: only to take an older `checkgroups` again. |
| `gonn group control key list`, `gonn group control key import`, `gonn group control key pattern`, `gonn group control key enable`, `gonn group control key disable`, `gonn group control key remove`, `gonn group control key defaults`, `gonn group control key refresh` | **Control keys** | |
| `gonn group unknown list`, `gonn group unknown review`, `gonn group unknown create`, `gonn group unknown junk` | **Unknown groups** | |
| `gonn group junk list`, `gonn group junk add`, `gonn group junk remove` | **Unknown groups** | |
| `gonn group junk enable`, `gonn group junk disable` | **Settings** | The setting is `articles.junk`. If there is no buffer for `junk`, only the command makes it in the same step. |
| `gonn moderators show`, `gonn moderators set`, `gonn moderators clear`, `gonn moderators address`, `gonn mail check` | **Moderators** | |
| `gonn motd show`, `gonn motd set`, `gonn motd clear` | **Message of the day** | |
| `gonn peer list`, `gonn peer status`, `gonn peer pause`, `gonn peer resume`, `gonn peer purge`, `gonn peer remove` | **Peers** | |
| `gonn peer inbound set`, `gonn peer inbound remove`, `gonn peer outbound remove` | **Peers** | |
| `gonn peer outbound set` | **Peers** | Not `--tls-ca`, which names a file that gonn reads. The [queue window](08-peers.md#the-queue-window) has no command: edit `identity.yaml` and reload. |
| `gonn peer legacy inbound set`, `gonn peer legacy inbound remove`, `gonn peer legacy outbound set`, `gonn peer legacy outbound remove` | **Peers** | |
| `gonn peer subscription show`, `gonn peer subscription limit`, `gonn peer subscription request` | **Peers** | |
| `gonn peer user list`, `gonn peer user add`, `gonn peer user rotate`, `gonn peer user remove` | **Peers** | |
| `gonn reader list`, `gonn reader add`, `gonn reader groups`, `gonn reader moderates`, `gonn reader limit`, `gonn reader rotate`, `gonn reader enable`, `gonn reader disable`, `gonn reader remove` | **Reader accounts** | |
| `gonn storage buffer list`, `gonn storage buffer add`, `gonn storage buffer retire`, `gonn storage buffer drain`, `gonn storage buffer remove` | **Storage** | |
| `gonn storage buffer cleanup` | No | The page deletes one buffer at a time, or each by itself when it is empty. |
| `gonn storage metabuf add`, `gonn storage metabuf remove` | **Storage** | |
| `gonn storage rule list`, `gonn storage rule set`, `gonn storage rule remove` | **Storage** | |
| `gonn storage sync`, `gonn storage discard` | **Storage** | |
| `gonn storage expire`, `gonn storage check`, `gonn search status`, `gonn search rebuild` | **Maintenance** | |
| `gonn spam status` | **Spam filter** | |
| `gonn spam list`, `gonn spam show` | **Spam hits** | |
| `gonn spam mode` | **Checks and limits** | |
| `gonn peer spam` | **Peers**, **Checks and limits** | |
| `gonn spam test` | No | To see what one rule finds, try it on its page. The page of an article shows what the filter found when it came. |
| `gonn spam rule list`, `gonn spam rule add`, `gonn spam rule set`, `gonn spam rule remove`, `gonn spam rule try` | **Spam rules** | |
| `gonn search enable`, `gonn search disable` | **Settings** | The setting is `search.enabled`. |

## The weekly round

Once a week, somebody has to decide what gonn leaves to you. In the browser this takes a few minutes:

1. **Overview.** Read the list from the top. If all is well and nothing waits, only the spam and the last two steps remain.
2. **Control messages.** A message waits because gonn does not know whether it is genuine, or leaves it to you. The mark beside it [says why](07-groups.md#the-review-list). Open the message, and compare it with the lists that its hierarchy publishes. **Approve what you found to be right, and ignore the rest.** Never approve an `rmgroup` only because it looks official: anybody can write one.
3. **Checkgroups** are among these messages. **Choose the changes** shows what would change. Additions are ticked and removals are not: tick a removal only if you know that the group is gone. What you leave out does not come up again before the next `checkgroups`.
4. **Unknown groups.** For each group gonn proposes an answer and says why. Look at the peers, the authors and the last article. Take what your readers may want, junk what is misspelt or advertising, and leave the rest for later. If the junk list has grown, [send the exclusions to your upstream](09-subscriptions.md#tell-the-upstream-what-you-do-not-want).
5. **Spam hits.** Once a check or a rule drops articles, set **Says** to **drop** and go through what was dropped. **Nobody else will tell you of a mistake.** [Chapter 19](19-spam-filter.md#when-a-good-article-was-dropped) says what to do about one. While all is in `report`, look whether the hits are right, and whether a check is [ready to drop](19-spam-filter.md#switch-a-check-to-drop).
6. **Spam rules.** Set **Which** to **Past their last day**, and then to **Without a hit**. Remove what nobody needs any more.
7. **Peers.** Look for a queue that only grows, and for a feed that is paused and should not be.
8. **Journal.** Set **When** to the last seven days. Is there a change that none of you made? Then set **Show** to **Logins**: do all of you know the addresses of your own? If not, go to [After a break-in](#after-a-break-in).

By keyboard the unknown groups go fastest: `c` creates, `j` junks, `l` is for later, and Enter takes the proposal. If you speak to your browser, switch the single keys off on that page, since a word may be taken for one.

The [schedule in chapter 12](12-maintenance.md#schedule) has the other jobs, and the commands for these.

## Read the pages

The menu has the pages that your account may open. On a phone it is behind **Menu**. The name of the site is always at the top, for people who run more than one. Each page has a link to the chapter of this handbook about its subject. Every view has an address of its own, with its period and filters, so you can bookmark it or send it to a colleague, who needs an account to open it.

If gonn does not answer, a line at the top says since when, and what is on the page is old. After an upgrade of gonn, an open page says that it has to be loaded again.

### Overview: do I have to do something?

**The large line at the top is the answer.**

| It says | It means |
|---|---|
| All is well | Nothing is on the list below it, and no peer is away. |
| No warnings | Articles wait for a peer that is not connected. That can be over in a moment, so it becomes a warning only after an hour. |
| Nothing is wrong | Something waits for your decision, such as a control message. It can wait until you have time. |
| 2 warnings | Look at it today. |
| 1 urgent problem | Look at it now: the site takes no articles, gets none, or its certificate has ended. |
| Not known now | gonn does not answer, or cannot read the list. What the page shows is from before. |

Below it is the list, the worst first. **What to do** leads to the part of this handbook that helps. The other link leads to the page with the charts. The list follows the [example alerts](11-monitoring.md#alerts), with the same limits, as far as gonn can know them by itself. It also has:

- [control messages](07-groups.md#the-review-list) that wait for review, and [unknown groups](07-groups.md#from-the-list-to-the-decision) that wait for a decision.
- a [flood of spam](19-spam-filter.md#floods) that runs now, and whether its articles get into the groups. It leaves the list when the flood is over.
- [rules of the spam filter](19-spam-filter.md#keep-something-out) past their last day. They no longer do anything.
- a spam filter that drops articles and [keeps no copies](19-spam-filter.md#switch-a-check-to-drop), so that you cannot look for mistakes. The page **Checks and limits** makes the buffer that is missing.
- what gonn could not read, since then the list may lack something.

**The list cannot say that gonn is down,** nor that the port cannot be reached from outside: gonn cannot see either. For that you need a [check from another machine](11-monitoring.md#external-checks).

Some rules look at the past, for example "no articles for an hour". They need that much past first, so they say nothing right after you switched the interface on. That the daily expiry failed is forgotten when gonn restarts.

Then come the site with its listeners, the articles of the last 24 hours, and the peers. In the table of the peers, **Feed to it** has one of these:

| It says | It means |
|---|---|
| 2 connections | Articles go out, or have just done so. |
| nothing to send | No connection, and nothing waits. gonn closes a connection without work, so this is normal. |
| not connected | Articles wait and there is no connection. For a moment that is normal. If it stays, the page of the peer has the reason under **Latest failure**. |
| paused | You [paused](08-peers.md) the feed. The articles wait. |
| – | There is no agreement for this direction. |

### The charts

Feed, Peers, Storage, Readers and Searches have charts for the last **Hour**, **Day**, **Week** or **90 days**. A single high number says little. Whether it is higher than yesterday at this time, or than last week, says more: so begin with **Day**, and look at **Week** if something seems odd.

- **Now** is the latest value. Beside it is the mean, the highest or the lowest of the time that you see.
- **Point at a chart** to read the values of one moment. By keyboard, go to the chart with Tab and use the arrow keys. **Table** shows all values as numbers.
- **A grey field is a time without values,** because gonn did not run or did not keep them. After a restart, a minute or two are missing.
- **"99 of 100 took less time than this"** is the time of the slow ones, not the usual one. They are what others notice.
- **In the longer periods, short peaks get lost.** A value stands for five minutes in the day, for an hour in the week, and for a day in the 90 days. Rates are the mean of that time, but of a queue you see only its length at the end. One that came and went within the day is not in the 90 days.
- **Metric** below a chart is the name of the value in the [reference](../reference/metrics.md) and in Prometheus.

The charts come from a [short history](../reference/metrics.md#the-history-of-metrics) that gonn keeps while the web port is on with `web.admin` or `web.peers`. If both were off until now, the past begins when you switch one on.

### Feed: does it run, and how much comes in?

| Chart | Look for |
|---|---|
| Articles by decision | *Accepted* follows the day: more in the evening, less at night. A sudden stop means that an upstream is down, or gonn takes nothing. *Refused* are mostly articles that gonn had already; with several upstreams they are the largest part, which is good. Many *rejected* or *junk and spam* mean that a peer sends [groups that you do not carry](09-subscriptions.md#tell-the-upstream-what-you-do-not-want), or that the [spam filter](19-spam-filter.md) drops much; the page **Spam hits** shows what it dropped. *Deferred* should be zero. |
| Size of accepted articles | How much the buffers take in, and so how long [they last](06-storage.md). |
| Time to answer peers | How long a peer waits for gonn. If it grows, the disk or the writer cannot keep up: look at Storage. |
| Offers put off | *In transfer* is normal. The other two should be zero. |

If gonn takes no articles, the page says so at the top, and with full access also the reason ([chapter 17](17-troubleshooting.md#admission-paused-or-stopped)).

### Peers: who falls behind?

The chart has the five longest queues. **A queue that goes up and down is normal. One that only goes up belongs to a peer that is down or too slow.** The table below has all peers, each with what waits now, its queue over the period, how many articles it took in a second, its connections, and the directions of the feed.

The name of a peer leads to its own page:

| Chart | Look for |
|---|---|
| Articles that wait for it | Whether the queue gets shorter again. |
| Its answers | *Refused* are mostly articles that it got from others first. If it refuses everything, it has a faster feed for all of it, or does not carry your groups. *Deferred* means that it asks for the article again later, for example because its disk is full. |
| Time until it answers | The way there and back, and the time that it takes. If only this grows, the peer or the line is slow, not you. |
| Connections to it | If it stays at the most that you [allow](08-peers.md#choosing-the-number-of-connections) while articles wait, more connections may help. |

**With full access, the page of a peer also has its state and settings,** with buttons to pause a feed, empty the queue and remove the peer. [Chapter 8](08-peers.md) explains them, and [chapter 9](09-subscriptions.md) the groups.

**A peer that only sends to you has no charts of its own,** since gonn counts what comes in for the whole site and not for each peer. See Feed.

If a peer asks how its feed is doing, it need not ask you: the [peers' app](09-subscriptions.md#letting-the-peer-manage-its-own-request) shows it the same charts for itself.

### Storage: does the disk keep up, and is there room?

| Chart | Look for |
|---|---|
| Free space | A line that falls for weeks. Buffers have a fixed size, so what grows is [something else](06-storage.md#disk-space), often a long queue. |
| How busy the writer is | Near 100 %, the feed waits for it ([chapter 14](14-performance.md)). |
| Time for commits and syncs | Milliseconds on an SSD. A time that is suddenly much longer can be a disk that begins to fail. |
| Work left for compactions | Up and down is normal. If it grows for hours, the disk is too slow for the feed, or too full. |
| Syncs of the buffers | One buffer that is slower than the others. With more than five buffers, the chart has the slowest, and a table all of them. |

**With full access, the page begins with the metabufs, their buffers and the rules.** [Chapter 6](06-storage.md) explains these words. "Keeps articles" is an estimate: the size of the metabuf by what came in during the last day. It says **Not known yet** until gonn has measured a whole day, so also on the first day after an upgrade to a gonn that has this page. While a metabuf is not full, it keeps all.

Changes come in two kinds:

| | What | When it takes effect |
|---|---|---|
| **Staged** | A new metabuf, a new buffer, a new or changed rule | When you press **Apply…**. Until then it is in a box at the top. **Drop…** throws it away. |
| **At once** | Retire, drain or delete a buffer | When you answer the question. None of them can be undone. |

**For groups with storage of their own, go in this order:** a new metabuf, a buffer in it, a rule that sends the groups there, and then **Apply…**. The question before it says what will be made, how much space that takes, and how much is free. gonn refuses if less than [`disk.min-free`](../reference/environment.md#free-space) would remain. It also refuses if somebody changed something since the question was shown: look at the box again, and apply again.

**To take a buffer away,** retire it, wait until it is empty or drain it, and then delete it. Draining removes all its articles, so your readers lose them. If a drain fails, for example because the disk has an error, some articles are gone and others not: drain it again.

### Readers: do their posts get out?

| Chart | Look for |
|---|---|
| Posts | *Mail failed* should be zero. Each one is a reader whose post did not reach a [moderator](17-troubleshooting.md#posts-to-moderated-groups-fail). Many *over a limit* can be a stolen account. |
| How long readers wait | For the answer to a post, and for a group to open in the web newsreader. |
| Requests of the web newsreader | *Failed* should be zero. The log has the cause. |
| Sessions in the web newsreader | How many devices used it in the last ten minutes. |

The page has no names. Who posts what is not in the statistics.

### Searches: do they work, and find the newest articles?

| Chart | Look for |
|---|---|
| Searches | *Failed* should be zero. *Aborted* is normal: the reader left, or typed on. |
| Time for a search | It grows with the number of articles that you keep. |
| How far the header file is behind | About a second. Searches do not find what is newer. |
| Size of the header file | It grows until your buffers are full. |

If searches are [switched off](12-maintenance.md#the-header-file-for-searches), the page says that it has no values.

### Spam filter: what does it find?

The page has what [`gonn spam status`](19-spam-filter.md#read-the-reports) shows, and the past.

- **Floods** that run now are at the top, the largest first, with who sent the first article. "They get through" means that no check or rule drops them: [decide what to do](19-spam-filter.md#floods).
- **Checks** has the mode and limit of each check, and its hits of the last day and week, those that were only reported and those that were dropped apart. With full access, its name leads to the hits. If nothing was found, or all checks are off, the page says so.

| Chart | Look for |
|---|---|
| Hits by check | A sudden rise is a flood, or a check that is wrong about something new. |
| Hits by peer | A peer that stands out for long. Tell its operator. |
| Hits by rule | A rule that hits far more than you meant it to, or one that no longer hits and can go. |

The last two have the five with the most hits in the time that you see. gonn keeps the past of the 50 rules with the most hits.

A read-only account sees all rules together and not their names, since a name can say whom a rule is about. For a flood that a reader sends, it sees "a reader".

[Chapter 19](19-spam-filter.md) says how to work with the filter. The next pages are for that, and for full access only.

### Spam hits: is the filter right?

Each hit has the time, the subject and the sender, the check or rule that found it, what was counted and the limit, and what became of the article. The hits of one flood are one row, which opens.

- **"Says" is the word of one check or rule.** What became of the article stands above it. The two can differ: a check that says `report` does not save an article that a rule drops.
- **The subject leads to the article,** as [text without anything that loads or runs](19-spam-filter.md#read-the-reports), and from there to a rule for all that are like it.
- **What became of an article?** takes a Message-ID and says whether gonn accepted the article, dropped it or never saw it. Use it when a peer or a reader asks. It works for articles without a hit too.
- **"The article is not here any more"** means that it is no longer stored, or was a post that gonn refused. Then there is nothing to show and nothing to make a rule from.

### Spam rules: what do yours do?

The list has the rules in the order of the file, with how often and when each last hit. **Which** finds those without a hit and those past their last day. If you change the field, the pattern or the groups of a rule, it counts from the start.

The form of a rule says what is wrong with a pattern while you type. You can [try the rule](19-spam-filter.md#keep-something-out) on the stored articles and on a single one before you save it.

### Checks and limits: when does a check hit?

For each check there are its mode and its limits, each with a button of its own. Below them are the moderated groups and the peers. All of it takes effect at once.

- **Before a check goes to `drop`,** the page shows its latest hits and asks. If there is no buffer for the copies yet, it says how much space that takes, and makes it if you agree.
- **Beside a limit** stands how many of the known hits another one would have left. Hits for which "gonn cannot tell" are mostly from before the limit was changed, or no longer in the list.
- **If a flag or a variable sets a value,** the page names it and has no form, since a change in `site.yaml` would do nothing.

### Groups, readers and what belongs to them

These are pages to change something. Other chapters explain them, beside the commands that do the same:

| Page | See |
|---|---|
| Groups, Control messages, Unknown groups | [Chapter 7](07-groups.md) |
| Control keys: whose control messages take effect without asking you | [The keys](07-groups.md#the-keys) |
| Moderators: where a post to a moderated group goes, and whether the mail server takes it | [Set up moderated groups](10-readers.md#set-up-moderated-groups) |
| Message of the day | [Message of the day](10-readers.md#message-of-the-day) |
| Reader accounts | [Chapter 10](10-readers.md) |

### Settings: what is in use, and from where?

Each setting has its value in use and where that comes from: `site.yaml`, a flag, a variable or the default. **Search** finds a setting by its name, or by what it does. Under the name is a short explanation, and **Reference** has the long one.

**Change** saves the value in `site.yaml` and uses it at once, as `gonn config set` does. If a flag or a variable sets it, that one wins, and the page says so. Before a change that cuts somebody off, such as another address of a listener, the page says who is connected. If it cuts you off yourself, it says where to go on.

These can only be looked at:

- **settings that need a restart.** Edit `site.yaml`, and restart gonn.
- **settings that a stolen session must not have** ([the list](15-security.md#what-an-admin-session-cannot-do)). The page shows the command.

Of a file with a password, the page says only whether one is set.

If somebody edited a file by hand, **Reload the files…** loads it. The question first lists the settings that will change. It cannot say what changes in the other files, such as the groups.

### Maintenance: what can I start by hand?

**Maintenance** has three jobs that gonn otherwise does by itself, or that you need after a fault: [expiry](12-maintenance.md#running-it-by-hand), the [check of the stores](12-maintenance.md#storage), and a new [header file](12-maintenance.md#the-header-file-for-searches). Each says what it does, how long it takes, and what happens if something is wrong.

- When somebody last ran one comes from the journal. **The daily expiry is not there,** since nobody started it. The log has it, and the page **Journal** has it if it failed.
- The job for the header file ends at once, because it only begins the work. How far that is stands below it, under **The file now**.

### Jobs: what runs in the background?

What takes long runs as a job, such as expiry, the check of the stores, and the try of a spam rule. A job does not need your browser: close the page, and it goes on.

- **A line at the top of each page** says what runs, and tells when it has ended. The page **Jobs** has all of them with their progress and result, whoever started them. One that has ended stays there for an hour.
- **To stop a job,** press **Stop** beside it, here or on the page where it began. Every admin with full access can stop the jobs of the others. What it did until then stays. A job without the button cannot be stopped halfway.
- **At most four run at once,** and only one of each kind.
- **When gonn stops, all jobs end.** They do not begin again by themselves.

A job that changes something is in the [journal](#the-journal) when it has ended. A try changes nothing, so it is not there.

### Journal: who changed what?

This page is for accounts with full access. It has [the journal](#the-journal), the latest entry first. Each has the time, what was to be done, on which thing, by whom, and **Done** or **Failed** with the reason. A change of a value also says what was there **Before** and **After**.

**Show** chooses the [kind of entries](../reference/cli.md#the-kinds-of-entries). Filter by who, what, about what, and when too. **Who** and **About** want a whole name, as in `gonn admin log`: `comp.lang.c` does not find `comp.lang.c.moderated`. New entries do not push away what you are reading: a button says how many there are.

Times are those of your browser, not of the server. The page names the time zone.

## The journal

gonn enters every change of the site in a journal: each command that can change something, also one that failed, with the time, who, and on which thing. The checks of the stores and of the mail server are in it too, and so is what none of you did: a peer that asks for other groups, and what gonn does by itself. **It answers the question "what did we change yesterday, before this began?"** It works whether or not the web interface is on:

```console
$ gonn admin log --site /var/lib/gonn --limit 4
2026-12-30T10:56:40Z	command	peer.pause	stopped.example.org	-	done
2026-12-30T10:56:40Z	command	user.add	ann	groups=""	done
2026-12-30T10:56:40Z	command	group.remove	local.nowhere	-	failed: group "local.nowhere" is not carried
2026-12-30T10:56:40Z	command	group.add	local.test	moderated=false description=Tests	done
```

**Who did it:**

| In the journal | It was |
|---|---|
| `kris` | The admin kris, in the browser |
| `command (alice)` | alice, with a `gonn` command and [`sudo`](15-security.md#the-control-socket). The command said so, and gonn cannot check it. If you must be sure, look into the log of `sudo`. |
| `command` | Somebody with a command. gonn does not know who, for example since they logged in as root and used `runuser`. |
| `peer downstream.example.com` | The staff of this peer, in the peers' app or with its API. The details have the login. |
| `reader alice` | The reader alice, in the browser. Only [logins](#logins) are by readers. |
| `gonn` | gonn itself, such as by a signed control message that took effect |

| To see | Run |
|---|---|
| What one admin did in the browser | `gonn admin log --by kris` |
| What somebody did with commands | `gonn admin log --by 'command (alice)'`, and `--by command` for all |
| All that happened to one group, peer, reader or setting | `gonn admin log --about downstream.example.com` |
| Which groups one large change removed | `journalctl -u gonn \| grep 'groups removed'` |
| What gonn did by itself | `gonn admin log --kind own` |
| The last day | `gonn admin log --since 24h` |
| Only one kind of change | `gonn admin log --action config.set` |

**To undo a change, look at what was there before.** The details have it as `old=`, and the page as **Before**:

```text
2026-12-30T10:58:02Z	kris	config.set	articles.crosspost-limit	value=7 old=5 new=7	done
```

Of a long list, such as the groups of a reader, the entry has what was removed and what was added. Not every change has old values: the files with the moderators and the messages of the day are too large, and `gonn group apply` changes too much at once. The [command reference](../reference/cli.md#the-journal-of-changes) has the list.

**An entry has at most 20 names.** A list of groups, a `checkgroups` or an approval of a whole hierarchy can change more. Then the entry names the removed groups first and says how many more there are, and `--about` finds only those that it names. The log has every removed group.

**What is not in it:** passwords, commands that only show something, a daily expiry that went well, good logins over NNTP, and what readers do after the login. An edit of a file by hand is not in it either, only the `gonn reload` after it. The [command reference](../reference/cli.md#the-journal-of-changes) has the details.

**How long it lasts:** the last 10,000 changes, as many of what gonn did, and logins for [90 days](15-security.md#who-changed-what). The journal is in `storage/metadata.sqlite`, so it is in the [backup of that file](13-backup-and-recovery.md#the-metadata-database-while-running), and goes back with it when you restore one. Each change by an admin or a command is also a line `site changed` in the log:

```text
2026/12/30 11:56:40 INFO site changed by=command action=peer.pause about=stopped.example.org result=done
```

**The log is the better witness.** Nobody can delete an entry of the journal in the browser. But who has a shell as the daemon user can change `metadata.sqlite`. They cannot change the journal of systemd, and still less a log that you send to another machine.

### Logins

The journal also has who logged in, but does not mix that with the changes. On the page, choose **Logins**, **Failed logins** or **Everything** under **Show**. Or run:

```console
$ gonn admin log --site /var/lib/gonn --kind all --about alice
2026-12-30T14:20:00Z	kris	session.end	alice	service=web-reader count=2	done
2026-12-30T14:02:11Z	-	login.failed	alice	unknown-names=15 lockout=yes service=web-reader address=2001:db8:1:2::/64 count=20 until=2026-12-30T14:09:40Z	failed: wrong name or password
2026-12-30T09:12:44Z	reader alice	login	alice	session=720h0m0s service=web-reader address=192.0.2.7	done
```

Read it from below. In the morning, alice logged in. In the afternoon, 20 logins from one network failed within seven minutes, five of them for alice and 15 for names that are no accounts, until gonn locked the address out. Then the admin kris ended both sessions of alice, with a new password.

- **One entry of failed logins stands for an hour,** a service and an address. The time is that of the first try, `until` that of the last, and `count` the number. gonn writes it up to a minute later, so it can stand above an entry with a later time.
- **`login.limit`** means that the account had [more logins that day](../reference/cli.md#logins-in-the-journal) than the journal takes. If it is an admin, look at the others in the log, as `login succeeded`: a script, or somebody who hides a login among many.
- **A peer has only the first use of a day,** since its programs send the password with each request.
- **`lockout=yes`** means that gonn [locked the address out](15-security.md#failed-logins-and-the-lockout). It does not count the tries that come after that.

| To see | Run |
|---|---|
| From where an admin logged in | `gonn admin log --kind login --by kris` |
| All logins to one account, also failed ones, and sessions that somebody ended | `gonn admin log --kind all --about alice` |
| Which accounts somebody tries passwords for | `gonn admin log --kind failed-login --since 24h` |

**Go to [After a break-in](#after-a-break-in)** if an admin was not there at the time of a login, if nobody of you knows the address, or if a good login follows many failed ones. Failed logins for names that you do not have (`unknown-names`) are usual on the Internet.

[The reference](../reference/cli.md#logins-in-the-journal) says what exactly is entered. Readers have a right to know what you keep of them, and for how long: see [chapter 15](15-security.md#what-you-can-see-of-a-reader).

## After a break-in

You have lost a device that was logged in, somebody knows a password, or something in the log looks wrong.

**1. Lock the account.** All its sessions end at once:

```sh
gonn admin disable --site /var/lib/gonn kris
```

If you do not know which account it is, close the interface for all: `gonn config set --site /var/lib/gonn web.admin false`. The commands go on working in either case, since nobody can lock them from the browser.

**2. Find out when and from where.** The journal has the logins of the last 90 days, with the address:

```sh
gonn admin log --site /var/lib/gonn --kind login --by kris
gonn admin log --site /var/lib/gonn --kind failed-login --about kris
gonn admin log --site /var/lib/gonn --kind login --since 72h
```

Look for an address that the owner does not know, and note the time of the first login from there. The third list has the logins of all: did the same address use other accounts too? An intruder who has only the cookie of a session does not log in, so there is nothing to see here.

The log of gonn has each login too, as `login failed` or `login succeeded`. The log of your proxy, if you have one, has every request after that:

```sh
journalctl -u gonn | grep -E 'login (failed|succeeded) service=admin'
grep '/admin/api/' /var/log/apache2/news.example.net.log
```

**3. Find out what was changed.**

```sh
gonn admin log --site /var/lib/gonn --by kris
gonn admin log --site /var/lib/gonn --since 72h
```

The first list has every change that was made with this account in the browser. With read-only access there are none. Go through it with the owner of the account, and undo what the owner did not do. `old=` in the details, or **Before** on the page, [says what was there](#the-journal), but never a password. Of a long list, it has what was removed and added.

| You find | What it gave them | Do |
|---|---|---|
| `user.add`, `user.enable`, `user.rotate`, `user.groups`, `user.moderates` | A reader's login, which still works | `gonn reader remove`, or `rotate` for an account that belongs to a reader. Correct its groups. |
| `peer.outbound.set`, `peer.legacy.outbound.set`, `peer.subscription.…` | Your articles, sent to a server of their choice | `gonn peer remove`, or set the right address, password and groups again |
| `peer.inbound.set`, `peer.legacy.inbound.set` | A way to send you articles | `gonn peer remove`, or set the right login again |
| `peer.user.add`, `peer.user.rotate` | A login for the peers' app | `gonn peer user remove`, or `rotate` |
| `group.…`, `controlmsg.…` | Nothing, but your groups are not as they were | Add the missing groups again. `group.remove`, `group.apply` and `controlmsg.apply-checkgroups` name them, the removed ones first; if the entry says "and 30 more", take the names from the lines `groups removed` in the log. Articles that are [still stored](07-groups.md#what-removing-a-group-does) come back. Check the junk list. |
| `controlkey.import`, `controlkey.enable`, `controlkey.pattern` | A key that counts. **Whoever has it can add and remove the groups that it is good for, without a login.** | `gonn group control key list`, and remove what you do not know. Compare the groups of the others. |
| `controlkey.refresh` | What the owner of a key has published, such as a revocation. The new keys that it finds are imported with `controlkey.import`. | Nothing; what is published counts |
| `controlkey.disable`, `controlkey.remove` | Nothing, but true messages now wait for you | `gonn group control key enable`, `defaults`, or `import` |
| `moderators.set`, `moderators.clear` | The posts of your readers to moderated groups, sent by mail to an address of their choice | Set the right list again, from your backup |
| `config.set`, `reload` | A listener on another address, readers or the metrics open that were not, lower limits, or articles that are forgotten sooner | Set the `old` value again with `gonn config set`. After a `reload`, look at `gonn config show --sources`. |
| `storage.rule.set`, `storage.buffer.add`, `storage.sync` | Nothing, but articles go elsewhere, are thrown away (`trash`), or the disk is fuller | Set the rules again. A new buffer can be retired and removed. |
| `storage.buffer.drain`, `storage.buffer.remove`, `storage.buffer.retire` | Nothing | The articles are lost, unless an upstream or a [backup](13-backup-and-recovery.md) still has them. Add a buffer for a retired one. |
| `motd.set`, `mail.check` | A word to your readers, or a test mail to an address of their choice | Set the message again |
| `spam.drop` | A rule or a check that keeps out whatever they like. No peer notices. | For a rule, `gonn spam rule remove`, or set it right again. For a check, `gonn spam mode <check> report`. |
| `spam.rule.add`, `spam.rule.set`, `spam.rule.remove` | With `action=accept`, a way past your filter | `gonn spam rule list`. Remove what you do not know, and correct the others. |
| `config.set` with `spam.…` | A filter that is off, or limits so low that a check that drops takes most articles | `gonn spam status` has the modes and limits. Set them again with `gonn spam mode` and `gonn config set`. |
| `peer.spam` | With `report`, a peer whose spam gets in | `gonn peer spam <peer> check` |
| `peer.purge`, `peer.remove`, `user.remove` | Nothing | A queue is lost. A removed peer [can be brought back](08-peers.md#removing-a-peer). A reader needs a new account. |

**What was dropped does not come back.** If you find a rule or a check that dropped articles, set it right first. Then see what is lost with `gonn spam list --limit 0`, or in the group [`spam`](19-spam-filter.md#the-copies-in-spam). The list keeps only the latest 100 hits of one rule, so after a rule that dropped everything, most are not in it. The metric `gonn_articles_total{decision="spam"}` has the number.

**The logins and the keys outlive the admin's login:** locking the account does not end them. `gonn admin log --about <name>` shows all that happened to one of them.

Look at the second list as well: if you find entries by `command` that nobody of you made, somebody has a shell on the server, or the rights of the daemon user. That is worse, and the web interface is not your problem then. A name in brackets proves nothing here, since an intruder can give any. Compare with the log of `sudo`, and with `site changed` in the log of gonn.

**If the journal begins only shortly before the break-in, look in the log.** Somebody who is logged in as an admin can fill the 10,000 changes of the journal in seconds with a script, so that the older ones go. The log has the same changes as `site changed`.

**4. Know what they saw.** With read-only access, the statistics with the names of your peers. With full access also the groups, the readers with what each may read, the peers with their addresses and login names, the settings with the names of files, the storage, the addresses of the moderators, the hits of the spam filter with the names of readers whose posts were hit, and the journal. Also every stored article, since the pages of the spam filter show them. No stored password: the interface never shows one, except a new one that it has just made up. A new reader account could read every article.

**5. Set a new password, and only then unlock the account:**

```sh
gonn admin rotate --site /var/lib/gonn kris
gonn admin enable --site /var/lib/gonn kris
```

In the other order, the old password works again for a moment. If the same password was used elsewhere, change it there too.

**6. Close the door further.** [Limit `/admin/` to some addresses](#limit-it-to-some-addresses), and remove accounts that nobody needs.

## Programs use the commands

**The interface has no API for programs.** The calls that its pages make are private to them. They have no version, and any release may change them without notice. A script that used them would also need an admin's password.

Use the `gonn` commands, some of which have [`--output json`](../reference/json-output.md), and for numbers over time [Prometheus](11-monitoring.md#prometheus).

## When something does not work

| You see | Cause and fix |
|---|---|
| `404` at `/admin/` | `web.admin` is off. `gonn config show` has the value in use. |
| "There is no admin account yet" | Make one with `gonn admin add`. |
| "Wrong name or password", and you are sure of both | The account is disabled (`gonn admin list`), or it is the account of a reader or peer. gonn does not say which, so as not to help somebody who guesses. |
| "Too many failed logins from your address" | The address is [locked out](15-security.md#failed-logins-and-the-lockout) for 15 minutes, for all logins together. If it hits everybody, gonn sees only the proxy: set `web.trusted-proxies`. |
| `403` with a page of Apache | Your address is not in `Require ip`. The access log of Apache has the address that it saw. |
| "The request came from another site" | The proxy does not pass on `Host` (`ProxyPreserveHost On`). |
| You are logged out all the time | A new password, a restart of gonn, or an hour without use. If it happens right after each login, the proxy or the browser drops the cookie. |
| Charts are empty | The history began less than two minutes ago, or cannot be read. The log has the reason ([messages](../reference/log-messages.md)). |
| "… has changes that are not loaded yet" | Somebody edited that file. Press **Reload the files…** on the page **Settings**, or run `gonn reload`, or undo the edit. Then try again. |
| "Something went wrong on the server. Its log has the reason." | gonn could not read or write something, often because the disk is full or a file has another owner. The browser does not get the details. Look for `admin request failed` in the [log](../reference/log-messages.md#the-admin-interface). |
| "gonn cannot read the rules and what is staged" | Somebody edited `storage-proposed.yaml`, and it is no longer valid. Mend it, or press **Drop…**, which does the same as [`gonn storage discard`](06-storage.md#drop-what-is-staged). |
| "This page is for accounts with full access" | Your account is read-only. `gonn admin access <name> full` changes that. |
| A peer has no past, and others do | The agreement is new. With more than about a hundred peers, those with the least traffic have only their queue and what they accept and refuse, which the warnings need. |

## Checklist

- [ ] Each person has an account of their own, and read-only access if that is enough
- [ ] Long passwords, used nowhere else
- [ ] `/admin/` limited to known addresses, if your admins have such, and tested from another one
- [ ] The web port not reachable past the proxy
- [ ] The fail2ban filter has `admin`
- [ ] `/admin/` in the access log of the proxy
- [ ] Somebody does [the weekly round](#the-weekly-round)
- [ ] Alerts set up besides, since the pages call nobody

## See also

- [Monitoring](11-monitoring.md)
- [Security](15-security.md)
- [`gonn admin`](../reference/cli.md#gonn-admin)
- [The admin interface in the management API reference](../reference/management-api.md#the-admin-interface)
