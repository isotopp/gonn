# 10. Reader accounts

The reader service lets people read and post with a newsreader. It is separate from transit: it has its own listeners and its own accounts, and a peer login does not work on it. This chapter covers turning it on, managing accounts, what readers can do, and what to send them.

## Turn on the reader service

The reader service is off on a new site. Its default listeners are on loopback: implicit TLS on port 1563 and STARTTLS on port 1119. To serve readers on the standard ports on all addresses:

```sh
gonn config set --site /var/lib/gonn reader.implicit-tls '[::]:563'
gonn config set --site /var/lib/gonn reader.starttls '[::]:119'
gonn config set --site /var/lib/gonn reader.enabled true
```

If transit already uses 563 and 119 on the same address, give the reader service other ports or another address; each address and port can belong to only one listener. A common split is transit on its own address, or transit on 563 and readers on another IP address of the same host.

Set an empty address to turn off one mode. Many current newsreaders support implicit TLS; offer STARTTLS too if your readers use older clients.

Before the first reader posts, check two settings:

- `path-identity` must be a fully qualified name (chapter 5). With the placeholder `gonn`, every post without its own Message-ID fails with `set path-identity to a fully qualified site name to generate or replace a Message-ID`.
- `mail-complaints-to`, the abuse address added to every local post (below).

Readers use the site's TLS certificate (chapter 4). Use a certificate from a public CA so newsreaders accept it without extra steps.

Turning `reader.enabled` off rejects all reader logins and ends open sessions at their next command.

## Add accounts

```sh
gonn reader add --site /var/lib/gonn alice --groups 'comp.*,sci.*,local.*'
```

gonn prompts for the password without echoing it. In scripts, use `--password-file <file>` or `--password-file -` for standard input. Passwords are 1 to 1024 bytes without line breaks; usernames are up to 255 printable ASCII characters without spaces or colons. gonn stores only an Argon2id verifier in `readers.yaml`.

Commands that change accounts print nothing on success.

### Group access

`--groups` sets the groups the reader can see and post to, using the pattern syntax of [chapter 7](07-groups.md#group-patterns). A reader sees a group only if it is carried **and** matches the account's patterns.

**Without `--groups`, the account sees nothing.** The login succeeds, but every group is hidden and every post is refused. Use `'*'` for full access.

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
| `gonn reader rotate <name>` | Set a new password. Open sessions end at their next command. Post ownership is kept. |
| `gonn reader disable <name>` | Block logins. Open sessions get `480` at their next command and close. |
| `gonn reader enable <name>` | Allow logins again. |
| `gonn reader remove <name>` | Delete the account. On a terminal it asks first, and says the post ownership goes too; `--yes` skips that. |

A disabled account and a wrong password both get `481 Authentication rejected`; three failures close the connection.

**Removing an account ends its post ownership.** If you create an account with the same name later, it is a new account and cannot cancel or supersede the old account's posts. Disable instead of removing if the person may come back.

### Many accounts at once

**(gap: gonn has no bulk import.)** A loop works. This reads `username patterns` lines, creates each account with a random password, and writes the passwords to a private file to hand out:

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

The reader service supports what common newsreaders need to browse and post:

| Command | Notes |
|---|---|
| `CAPABILITIES`, `MODE READER`, `STARTTLS`, `AUTHINFO USER/PASS`, `QUIT` | |
| `LIST`, `LIST ACTIVE`, `LIST ACTIVE.TIMES`, `LIST COUNTS`, `LIST NEWSGROUPS`, `LIST HEADERS`, `LIST OVERVIEW.FMT` | Visible groups only. `LIST COUNTS` adds each group's article count. [Moderated groups](#moderated-groups) have status `n`. `LIST NEWSGROUPS` gives the descriptions set with `gonn group describe` (chapter 7), with ` (Moderated)` for a moderated group, and leaves out groups without one. |
| `LIST MOTD` | The [message of the day](#message-of-the-day), or `503` when none is set |
| `NEWGROUPS` | Visible groups created since a date and time, with or without `GMT` |
| `GROUP`, `LISTGROUP` | Counts and number ranges for visible groups |
| `OVER`, `XOVER` | Overview in article-number order |
| `HDR`, `XHDR` | One header, or `:bytes` or `:lines`, of an article or a range; any header works |
| `ARTICLE`, `HEAD`, `BODY`, `STAT` | By number or Message-ID |
| `NEXT`, `LAST` | Move to the next or previous article of the group, skipping numbers that are gone |
| `DATE` | The server's time, in UTC |
| `POST` | |

Not supported: `NEWNEWS`, `XPAT`, `COMPRESS` and some `LIST` keywords. The [NNTP responses reference](../reference/nntp-responses.md#not-provided) lists them, with what to use instead.

All commands require TLS and a login. A session must log in within 20 seconds (`login.deadline`) and is closed after three minutes idle. At most `GONN_MAX_SESSIONS` (default 128) reader sessions run at once, and at most half of them, and 8 from one address (`GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS`), may be waiting to log in. A further connection gets a `400` greeting with the reason and is closed. Repeated failed logins are delayed, and an address that keeps failing is locked out for a while (chapter 15); readers behind one shared address share that lockout.

Readers see an article while its body is in a buffer. When a buffer wraps or expiry runs, the article disappears from counts and listings, usually within ten seconds (chapter 6).

## Message of the day

Newsreaders that support it show the message of the day from `LIST MOTD`, for example to announce maintenance. Set it from a file or from standard input; it applies at once, and new sessions see it:

```sh
gonn motd set --site /var/lib/gonn --file motd.txt
echo "Maintenance on Sunday, 06:00 to 07:00 UTC." | gonn motd set --site /var/lib/gonn
gonn motd show --site /var/lib/gonn
gonn motd clear --site /var/lib/gonn
```

The message is kept in `motd.txt` in the site directory. You may edit that file instead and run `gonn reload`. It must be UTF-8 without control characters other than TAB, at most 64 KiB; gonn refuses another with the line and the reason, and keeps the running message ([site directory](../reference/site-directory.md#the-message-of-the-day)).

## Posting

A post is accepted only if:

- every group in `Newsgroups` is carried, allowed by the account, and unmoderated;
- it names at most `articles.crosspost-limit` groups (default 5);
- it is at most `articles.max-bytes` (default 128 KiB) and dated no more than a day ahead;
- it does not already carry injection headers (`Injection-Info`, `Xref`, or `.POSTED` in `Path`);
- the storage rules send it to a buffer, not to `trash`.

Otherwise the reader gets `441 Posting failed:` with the reason, such as `posting is prohibited in one or more destinations` or `post exceeds the crosspost limit`. The whole post is refused; gonn never posts to the allowed groups only.

### Moderated groups

**(gap: gonn does not forward posts for moderated groups to their moderators.)** A post that names a moderated group, alone or in a crosspost, is refused with

```text
441 Posting failed: posting is prohibited in one or more destinations
```

Nothing is mailed to the moderator, and the message does not say that moderation is the reason. The reader has to email the post to the group's submission address. To find it:

- look for it in the group: in its FAQ or charter, or in the moderator's posts;
- or try the usual forwarding address: the group's name with each dot turned into a dash, at `moderators.isc.org`, for example `comp-lang-c-moderated@moderators.isc.org` for `comp.lang.c.moderated`. INN uses it for groups without an entry of their own. Some hierarchies have other forwarders; an INN server lists those it knows in reply to `LIST MODERATORS`, which gonn does not have.

A moderator's own post is refused too, even with an `Approved` header, so moderators need an account at another server. Their approved articles then reach your readers through your peers.

`LIST ACTIVE`, `LIST COUNTS` and `NEWGROUPS` show a moderated group with status `n` (no posting), not `m`, because `m` promises that posts are forwarded to the moderator. Newsreaders cannot tell it from a closed group by the status. The ` (Moderated)` in `LIST NEWSGROUPS` tells them apart, if the group has a description (chapter 7).

### What gonn adds to a post

| Header | Content |
|---|---|
| `Path` | `<path-identity>!.POSTED.<host>!not-for-mail` |
| `Injection-Info` | `<path-identity>; posting-host="<host>:<address>"`, and `mail-complaints-to="<address>"` if set |
| `Message-ID` | `<random@path-identity>` if the post has none. A Message-ID ending in a loopback or private IPv4 address, as some clients generate, gets your path identity instead. |
| `Date`, `Injection-Date` | The time of posting, if missing |
| `Cancel-Lock` | A lock tied to the account, alongside any the client supplied |

`<host>` is the reader's reverse DNS name if it resolves within a second to a fully qualified name, and the IP address otherwise. **Every post publishes the reader's IP address.** Tell your readers; the [posting handout](../handouts/readers/posting.md) does.

Set the abuse address readers' posts will name:

```sh
gonn config set --site /var/lib/gonn mail-complaints-to abuse@example.net
```

Accepted posts are numbered in their groups, stored, and relayed to peers whose subscriptions match, like any other article.

### Cancel and supersede

A reader can withdraw or replace their own post by posting a cancel (`Control: cancel <message-id>`) or a replacement (`Supersedes: <message-id>`). gonn accepts the request only from the account that wrote the original, within `articles.owner-withdrawal-window` (default 30 days) of the original post. It adds the key matching its lock, removes the original locally, and relays the request so other sites that honour Cancel-Lock do the same. Other accounts get `441 Posting failed: target has no active ownership for this account`.

Change the window for new posts:

```sh
gonn config set --site /var/lib/gonn articles.owner-withdrawal-window 720h
```

## Handling abuse

**(gap: gonn has no operator command to cancel a post.)** What you can do today:

1. Disable the account: `gonn reader disable <name>`. This stops further posts at once.
2. To remove posts the account made within the ownership window, act as the account: set a temporary password with `gonn reader rotate <name>`, log in with a newsreader as that user, and post a cancel for each post. gonn accepts it because the account owns the posts. Then disable the account again.
3. Posts outside the window, or already relayed to sites that ignore cancels, cannot be withdrawn.

Keep a record of what you did and why.

## What to send a new reader

Fill in and send:

- [Getting started](../handouts/readers/getting-started.md): server, ports, and newsreader setup.
- [Posting](../handouts/readers/posting.md): rules and what a post reveals.
- [Cancel and supersede](../handouts/readers/cancel-and-supersede.md).

Send the password separately.

## Checklist

- [ ] `path-identity` is a fully qualified name
- [ ] `mail-complaints-to` set
- [ ] Reader listeners reachable; certificate from a public CA
- [ ] Each account has the group patterns it needs (empty means nothing)
- [ ] Handouts filled in with your site's details

## See also

- [Group patterns](07-groups.md#group-patterns)
- [Configuration](05-configuration.md) and the [`site.yaml` reference](../reference/site-yaml.md)
- [Security](15-security.md)
- [NNTP responses reference](../reference/nntp-responses.md)
