# 10. Reader accounts

People read and post with a newsreader on the same NNTP ports that your peers feed on. A session starts in transit mode, for peers. A newsreader sends `MODE READER`, which switches its session to reader mode, and then logs in with a reader account. The two kinds of account are separate: a peer login does not work in reader mode, and a reader login does not work in transit mode. The same accounts work for the [web interface](#the-web-interface-for-readers), which is off by default. This chapter covers turning both on, managing accounts, what readers can do, moderated groups, and what to send your readers. The readers have a [handbook](../reader/README.md) of their own, which your site serves at `/handbooks/reader/`, without a login.

## Turn on reader mode

Reader mode is off on a new site. Turn it on:

```sh
gonn config set --site /var/lib/gonn reader.enabled true
```

Readers connect to the NNTP listeners, `nntp.implicit-tls` and `nntp.starttls`. Their defaults are on loopback, port 1563 for implicit TLS and port 1119 for STARTTLS. If peers already reach you on the standard ports, there is nothing more to do. Otherwise open them to the network, as for peers ([chapter 3](03-installing.md#open-the-nntp-service-to-the-network)):

```sh
gonn config set --site /var/lib/gonn nntp.implicit-tls '[::]:563'
gonn config set --site /var/lib/gonn nntp.starttls '[::]:119'
```

Set an empty address to turn off one TLS mode, for peers and readers alike. Many current newsreaders support implicit TLS; offer STARTTLS too if your readers use older clients.

Before the first reader posts, check two settings:

- `path-identity` must be a fully qualified name (chapter 5). With the placeholder `gonn`, every post without its own Message-ID fails with `set path-identity to a fully qualified site name to generate or replace a Message-ID`.
- `mail-complaints-to`, the abuse address added to every local post (below).

Readers use the site's TLS certificate (chapter 4). Use a certificate from a public CA so newsreaders accept it without extra steps.

Turning `reader.enabled` off ends every session in reader mode at once, and `MODE READER` then gets `502`. Peers' sessions go on. It does not concern the web interface.

### Newsreaders must send `MODE READER`

**A newsreader that doesn't send `MODE READER` can't log in.** Its session stays in transit mode, so gonn checks its login against the peer logins. A correct reader password then gets `481 Authentication rejected`, as a wrong one does. Thunderbird, slrn, tin and Pan send `MODE READER` on their own; gonn lists `MODE-READER` in `CAPABILITIES` to ask for it (RFC 3977 section 3.4.2), until the login and also after `STARTTLS`. Clean Express 1.0.6 does not send it, on either port. A program written for a server that serves only readers may not, and has to send `MODE READER` after the greeting and before `AUTHINFO`. Python's `nntplib`, for example, sends it only with `readermode=True`.

The journal tells the two cases apart. A reader whose newsreader didn't switch shows up as a failed peer login:

```text
WARN login failed service=transit user=alice addr=192.0.2.7:119
```

A wrong reader password says `service=reader`. Once `MODE READER` has switched a session, nothing switches it back. After a peer login, `MODE READER` gets `502 Already logged in as a peer` and closes the connection. While `reader.enabled` is off it gets `502 Transit service only` and closes the connection too.

## Add accounts

```sh
gonn reader add --site /var/lib/gonn alice --groups 'comp.*,sci.*,local.*'
```

gonn prompts for the password without echoing it. In scripts, use `--password-file <file>` or `--password-file -` for standard input. Passwords are 1 to 1024 bytes without line breaks; usernames are up to 255 printable ASCII characters without spaces or colons. gonn stores only an Argon2id verifier in `nnrp/readers.yaml`.

Commands that change accounts print nothing on success.

**In the browser,** the page **Reader accounts** of the [admin interface](20-admin-interface.md) does the same for one account at a time. It can make up a password. It shows it once, so copy it before you leave the page: gonn cannot show it again. While you type a pattern, it counts the groups that match.

### Group access

`--groups` sets the groups the reader can see and post to, using the pattern syntax of [chapter 7](07-groups.md#group-patterns). A reader sees a group only if it is carried **and** matches the account's patterns.

**Without `--groups`, the account sees nothing.** The login succeeds, but every group is hidden and every post is refused. Use `'*'` for full access.

`'*'` also shows the four [control groups](07-groups.md#the-control-groups), such as `control.cancel`, with status `n`: nobody can post there. It does not show [`junk`](07-groups.md#the-group-junk) and [`spam`](19-spam-filter.md#the-copies-in-spam), which an account sees only if its pattern names them. To hide the control groups, add `!control.*`:

```sh
gonn reader groups --site /var/lib/gonn alice '*,!control.*'
```

Change the patterns at any time; open sessions use the new patterns from their next command:

```sh
gonn reader groups --site /var/lib/gonn alice 'comp.*,sci.*,local.*,!local.staff'
```

### Listing and changing accounts

```console
$ gonn reader list --site /var/lib/gonn
alice	enabled	comp.*,sci.*,local.*,!local.staff
bob	disabled	local.*
```

| Command | Effect |
|---|---|
| `gonn reader rotate <name>` | Set a new password. Open sessions end at their next command, and [web sessions](#web-sessions) for good. Post ownership and web reader data are kept. |
| `gonn reader disable <name>` | Block logins. Open sessions end at their next command, and [web sessions](#web-sessions) for good, also if you enable the account again. All data is kept. |
| `gonn reader enable <name>` | Allow logins again. |
| `gonn reader remove <name>` | Delete the account, its post ownership and its web reader data. On a terminal it asks first; `--yes` skips that. |

A disabled account and a wrong password both get `481 Authentication rejected`; three failures close the connection. On the web both get `401`.

**Removing an account ends its post ownership.** If you create an account with the same name later, it is a new account and cannot cancel or supersede the old account's posts. What the old account stored in the web reader, such as its read articles, is deleted too. Disable instead of removing if the person may come back.

### Many accounts at once

gonn has no command to import accounts, but a shell loop does it. This one reads `username patterns` lines, creates each account with a random password, and writes the passwords to a private file to hand out:

```sh
umask 077
while read -r name patterns; do
    password=$(openssl rand -base64 18)
    printf '%s\n' "$password" |
        gonn reader add --site /var/lib/gonn "$name" --groups "$patterns" --password-file - &&
        printf '%s\t%s\n' "$name" "$password" >> new-accounts.txt
done < users.txt
```

Each account takes a moment, because hashing a password is deliberately slow.

## What readers can do

Reader mode supports what common newsreaders need to browse and post:

| Command | Notes |
|---|---|
| `CAPABILITIES`, `MODE READER`, `STARTTLS`, `AUTHINFO USER/PASS`, `QUIT` | |
| `LIST`, `LIST ACTIVE`, `LIST ACTIVE.TIMES`, `LIST COUNTS`, `LIST NEWSGROUPS`, `LIST HEADERS`, `LIST OVERVIEW.FMT` | Visible groups only. `LIST COUNTS` adds each group's article count. [Moderated groups](#moderated-groups) have status `m` or `n`. `LIST NEWSGROUPS` gives the descriptions set with `gonn group describe` (chapter 7), with ` (Moderated)` for a moderated group, and leaves out groups without one. |
| `LIST MODERATORS` | The [moderators list](#set-up-moderated-groups), or `503` when none is set |
| `LIST MOTD` | The [message of the day](#message-of-the-day), or `503` when none is set |
| `NEWGROUPS` | Visible groups created since a date and time, with or without `GMT` |
| `NEWNEWS` | Message-IDs of the articles in visible groups that arrived since a date and time ([below](#fetching-new-articles-with-a-program)) |
| `GROUP`, `LISTGROUP` | Counts and number ranges for visible groups |
| `OVER`, `XOVER` | Overview in article-number order |
| `HDR`, `XHDR` | One header, or `:bytes` or `:lines`, of an article or a range; any header works |
| `XPAT` | The headers that match a pattern, in the current group or one article. Newsreaders such as Thunderbird search on the server with it ([below](#searching)) |
| `ARTICLE`, `HEAD`, `BODY`, `STAT` | By number or Message-ID |
| `NEXT`, `LAST` | Move to the next or previous article of the group, skipping numbers that are gone |
| `DATE` | The server's time, in UTC |
| `POST` | |

Not supported: `COMPRESS` and some `LIST` keywords. The [NNTP responses reference](../reference/nntp-responses.md#not-provided) lists them, with what to use instead.

Every command that reads or posts requires TLS and a login. A session must log in within 20 seconds (`login.deadline`) and is closed after three minutes idle. At most `concurrency.max-sessions` (`GONN_MAX_SESSIONS`, default 256) NNTP sessions run at once, readers' and peers' together, and at most half of them, and 8 from one address (`login.max-sessions-per-address`), may be waiting to log in, in either mode. One account may have 16 sessions (`reader.max-sessions-per-account`), and all readers together three quarters. A further connection or login gets `400` with the reason and is closed. Repeated failed logins are delayed, and an address that keeps failing is locked out for a while (chapter 15); readers behind one shared address share that lockout.

Readers see an article while its body is in a buffer. When a buffer wraps or expiry runs, the article disappears from counts and listings, usually within ten seconds (chapter 6).

### Fetching new articles with a program

Newsreaders find new articles by number, group by group. `NEWNEWS` is for programs that copy or archive news: one command names everything that arrived in many groups, and the program fetches each article by its Message-ID. For example, for everything in `comp.*` except `comp.lang.*` since noon UTC on 14 December 2026:

```
NEWNEWS comp.*,!comp.lang.* 20261214 120000 GMT
230 List of new articles follows
<b2@example.net>
<a1@example.net>
.
```

**Cancels and group control messages are listed only for the control groups they are filed in,** not for the groups they name. A program that shall copy them too needs `control.*` in its account's pattern and in the command, as in `NEWNEWS comp.*,control.* …`.

A crosspost is listed once. Only groups the account may see count, and only articles that can still be fetched are listed. The program should take the time from `DATE` before it asks, keep it for the next run, and ask from a little earlier than that: an article can be filed some moments after it arrived. It then meets a few Message-IDs twice and must skip those it has.

`NEWNEWS` is always on; there is no setting for it. A day's articles take well under a second, a history of a million articles a few seconds, while filing and other readers go on. gonn ends a reply that takes longer than 30 seconds by closing the connection, so a program that is behind a slow line should ask often, for short periods.

## The web interface for readers

gonn has a newsreader that runs in the browser, at `/readers/`. A reader logs in with his account and needs no program. The server keeps what he has read, so it is the same on all his devices.

It works like the old newsreader `nn`: first the reader selects threads from a menu of everything new, then he reads them, and Space always leads on. **What he passes over with Space is marked read too**, and he can undo it. The [handbook for readers](../reader/browser/README.md) explains it, and the help of the app leads there.

A reader can also post and cancel there, keep articles for later, [search all groups](#searching) or one menu, and make rules that select or hide threads and authors. It works with a keyboard, a mouse and a screen reader, and on a phone. The interface below the app is open too: JSON calls that [`curl`](../reference/reader-api.md#a-visit-with-curl) or a program of your own can make.

It is part of the management listener:

```sh
gonn config set --site /var/lib/gonn web.address '[::]:8443'
gonn config set --site /var/lib/gonn web.readers true
gonn config set --site /var/lib/gonn web.enabled true
```

Give your readers the address with `/readers/` at the end, such as `https://news.example.net:8443/readers/`. This also offers the peers' subscription app. To offer only one of the two, set `web.peers` or `web.readers` to `false`. All of these settings apply at once. Behind a reverse proxy, follow [chapter 5](05-configuration.md#behind-a-reverse-proxy) before you let anybody in.

Check that it answers. Without a login, the right answer is an error:

```console
$ curl https://news.example.net:8443/readers/api/v1/session
{"error":{"code":"no_session","text":"Log in first."}}
```

The [reader API reference](../reference/reader-api.md) lists all calls.

**Offer it in this order:**

1. Log in with an account of your own, read a group to its end, and post to a test group.
2. Fill in the [handout](../handouts/readers/getting-started.md). Keep its links to your own server, and the paragraph that says **what you can see of a reader**: more than with a newsreader program.
3. Send the address with `/readers/` at the end. The first visit shows the app in three short steps.

**Accounts.** There is nothing to set up for an account. The username, password, groups and limits are those for NNTP, and a post counts for the same [post limits](#post-limits). The switches are separate:

| `reader.enabled` | `web.readers`, with `web.enabled` | An account works |
|---|---|---|
| on | off | with a newsreader |
| off | on | over the web |
| on | on | with both |

You cannot allow a single account only one of the two.

**What differs from NNTP.** The app asks for a name and address before the first post. gonn keeps them for the next ones, and does not check that they are right, as it does not check the `From` of a newsreader. An article in a moderated group cannot be cancelled over the web.

**A text that is not posted** stays in the reader's browser, not on the server. It is gone after a logout, or when another reader logs in there.

**What gonn keeps.** With the first web login, an account gets a database in `storage/users/` with its groups, read articles, rules and more ([list](../reference/site-directory.md#the-readers-databases)). It is what makes all devices of a reader show the same. Back it up ([chapter 13](13-backup-and-recovery.md#the-readers-databases-while-running)), and know [what you can see in it](15-security.md#what-you-can-see-of-a-reader). It is deleted with the account, and `disable` and `rotate` keep it.

**Limits.** gonn works on at most 8 requests of one reader and 64 of all readers at a time, where the second half of the 64 is for readers who have none running. It refuses more at once ([all limits](../reference/reader-api.md#limits)). Menus use at most half of the processors together, so that the feeds go on. All this is fixed. [Chapter 11](11-monitoring.md#the-web-interface-for-readers) says how to see whether they are reached.

### Web sessions

A reader logs in once for each device, and stays logged in, also when gonn restarts, until 30 days pass without use. An account has at most 50 sessions. gonn has no command to list or end single sessions. To end them:

| To end | Do this |
|---|---|
| All sessions of a reader, for example after a phone was lost | `gonn reader rotate <name>`, and give the reader the new password |
| All sessions and all access of a reader | `gonn reader disable <name>` |
| One session | The reader logs out on that device |
| Access for everybody, for a while | `gonn config set web.readers false`. The sessions go on when you turn it on again. |

**A device or password in wrong hands.** `disable` ends every session and stops new logins at once. When you enable the account again, all devices have to log in again. The old password still works then, so if somebody else may know it, use `rotate` before `enable`.

## Searching

Readers can search for articles by subject and author, in two ways:

| | In the web newsreader | With a program |
|---|---|---|
| Covers | All groups that the account may see, or those the reader names | One group for each `XPAT` command |
| Finds | Words in the subject, and in the author's name or address, also inside other words. Case and accents do not matter. | What a pattern matches in any header. Case matters, but a newsreader can send both cases of each letter ([details](../reference/nntp-responses.md#patterns-of-xpat)) |
| Reads | The **header file**, a file with the subject and author of each stored article | The articles of the group themselves |
| Without the header file | One group at a time | The same |

**The text of articles cannot be searched.** A word that is only in the body is not found by the web newsreader, nor by `XPAT`. gonn has no such search, and none is planned.

gonn makes the header file by itself. A new article can be found about a second after it was filed. `gonn search status` shows the file, and [chapter 12](12-maintenance.md#the-header-file-for-searches) says how to look after it, and how to do without it.

**Limits.** Searches in the web newsreader and `XPAT` over a range have these, so that they do not slow the feeds:

- One search at a time for each account, over all its devices and programs. A request for a whole thread in the web newsreader counts as one.
- For the site four in the web newsreader, and four with `XPAT`. So programs cannot keep the web newsreader from searching, nor the other way round.
- Others wait up to 10 seconds. Then the web newsreader gets `503` `busy`, and a program `403 Too many searches at once; try again later`. Its session goes on.
- An `XPAT` that takes longer than 30 seconds, the wait included, ends with the connection.

These numbers are fixed. A program that takes the results slowly keeps its own account from searching again, but none of the four places: gonn collects some results and gives the place to others while it sends them. `XPAT` for a single Message-ID does not wait for others.

**Newsreaders that load many headers at once** have similar limits: `OVER`, `XOVER`, `HDR`, `XHDR` and `LISTGROUP` over more than 1,000 articles, and `NEWNEWS` over more than 1,000 entries of the history, [take turns](../reference/nntp-responses.md#long-ranges). A newsreader that loads 50,000 headers gets them all, and waits only while others load as many. Up to 1,000 articles it never waits.

## Message of the day

Newsreaders that support it show the message of the day from `LIST MOTD`, for example to announce maintenance. Set it from a file or from standard input; it applies at once, and new sessions see it:

```sh
gonn motd set --site /var/lib/gonn --file motd.txt
echo "Maintenance on Sunday, 06:00 to 07:00 UTC." | gonn motd set --site /var/lib/gonn
gonn motd show --site /var/lib/gonn
gonn motd clear --site /var/lib/gonn
```

In the browser, this is the page **Message of the day** of the [admin interface](20-admin-interface.md). It also shows the message as the web newsreader does.

The message is kept in `nnrp/motd.txt` in the site directory. You may edit that file instead and run `gonn reload`. It must be UTF-8 without control characters other than TAB, at most 64 KiB; gonn refuses another with the line and the reason, and keeps the running message ([site directory](../reference/site-directory.md#the-message-of-the-day)).

## Posting

A post is accepted only if:

- every group in `Newsgroups` is carried and allowed by the account;
- it names at most `articles.crosspost-limit` groups (default 5);
- it is at most `articles.max-bytes` (default 128 KiB) and dated no more than a day ahead;
- it does not already carry injection headers (`Injection-Info`, `Xref`, or `.POSTED` in `Path`);
- the storage rules send it to a buffer, not to `trash`;
- the account has not reached its [post limit](#post-limits);
- if it has an `Approved` header, the account [moderates](#accounts-that-moderate) every moderated group it names;
- the [spam filter](#posts-and-the-spam-filter) does not drop it. On a new site, the filter only reports.

Otherwise the reader gets `441 Posting failed:` with the reason, such as `posting is prohibited in one or more destinations` or `post exceeds the crosspost limit` ([all reasons](17-troubleshooting.md#posts-are-rejected)). The whole post is refused; gonn never posts to the allowed groups only.

### Moderated groups

A post that names a moderated group, alone or in a crosspost, is mailed to the group's moderator and not published. The article appears once the moderator has posted it with an `Approved` header, here or at another site. [Chapter 7](07-groups.md#moderated-groups) describes the way of a post, and [Set up moderated groups](#set-up-moderated-groups) below what you have to do for it. Until then, such posts are refused and newsreaders see the groups as closed for posting.

### Post limits

Two limits hold down what a stolen or careless account can do. Both count the posts of one account in any 60 minutes:

| Setting | Default | Counts |
|---|---|---|
| `reader.posts-per-hour` | `60` | All posts |
| `reader.moderated-posts-per-hour` | `10` | Posts mailed to moderators, which count for the first limit too |

Change them for the whole site with `config set`; `0` means no limit:

```sh
gonn config set --site /var/lib/gonn reader.posts-per-hour 30
```

Give one account its own limits, higher or lower, for example a moderator who approves many articles, and go back to the site's:

```sh
gonn reader limit --site /var/lib/gonn mona --posts 300
gonn reader limit --site /var/lib/gonn mona --reset
```

Changes apply at once. A post over a limit gets `441` with the limit and the time when the next post is possible, and sends no mail. The [`site.yaml` reference](../reference/site-yaml.md#post-limits) says what counts.

### Posts and the spam filter

The [spam filter](19-spam-filter.md#posts-of-your-own-readers) looks at each post for a text that was posted again and again, for binaries in groups that take none, and by your own rules. If one of these is set to `drop`, the reader gets `441` with one of these reasons, and keeps the text:

- `the same text was posted too often`
- `binaries are not accepted in one or more of the groups`
- `this site does not accept the post`

The last one stands for a rule of yours. The reader cannot know which, so they will ask you. `gonn spam list --account <name>` shows the hits of an account, also of posts that went out because the check only reports. A post that is refused does not count for the post limits, and can be corrected and sent again.

- **A program that posts the same text again and again,** such as a bot with a status report, may need a [rule that lets it through](19-spam-filter.md#let-something-through).
- **Cancels are never refused by the filter.**

### What gonn adds to a post

| Header | Content |
|---|---|
| `Path` | `<path-identity>!.POSTED.<host>!not-for-mail` |
| `Injection-Info` | `<path-identity>; posting-host="<host>:<address>"`, and `mail-complaints-to="<address>"` if set |
| `Message-ID` | `<random@path-identity>` if the post has none. A Message-ID ending in a loopback or private IPv4 address, as some clients generate, gets your path identity instead. |
| `Date` | The time of posting, if the post has none |
| `Injection-Date` | The time of posting, unless the post has it already or came with both a `Message-ID` and a `Date` |
| `Cancel-Lock` | A lock tied to the account, alongside any the client supplied |

`<host>` is the reader's reverse DNS name if it resolves within a second to a fully qualified name, and the IP address otherwise. **Every published post shows the IP address it was posted from.** Tell your readers; the [handbook for readers](../reader/03-writing.md#what-a-post-shows) does. gonn adds only `Message-ID` and `Date` to a post it mails to a moderator. The approved article then shows the address of the moderator, who posted it.

Set the abuse address readers' posts will name:

```sh
gonn config set --site /var/lib/gonn mail-complaints-to abuse@example.net
```

Accepted posts are numbered in their groups, stored, and relayed to peers whose subscriptions match, like any other article.

### Cancel and supersede

A reader can withdraw or replace their own post from a newsreader by posting a cancel (`Control: cancel <message-id>`) or a replacement (`Supersedes: <message-id>`). gonn accepts the request only from the account that wrote the original, within `articles.owner-withdrawal-window` (default 30 days) of the original post. It adds the key matching its lock, removes the original locally, and relays the request so other sites that honour Cancel-Lock do the same. The cancel itself is filed in `control.cancel`, so a reader sees it only if the account's pattern selects that group. Other accounts get `441 Posting failed: target has no active ownership for this account`.

Change the window for new posts:

```sh
gonn config set --site /var/lib/gonn articles.owner-withdrawal-window 720h
```

## Set up moderated groups

gonn sends mail through a mail server you already have: it logs in as a mail program does, and hands over each post. Follow these steps in order. They end with an approved article in a local test group, `local.review`, where you are the moderator.

**1. Get an account at the mail server.** gonn needs:

- a server that offers `STARTTLS`, usually on port 587, and a login with `AUTH PLAIN`. Port 465 does not work.
- a username and password, best an account of its own for gonn, so that you can change or close it without touching other mail;
- an address to send from. Most providers let an account send only from its own addresses, so take one of those. Somebody should read its mailbox: if a moderator's address does not work, the error mail goes there.

**2. Write the password file.** Run this as the daemon user, type the password, press Enter and then Ctrl-D:

```sh
(umask 077; cat > /var/lib/gonn/mail.password)
```

The file must have mode `0600`, or gonn refuses it:

```sh
chmod 0600 /var/lib/gonn/mail.password
```

**3. Enter the settings.** Set `mail.server` last: it turns mail on, and is refused while one of the others is missing.

```sh
gonn config set --site /var/lib/gonn mail.username gonn
gonn config set --site /var/lib/gonn mail.password-file mail.password
gonn config set --site /var/lib/gonn mail.from news@example.net
gonn config set --site /var/lib/gonn mail.server mail.example.net
```

The browser shows these settings, but only the command changes them, all but `mail.timeout`: they [decide where the mail password goes](15-security.md#what-an-admin-session-cannot-do).

If the mail server's certificate comes from a private CA, set `mail.ca-file` too. All keys are in the [`site.yaml` reference](../reference/site-yaml.md#mail).

**4. Check the mail server.** The first command only logs in; the second also sends a test message, so give it an address you read:

```console
$ gonn mail check --site /var/lib/gonn
logged in to mail.example.net:587 as gonn over verified TLS; nothing was sent
$ gonn mail check --site /var/lib/gonn --to operator@example.net
logged in to mail.example.net:587 as gonn over verified TLS; the server took a test message to operator@example.net
```

In the browser, the page **Moderators** has the same check, with a field for the address. A failure names the step; the [CLI reference](../reference/cli.md#gonn-mail) says what each means. Success means that your mail server took the message. Check that it also arrived, and not in the spam folder.

**5. Check the moderators list.** It says which address each group's posts go to. `gonn init` writes the lines of INN's sample list, and the one that the administration of `de.*` recommends, with comments:

```text
de.*:%s@moderators.dana.de
fido7.*:%s@fido7.org
fj.*:%s@moderators.fj-news.org
medlux.*:%s@news.medlux.ru
nl.*:%s@nl.news-admin.org
perl.*:news-moderator-%s@perl.org
relcom.*:%s@moderators.relcom.ru
si.*:%s@arnes.si
*:%s@moderators.isc.org
```

The first matching line counts. `%s` becomes the group's name with dashes for dots. `moderators.isc.org` is a forwarding service that ISC runs for the public moderated groups; the lines above it are hierarchies it does not serve well. Corrections for it go to `moderators-request@isc.org`. gonn cannot check that the service knows a group, so try it before you rely on it.

**The line for `*` matches your local groups too.** Without a line above it, their posts leave your site. Put your own address for the test group first:

```console
$ { echo 'local.*:operator@example.net'; gonn moderators show --site /var/lib/gonn; } | gonn moderators set --site /var/lib/gonn
$ gonn moderators address --site /var/lib/gonn local.review
operator@example.net
$ gonn moderators address --site /var/lib/gonn comp.lang.c.moderated
comp-lang-c-moderated@moderators.isc.org
```

In the browser, the page **Moderators** has the list as a text. It also says where the post to a group would go, with the list in use and with the one that you are typing.

Remove the `*` line if you carry no public moderated groups; `gonn moderators clear` removes the whole list. The [format](../reference/site-directory.md#the-moderators-list) is that of INN's `moderators` file, with gonn's group patterns.

**6. Add the group and the accounts.** `alice` posts, `mona` moderates:

```sh
gonn group add --site /var/lib/gonn local.review --moderated --description 'Reviewed posts'
gonn reader add --site /var/lib/gonn alice --groups 'local.*'
gonn reader add --site /var/lib/gonn mona --groups 'local.*' --moderates 'local.review'
```

If `alice` has an account already, check that its groups include `local.review`.

**7. Post as `alice`** to `local.review` with a newsreader. The server answers `240 Article sent to the moderator for approval` with the Message-ID, the group stays empty, and the journal has:

```text
INFO post sent to the moderator account=f6f2859421fa0b73e7ce6e4432b2e1af group=local.review message-id=<rknqmygtm7miy3j2to23iivrle@news.example.net>
```

**8. Approve the post as `mona`.** The mail is now in your mailbox. Follow the [handout for moderators](../handouts/moderators/approving.md): decode the mail, add an `Approved` header, and post the article. It appears in `local.review` under the Message-ID from step 7, for `alice` too.

After that, replace the test address with those of your real moderators. Before your readers use other moderated groups, find out whether their moderators can read [wrapped mail](07-groups.md#wrapped-or-plain-mail).

To change the password later, replace the file and run `gonn reload`. To turn mail off, run `gonn config set mail.server ''`; posts to moderated groups are refused again.

### Accounts that moderate

A moderator needs an account here only if they post approved articles through your site. `--moderates` on `reader add` names the groups, or later:

```sh
gonn reader moderates --site /var/lib/gonn mona 'local.review,local.staff.*'
gonn reader moderates --site /var/lib/gonn mona ''
```

The second command takes all of them away. The patterns have the [usual syntax](07-groups.md#group-patterns), and a change applies at once. `gonn reader list` shows them as `moderates=<patterns>`.

- The account also needs the groups in `--groups`.
- It must moderate every moderated group an article names. Otherwise the post is refused, not mailed on.
- Without an `Approved` header, a moderator's post goes to the moderator by mail like anybody's.
- gonn checks only that `Approved` holds a mail address, not whose it is.
- The approved article belongs to the account that posted it, not to the author. Only that account can [cancel](#cancel-and-supersede) it here, also when another account moderates the group. An author's cancel goes to the moderator by mail, who can post it with an `Approved` header from the same account.
- Approved articles count for the account's [post limit](#post-limits).

Send each moderator the [handout](../handouts/moderators/approving.md), also those without an account here: it explains the wrapped mail.

## Handling abuse

gonn has no command for the operator to cancel a reader's post. What you can do:

1. Disable the account: `gonn reader disable <name>`. This stops further posts at once.
2. To remove posts the account made within the ownership window, act as the account: set a temporary password with `gonn reader rotate <name>`, log in with a newsreader as that user, and post a cancel for each post. gonn accepts it because the account owns the posts. Then disable the account again.
3. Posts outside the window, or already relayed to sites that ignore cancels, cannot be withdrawn.

To slow an account down without closing it, lower its [post limit](#post-limits): `gonn reader limit <name> --posts 5 --moderated-posts 1`.

An account that sends the same text to many groups shows up in `gonn spam list --account <name>`, and in the log as `a spam flood begins` with `user=<name>`. If the check `body` is set to `drop`, gonn refuses the sixth copy.

Keep a record of what you did and why.

## What to send a new reader

Fill in and send [Getting started](../handouts/readers/getting-started.md). It has what is true only on your site: the server, ports, groups, limits, your rules, and how long you keep what. For everything else it leads to the [handbook for readers](../reader/README.md): on your own server if you offer the web interface, and on GitHub if not.

Moderators get [Approving posts](../handouts/moderators/approving.md).

Send the password separately.

## Checklist

- [ ] `path-identity` is a fully qualified name
- [ ] `mail-complaints-to` set
- [ ] `reader.enabled` on, NNTP listeners reachable by readers; certificate from a public CA
- [ ] Each account has the group patterns it needs (empty means nothing)
- [ ] For moderated groups: `gonn mail check --to` arrives, and each group has the right address (`gonn moderators address <group>`)
- [ ] Moderators asked whether they can read wrapped mail
- [ ] For the web interface: the reverse proxy passes on the client's address, the databases are in the backup, and the readers know what you can see
- [ ] Handouts filled in with your site's details

## See also

- [Moderated groups](07-groups.md#moderated-groups) and [group patterns](07-groups.md#group-patterns)
- [Configuration](05-configuration.md) and the [`site.yaml` reference](../reference/site-yaml.md)
- [Security](15-security.md)
- [NNTP responses reference](../reference/nntp-responses.md)
