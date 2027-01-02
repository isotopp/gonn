# 15. Security

This chapter describes who can reach what on a gonn site, with which credential, and how to keep each door narrow.

## Who can do what

| Entry point | Who | Credential | Can do |
|---|---|---|---|
| Control socket `run/control.sock` | Local users who can open it | File permissions | Everything: configuration, accounts, peers, storage, expiry |
| NNTP listeners, transit mode | Peers | Inbound username and password (per peer) | Offer articles. With `HEAD` and `STAT`, ask by Message-ID for an article in any group you carry, also one the peer does not get, and read its [header](../reference/nntp-responses.md#transit) |
| STARTTLS listener, without TLS | [Legacy peers](#legacy-peers) | Their address | Offer articles. Nothing else. |
| NNTP listeners, reader mode (after `MODE READER`, while `reader.enabled` is on) | Readers | Reader username and password | Read allowed groups; post to allowed groups, and so send mail to the moderators of moderated ones; cancel own posts |
| Management HTTPS `/peers/` | Peers' staff | Inbound login or dedicated management login | Read the peer's subscription and statistics, and the [sums of the whole site](../reference/management-api.md#get-peersapiv1peerstatistics); change its request |
| Management HTTPS `/readers/`, if `web.readers` is on | Readers | Reader username and password, then a session cookie | As in reader mode, and keep their own groups, marks, rules and settings |
| Management HTTPS `/admin/`, if [`web.admin`](20-admin-interface.md) is on | [Admins](20-admin-interface.md#who-gets-in) | Admin name and password, then a session cookie | Read the statistics. With full access, also read the [journal of changes](#who-changed-what), and change groups, readers, peers, the spam filter, storage and most settings, [but not all that a command can](#what-an-admin-session-cannot-do) |
| Management HTTPS `/` and `/handbooks/` | Anyone who can reach it | None | Read the welcome page and this documentation |
| Management HTTPS `/metrics` | Prometheus | Bearer token from `metrics.token-file` | Read counters |
| Metrics HTTP | Anyone who can reach it | None | Read counters |
| Outbound connections | gonn, to peers | Outbound password per peer, stored in plain text; none for a legacy peer | Offer articles to the peer |
| Outbound mail | gonn, to the mail server in `mail.server` | Password in `mail.password-file`, in plain text | Send mail as `mail.from`, to the addresses in the moderators list |

Every network service except metrics HTTP requires TLS 1.2 or later, and every NNTP command except `CAPABILITIES`, `HELP`, `STARTTLS`, `MODE READER` and `QUIT` requires TLS. Every command that reads, offers, or posts an article also requires a login. The exception to both are the commands with which a [legacy peer](#legacy-peers) offers its articles. A login works only where the table says: a peer login not for reading, a reader login not for transit or a peer's subscription, and neither for the admin interface. On NNTP the session's mode decides which accounts a login is checked against, and `MODE READER` must come before the login. Two kinds work in two places. A reader login is good for NNTP and the web interface. The inbound login also manages the peer's subscription; give the peer a dedicated management login if its staff should not have the feed password (chapter 9).

## The control socket

Anyone who can connect to the control socket controls the site. gonn has no other check: it relies on file permissions.

- The socket's directory must be owned by the daemon user and closed to everyone else (`0700`), or gonn refuses to start: `control socket directory ... must be private and owned by the daemon user`.
- The socket itself is `0600`.
- Root can always connect.

**The commands check whom they talk to,** since a request can have a password. They send nothing if `.control-address` or the gonn at the socket belongs to another user than your own or root. Root also accepts the owner of `site.yaml`. So a command that you run by mistake in a directory of somebody else gives nothing away. This does not hold for root itself in a directory with a `site.yaml` of theirs: run commands as the daemon user, and name the site with `--site` or `GONN_SITE`. By default `sudo` does not pass on `GONN_SITE`, and without it a command looks in the current directory.

Run administrative commands as the daemon user (`runuser -u gonn -- gonn ...`, chapter 3). Do not add people to the `gonn` group to give them access; the directory is closed to the group anyway. Give administrators `sudo` rights to run `gonn` as the daemon user instead, and log those.

If you move the socket with `paths.control-socket`, the same rules apply to its directory.

## Files and permissions

gonn creates everything in the site directory private to the daemon user (directories `0700`, files `0600`; only the certificate is `0644`, as it is public) and checks some of it:

| File | Holds | gonn checks |
|---|---|---|
| `peers/<peer>/identity.yaml` | Inbound verifier; **outbound password in plain text** | Refuses to load it unless it is a regular file closed to group and others |
| `peers/.removed/<peer>-<UTC time>/` | The files of a [removed peer](08-peers.md#removing-a-peer), with the same verifier and **password in plain text**, until you delete them | Nothing; it never loads them |
| `peers/<peer>/` | Peer files | Refuses to write to it unless it is private |
| `nnrp/readers.yaml` | Reader verifiers | Refuses to load it unless private |
| `admins.yaml` | Admin verifiers | Refuses to load it unless private |
| `storage/metadata.sqlite` | [Who changed what](#who-changed-what), without passwords, and what [unknown groups](#unknown-groups) need | Nothing; it creates it `0600` |
| `storage/users/*.sqlite` | [What each web reader reads](#what-you-can-see-of-a-reader), and hashes of session secrets | Nothing; it creates them `0600` in a directory of mode `0700` |
| `tls.key` | TLS private key | Refuses to start or reload unless it is a regular file closed to group and others |
| Mail password file (`mail.password-file`) | Password for the mail server, **in plain text** | Refuses to start, reload or change a setting while `mail.server` is set, unless it is a regular file closed to group and others |
| Metrics token file | Bearer token | Refuses to start or reload if it is not a regular file closed to group and others; answers `503` while it is missing or if it becomes readable; warns if the token has fewer than 32 characters |

**The header file** in `storage/headers/` has the author, subject, date and groups of every stored article. It shows who wrote what and when, as the buffers do, and nothing that is not in the articles. Only the daemon user and root can read it. Readers get at it only through searches, and see only what is in their own groups ([below](#searches)).

Keep the site directory `0700` and owned by the daemon user. gonn warns at the start if its group or others can write to it, since they could replace the files there. If the TLS key lives outside the site directory, as with the hooks in chapter 4, it must still be owned by the daemon user with mode `0600`.

Passwords for peers' inbound logins, management logins, readers, and admins are stored as Argon2id verifiers. Outbound peer passwords and the mail password must be usable, so they are stored as given. Treat backups as secret (chapter 13).

## Network exposure

- **NNTP**: peers and readers share the two ports. Without readers, open them to your peers' addresses only, if you can: firewall rules by peer address add a layer the login alone does not. With readers, open them to your readers too, and if those are on known networks, restrict the ports to those networks and your peers.
- **Management HTTPS**: open to peers who manage their subscriptions, to readers if `web.readers` is on, to admins if `web.admin` is on, and to Prometheus if it uses the token endpoint. Nothing else is served there except `/metrics`, the three web apps with their interfaces, the welcome page, and the handbooks. The pages are served with a strict content security policy (`default-src 'self'`, no framing, no form posts), and they load nothing from other sites: their scripts and stylesheets come from the listener itself, and their API calls go to the same listener. The answers to those calls have a policy too, under which a browser loads and runs nothing, and shows them in no page of another site. If somebody follows a link from a page to another site, that site does not learn where the link was (`Referrer-Policy: same-origin`). Wrong tokens for `/metrics` are in the log as `metrics token refused`, at most once a minute with their number. They lock nobody out, since a Prometheus with an old token would then lose its address for all logins.
- **The admin interface** is on the same port as the rest, so whoever reaches the newsreader reaches its login page. If your admins come from known addresses, [let only those reach `/admin/`](20-admin-interface.md#limit-it-to-some-addresses). While `web.admin` is off, as it is by default, there is nothing at that path.
- **The handbooks** at `/handbooks/` are there for everybody who reaches the management listener, and cannot be switched off. They are part of the program: the same text as in gonn's public source, without a name, setting or version of your site. They do show that the site runs gonn, as the welcome page does. That one also shows the version, from which others can tell which known faults your site has; `web.show-version` switches it off. If you do not want that, refuse the path in a [reverse proxy](05-configuration.md#behind-a-reverse-proxy); the [example for Apache](../examples/proxy/apache.conf) has the lines, commented out. **If you feed peers who choose their groups themselves, leave `/handbooks/peer/` open:** the help in their app and the [handout](../handouts/peers/feed-subscription.md) lead there. **If you have readers, leave `/handbooks/reader/` open** for the same reason: the help of the newsreader and the [handout for readers](../handouts/readers/getting-started.md) lead there. The example does both. Links from there to these pages, such as the reference, are then refused to them.
- **Metrics HTTP**: loopback or a private network only. It has no authentication. It reveals every peer's name, queue depth, reply counts and round trips, sync times, article counts, free space, the admission state and the buffer names ([metrics reference](../reference/metrics.md#what-the-plain-listener-reveals)). When it is bound to anything but loopback, gonn warns at start, on `reload` and on `config set`:

  ```text
  WARN plain metrics listener is not on loopback; it serves peer names and traffic without authentication address=[::]:9564
  ```

  For a Prometheus on another host, use the token endpoint on the management listener (chapter 11).

Peers are identified by their login, not by their address: in the cloud, peers share egress addresses, move between them, and sit behind NAT, so an address says little about who connects. gonn has no list of addresses that restricts peers with a login. Only [legacy peers](#legacy-peers) are known by address, as in INN's `incoming.conf`. A firewall rule by address is still a useful extra layer where your peers' addresses are stable. Client certificates for peers (mutual TLS) would be a stronger check; gonn does not have them.

### Legacy peers

The feeds of a [legacy peer](08-peers.md#legacy-peers) have neither TLS nor a login. gonn has them because many INN sites can do no better. Each one is a door that only an address keeps:

- **Anybody on the way can read, change, drop and add articles**, in both directions. What is filed from such a feed has the peer's name in `Path`, but is no proof that the peer sent it. Your other peers get it from you.
- **Anybody who sends from the address can feed you**: other users of that host, others behind its NAT, a later owner of the address, and for a host name whoever controls the DNS. An answer from a forged DNS also counts. Prefer fixed addresses, and small networks to large ones.
- **Such a feed can do no more than a peer with a login**: offer articles. They go through the same checks. A group control message takes effect by itself only with a good signature, as from every peer. An `Approved` header is as easy to forge as from any peer.
- **Never by address or without TLS**: readers, the web, and every password. From the address of a legacy peer, `AUTHINFO` without TLS gets `483`, as from any other. gonn sends no login to a legacy peer, also when it asks for one.
- **Its sessions do not count among those waiting for a login**, and the limit for one address does not hold them back, unless you have paused the peer. Instead, all sessions of one legacy peer together may take a quarter of `GONN_MAX_SESSIONS`, so it cannot shut out the others.

Give such a peer no group that is not public. Let only its address through the firewall to port 119, if the port serves nobody else. `gonn peer list` shows which peers are legacy, and gonn warns of each at the start.

## Logins

Logins in transit mode, in reader mode and on management are defended in the same way. Management stands for the whole web here: the logins of peers, web readers and admins.

**Every login costs the same.** Each attempt with a well-formed password runs one Argon2id password check, also when the name is unknown or the account is disabled; those are checked against a dummy verifier made at start. The reply is the same in each case (`481 Authentication rejected` on NNTP, `401` on management), so neither the reply nor its timing tells an attacker whether a name exists.

**Password checks wait for a slot.** At most four checks run at once for NNTP, peers and readers together, because each takes 64 MiB of memory. Peers, readers and admins on the web share another four. A login that finds all four busy waits:

- On NNTP, until the session's login deadline, 20 seconds after it connected unless `login.deadline` says otherwise. Then it gets `400 Authentication temporarily unavailable`, and the connection closes. If the deadline passed while it waited after [failures](#failed-logins-and-the-lockout), it still has 10 seconds.
- On management, up to 20 seconds (`web.login-wait`), then `503` with `Retry-After: 1`.

The log then has `logins find no free place`, at most once a minute for each service, and [`gonn_logins_total`](../reference/metrics.md#logins) counts them.

**Those who wait are served in turn by network,** which is an IPv4 address or an IPv6 /48, and within one network in the order they came. So a network with hundreds of logins at once delays those of the others by a check or two, and itself for longer. For the web, `web.trusted-proxies` must name a reverse proxy: otherwise all behind it are one network.

**Nobody can take all NNTP sessions.** The limits count the sessions of both modes together:

| Limit | Default | A further connection or login gets |
|---|---|---|
| All sessions | `GONN_MAX_SESSIONS`, 256 | `400 Too many connections` |
| Sessions of one peer, by login or as a [legacy peer](#legacy-peers) before TLS | a quarter of `GONN_MAX_SESSIONS`, 64 | `400 Too many connections of this peer` |
| Sessions of one reader account | `reader.max-sessions-per-account`, 16 | `400 Too many connections of this account` |
| Sessions of all readers | three quarters of `GONN_MAX_SESSIONS`, 192 | `400 Too many connections of readers` |
| Sessions that have not logged in | half of `GONN_MAX_SESSIONS` | `400 Too many sessions waiting for login` |
| Sessions that have not logged in, from one address (IPv6: one /64) | `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS`, 8 | `400 Too many sessions waiting for login from your address` |

The connection is closed after the reply. A session stops counting against the two login limits once it logs in.

- **A network that connects and never logs in does not keep others out.** When the places before the login are full, gonn closes the oldest of these sessions from the network that has the most (IPv4 /24, IPv6 /48), and the newcomer gets its place. A newcomer from that same network is refused. An attack from very many networks can still disturb logins.
- **Readers cannot crowd out the peers,** since a quarter of the sessions is never for readers. Raise `GONN_MAX_SESSIONS` if they come near their share. If one user needs more connections, raise the limit for each account with `gonn config set reader.max-sessions-per-account`; it takes effect at once.
- **Sites with few sessions** have small shares: see the [table](../reference/environment.md#shares-of-the-sessions).

A session that has not logged in is closed at its login deadline (`login.deadline`, 20 seconds by default), and after three failed logins.

### Web connections

**Open web connections are limited,** so that they cannot take the files that NNTP, the queues and the stores need. A connection over a limit is closed at once, before TLS:

- **In all:** a quarter of the files that gonn may open, or less if NNTP and the stores need them, and at most 16,384. The systemd unit allows 65,536 files, so 16,384 connections. With a limit of 1024 it is 256.
- **From one address** (IPv6: one /64): 100, and never more than half of all. `gonn config set web.max-connections-per-address` changes it at once. Browsers need one to six each, so raise it if many readers share an address, as behind the NAT of a school.
- **Loopback and the addresses in `web.trusted-proxies`** have only the limit in all, since many users come from there. A reverse proxy on another host that is not named there counts as one address. [Name it](05-configuration.md#behind-a-reverse-proxy), and let the proxy limit the connections of its clients: gonn does not see those.

The journal says at most once a minute how many were refused:

```text
WARN web connections refused service=management count=212 over-total=0 over-address=212 addr=192.0.2.7
```

Many from one address may be a broken client or an attack; keep the address out with the firewall. The [reference](../reference/management-api.md#limits-for-connections) has the exact numbers, also for the plain metrics listener.

### Failed logins and the lockout

**Repeated failures are slowed, then shut out.** gonn counts failed logins in memory, per source address and per login name, for NNTP transit, NNTP readers and the web together. A reader, a peer and an admin with the same name count apart, since they are different accounts. An IPv4 address counts on its own, an IPv6 address with the rest of its /64.

- **The wait.** After 5 failures (`GONN_LOGIN_DELAY_AFTER`), each further attempt from that address or for that name waits before its password is checked: 1 second, then twice as long with each failure, up to 30 seconds (`GONN_LOGIN_MAX_DELAY`). If both the address and the name have a wait, the longer one applies.
- **Attempts for one name from one address wait for each other** as soon as further failures would bring a wait. So many attempts sent at once are no faster than one after the other. Failures from other addresses do not count for this: nobody can make you wait in line by guessing at your name from elsewhere. On the web, an attempt that has stood in line for longer than `GONN_LOGIN_MAX_DELAY` and `web.login-wait` together, 50 seconds by default, gets `503`. On NNTP, only the latest attempt waits behind the one whose turn it is, for as long as that takes, 30 seconds by default, and then for its own delay. The others get `400 Authentication temporarily unavailable` at once, without a password check, and the connection closes. They do not count as failures, and the client can try again. So a device with an old password that gives up and comes back takes at most two of the sessions before login of its address.
- **The lockout.** After 20 failures (`GONN_LOGIN_LOCKOUT_AFTER`; `0` turns it off), of which at most 5 count for each name, the address is locked out for 15 minutes (`GONN_LOGIN_LOCKOUT`), and then counting starts again from nothing. The lockout shuts the address out of all services, whichever it failed on. It stops logins only: open NNTP sessions and web sessions go on.
- **The end of a count.** A count ends 10 minutes (`GONN_LOGIN_WINDOW`) after its latest failure. For an address, only failures that count towards the lockout prolong it.
- A locked-out address gets `481` on NNTP, the same reply as a wrong password, and `429` with `Retry-After` on management. No password is checked.
- **A successful login clears only its own name:** the count of the name, and what this name added to the count of the address. The failures of other names still count towards the lockout. Otherwise anybody with a login of their own could guess the passwords of others without ever being locked out. The wait of the address does begin anew, so others behind it need not wait for one device that fails.
- **Failed logins at the admin interface all count,** also more than 5 for one name. Only a login of the same admin clears them, and no login does if they were for several admins.
- **Names are never locked out.** Anyone who knows a reader's or a peer's login name could otherwise keep that account locked out for good. A name only gets the growing wait, which makes every attempt on it, from any address, wait up to `GONN_LOGIN_MAX_DELAY`, but never refuses the real owner.
- The wait takes no password-check slot. On NNTP it runs in full, even past the login deadline. Cutting it at the deadline would let a client skip the wait by sending its password just before the deadline; refusing a login whose wait does not fit would refuse every login for a name with ten or more failures, which is the name lockout gonn avoids. A session that waited past its deadline is closed after the reply unless it logged in, and it counts against the login limits above while it waits.
- The counts are lost on restart, and at most 100,000 addresses and 100,000 names are counted. When a table is full, the entry whose latest failure is oldest goes.

**Shared addresses.** Readers behind one NAT or carrier-grade NAT share an address. One misconfigured newsreader that tries an old password again and again does not lock out the others, since at most 5 of its failures count. Four of them, or somebody who tries many names, lock out everyone behind that address for `GONN_LOGIN_LOCKOUT`. If many of your readers come from a few addresses, raise `GONN_LOGIN_LOCKOUT_AFTER`, shorten `GONN_LOGIN_LOCKOUT`, or turn the lockout off with `GONN_LOGIN_LOCKOUT_AFTER=0` and rely on the wait and on fail2ban. The same holds for peers sharing a cloud egress address.

**Reverse proxies.** Behind a reverse proxy, all users of the web share its address, unless `web.trusted-proxies` names it ([chapter 5](05-configuration.md#behind-a-reverse-proxy)). Without it, 20 wrong passwords from anyone lock out all of them, and fail2ban would block the proxy. With it, anybody who can connect to gonn from the proxy's address can pretend to be any client, so name only the proxy, and keep others off its host.

The settings are [runtime settings](05-configuration.md#runtime-tuning), listed in the [environment reference](../reference/environment.md#login-failures). Set them in the section `login` of `site.yaml` or as variables in the systemd unit, and restart.

### The log lines

Each failed login logs one line, but for those that a lockout refuses:

```text
2026/12/14 15:06:33 WARN login failed service=reader user=mallory addr=127.0.0.1:563
2026/12/14 15:07:41 WARN login failed service=reader user=alice addr=[::1]:119
2026/12/14 15:07:23 WARN login failed service=management user="evil addr=192.0.2.1 \"x" addr=127.0.0.1:8443
```

`service` is `transit` for an NNTP session before `MODE READER`, `reader` after it, `management` for the peers' web app, `web-reader` for the readers' web interface, or `admin` for the admin interface, and `addr` is the client's address, not its /64. After it comes the port of gonn to which the client connected, not the client's own. So you see which listener was used. It is the port on which gonn listens: behind a redirect or in a container that is, for example, 1119 and not 119, and behind a reverse proxy it is gonn's, not the proxy's. An IPv6 address is in brackets. The name is cut to 64 bytes and quoted when it holds a blank, a quote, an equals sign or a control character, so a name cannot forge a field or a line. A lockout logs its start and its end once each, with the address as counted (an IPv6 address as its /64):

```text
2026/12/14 15:06:40 WARN login lockout started addr=127.0.0.1 until=2026-12-14T15:07:10.745+01:00
2026/12/14 15:06:58 WARN login lockout refused attempts addr=127.0.0.1 count=57
2026/12/14 15:07:23 INFO login lockout ended addr=127.0.0.1
```

**A lockout does not fill the log.** The attempts that it refuses, over NNTP and on the web, have one line a minute for each address, with their `count` since the line before. The client sees no difference.

A login to the admin interface that succeeds logs a line too, with what the account may do. For peers and readers there is none:

```text
2026/12/30 18:12:09 INFO login succeeded service=admin user=kris access=full addr=192.0.2.7
```

gonn looks for ended lockouts once a minute, so the end is logged within a minute even if the address does not come back.

### fail2ban

gonn's own lockout lasts minutes and is forgotten on restart. To block an address in the firewall for longer, let fail2ban read the `login failed` lines. Save this filter as `/etc/fail2ban/filter.d/gonn.conf`:

```ini
[Definition]
failregex = WARN login failed service=(?:transit|reader|management|web-reader|admin) user=(?:"(?:[^"\\]|\\.)*"|[^"\s]+) addr=\[?<ADDR>\]?(?::\d+)?$
datepattern = ^%%Y/%%m/%%d %%H:%%M:%%S
journalmatch = _SYSTEMD_UNIT=gonn.service
```

The `user` part matches a plain name and a quoted one. The port after the address may be missing, so the filter also reads the lines of gonn up to v0.12.3. `addr` is the last field of the line and a name cannot contain a line break, so the address fail2ban takes is always the client's, even when a hostile name contains `addr=`.

The attempts that a lockout refuses are not among these lines. By then the address has failed `GONN_LOGIN_LOCKOUT_AFTER` times or more, 20 by default, each with a line of its own. So keep `maxretry` below that number.

Then add a jail in `/etc/fail2ban/jail.d/gonn.local`, with the ports of your listeners:

```ini
[gonn]
enabled  = true
backend  = systemd
filter   = gonn
port     = 563,119,8443
maxretry = 10
findtime = 10m
bantime  = 1h
```

Check the filter against the journal before you enable the jail:

```sh
fail2ban-regex systemd-journal /etc/fail2ban/filter.d/gonn.conf
```

Behind a reverse proxy, `port` must have the proxy's port, and the proxy must run on this host: the banned clients connect to the proxy and not to gonn. If it runs elsewhere, the ban has to happen there.

The same advice about shared addresses applies: a ban from fail2ban shuts out everyone behind the address. Add known NAT addresses to `ignoreip`. fail2ban also counts each failure, while gonn counts at most 5 for one name. So one device that tries an old password again and again does not lock out the others behind its address in gonn, but this jail bans the address.

## Passwords

Peers' inbound logins, management logins and readers' passwords are stored as Argon2id verifiers, with m = 64 MiB, t = 3, p = 1, a 16-byte salt and a 32-byte key. That is RFC 9106's second recommended option, except one lane instead of four; one lane is fine for a server and keeps the memory per login at 64 MiB. Four checks at once per service therefore take 256 MiB, which is why there are four slots.

The parameters are part of each verifier, and gonn accepts only verifiers with these exact parameters. Changing them would need gonn to accept the old verifiers and rehash each password at its next successful login. gonn does not do that, so the parameters stay as they are.

## Credentials

Give every peer and every person their own login. Rotate them (chapter 12):

| Credential | Rotate with | Takes effect |
|---|---|---|
| Inbound peer password | `gonn peer inbound set` | At once; open sessions finish their transfers and [end](08-peers.md#rotating-credentials) |
| Outbound peer password | `gonn peer outbound set` | Next connection |
| Management login | `gonn peer user rotate` | At once, including requests in progress |
| Admin password | `gonn admin rotate` | At once; all sessions of the account end |
| Reader password | `gonn reader rotate` | At once; open sessions end at their next command, and all web sessions with it |
| Metrics token | Replace the file | Next scrape |
| Mail password | Replace the file, `gonn reload` | Next mail |
| TLS certificate | Replace the files, `gonn reload` | New connections |

Pass passwords with `--password-file` from a file that you then delete, or from a password manager on standard input. Do not put them on the command line, where other users can see them in the process list.

## Web sessions

After a login on the web, the browser has a cookie in place of the password. Whoever has the cookie is the reader, for up to 30 days after its last use, so it is worth as much as the password:

- The browser sends it only over HTTPS and only to `/readers/`, and scripts cannot read it.
- gonn keeps only a hash of its secret. Nobody can log in with what is in the database or its backup.
- It works only here, not for NNTP. It cannot change the password; only you can.
- Requests for changes that come from another web site are refused.

[Chapter 10](10-readers.md#web-sessions) says how to end sessions. The peers' app has none: it sends the login with each request.

**The [sessions of admins](20-admin-interface.md#sessions) are shorter:** they end after an hour without use, after twelve hours in any case, and when gonn restarts. Their cookie goes only to `/admin/`, and gonn keeps them in memory, so no file and no backup has them. gonn also refuses reads that come from another web site, not only changes.

The three apps have the same web address, so a script that ran in the newsreader could act as an admin who is logged in with the same browser. Articles are written by strangers, so gonn never sends one as a web page: text goes out as JSON, the raw article as plain text, and an attachment as a download, or as an image if it is one ([headers](../reference/reader-api.md#headers-of-these-replies)).

### What an admin session cannot do

Somebody who gets hold of a session with full access can damage your news: remove groups, make reader accounts, feed your articles to a server of their own, let the [spam filter](19-spam-filter.md) drop what they like, empty the buffers, switch listeners off, or import a key with which they create and remove groups. **They cannot run a program, read a file of the server, learn a stored password, or keep you out.** For these things the web refuses, or has no page:

- **Admin accounts.** Nobody can make one to come back with, or lock yours.
- **Settings that name a file:** `tls.certificate`, `tls.key`, `metrics.token-file`, `mail.password-file`, `mail.ca-file`, all below `paths`, and a peer's `--tls-ca`. They would make gonn read a file.
- **`mail.server` and `mail.username`.** gonn sends its mail password there.
- **`mail.from`.** gonn's mail account could then send mail in the name of others.
- **`web.trusted-proxies`.** Whoever is trusted there can lock others out of the login, or get round the [lockout](#failed-logins-and-the-lockout).
- **Settings that need a restart,** among them the limits of the lockout, `login.lockout-after` and the like. These are edited in `site.yaml`.
- **Passwords that gonn stores.** The browser learns only that there is one. gonn also [does not send them elsewhere](08-peers.md#options): a peer's new address needs the password again.

The page **Settings** shows these settings with the command that changes them, but of a file with a password only whether one is set. gonn itself refuses the change, whatever the browser sends, and enters the attempt in the [journal](#who-changed-what). An error in the browser says which file is meant, but not where it is; the log has the whole path.

**What an intruder made outlives the session:** a reader's login, a peer, or a key for control messages goes on working after you lock the account.

The commands do all of this. So the [control socket](#the-control-socket) is worth more to an intruder than any admin account. [After a break-in](20-admin-interface.md#after-a-break-in) says how to find out what was done, and what to undo.

## Who changed what

gonn enters each change of the site in a journal: who, what, on which thing, when, and whether it worked. `gonn admin log` lists it, and the [admin interface](20-admin-interface.md#journal-who-changed-what) has a page for it. [Chapter 20](20-admin-interface.md#the-journal) says how to use it. For the safety of your site, these things matter:

- **It never has a password.** An error that quotes one is replaced by a sentence that says so. The value for a setting that gonn does not know is left out, since it could be one, and so is an address with a login, such as `user:password@host`. If a password was replaced, the entry says `password=changed`, and has neither the old nor the new one.
- **It has names:** of readers, peers, admins and groups. Only admins with full access see it in the browser. Treat the backup of `metadata.sqlite` accordingly.
- **It has who ran a command only as the command said it.** With `sudo`, that is the person who called it: `command (alice)`. For somebody who logged in as root and used `runuser`, it is only `command`. The name helps among honest people, but whoever may run commands as the daemon user can give any. The log of `sudo` is the proof.
- **It is no proof against somebody who has the rights of the daemon user:** they can change the file. The same entries are in the log as `site changed`. Send the log to another machine if you want a record that an intruder on this one cannot change.
- **It has old and new values,** so you can see what somebody replaced, and undo it.
- **It has the logins on the web, and failed logins everywhere,** in lists of their own ([how to read them](20-admin-interface.md#logins)). A stranger can cause failed logins, but cannot push out anything else with them: gonn sums them up by hour and address, and each kind of entry has a limit of its own. A name that somebody typed is there only if it is an account.

How long the journal keeps what:

| What | How long |
|---|---|
| Changes by somebody, and what gonn did by itself | The last 10,000 of each, of any age. An entry about a reader stays when the account is removed. |
| Logins and logouts of admins, and the first use in a day of a peer's login from an address | 90 days, at most 20,000 with those of readers |
| Logins and logouts of readers in the browser | The same, but **the address goes after 30 days.** When you remove the account, all of them go. |
| Failed logins, with the address, and the name if it is an account | 90 days, at most 10,000. Where readers log in, **the address goes after 30 days,** and also where peers log in over NNTP, unless the entry names a peer. When you remove a reader, the name and the address go, and the number of tries stays. |

- **A newsreader that does not send [`MODE READER`](10-readers.md#newsreaders-must-send-mode-reader)** fails where peers log in. So an address there without the name of a peer can be that of a reader, and goes after 30 days too. Who types the name of a peer's login is taken for the peer: that address stays for 90 days.
- **An account has a limit for each day:** 200 logins and logouts of an admin, 50 of a reader or peer. An entry `login.limit` says that there were more. The log has all logins of admins.
- **The daily [expiry](12-maintenance.md#expiry) deletes what is too old.** If it does not run, all stays.
- **If you take a reader out of `readers.yaml` while gonn is stopped,** the next start deletes the logins. If the whole file is missing, gonn deletes nothing, since the file may only be lost.
- **A backup** keeps what was there when you made it.

**A change in the browser has the name of the admin,** and one by a peer's staff in their own app that of the peer, with their login. What gonn does by itself, such as a signed control message that takes effect, is by `gonn`.

## Outbound TLS

A feed to a [legacy peer](#legacy-peers) has no TLS and no password. For all others, gonn verifies the peer's certificate before it sends the password, against the system's CAs or the peer's `--tls-ca` file, and the name in the address or `--tls-name`. There is no way to turn verification off. For a peer with a self-signed certificate, put that certificate in its `--tls-ca` file.

The same holds for the mail server: gonn requires `STARTTLS` and verifies the certificate and the name before it sends the password or a mail. `mail.ca-file` names a private CA.

## The systemd unit

[`examples/systemd/gonn.service`](../examples/systemd/gonn.service) runs gonn as the `gonn` user with only `CAP_NET_BIND_SERVICE`, a read-only system except the site directory, private `/tmp`, no new privileges, and a system-call filter. Keep those settings; add `ReadWritePaths` for any other path gonn must write, such as a storage directory outside the site directory.

## What you can see of a reader

You run the server, so you can see more of your readers than they may think. They have a right to know it. The [handbook for readers](../reader/03-writing.md#what-the-operator-can-see) tells them the same as this section, and the [handout](../handouts/readers/getting-started.md#what-the-operator-can-see) how long you keep what; change the handout if your site does it differently.

| What | Where | For whom | For how long |
|---|---|---|---|
| Subscribed groups, and the numbers of the articles that were read, selected or kept for later | `storage/users/` | Web readers | Until the account is removed. gonn notes since when an article is selected or kept for later, but not when it was read. |
| Rules: whom and what the reader hides or selects | `storage/users/` | Web readers | Until the reader deletes them, or 30 days after they expire |
| Name and address for posts, and the app's other settings | `storage/users/` | Web readers | Until changed |
| When each session began and was last used, without the address or the device | `storage/users/` | Web readers | Until the session ends. One that nobody used for 30 days is deleted when the reader next logs in or uses another device. |
| Message-IDs of the newest 2,000 posts, over NNTP too | `storage/users/` | Who has logged in on the web once | Until the account is removed |
| Which account made which post | `storage/articles.pebble` | Everybody | [`articles.owner-withdrawal-window`](../reference/site-yaml.md#articles), 30 days by default |
| Posts that the [spam filter](#the-spam-filter) found or refused: the account, the Message-ID, the time and the reason, without the text | `storage/metadata.sqlite` | Everybody who posts | 30 days at most |
| The address a post came from | The article, for the whole world | Everybody who posts | As long as the article exists anywhere |
| Logins and logouts in the browser, with the address | `storage/metadata.sqlite`, in [the journal](#who-changed-what) | Web readers | 90 days, the address 30 days. All of it goes with the account. |
| Failed logins, summed up by hour, with the address, and the name if it is an account | The same | Everybody | 90 days, the address 30 days. The name and the address go with the account. |
| That you made, changed or removed the account, with its groups and limits | The same, and the log | Everybody | As one of the last 10,000 changes, also after the account is removed |
| Failed logins, and all logins of admins, with name and address; refused connections with the address; posts to moderators, posts over a limit, and floods of posts, with the account | The log | Everybody | As long as you keep the log |

**gonn does not record** what a reader searches for, good logins with a newsreader, or what is read with one: there the program on the reader's computer keeps the list. It does not log requests of the web interface either. But:

- **A reverse proxy does.** The access log of Apache or nginx has a line for each request, with the client's address, the group and the number of the article, and for a search the words. That is a record of who read and looked for what and when, in more detail than gonn's own. The [example for Apache](../examples/proxy/apache.conf) leaves `/readers/` out of its log. If you log it, keep the log for a few days only and tell your readers.
- **Backups** keep all of this for as long as you keep them, also after an account is removed.
- **You can act as any reader**, by setting a new password. The reader notices only that the old one does not work.
- gonn cannot hide any of this from you. None of it is encrypted on the disk, so whoever can read the storage directory or a backup of it sees it too.

Look into a reader's database only when you must, for example to repair it. No `gonn` command and no metric shows its contents.

## Searches

A [search](10-readers.md#searching) finds articles in the groups that the account may see, and no others. The same holds for a whole thread. If an article is also in a group that is hidden from the account, the answer does not name that group. An answer does not say that something hidden was left out.

One small trace remains, in the time that an answer takes. The header file is one file for all groups, so a search takes a little longer if more was filed in hidden groups. Somebody who measures many searches could learn how much is filed there. The words of a search are compared only with articles in groups that the account may see, so the time does not tell whether hidden articles have a word, nor in which group they are or from whom. A whole thread could take a little longer if hidden articles answer one of it.

gonn logs no search terms and shows none in its metrics. They are in the address of the request, so a [reverse proxy](#what-you-can-see-of-a-reader) that logs `/readers/` does log them.

## Cancels and withdrawals

Anyone can send a cancel message. gonn decides whether to honour one as INN does with `docancels auth`:

- An incoming cancel or `Supersedes` withdraws the target only if the target has no `Cancel-Lock`, or the request carries a matching `Cancel-Key` (RFC 8315, SHA-256 or SHA-512).
- So anybody can withdraw an article without a lock. With `articles.strict-cancels` set to `true`, nobody can. See [below](#strict-cancels).
- If the target is not on the site, the request has no effect here; a later arrival of the target is accepted as usual.
- Every local post carries a site lock tied to the reader's account, so only that account can withdraw it, through gonn (chapter 10).
- Cancel messages are relayed to peers like any other article, so peers make their own decision.

### Strict cancels

```sh
gonn config set --site /var/lib/gonn articles.strict-cancels true
```

This is `docancels require-auth` of INN, and the default there if INN was built with support for locks. In gonn it is off by default. It takes effect at once, and brings back nothing that is gone already.

- **What you gain:** a forged cancel no longer removes the article of somebody whose server sets no locks.
- **What you lose:** honest cancels for such articles have no effect either. The old copy of a text that is posted regularly stays beside the new one, and cancels of others against spam do nothing.
- **What stays:** your readers can still cancel their own posts, since each has a lock.

## Moderated groups

**Approvals are not proof.** `Approved` is a line of text that anyone can write, and gonn cannot check it. From peers, gonn refuses articles to moderated groups without the header and accepts those with one, so a forged approval gets in, as at any site. The spam filter does not look at articles in moderated groups alone, so it does not stop such a forgery unless you [switch that exemption off](19-spam-filter.md#moderated-groups). For your own readers it is stricter: only an account that [moderates](10-readers.md#accounts-that-moderate) the group can post with `Approved`. Give that right only for the groups a person moderates, and treat the account's password accordingly.

**What the mail contains.** A post to a moderated group leaves your site as mail. It holds the whole post with the headers the reader's newsreader wrote, often with a name, an address and the name of the program. gonn adds a `Message-ID` and a `Date` if they are missing, but no host name, IP address or account name of the reader. The mail server and the moderator's provider can read it: TLS protects only the way from gonn to your mail server. `LIST MODERATORS` shows the whole moderators list, with your local addresses, to every reader who logs in.

**What an account can do with it.** Readers can make your mail server send mail with text they choose, so a stolen account is worth something to a spammer. These limits hold it down:

- Mail goes only to the addresses in your moderators list. No `To`, `Cc` or `Bcc` in a post adds a recipient.
- By default, an account sends at most 10 posts to moderators an hour, in all its sessions together. Attempts that fail at the mail server count too ([post limits](10-readers.md#post-limits)). The counts start again when gonn restarts.
- At most four mails are on their way at once, each for at most `mail.timeout`. Only the poster's session waits.
- The log names the account, the group and the Message-ID of each mail.

gonn does not check that the `From` of a post is the reader's own address. Mail to moderators always comes from `mail.from` in both [forms](07-groups.md#wrapped-or-plain-mail), so your mail server never sends mail with a reader's address in `From`, only the reader's name beside yours in plain form; the reader's address goes to the moderator in `Reply-To`, and in plain form also in `X-Original-From`.

**The mail account.** Give gonn an account of its own at the mail server, which can send only as `mail.from`. Whoever gets the password file can then send as that address and no other, and you can close the account without touching other mail.

## Control messages

Anyone can send a control message, with any sender. What proves one is its signature, and **whoever holds a key that is on can add and remove the groups its pattern selects, without asking you** ([chapter 7](07-groups.md#control-messages)). They can do no more: other groups, and articles, are out of their reach, and an `rmgroup` does not delete articles at once ([chapter 7](07-groups.md#what-removing-a-group-does)). Verify any other message by other means before you approve it or run its script.

**The signature of `de.*` is weak.** Its key is an RSA key of 1024 bits from 1996, and it signs with MD5. Both have been too weak for new signatures for many years. It stops the ordinary forger, who only writes a false sender, but not an attacker with much money or computing power. If that is not enough for you, [switch the key off](07-groups.md#carry-only-a-part-of-a-hierarchy) and decide on `de.*` yourself. The key of the Big 8 has 4096 bits.

**Only import a key whose fingerprint you have compared** ([chapter 7](07-groups.md#the-keys)), and give it the narrowest pattern that does. Whoever can write to `control-keys.yaml` and `control-keys.gpg` in the site directory decides which keys count.

**A refresh trusts the servers with a little only.** `gonn group control key refresh` fetches published keys from two fixed addresses, and checks the certificate of each server. Whoever controls a server can hold back a revocation, and can offer you a wrong new key. They cannot forge a revocation or change the groups of a key, and gonn installs no new key without you. **So compare the fingerprint of a new key with another source**, such as a signed message from before the change. The two servers learn the address of yours. gonn never asks them by itself.

**gonn checks the signatures itself**, with the public keys in the site directory alone. It starts no other program for it. A stranger can send anything as a signature, so gonn reads only a single, complete signature, and checks it only if one of your keys made it. RSA and DSA keys of fewer than 1024 bits are refused, since they can be broken, and so are RSA keys of more than 16,384 bits and DSA keys of more than 3072, since a check would take too long. MD5 and keys of 1024 bits are weak too, but `de.*` still signs with them, so gonn takes them, MD5 only from keys as old as that one; [chapter 7](07-groups.md#carry-only-a-part-of-a-hierarchy) says how to switch such a key off or narrow it.

A feed cannot use control messages to fill your disk or slow the site. The review list lives in `metadata.sqlite`, each message that is listed costs one indexed write, long names are not listed and long senders are cut, a newer message for the same group or scope replaces the older, and the list is capped (`GONN_MAX_PENDING_CONTROLS`, and `GONN_MAX_PENDING_CHECKGROUPS_BYTES` for the group lists of `checkgroups`). When the list is full, a `newgroup` for an invented group, or a `checkgroups` for an invented hierarchy, gives way to messages with a good signature and to those about single groups that you carry, and cannot push out what came before it ([chapter 7](07-groups.md#the-review-list)). What is not listed is still filed as before, and gonn logs a warning at most once a minute. Only genuine messages write `groups.yaml`. gonn runs at most two checks of signatures at a time, so a flood of signed messages does not stop the feed. A message by a key that you do not have needs no check.

**The signatures do not cover the whole article.** The signer chooses the headers, and `Content-Type` is often not among them. If an unsigned `Content-Type` or `Content-Transfer-Encoding` changes what a genuine message says, the message [waits for you](07-groups.md#the-review-list). gonn also looks at the body of a genuine `checkgroups` for parts and encodings that no signed header announces. So a list that would give other groups or another moderation without its headers waits too, whether they were removed or replaced on the way. Descriptions are not compared: after such a change, one may be missing or hard to read, also that of a `newgroup`.

## Unknown groups

**`junk` holds whatever strangers send** to groups that you do not carry, spam and worse included, until its buffer wraps. The [spam filter](#the-spam-filter) looks at them, but drops nothing unless you tell it to. No reader sees `junk` unless you name it in the pattern of an account, and it is not passed on. If you do not want such articles on your disk at all, run `gonn group junk disable`.

**Names of groups cost little.** Anybody can invent them. gonn counts at most 10,000 unknown groups, in memory and in `metadata.sqlite`. At most 9,000 of them can be proposals, so that there is always room for a new group to be counted. When the places are full, the ones with the fewest articles go. A group without articles for 90 days goes too.

**What gonn keeps about authors.** A group is proposed only if different people wrote there, so gonn has to tell authors apart. For each unknown group it keeps up to 16 short hashes, made from the address in `From` and the name of the group with a secret key. It keeps no name and no address. The key is in `metadata.sqlite` beside the hashes: whoever has that file or a backup of it can test whether an address that they guess is among them. Protect it like the rest. gonn also keeps the Message-ID and the subject of the last article of each group. All of it goes when you create the group or put it on the junk list.

**A proposal is no recommendation.** Two addresses and three articles are enough for one, and anybody can have two addresses. gonn creates nothing by itself.

## The spam filter

**The filter treats what it reads as hostile.** It looks at limited parts of an article, and the patterns of your rules take a time that grows only with the length of the text, so no article can stall it. If it fails, the article passes: a fault in the filter lets spam in, but does not stop the feed.

**It is no protection against an attacker.** Whoever knows the limits can stay below them, or change each text. It takes the load off you and your readers, not more.

**An `accept` rule opens a door.** It beats every check and every other rule, and anybody can write any `From`. Make it narrow, and do not publish it.

**The group `spam` holds what was dropped,** the worst included, until its buffer wraps. No reader sees it unless you name `spam` in the pattern of an account. Give it only to yourself, and look at attachments with care. To judge an article, the page [**Spam hits**](20-admin-interface.md#spam-hits-is-the-filter-right) is safer than a newsreader: it shows text only, and opens and loads nothing.

**What gonn keeps about authors.** For the counts, it keeps only hashes of texts, senders and hosts, made with a secret key, and no names or addresses. As with the [unknown groups](#unknown-groups), the key is in `metadata.sqlite` beside the hashes, so whoever has that file can test a guess. The list of hits has Message-IDs, peers, and the names of accounts of your own readers. In the browser, only admins with full access see it. Sender and subject come from the article, and are gone with it.

**`spam-rules.yaml` tells a spammer how to get past you,** and may name people. It belongs to the daemon user alone, like the rest of the site directory.

**Silence has a price.** Peers are not told that you dropped their articles. If you drop, tell your readers that you filter, and look through [what was dropped](19-spam-filter.md#when-a-good-article-was-dropped).

## Crossposts on transit

`articles.crosspost-limit` applies only to reader posts. An article from a peer may name any number of groups, as in INN, which has no default limit either. The check `crosspost` of the [spam filter](19-spam-filter.md#the-checks) reports one with more than 14, and drops it only if you say so. Such an article costs one index row per group you carry, not per group it names, so the catalogue bounds the cost.

## Articles

gonn refuses articles whose header block could be read in two ways (the [malformed headers](../reference/nntp-responses.md#malformed-headers) list): NUL, bare CR or LF, control bytes, 8-bit bytes or blanks in field names, and a blank before the colon (`Path : x`). A continuation line cannot start a new `Path`, `Xref` or `Control` field. A reader's post may not carry `Xref` or `Injection-Info`; gonn adds its own. A post that fails for a local reason, such as a storage error, gets the fixed `441 Posting temporarily unavailable`, and the details go only to the journal.

## Checklist

- [ ] Site directory `0700`, owned by the daemon user; nobody else in its group needs access
- [ ] Administrators run `gonn` through `sudo -u gonn` or `runuser`
- [ ] Metrics HTTP on loopback or a private address; no `not on loopback` warning in the journal
- [ ] TLS key, metrics token file and mail password file mode `0600`, owned by the daemon user
- [ ] A mail account for gonn alone, if you carry moderated groups
- [ ] fail2ban watching the `login failed` lines, with shared NAT addresses in `ignoreip`
- [ ] If `web.admin` is on: `/admin/` limited to known addresses where possible, one account with a long password for each person, and `admin` in the fail2ban filter
- [ ] `web.trusted-proxies` set, if the web listener is behind a reverse proxy, to that proxy alone
- [ ] Readers told [what you can see](#what-you-can-see-of-a-reader), and `/readers/` left out of the proxy's access log
- [ ] `gonn peer list` shows `legacy` only for peers that can do no better, and none of them gets a group that is not public
- [ ] Firewall: NNTP limited to peers, and readers' networks, where possible
- [ ] Every peer and person has an own login; only moderators have `moderates` patterns in `gonn reader list`
- [ ] Keys that sign control messages: only those you want in `gonn group control key list`, with patterns that leave out your own groups
- [ ] No account but your own has `spam` or `junk` in its pattern; `accept` rules of the spam filter are narrow
- [ ] Backups encrypted
- [ ] systemd hardening kept

## See also

- [Installing a server](03-installing.md)
- [TLS certificates](04-tls.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Site directory reference](../reference/site-directory.md)
