# 20. The admin interface

gonn has web pages for the people who run the site. They show in the browser whether the site is well, how the feed, the peers and the disk did over the last hour, day, week and 90 days, and who changed what. This chapter says how to switch them on, who gets in, how to read them, and what to do if somebody got in who should not.

**The pages only show. To change something, use the `gonn` commands.** The one thing you can change in the browser is whether you are logged in.

You do not need the interface to run a site. All that it shows can also be had from [`gonn stats`](11-monitoring.md#gonn-stats), [Prometheus](11-monitoring.md#prometheus) and [`gonn admin log`](#the-journal). It helps if you have no Prometheus, or if somebody without a shell on the server should see how the site does. It raises no alarm by itself: nobody learns of a problem who does not look. For that, use the [alerts](11-monitoring.md#alerts).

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
| Journal | yes | no |

**Give read-only access to those who only want to know how the site does,** such as a colleague on call. It covers the statistics: the numbers of the site and its searches, and the names of your peers and buffers with theirs. It has no names of readers or groups, no addresses, and no errors with paths, so it shows less than `gonn stats` prints. gonn checks the access at every request, not only in the menu.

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

**Accounts can only be managed with commands,** so nobody who gets into the interface can make an account to come back with, or lock you out. They are in [`admins.yaml`](../reference/site-directory.md#files), with verifiers and not the passwords themselves. Use the commands and not an editor: a command that saves the file overwrites what you typed there and did not [load with `gonn reload`](05-configuration.md#editing-files-by-hand).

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

**Keep `/admin/` in the access log of the proxy.** gonn logs failed logins but not successful ones, so that log is the only place that tells when somebody got in, and from where. The example leaves only `/readers/` out.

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

- free space below twice [`disk.min-free`](../reference/environment.md#free-space). Below `disk.min-free` itself, gonn takes no more articles.
- [control messages](07-groups.md#the-review-list) that wait for review, and [unknown groups](07-groups.md#from-the-list-to-the-decision) that wait for a decision.
- what gonn could not read, since then the list may lack something.

**The list cannot say that gonn is down,** nor that the port cannot be reached from outside: gonn cannot see either. For that you need a [check from another machine](11-monitoring.md#external-checks).

Some rules look at the past, for example "no articles for an hour". They need that much past first, so they say nothing right after you switched the interface on.

Then come the site with its listeners, the articles of the last 24 hours, and the peers. In the table of the peers, **Feed to it** has one of these:

| It says | It means |
|---|---|
| 2 connections | Articles go out, or have just done so. |
| nothing to send | No connection, and nothing waits. gonn closes a connection without work, so this is normal. |
| not connected | Articles wait and there is no connection. For a moment that is normal. If it stays, the log has `outbound connection failed` with the reason. |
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
| Articles by decision | *Accepted* follows the day: more in the evening, less at night. A sudden stop means that an upstream is down, or gonn takes nothing. *Refused* are mostly articles that gonn had already; with several upstreams they are the largest part, which is good. Many *rejected* or *junk* mean that a peer sends [groups that you do not carry](09-subscriptions.md#tell-the-upstream-what-you-do-not-want). *Deferred* should be zero. |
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

### Journal: who changed what?

This page is for accounts with full access. It has [the journal](#the-journal), the latest entry first. Each has the time, what was to be done, on which thing, by whom, and **Done** or **Failed** with the reason.

Filter by who, what, about what, and when. **Who** and **About** want a whole name, as in `gonn admin log`: `comp.lang.c` does not find `comp.lang.c.moderated`. New entries do not push away what you are reading: a button says how many there are.

Times are those of your browser, not of the server. The page names the time zone.

## The journal

gonn enters every change of the site in a journal: each command that can change something, also one that failed, with the time, who, and on which thing. **It answers the question "what did we change yesterday, before this began?"** It works whether or not the web interface is on:

```console
$ gonn admin log --site /var/lib/gonn --limit 4
2026-12-30T10:56:40Z	command	peer.pause	stopped.example.org	-	done
2026-12-30T10:56:40Z	command	user.add	ann	groups=""	done
2026-12-30T10:56:40Z	command	group.remove	local.nowhere	-	failed: group "local.nowhere" is not carried
2026-12-30T10:56:40Z	command	group.add	local.test	moderated=false description=Tests	done
```

`command` stands for everybody who used a `gonn` command. gonn cannot tell them apart, since they all come as the daemon user. If you need to know who it was, let your administrators use `sudo`, which [logs their names](15-security.md#the-control-socket).

| To see | Run |
|---|---|
| All that happened to one group, peer, reader or setting | `gonn admin log --about downstream.example.com` |
| The last day | `gonn admin log --since 24h` |
| Only one kind of change | `gonn admin log --action config.set` |

**What is not in it:** passwords, commands that only show something, what gonn does by itself, such as a signed control message that takes effect, and what a peer changes in its own subscription. An edit of a file by hand is not in it either, only the `gonn reload` after it. The [command reference](../reference/cli.md#the-journal-of-changes) has the details.

**How long it lasts:** the last 10,000 entries, in `storage/metadata.sqlite`. So it is in the [backup of that file](13-backup-and-recovery.md#the-metadata-database-while-running), and goes back with it when you restore one. Each entry is also a line `site changed` in the log:

```text
2026/12/30 11:56:40 INFO site changed by=command action=peer.pause about=stopped.example.org result=done
```

**The log is the better witness.** Nobody can delete an entry of the journal in the browser. But who has a shell as the daemon user can change `metadata.sqlite`. They cannot change the journal of systemd, and still less a log that you send to another machine.

## After a break-in

You have lost a device that was logged in, somebody knows a password, or something in the log looks wrong.

**1. Lock the account.** All its sessions end at once:

```sh
gonn admin disable --site /var/lib/gonn kris
```

If you do not know which account it is, close the interface for all: `gonn config set --site /var/lib/gonn web.admin false`. The commands go on working in either case, since nobody can lock them from the browser.

**2. Find out when and from where.** Failed logins are in the log of gonn. Successful ones are only in that of your proxy, if you have one, as `POST /admin/api/session` with status `200`:

```sh
journalctl -u gonn | grep 'login failed service=admin'
grep 'POST /admin/api/session' /var/log/apache2/news.example.net.log
```

**3. Find out what was changed.**

```sh
gonn admin log --site /var/lib/gonn --by kris
gonn admin log --site /var/lib/gonn --since 72h
```

The pages can change nothing, so `--by kris` should print `no entries`. Look at the second list as well: if you find entries by `command` that nobody of you made, somebody has a shell on the server, or the rights of the daemon user. That is worse, and the web interface is not your problem then. Compare with `site changed` in the log.

**4. Know what they saw.** With read-only access, the statistics with the names of your peers. With full access the journal too, and so the names of groups, readers and admins that were changed, but no password. The interface never shows one.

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
| A peer has no past, and others do | The agreement is new. With more than about a hundred peers, those with the least traffic have only their queue and what they accept and refuse, which the warnings need. |

## Checklist

- [ ] Each person has an account of their own, and read-only access if that is enough
- [ ] Long passwords, used nowhere else
- [ ] `/admin/` limited to known addresses, if your admins have such, and tested from another one
- [ ] The web port not reachable past the proxy
- [ ] The fail2ban filter has `admin`
- [ ] `/admin/` in the access log of the proxy
- [ ] Alerts set up besides, since the pages call nobody

## See also

- [Monitoring](11-monitoring.md)
- [Security](15-security.md)
- [`gonn admin`](../reference/cli.md#gonn-admin)
- [The admin interface in the management API reference](../reference/management-api.md#the-admin-interface)
