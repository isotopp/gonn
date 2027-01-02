# NNTP responses reference

The status lines gonn sends, in which [mode](#modes), and why. Codes follow RFC 3977 (NNTP), RFC 4642 (STARTTLS), RFC 4643 (AUTHINFO), and RFC 4644 (streaming); `XHDR`, `XOVER` and `XPAT` follow RFC 2980, and the newer `LIST` keywords RFC 6048. Handbook chapters 8, 10, and 17 explain what to do about them. [Differences from INN](#differences-from-inn) is at the end.

## Both modes

| Code | Text | When |
|---|---|---|
| `201` | `gonn ready` | Greeting; the session is in transit mode |
| `400` | `Too many connections` | Greeting: the service already has `concurrency.max-sessions` (`GONN_MAX_SESSIONS`) sessions; the connection closes at once (RFC 3977 section 5.1) |
| `400` | `Too many sessions waiting for login` | Greeting: half of `GONN_MAX_SESSIONS` sessions on the service have not logged in yet, and none of them [makes room](environment.md#shares-of-the-sessions); the connection closes. A session that has to make room is closed without a reply. |
| `400` | `Too many sessions waiting for login from your address` | Greeting: `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` sessions from this address (IPv6: its /64) on the service have not logged in yet; the connection closes |
| `400` | `Too many connections of this peer` | The peer has a [quarter](environment.md#shares-of-the-sessions) of `GONN_MAX_SESSIONS` sessions. For a [legacy peer](#legacy-peers) it is the greeting, for any other the answer to `AUTHINFO PASS` with the right password. The connection closes. |
| `400` | `Too many connections of this account` | `AUTHINFO PASS` with the right password: the reader account has `reader.max-sessions-per-account` sessions; the connection closes |
| `400` | `Too many connections of readers` | The same: all readers together have [three quarters](environment.md#shares-of-the-sessions) of `GONN_MAX_SESSIONS`; the connection closes |
| `101` | `Capability list follows` | `CAPABILITIES` |
| `100` | `Help text follows` | `HELP`: one line per command the session can run now, with its arguments, in UTF-8. Before TLS that is `CAPABILITIES`, `HELP`, `QUIT` and `STARTTLS`; after TLS `AUTHINFO` and the commands that need no login are added and `STARTTLS` goes; after login, every command of the mode but `AUTHINFO` and `STARTTLS`. `MODE READER` is listed wherever it works: in reader mode, and in transit mode before login while `reader.enabled` is on. `HELP` with arguments gets `501`. |
| `205` | `Connection closing` | `QUIT` |
| `382` | `Continue with TLS negotiation` | `STARTTLS` accepted |
| `580` | `Cannot initiate TLS` | Data was sent after `STARTTLS` before the handshake; the connection closes |
| `502` | `TLS is already active` | `STARTTLS` on a TLS connection |
| `483` | `Encryption required` | Any command but `CAPABILITIES`, `HELP`, `QUIT`, `STARTTLS` and `MODE READER` before TLS. A [legacy peer](#legacy-peers) may also feed. |
| `381` | `Password required` | `AUTHINFO USER` |
| `281` | `Authentication accepted` | `AUTHINFO PASS` succeeded |
| `481` | `Authentication rejected` | Wrong password, unknown user, disabled reader, or an account of the other [mode](#modes). Each costs one password check, so the reply and its timing do not tell whether a user exists. Also, at once and without a password check, any login from an address that is locked out after repeated failures; the reply does not tell a lockout from a wrong password. The third failure closes the connection. |
| `482` | `Send AUTHINFO USER first` | `AUTHINFO PASS` without `USER` |
| `502` | `Already authenticated` | `AUTHINFO` after logging in |
| `400` | `Authentication temporarily unavailable` | Four password checks were running on this service until the session's login deadline, 20 seconds after connecting; the login waited for one to finish until then. Or, after failed logins for this name from this address, a later login for it took the place of this one, which was waiting for its turn; its password was not checked and it does not count as a failure ([failed logins](../handbook/15-security.md#failed-logins-and-the-lockout)). The connection closes; try again. |
| `480` | `Authentication required` | Command needs a login; also when a reader's login stops being valid mid-session (the session then closes) |
| `500` | `Command unavailable` | Command not supported in the session's mode. Never for the commands every server must have: `CAPABILITIES`, `HEAD`, `HELP`, `QUIT`, `STAT`. |
| `501` | `Command too long`, `Invalid command line`, `Invalid capability keyword`, `Expected AUTHINFO USER or PASS`, `Expected an authentication username`, `Expected an authentication password`, `HELP takes no arguments`, `QUIT takes no arguments`, `STARTTLS takes no arguments` | Syntax errors. Too long is over 512 bytes, `AUTHINFO` excepted; over 64 KiB, the connection closes. An invalid line has a NUL or a bare CR in it, or no CRLF at its end. |

After repeated failed logins from an address or for a name, `AUTHINFO PASS` is answered only after a wait, which can end after the login deadline (`login.deadline`). After more, the address is locked out and gets `481`. [Chapter 15](../handbook/15-security.md#failed-logins-and-the-lockout) of the handbook explains both.

A refused connection gets its `400` greeting after the TLS handshake on an implicit TLS listener, and in plain text on a STARTTLS listener. The handshake has the 10 seconds any session has for it, and the greeting 5 seconds to be written; then the connection closes. A refused connection does not hold a session slot. Refusals are logged at `INFO`, at most once per address per minute:

```
INFO connection refused service=nntp addr=192.0.2.7 reason="Too many connections"
```

The log remembers up to 1024 addresses a minute; refusals from further addresses in that minute are not logged. While 16 refused connections are already being greeted, further refused connections are closed without a greeting. See [environment variables](environment.md#concurrency).

## Capabilities

`CAPABILITIES` lists `VERSION 2` and what the session offers in its [mode](#modes) and state. "Before login" is after TLS. A [legacy peer](#legacy-peers) also gets `IHAVE` and `STREAMING` before TLS.

| Capability | Transit mode | Reader mode | Meaning |
|---|---|---|---|
| `VERSION 2` | always | always | NNTP version 2 (RFC 3977) |
| `STARTTLS` | before TLS | before TLS | `STARTTLS` starts TLS on this connection (RFC 4642) |
| `AUTHINFO USER` | before login | before login | Log in with `AUTHINFO USER` and `AUTHINFO PASS` (RFC 4643) |
| `MODE-READER` | until login | never | `MODE READER` switches to reader mode (RFC 3977 section 3.4.2). Only while `reader.enabled` is on. gonn lists it after `STARTTLS` too, which RFC 4642 section 2.2.2 forbids: a newsreader that has not switched by then could not log in otherwise. |
| `IHAVE` | after login | never | `IHAVE` (RFC 3977 section 6.3.2) |
| `STREAMING` | after login | never | `MODE STREAM`, `CHECK` and `TAKETHIS` (RFC 4644). `CHECK` and `TAKETHIS` work without `MODE STREAM`. |
| `READER` | never | always | The commands for reading (RFC 3977 section 3.3.2): `ARTICLE`, `BODY`, `DATE`, `GROUP`, `LAST`, `LISTGROUP`, `NEWGROUPS` and `NEXT`. They need a login, as do those of the next four rows. |
| `HDR` | never | after TLS | `HDR` and `LIST HEADERS` (RFC 3977 sections 8.5 and 8.6) |
| `NEWNEWS` | never | after TLS | `NEWNEWS` (RFC 3977 section 7.4; [below](#reader)) |
| `OVER` | never | after TLS | `OVER` by number or range, not by Message-ID, and `LIST OVERVIEW.FMT` (RFC 3977 sections 8.3 and 8.4) |
| `LIST` | never | after TLS | `LIST` with the keywords below, which follow on the same line |
| `POST` | never | after login | `POST` (RFC 3977 section 6.3.1) |

| `LIST` keyword | Gives |
|---|---|
| `ACTIVE` | Name, high and low water marks and status of each group (RFC 3977 section 7.6.3); also `LIST` without a keyword. The status is `y`, or for a moderated group `m` if its posts can be [mailed to the moderator](#posts-to-moderated-groups) and `n` if not. |
| `ACTIVE.TIMES` | Name, creation time and creator of each group (section 7.6.4; [below](#reader)) |
| `COUNTS` | As `ACTIVE`, with the article count (RFC 6048 section 2.2; [below](#reader)) |
| `NEWSGROUPS` | Name and description of each group that has one (RFC 3977 section 7.6.6) |
| `HEADERS` | The fields `HDR` takes (section 8.6) |
| `OVERVIEW.FMT` | The fields of an `OVER` line (section 8.4) |
| `MODERATORS` | The address templates for posts to moderated groups (RFC 6048 section 2.4; [below](#reader)) |
| `MOTD` | The message of the day (RFC 6048 section 2.5; [below](#reader)) |

`ACTIVE`, `ACTIVE.TIMES`, `COUNTS` and `NEWSGROUPS` take a wildmat and list only the groups the account may see. `XHDR`, `XOVER` and `XPAT` work too, but have no capability of their own. See also what gonn does [not provide](#not-provided).

## Modes

Peers and readers use the same listeners. A session starts in transit mode and answers as under [Transit](#transit). `MODE READER` switches it to reader mode, where it answers as under [Reader](#reader), and nothing switches it back. The mode decides which accounts a login is checked against, so it is chosen before login.

| Code | Text | When |
|---|---|---|
| `201` | `Reader mode, posting prohibited` | `MODE READER` in transit mode before login, with or without TLS, while `reader.enabled` is on. The session is now in reader mode, and an `AUTHINFO USER` still waiting for its `PASS` is forgotten. A failed peer login before it does not matter. In reader mode, `MODE READER` answers as under [Reader](#reader), also before TLS. |
| `502` | `Transit service only` | `MODE READER` while `reader.enabled` is off, in any state; the connection closes (RFC 3977 section 5.3.2) |
| `502` | `Already logged in as a peer` | `MODE READER` after a peer's login; the connection closes (RFC 4643 section 2.2) |
| `481` | `Authentication rejected` | Also a reader's login in transit mode, and a peer's in reader mode |

[Capabilities](#capabilities) says what `CAPABILITIES` lists in each mode. In reader mode, every command but `CAPABILITIES`, `HELP`, `QUIT`, `STARTTLS` and `MODE READER` answers `483` before TLS, and `STARTTLS` keeps the session in reader mode.

Turning `reader.enabled` off ends the sessions in reader mode; those in transit mode go on. Log lines name the session's mode, `service=transit` or `service=reader`; a refused connection has no mode yet and says `service=nntp`.

## Transit

| Code | Text | When |
|---|---|---|
| `203` | `Streaming permitted` | `MODE STREAM` after login |
| `223` | `0 <message-id> Article exists` | `STAT <message-id>` after login, for an article in a carried group |
| `221` | `0 <message-id> Headers follow` | `HEAD <message-id>` after login; the headers are those reader mode gives, with `Xref` listing every carried group |
| `430` | `No article with that Message-ID` | `HEAD` or `STAT` for an article gonn does not have |
| `412` | `No newsgroup selected` | `HEAD` or `STAT` with an article number or no argument: transit has no current group |
| `501` | `Expected an article number or Message-ID` | `HEAD` or `STAT` with an argument that is neither |
| `501` | `MODE STREAM takes no arguments` | `MODE STREAM` with an argument |
| `501` | `Expected a Message-ID` | `CHECK`, `TAKETHIS` or `IHAVE` with a malformed argument ([Message-IDs](#message-ids)); the article after `TAKETHIS` is read and dropped, and the session goes on unless [the end of the article is unclear](#an-unclear-end-of-an-article) |
| `403` | `Article temporarily unavailable` | `HEAD` or `STAT`: a local error while reading; try again |
| `400` | `Inbound feed temporarily unavailable` | After login, or at the first command for feeding from a [legacy peer](#legacy-peers), the peer's inbound direction is paused or removed. The connection closes. When that happens during a session, gonn ends it after the transfers in progress; only a command sent during them gets this reply, and an idle session is closed without one. |
| `335` | `Send article` | `IHAVE` for an unknown article |
| `435` | `Article not wanted` | `IHAVE` for a Message-ID in history: gonn has the article, had it, or [rejected it](#rejected-articles) |
| `435` | `<message-id> Article not wanted` | `IHAVE` with a [Message-ID no article may have](#message-ids) |
| `436` | `Article transfer deferred` | `IHAVE` while the same article is in transfer from another peer, while admission is stopped ([admission state](metrics.md#admission-state)), or after the transfer when it could not be filed |
| `235` | `Article transferred` | Stored, perhaps only in [`junk`](#articles-for-unknown-groups), or dropped by [the spam filter](#the-spam-filter) |
| `437` | `Article rejected: <reason>` | Not stored: `Path already names this site` (see [Path](#path)), `article has no carried newsgroup`, `article is older than the posting cutoff`, `article date is more than 24 hours in the future` (see [Dates](#dates)), `no Approved header for moderated group <name>` (see [Approval](#approval)), `article exceeds the size limit`, `article does not fit in buffer: length <n>`, `invalid article framing`, `invalid article framing, and its end is unclear` ([the connection closes](#an-unclear-end-of-an-article)), a missing, repeated or [malformed](#malformed-headers) header, or `article Message-ID differs from offer` |
| `238` | `<message-id>` | `CHECK`: send it |
| `438` | `<message-id>` | `CHECK`: already have it, have [rejected it](#rejected-articles) before, or a [Message-ID no article may have](#message-ids) |
| `431` | `<message-id>` | `CHECK`: in transfer from another peer, admission is stopped ([admission state](metrics.md#admission-state)), or history lookup failed; try later |
| `239` | `<message-id>` | `TAKETHIS`: stored, perhaps only in [`junk`](#articles-for-unknown-groups), or dropped by [the spam filter](#the-spam-filter) |
| `439` | `<message-id>` | `TAKETHIS`: not stored (already known, a [Message-ID no article may have](#message-ids), its `Path` already names this site, rejected for a `437` reason such as a [malformed header](#malformed-headers) or a [date](#dates) more than 24 hours ahead, not [approved](#approval) for a moderated group, or in transfer from another peer at that moment). The connection closes after it if [the end of the article is unclear](#an-unclear-end-of-an-article). |
| `400` | `Article transfer temporarily unavailable` | `TAKETHIS` while admission is stopped ([admission state](metrics.md#admission-state)), or whose article could not be filed because of a local error, or whose [signature](#control-messages-for-groups-not-carried) could not be checked now; the connection closes and the peer retries |

Before login, `MODE STREAM` and the reader commands transit does not offer (`ARTICLE`, `BODY`, `GROUP`, `HDR`, `LAST`, `LISTGROUP`, `NEWNEWS`, `NEXT`, `OVER`, `POST`) get `480`, so a client learns nothing before it logs in; after login they and other commands get `500`. Transit's `CAPABILITIES` does not list `HEAD` and `STAT`: every server has them.

### Legacy peers

On a STARTTLS listener, a session from the address of a [legacy peer](cli.md#legacy-peers) may use `MODE STREAM`, `CHECK`, `TAKETHIS` and `IHAVE` at once, without TLS and login. The replies are those that a peer gets after its login. All other commands answer as from any address before TLS, so `AUTHINFO`, `HEAD`, `STAT` and all commands for reading get `483`.

- gonn looks at the address once, when the connection comes. On an implicit TLS listener it never does.
- `STARTTLS` and `MODE READER` end this for the rest of the session. It then needs TLS and a login as from any address, and works as from any address.
- The session does not count among those waiting for a login, and has no login deadline, until `STARTTLS` or `MODE READER`. If too many sessions wait then, these answer `400` with the text of the greeting for that, and the connection closes.
- All sessions of one legacy peer together may be at most a quarter of `GONN_MAX_SESSIONS` (at least one). A further one gets the greeting `400 Too many connections of this peer`. A session counts until it ends, or until `STARTTLS` or `MODE READER`.
- While the peer is paused, the commands for feeding answer `400` and the connection closes. `STARTTLS` and `MODE READER` work. Its sessions then count among those waiting for a login, and have the login deadline from the start.
- A pause, the removal of the peer, or new addresses for it that leave out this one end the session after the transfers in progress. A change in the DNS does not.

### An unclear end of an article

An article ends with a line that is only a dot, and every line ends with CRLF. If the line before that dot ends with a bare LF, gonn cannot know whether the sender meant the dot as the end or as a part of the article. What follows could be commands, or more of the article.

gonn then rejects the article as badly framed (`439`, `437`, or `441` for a post; `501` after `TAKETHIS` with a malformed argument), sends the replies that are due before that, and closes the connection. It runs nothing that follows. The article does not enter history. A peer takes `439` and `437` as final and goes on with its next articles over a new connection. An article with a bare LF elsewhere is rejected too, but the session goes on.

### Rejected articles

An offer has only the Message-ID, so gonn can judge an article only after it has been transferred once. When it then decides against the article, it enters the Message-ID in history, without a body, and refuses the next offer, from any peer, with `435` or `438`. The entry expires with the [week](site-yaml.md#articles) in which the article arrived, one history window later, whatever the article's own date is.

| Rejected because | In history |
|---|---|
| No carried group, and no [genuine control message](#control-messages-for-groups-not-carried), while [`junk`](#articles-for-unknown-groups) is off or cannot take the article, or the [junk list](cli.md#the-junk-list) has its groups | yes |
| Not [approved](#approval) for a moderated group | yes |
| Too old, or [dated](#dates) more than 24 hours ahead | yes |
| Larger than `articles.max-bytes`, if the header is within that size, has the offered `Message-ID` and has no fault that says "no" below | yes |
| Larger than `articles.max-bytes` otherwise: what arrived need not be the offered article | no |
| Larger than every active buffer of the metabuf it would go to | yes |
| Larger than the buffer whose turn it is, but not than another of the metabuf: it fits on that one's turn | no |
| [`Path`](#path) already names this site | yes |
| A header line or field other than `Path` and `Message-ID` is missing, repeated or [malformed](#malformed-headers) | yes |
| `Path` is missing, repeated or invalid: every peer's copy has its own, so another may be good | no |
| `Message-ID` is missing, repeated or invalid, or differs from the offer: the offered article did not arrive | no |
| Invalid article framing (`invalid article framing`), or no empty line after the header: the article did not arrive whole | no |

If several of these apply, one "no" is enough to keep the Message-ID out. A transfer that breaks off and one that gonn defers (`436`, `400`) are not entered either, and neither is a [reader's post](#reader) that is refused or mailed to a moderator. If the entry cannot be written, the peer gets the rejection all the same, gonn logs `rejected article not entered in history`, and the [admission state](metrics.md#admission-state) changes as after any failed commit.

Because of this, a group you add does not get the articles that were rejected before you carried it, and an approved copy of an article that came without approval is refused.

### Articles for unknown groups

With [`articles.junk`](site-yaml.md#articles) on, an article that names no carried group is accepted into the group `junk`, if nothing else is wrong with it. The peer gets `235` or `239`.

- It is only in `junk`, which has a metabuf of its own. No storage rule applies to it.
- It is not passed on, whatever the peers subscribe to. `HEAD` and `STAT` do not find it in transit mode.
- A `newgroup`, `rmgroup` or `checkgroups` in `junk` changes nothing. A `newgroup` for a new group is [listed for review](cli.md#newgroups-for-new-groups), the others are not. A cancel or `Supersedes` there works only on articles in `junk`.
- An account sees `junk` only if its pattern names it: `*,junk`, but not `*`. Nobody can post there.
- If the buffer cannot take the article, it is rejected as with `junk` off.
- If [the junk list](cli.md#the-junk-list) has all groups of the article, or the group of a `newgroup`, the article is rejected as with `junk` off.

An article that also names a carried group is filed there, and not in `junk`.

### The spam filter

The filter looks at each article of a peer that gonn would otherwise accept, also into `junk`, and at the [posts of readers](#posts-and-the-spam-filter). A check has a [mode](site-yaml.md#spam): with `off` it does not run, with `report` it changes nothing, and with `drop` gonn drops the articles that it hits.

A dropped article gets `235` or `239`, so the peer does not learn of it. Its Message-ID enters history, and later offers from any peer get `435` or `438`. The article is not filed in its groups, nor in `junk`, and not passed on. Its `Control` or `Supersedes` does nothing, and it does not count for unknown groups. A copy goes to [the group `spam`](#the-group-spam).

| Check | Hits an article that |
|---|---|
| `crosspost` | names more groups than `spam.crosspost-limit`, carried or not |
| `binary` | has a binary in yEnc or uuencode, or more than 150 lines of base64 that are neither text nor a signature, unless every group that it names [takes binaries](site-yaml.md#spam) |
| `body` | has the same text as more than `spam.body-limit` articles, or `spam.body-followup-limit` if it is a follow-up |
| `sender` | has the same address in `From`, subject and number of lines as more than `spam.sender-limit` articles |
| `host` | has the same author and number of lines as more than `spam.host-limit` articles |

The last three count articles, the one at hand included. Dropped ones count too, so a flood stays blocked while it runs. A count starts again when nothing came for a while: for 2 hours with `body`, 30 minutes with `sender` and an hour with `host`. `body` goes by the arrival, the others by the date of the article, so a peer that delivers a backlog does not look like a flood. Control messages do not count.

- **The text** is the decoded body without quoted lines, compared by its letters and digits, in any case. Attachments are left out. Of a text in several forms, the plain one is compared, or all if that has fewer than 40 letters and digits. A text with fewer than 40 in all does not count. Of a body of more than 8 KiB, only the first 8 KiB and the length are compared. If these 8 KiB have fewer than 40 letters and digits, they are compared as they came, with the length, without the lines between its parts, unless much of their text is quoted or all groups of the article take binaries. Of an article with a binary, as `binary` finds it, the text around the binary is compared, also if `binary` is `off`. But if its body has more than 8 KiB and all its groups [take binaries](site-yaml.md#spam), it does not count, since the parts of a file may have the same text.
- **The subject** is compared without digits at its end.
- **Base64** is known by its lines: those of 40 characters or more, and shorter ones if many of the same length follow each other. Blanks at the end of a line do not matter. Lines of more than 100 characters count as several, and short ones as the usual lines of 76 that they would fill. A file in another encoding, such as quoted-printable, is no hit.
- **The author** for `host` is what the injecting site says in `Injection-Info`: its name with `posting-account`, or else with `posting-host`. If the article has no `Injection-Info`, it is `NNTP-Posting-Host` with the last site in `Path`. An article does not count if no author is named, or if the posting host is the site itself.

Each of these checks remembers at most 100,000 keys. If there are more, new ones take the place of those with a low count that were quiet for long. gonn keeps only hashes made with a secret of the site, no names or addresses. The counts are in `metadata.sqlite`, written once a minute and at the stop, so they survive a restart.

Then come [your own rules](cli.md#spam-rules), each with its action: `report`, `drop` or `accept`. An `accept` rule beats all checks and all other rules, but not the reasons to reject an article: those come before the filter. An article that it lets through is not counted by any check.

The filter never drops:

- an article or post whose carried groups are all moderated, unless `spam.exempt-moderated` is `false`;
- a `newgroup`, `rmgroup` or `checkgroups` with a [good signature](cli.md#signatures), or with one that gonn cannot check at the moment;
- an article of a peer with [`gonn peer spam <peer> report`](cli.md#gonn-peer).

If the filter fails, the article goes past it.

### Posts and the spam filter

A post of a reader, by a program or in the browser, goes through `body`, `binary` and your rules. The other checks leave it alone, since readers have [`articles.crosspost-limit`](site-yaml.md#articles) and the [post limits](site-yaml.md#post-limits). It counts for `body` together with the articles of peers.

A post that would be dropped is refused with `441` and [a reason](#reasons-for-refusing-a-post) that names no rule. gonn keeps no copy, and the Message-ID does not enter history, so the corrected post can have the same one. A refused post does not count for `body` nor for the post limits. In `spam rule list` it does count as a hit of its rules.

- **A post for a moderator** is checked before the mail, unless all its groups are moderated and `spam.exempt-moderated` is on. It does not count then: the approved article is checked and counted when it comes back.
- **A cancel** always goes past the filter, so that readers can take back their articles. A post with `Supersedes` is checked and counted like any other. A corrected text is a new one, but a replacement with the same text counts as one more article with it.
- **An `accept` rule** lets a post through, for example those of a bot that posts the same text each day.

### The group `spam`

gonn has this group by itself, for the operator to look at what [the spam filter](#the-spam-filter) dropped.

- A copy is only in `spam`, which has a metabuf of its own. No storage rule applies to it. When the buffer is full, new copies overwrite the oldest ones.
- It is not passed on, whatever the peers subscribe to. `HEAD` and `STAT` do not find it in transit mode. It never comes back into its groups.
- An account sees `spam` only if its pattern names it: `*,spam`, but not `*`. Nobody can post there.
- If the buffer cannot take the copy, or there is none, the article is dropped all the same, with the same reply, and gonn [logs it](log-messages.md#spam-filter).
- A site that carries an ordinary group `spam` keeps it, and has no copies.

### Control messages for groups not carried

An article that names no carried group is accepted if it is a `newgroup`, `rmgroup` or `checkgroups` with a [good signature](cli.md#signatures). gonn files it in the control group of its command, [applies it](cli.md#genuine-messages) and passes it on. Any other is treated as [every article for unknown groups](#articles-for-unknown-groups): it is rejected, with `437 Article rejected: article has no carried newsgroup` or `439`, or it goes to `junk`, where it changes nothing. In either case a `newgroup` for a group that is not carried is [listed for review](cli.md#newgroups-for-new-groups), unless its signature is bad. So a signature that is bad or of an unknown key makes no difference to the peer.

| Signature | `IHAVE` | `TAKETHIS` | In history |
|---|---|---|---|
| Good, by a key that is on and good for all the groups | `235` | `239` | yes, with the article |
| None, bad, or by another key; or gonn [cannot check signatures](metrics.md#control-messages) | `437` | `439` | yes |

`CHECK` cannot see any of this and answers `238`; while the message is being checked it answers `431`. gonn checks a signature only for an article that passes all other checks, and only if a key that is on is good for the groups. No message is put off because of the check.

### Refused `TAKETHIS` commands

The article follows `TAKETHIS` at once, without waiting for a reply. When gonn refuses the command line itself, it cannot tell the article's lines from commands, so it answers and closes the connection:

- `501 Command too long` for a line over 512 bytes, and `501 Invalid command line` for one with a NUL or a bare CR, or that does not end in CRLF;
- `483` before TLS, and `480` before login;
- `500` in reader mode.

A well-formed line with a bad argument does not end the session; see the next section.

### Message-IDs

`CHECK`, `TAKETHIS` and `IHAVE` look at their argument in two steps:

- It must have the NNTP form of a Message-ID (RFC 3977 section 9.8): `<`, 1 to 248 printable ASCII characters other than space and `>`, then `>`. Anything else, such as `x.y` or a missing argument, gets `501`.
- It must be a Message-ID an article may have (RFC 5536 section 3.1.3), with an `@` between two valid parts. One that is not, such as `<x.y>`, is refused as not wanted: `438` to `CHECK`, `439` to `TAKETHIS` once the article is read, and `435` to `IHAVE`, also while admission is stopped, since a retry cannot succeed. These count as `refused` in the [metrics](metrics.md#decisions).

The commands that retrieve by Message-ID, such as `STAT` and `HDR`, check only the first rule. They answer `430` for `<x.y>`, as for any unknown article.

### Dates

An article whose `Injection-Date`, or `Date` without it, is more than 24 hours after its arrival is refused with `437` to `IHAVE` and `439` to `TAKETHIS` (RFC 5537 section 3.6); exactly 24 hours ahead is accepted. `CHECK` cannot see the date and answers `238`. The refusal counts as `rejected` in the [metrics](metrics.md#decisions) and is not logged.

### Approval

An article whose `Newsgroups` names a moderated group this site carries needs an `Approved` header with at least one mailbox. Without one, the whole article is refused, also when it is crossposted to unmoderated groups: `437 Article rejected: no Approved header for moderated group <name>` to `IHAVE`, with the first such group, and `439` to `TAKETHIS` (RFC 5537 section 3.7). Cancels and group control messages need it too. `CHECK` cannot see the header and answers `238`. gonn cannot tell whether the approval is genuine. The refusal counts as `rejected` in the [metrics](metrics.md#decisions) and is logged at `INFO` with the group, the Message-ID and the peer, at most once per peer per minute. The Message-ID [enters history](#rejected-articles), so an approved copy under the same one is refused.

### Path

An article whose `Path` already holds gonn's `path-identity` as a Path identity has passed through this site, and is refused with `437 Article rejected: Path already names this site` to `IHAVE` and `439` to `TAKETHIS` (RFC 5537 section 3.2). The comparison ignores case; the tail entry (`not-for-mail`) and the identities after a `.POSTED` diagnostic do not count. `CHECK` cannot see `Path` and answers `238`. The refusal counts as `refused` in the [metrics](metrics.md#decisions) and is not logged. The article is not stored, but its Message-ID [enters history](#rejected-articles).

An accepted article is stored with gonn's identity and a Path diagnostic added before the `Path` it arrived with (RFC 5537 section 3.2.1):

- `<path-identity>!!<original>` when the original's leftmost Path identity is one of the sending peer's Path identities (`--path-identity`, or the peer's name without them), compared without case;
- `<path-identity>!.MISMATCH.<peer's first identity>!<original>` otherwise.

Readers get that `Path`, and outbound peers get the stored article as it is, without its `Xref`. A reader post keeps the `Path` it gets at injection, `<path-identity>!.POSTED[.<host>]!...`.

### Malformed headers

`IHAVE` (`437`), `TAKETHIS` (`439`) and `POST` (`441`) refuse an article whose header block has:

- a control byte other than TAB, or DEL, in a field;
- a field name with a byte other than a letter, a digit or one of ``!#$%&'*+-.^_`|~``, or with a blank (space or tab) inside it or between it and the colon, such as `Path : x` or `Xref\t: x`. A blank before the colon is RFC 5322 obsolete syntax, which RFC 5536 does not allow in an article;
- a continuation line as its first line, or a line without a colon.

The reason reads `malformed article headers`, or `malformed article header name` for a blank before the colon. Other faults have their own reasons:

| Reason | Fault |
|---|---|
| `invalid article framing` | A NUL, a bare CR or a bare LF anywhere in the article, the body included |
| `invalid article framing, and its end is unclear` | A bare LF right before the final dot; [the connection closes](#an-unclear-end-of-an-article) |
| `missing header and body separator` | No empty line after the header |
| `expected one <field> header` | `From`, `Newsgroups`, `Subject`, `Date`, `Message-Id` or `Path` is missing or repeated; a post may lack `Date`, `Message-ID` and `Path` |
| `duplicate <field> header` | `Approved`, `Archive`, `Control`, `Distribution`, `Expires`, `Followup-To`, `Injection-Date`, `Injection-Info`, `Lines`, `Organization`, `Summary`, `Supersedes`, `User-Agent` or `Xref` is repeated |
| `invalid <field> header` | `From`, `Newsgroups`, `Date`, `Injection-Date` or `Message-ID` cannot be read |
| `invalid Path tail`, `invalid Path identity` | The last entry of `Path`, or another one, has a form RFC 5536 section 3.1.5 does not allow |

Nothing is filed or relayed.

Names in `From` and `Approved` may be encoded in any character set (RFC 2047). In an article from a peer they may also be in raw bytes of a legacy one, such as Latin-1. RFC 5536 section 2.2 does not allow that, but old newsreaders write it. gonn keeps and relays such an article as it came. In a post, raw names must be UTF-8.

## Reader

| Code | Text | When |
|---|---|---|
| `200` | `Reader mode, posting permitted` | `MODE READER` for a reader who may post |
| `201` | `Reader mode, posting prohibited` | `MODE READER` before login, or for a reader without access |
| `215` | `List of newsgroups follows`, `Group creation times follow`, `Group descriptions follow`, `Fields follow`, `Overview format follows`, `Moderators list follows`, `Message of the day follows` | `LIST`, `LIST ACTIVE`, `LIST ACTIVE.TIMES`, `LIST COUNTS`, `LIST NEWSGROUPS`, `LIST HEADERS`, `LIST OVERVIEW.FMT`, `LIST MODERATORS`, `LIST MOTD`. `LIST HEADERS` with or without `MSGID` or `RANGE` lists `:` (any header), `:bytes` and `:lines`. |
| `230` | `List of new articles follows` | `NEWNEWS` |
| `231` | `List of new newsgroups follows` | `NEWGROUPS` |
| `211` | `<count> <low> <high> <group>` | `GROUP`, `LISTGROUP` |
| `411` | `No such newsgroup` | Group not carried or not visible to the account |
| `412` | `No newsgroup selected` | Numbered command, `NEXT`, `LAST`, `OVER`, `XOVER`, `LISTGROUP` without a group, or `HDR`, `XHDR` or `XPAT` without a Message-ID, without a current group |
| `224` | `Overview information follows` | `OVER`, `XOVER` |
| `225` | `Headers follow` | `HDR`: one line per article, the number (`0` by Message-ID), a space and the field's contents: the first occurrence of the header, unfolded, each TAB a space, empty if the header is missing; or `:bytes` or `:lines` as `OVER` gives them. Any header works. |
| `221` | `Headers follow` | `XHDR`: as `HDR`, but a line by Message-ID starts with the Message-ID, and an article without the header has no line |
| `221` | `Headers follow` | `XPAT`: the lines of `XHDR` whose value matches the [pattern](#patterns-of-xpat). There may be none, also when the range has no articles. |
| `503` | `HDR not permitted on <field>`, `XHDR not permitted on <field>`, `XPAT not permitted on <field>` | A metadata item other than `:bytes` and `:lines` |
| `503` | `Overview by Message-ID unavailable` | `OVER` or `XOVER` with a Message-ID |
| `503` | `No message of the day` | `LIST MOTD` when no message is set |
| `503` | `No moderators list` | `LIST MODERATORS` when no list is set |
| `420` | `Current article number is invalid` | No current article: the group is empty, or `ARTICLE`, `HEAD`, `BODY`, `STAT`, `OVER`, `XOVER`, `HDR` or `XHDR` without an argument after the current article was withdrawn. `NEXT` and `LAST` still move from a withdrawn current article. |
| `420` | `No articles in that range` | `XHDR` (RFC 2980 §2.6) and `XOVER` (§2.8) with a number or range without articles; `HDR` and `OVER` answer `423` |
| `223` | `<n> <message-id> Article found` | `NEXT` or `LAST` moved the current article to the next higher or lower article of the group, skipping numbers whose article is gone |
| `421` | `No next article in this group` | `NEXT` at the last article; the current article stays |
| `422` | `No previous article in this group` | `LAST` at the first article; the current article stays |
| `111` | `<yyyymmddhhmmss>` | `DATE`: the server's time in UTC, from the clock that stamps arrival times |
| `423` | `No articles in that range`, `No article with that number` | Nothing at that number or range, also for `OVER` and `HDR` when the second number is lower than the first |
| `220`, `221`, `222`, `223` | `<n> <message-id> Article follows`, `<n> <message-id> Headers follow`, `<n> <message-id> Body follows`, `<n> <message-id> Article exists` | `ARTICLE`, `HEAD`, `BODY`, `STAT`. By Message-ID, `<n>` is `0`. |
| `430` | `No article with that Message-ID` | Unknown, unavailable, or not in a visible group |
| `403` | `Article temporarily unavailable`, `Article list temporarily unavailable`, `Group temporarily unavailable`, `Group list temporarily unavailable`, `Overview temporarily unavailable`, `Headers temporarily unavailable` | A local error while reading, also in `NEXT`, `LAST`, `NEWGROUPS`, `NEWNEWS` and `LIST ACTIVE.TIMES`; try again. The current article stays. |
| `403` | `Too many searches at once; try again later` | `XPAT` waited 10 seconds for [other searches](#patterns-of-xpat). The session goes on. |
| `403` | `Too many large requests at once; try again later` | `HDR`, `XHDR`, `OVER`, `XOVER`, `LISTGROUP` or `NEWNEWS` waited 10 seconds for its [first turn](#long-ranges). The session goes on, and the current group stays. |
| `340` | `Send article` | `POST` |
| `240` | `Article received <message-id>` | Post accepted; the ID is the one published |
| `240` | `Article sent to the moderator for approval <message-id>` | The mail server took the post for the moderator. It is not published yet; see [posts to moderated groups](#posts-to-moderated-groups) |
| `441` | `Posting failed: <reason>` | Post refused; see [reasons for refusing a post](#reasons-for-refusing-a-post) |
| `441` | `Posting failed: posts per hour are limited to <n>; the next is possible at <date> <time> UTC` | The account reached its [post limit](site-yaml.md#post-limits). For the limit of posts forwarded to moderators, the text starts with `posts to moderated groups per hour`. |
| `441` | `Posting temporarily unavailable` | A local error while filing, admission is stopped ([admission state](metrics.md#admission-state)), or the sync round the post waits for failed to sync a buffer, the article store or `metadata.sqlite`; try again. The post may still have been filed. |
| `501` | `Unknown LIST keyword`, `Invalid wildmat`, `Invalid group arguments`, `Invalid article range`, `Expected a field name`, `Expected a field name, a range or Message-ID, and a pattern`, `Expected MSGID or RANGE`, `LIST MODERATORS takes no argument`, `LIST MOTD takes no argument`, `Unexpected overview format argument`, `DATE takes no arguments`, `NEXT takes no arguments`, `LAST takes no arguments`, `POST takes no arguments`, `Expected MODE READER`, `Expected an article number or Message-ID`, `Invalid date or time` | Syntax errors. The text with a pattern is for `XPAT`, that on the overview format for `LIST OVERVIEW.FMT` with an argument. |

`NEWGROUPS date time [GMT]` lists, in `LIST ACTIVE` format, the groups the account may see that were created at or after the date and time. The date has 8 digits (`yyyymmdd`) or 6 (`yymmdd`, in the current century if `yy` is not after the current year, else in the previous one), the time 6 (`hhmmss`, seconds up to 60). With `GMT` the time is UTC, without it the server's local time. Any other argument gets `501 Invalid date or time`. An empty list is a valid answer.

`NEWNEWS wildmat date time [GMT]` lists the Message-IDs of the articles that arrived here at or after the date and time, one per line. Date and time are those of `NEWGROUPS`. What counts is the arrival, not the article's `Date`. An article is listed if a group it is filed in matches the wildmat and is visible to the account, once however many groups match, and only while it can be retrieved. The article filed last comes first. An empty list is a valid answer. A missing or wrong wildmat gets `501 Invalid wildmat`.

A list that takes more than 1,000 entries of the history takes [turns](#long-ranges) with others. The whole list must reach the client within 30 seconds, as for the other commands that read groups. Otherwise gonn closes the connection, and the list lacks its final `.`; ask again for a later time.

`LIST MOTD` gives the message of the day that the operator set with `gonn motd set` or in `nnrp/motd.txt` ([site directory](site-directory.md#the-message-of-the-day)), one line per line, dot-stuffed. An empty message is a `215` with no lines; without a message the answer is `503`, and with any argument `501`.

`LIST MODERATORS` gives the [moderators list](site-directory.md#the-moderators-list) that the operator set with `gonn moderators set` or in the file `nnrp/moderators`, without comments and blank lines. Each line is a wildmat, a colon and an address template; the first line that matches a group counts. The terms of a wildmat go from general to specific, because the last matching one counts (RFC 3977 section 4.2), so they may be in another order than in the file. An empty list is a `215` with no lines; without a list the answer is `503`, and with any argument `501`.

`LIST ACTIVE.TIMES [wildmat]` gives, for each group the account may see, its name, its creation time in seconds since 1970, and its creator, separated by single spaces. The creator is `operator` for a group added by command, `group apply`, a checkgroups script or a reload; the address of the `Sender`, else the `From`, of an approved `newgroup` and of a [genuine control message](cli.md#genuine-messages); and `gonn` for a group carried before creation times were recorded, or added to `groups.yaml` while the daemon was stopped. Both commands leave out a group without a creation time.

`LIST COUNTS [wildmat]` (RFC 6048 §2.2) gives, for each group the account may see, its name, its high and low water marks and its article count as `GROUP` reports them, and its `LIST ACTIVE` status, separated by single spaces. An empty group has a low water mark one above its high water mark and a count of `0`.

The four [control groups](../handbook/07-groups.md#the-control-groups) are in these lists for an account whose pattern selects them, with status `n`. So are [`junk`](#articles-for-unknown-groups), if it is on, and [`spam`](#the-group-spam), if it has a buffer, for a pattern that names them. `LIST ACTIVE.TIMES` and `NEWGROUPS` leave them out. `NEWNEWS` lists cancels and group control messages under them, and not under the groups they name.

### Long ranges

`HDR`, `XHDR`, `OVER`, `XOVER` and `LISTGROUP` over more than 1,000 articles, and `NEWNEWS` over more than 1,000 entries of the history, take turns, so that they do not slow the feeds. Up to 1,000, they never wait. What counts are the articles that are there, not the numbers in the range.

- In a turn, gonn reads up to 512 articles, for `LISTGROUP` only their numbers, or a page of the history. Then others have the turn, while it sends the lines. So a client gets all it asked for, only later if others ask for much at the same time.
- One session of an account reads at a time, and two of all accounts together. A newsreader can load several large groups over several connections; they take turns.
- A search of the same account, with [`XPAT`](#patterns-of-xpat) or in the web newsreader, is a turn as well. The searches of other accounts have places of their own.
- A command that has not had its first turn after 10 seconds gets `403`. One that takes longer than 30 seconds, the wait included, ends with the connection, as any command that reads. Ask for fewer articles at a time then.

### Patterns of `XPAT`

`XPAT <field> <range or Message-ID> <pattern> [<pattern> ...]` (RFC 2980 section 2.9) takes the fields of `HDR`, and patterns as INN does:

- `*` stands for any text, `?` for one character, `[a-z]` for one of a set, `[^a-z]` for one that is not in it. A backslash takes the special meaning from the next character, but not inside a set.
- The pattern must match the whole value, and upper and lower case differ. To find `foo` anywhere, send `*[Ff][Oo][Oo]*`.
- Several patterns are one, with a single blank between them. They are not alternatives, and commas and `!` have no special meaning.
- A pattern with a set that does not end, or with a backslash at its end, matches nothing.
- The command line, and with it the pattern, is limited to 512 bytes.

gonn compares the pattern in UTF-8 with the value as it is and, if that does not match, with the decoded one (RFC 2047). The line in the reply has the value as it is.

Each account has one search over a range at a time, and those in the web newsreader count too. All accounts together have four with `XPAT`; the web newsreader has four of its own. gonn collects about 64 KiB of results before it sends them, and reads no further meanwhile, so very long headers do not fill its memory. While it sends them, a search is not one of the four. Others wait up to 10 seconds, then get `403`. A search that takes longer than 30 seconds, the wait included, ends with the connection, as any command that reads.

### Reasons for refusing a post

Besides [malformed headers](#malformed-headers), [`Approved`](#approved-in-posts), the [post limits](site-yaml.md#post-limits) and [mail to the moderator](#posts-to-moderated-groups), `441 Posting failed:` gives one of these reasons. [Chapter 17](../handbook/17-troubleshooting.md#posts-are-rejected) says what to do about them.

| Reason | When |
|---|---|
| `posting is prohibited in one or more destinations` | A group is not carried or not allowed for the account |
| `post exceeds the crosspost limit` | More groups than `articles.crosspost-limit` |
| `the post quotes more than 8 levels deep; remove old quotations` | A line of the text has more than eight `>` at its start, or HTML has as many quotations inside each other. Signatures, attachments and articles inside do not count, and neither do the articles of peers. |
| `post has no retaining storage destination` | The storage rules send the post to `trash` |
| `article exceeds the size limit` | Over `articles.max-bytes` |
| `article does not fit in buffer: length <n>` | Larger than the buffer it would go to. A post with `Supersedes` may also get `article does not fit in buffer without overwriting the superseded article`. |
| `article is older than the posting cutoff` | `Injection-Date`, or `Date` without it, is older than `articles.history-window` |
| `post date is too far in the future` | More than 24 hours ahead |
| `the same text was posted too often` | [The spam filter](#posts-and-the-spam-filter): `spam.body` is `drop`, and more articles than `spam.body-limit`, or `spam.body-followup-limit` for a follow-up, have this text |
| `binaries are not accepted in one or more of the groups` | The spam filter: `spam.binary` is `drop`, and the post has a binary |
| `this site does not accept the post` | The spam filter: a [rule](cli.md#spam-rules) with the action `drop` hits the post |
| `Message-ID is already known` | The article is here, was here, or was [rejected](#rejected-articles) |
| `post contains an existing injection trace` | The post has `Injection-Info`, `Xref`, or a `Path` with `.POSTED` |
| `expected at most one Path header` | `Path` is repeated |
| `unsupported reader Also-Control header` | The post has `Also-Control` |
| `reader post cannot combine Control and Supersedes` | It has both |
| `expected a cancel or supersede targeting another Message-ID` | `Control` is not a valid cancel, or the post targets itself |
| `target has no active ownership for this account` | The target of a cancel or `Supersedes` is not the account's post, or its `articles.owner-withdrawal-window` has ended |
| `set path-identity to a fully qualified site name to generate or replace a Message-ID` | The post needs a Message-ID from gonn, and `path-identity` has no dot |
| `Message-ID exceeds 250 octets with the configured path-identity` | The Message-ID gonn would make is too long |
| `reader credentials are no longer valid` | The account was disabled, rotated or removed while the post arrived |

### `Approved` in posts

A post with an `Approved` field is accepted if the account [moderates](cli.md#gonn-reader) every moderated group in its `Newsgroups`, and the other rules for posts hold. gonn publishes the field unchanged. Otherwise the reply is `441 Posting failed:` with one of these reasons:

| Reason | When |
|---|---|
| `posting is prohibited in one or more destinations` | A group is not carried or not allowed for the account |
| `Approved is only allowed in a post to a moderated group` | No group in `Newsgroups` is moderated here; it may be at other sites |
| `you do not moderate <group>` | The first moderated group in `Newsgroups` that the account does not moderate |
| `invalid Approved header` | The field is empty or not a list of mailboxes (RFC 5536 section 3.2.1), such as `Name <mod@example.net>, second@example.net` |
| `duplicate Approved header` | More than one `Approved` field |

### Posts to moderated groups

A post without `Approved` that names a moderated group is mailed to the moderator of the leftmost moderated group in `Newsgroups` (RFC 5537 sections 3.5 and 3.5.1). The address comes from the [moderators list](site-directory.md#the-moderators-list), and the [`mail` keys](site-yaml.md#mail) say how it is sent.

- **Checks.** The post first has to pass every check of an ordinary post, so a post for a moderator gets the same refusals. That includes `Message-ID is already known`: an article with the ID of one that is here could not be published.
- **What is sent.** The post as it came, with a `Message-ID` and a `Date` if it has none. gonn adds no `Path`, `Injection-Date`, `Injection-Info` or `Cancel-Lock`, so the mail does not show the reader's address. A `Message-ID` whose domain is a private address is changed as in any post.
- **Form.** The [submission form](cli.md#submission-form) of that group.
- **Nothing stays here.** The post is not filed, numbered or sent to peers, also not in unmoderated groups it names, and its Message-ID is not remembered. The approved article can come back under the same one.
- **Cancels.** A cancel or a post with `Supersedes` is mailed in the same way. It withdraws nothing here, and the target need not be the reader's own.
- **Status.** `LIST ACTIVE`, `LIST COUNTS` and `NEWGROUPS` show the group with status `m` if `mail.server` is set and the moderators list has an address for it, else `n` (RFC 3977 section 7.6.3). A change of either shows at once.
- **Limits.** The post counts for both [post limits](site-yaml.md#post-limits) once gonn has tried to submit it, also if that fails.

The reply comes after the mail server's, at most `mail.timeout` later. Only this session waits. A reader who disconnects meanwhile does not stop the mail; a shutdown of gonn does. While [admission is stopped](metrics.md#admission-state), posts are still mailed, since nothing is filed.

If the post could not be mailed, the reply is `441 Posting failed:` with one of these reasons:

| Reason | When |
|---|---|
| `this site does not send mail to moderators` | `mail.server` is not set |
| `this site has no moderator address for <group>` | There is no moderators list, no line of it matches, or the address is too long for a mail address |
| `the mail server cannot be reached; try again later` | No connection or greeting |
| `the mail server cannot be used; try again later` | TLS, the certificate or the login failed |
| `the mail server did not take the post` | It refused the sender, the recipient or the mail |
| `the mail server does not take 8-bit text, and the post has some` | In plain form only. 8-bit text in the header must also be UTF-8. |
| `the mail server did not answer in time; try again later` | `mail.timeout` ran out, or all four places for submissions were taken for that long |
| `the mail server did not confirm the post; the moderator may have got it` | The connection or the time ended after the whole mail was sent. Posted again, it may reach the moderator twice. |
| `the post cannot be sent by mail` | The mail has a form gonn cannot submit |

The log has the details, with the account ID as in `nnrp/readers.yaml`, the group and the Message-ID, and for a failure the step and the mail server's reply:

```
INFO post sent to the moderator account=5f0c3f0e8d1b4a7c9e2d6b8a1c3e5f70 group=local.review message-id=<a1@example.net>
WARN post not sent to the moderator account=5f0c3f0e8d1b4a7c9e2d6b8a1c3e5f70 group=local.review message-id=<a2@example.net> step=recipient error="name the recipient to the mail server: the server replied 550 5.1.1 unknown user"
```

A post that cannot be mailed at all, for example because mail is off, is logged at most once a minute, whoever posts. Both are counted in [`gonn_posts_forwarded_total` and `gonn_posts_forward_failed_total`](metrics.md#prometheus-series).

## Not provided

These commands are not offered, so `CAPABILITIES` and `HELP` do not list them. The replies are reader mode's after login; before TLS it answers `483`, and before login `480` to `LIST` and `OVER`.

| Command | Defined in | Reply | Use instead |
|---|---|---|---|
| `IHAVE` | RFC 3977 section 6.3.2 | `500` | Transit mode. RFC 3977 section 3.4.1 lets a server keep transit and reading apart. |
| `OVER <message-id>` | RFC 3977 section 8.3 | `503` | `OVER` by number, or `HDR` by Message-ID. The `OVER` capability has no `MSGID`. |
| `LIST DISTRIB.PATS` | RFC 3977 section 7.6.5 | `501` | |
| `LIST DISTRIBUTIONS` | RFC 6048 section 2.3 | `501` | |
| `LIST SUBSCRIPTIONS` | RFC 6048 section 2.6 | `501` | |
| `COMPRESS DEFLATE` | RFC 8054 | `500` | |
| `XGTITLE` | RFC 2980 section 2.4 | `500` | `LIST NEWSGROUPS` |
| `AUTHINFO SASL` | RFC 4643 section 2.4 | `501` before login | `AUTHINFO USER` |

The `LIST` keywords get `501 Unknown LIST keyword`, the code RFC 3977 section 7.6.1 gives for a keyword the server does not recognise. `503` is for one it recognises but has no data for, such as `LIST MOTD` without a message or `LIST MODERATORS` without a list.

## Outbound

When gonn feeds a peer, it reads the peer's replies:

| Peer reply | gonn counts it as | Then |
|---|---|---|
| `200`, `201` greeting | | Continues |
| Other greeting | | Disconnects, retries in 2 seconds |
| `382` to `STARTTLS` | | Starts TLS |
| `381` and `281` to `AUTHINFO` | | Logged in. A peer may answer `281` to the username alone. |
| `101` to `CAPABILITIES` | | Streams if the list has `STREAMING`, else uses `IHAVE` |
| `500`, `501`, `502` to `CAPABILITIES` | | Tries `MODE STREAM` |
| `203` to `MODE STREAM` | | Streams |
| `500`, `501`, `502` to `MODE STREAM` | | Uses `IHAVE` |
| `335`, `238` | | Sends the article |
| `235`, `239` | `accepted` | Removes from queue |
| `435`, `437`, `438`, `439` | `refused` | Removes from queue |
| `436`, `431` | `deferred` | Keeps in queue, retries |
| Anything else | | Disconnects, retries in 2 seconds |

With several connections, this is for the last one. If the peer refuses a further connection while others are open, gonn tries another after a minute.

## Differences from INN

Where gonn's replies differ from those of INN 2.8.0 (prerelease), from a comparison of 2026-12-15. The other reply codes and lists compared agreed. What the differences mean for a feed is in [chapter 8](../handbook/08-peers.md#peering-with-inn).

| Command or article | gonn | INN | Why |
|---|---|---|---|
| Most commands from a peer without TLS | `483` | Runs them; `innd` has no TLS for feeds | gonn needs TLS in both modes, so passwords never cross the network in the clear, and articles only in the feeds of a [legacy peer](#legacy-peers) |
| A reader's login without `MODE READER` first | `481` | Accepted, when the address is not a peer's in `incoming.conf`: `innd` hands it to `nnrpd` | gonn tells peers from readers by the mode, not by the address, so a session is in transit mode until `MODE READER` ([modes](#modes)). This is by design, not from the comparison. |
| Greeting | `201` | `200` | Nobody may post or send before login (RFC 3977 section 5.1.2). Clients should go by `CAPABILITIES`; `innfeed` accepts `201`. |
| `MODE READER` before login | `201` | `200` | As the greeting. After login both answer `200`. |
| `LIST ACTIVE`, `LIST COUNTS`, `NEWGROUPS`: moderated group without `mail.server` or a moderator address | status `n` | status `m` | `m` says that posts are forwarded to the moderator (RFC 3977 section 7.6.3), which gonn does only once it is [set up](#posts-to-moderated-groups); then it shows `m` too |
| Mail with a post for a moderator | Wrapped as `application/news-transmission`, or plain as an [option of the group](cli.md#submission-form); both from `mail.from`, with the poster in `Reply-To`, and plain with the poster's `From` in `X-Original-From` | Plain, with the poster's `From`, the site's `Path` and `Organization` | Wrapped, every byte of the post arrives as it was (RFC 5537 section 3.5.1). Moderators whose software expects plain mail need the option. Mail from the site passes DMARC, which mail with the poster's `From` fails for domains that publish a policy. |
| `LIST OVERVIEW.FMT` | Seven fields | Also `Xref:full` | gonn's overview has no `Xref`; `HEAD`, `ARTICLE` and `HDR Xref` give it |
| `LIST HEADERS`, `LIST HEADERS MSGID` | `:`, `:bytes`, `:lines` | `:` | In gonn every form of `HDR` takes the same fields |
| `HDR :bytes` or `:lines` by Message-ID | `225` | `503` | As above. `XHDR` gives the value, INN an empty list. |
| `XOVER` without articles in the range | `420` | `224`, no lines | RFC 2980 section 2.8. `OVER` answers `423`. |
| `XHDR` without articles in the range | `420` | `221`, no lines | RFC 2980 section 2.6. `HDR` answers `423`. |
| `XPAT` with an encoded header | Matches the value as it is or decoded | Only as it is | A reader searches for what the newsreader shows. This row and the next are from INN's source, not from the comparison. |
| `XPAT` in `CAPABILITIES` | Not listed | Listed | RFC 3977 has no label for it, and `HELP` lists it, as `XHDR` and `XOVER` |
| `TAKETHIS` whose article has another Message-ID | `439`, stores nothing | `239`, stores it under the article's own ID | The history must agree with what was offered |
| Article whose [`Path`](#path) names the receiving site | `437`, `439` | Accepts it | It has been here before |
| Article whose `Path` ends in an entry with a dot, such as `!host.example` | `437 Article rejected: invalid Path tail`, `439` | Accepts it | RFC 5536 section 3.1.5 allows no dot in the tail entry |
| Article that a spam filter drops | `235`, `239`: [the peer is not told](#the-spam-filter) | `437`, `439`, if a filter such as Cleanfeed is installed | Nobody can try out what gets past the filter. This is by design, not from the comparison; INN has no filter of its own. |
| Cancels for a peer whose pattern is `control.cancel` | None: a pattern selects by the groups an article names | All cancels | A peer gets the cancels for the groups it takes, without a pattern for them. INN's side is from its manual (`innd`), not from the comparison. |

INN also lists the commands and `LIST` keywords under [Not provided](#not-provided) in its `CAPABILITIES` or `HELP`, except `OVER` by Message-ID and `AUTHINFO SASL`, which were not compared.

## See also

- [Troubleshooting](../handbook/17-troubleshooting.md)
- [Metrics reference](metrics.md)
