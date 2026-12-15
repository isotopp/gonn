# NNTP responses reference

The status lines gonn sends, on which service, and why. Codes follow RFC 3977 (NNTP), RFC 4642 (STARTTLS), RFC 4643 (AUTHINFO), and RFC 4644 (streaming). Handbook chapters 8, 10, and 17 explain what to do about them.

## Both services

| Code | Text | When |
|---|---|---|
| `201` | `gonn transit ready`, `gonn reader ready` | Greeting |
| `400` | `Too many connections` | Greeting: the service already has `concurrency.max-sessions` (`GONN_MAX_SESSIONS`) sessions; the connection closes at once (RFC 3977 section 5.1) |
| `400` | `Too many sessions waiting for login` | Greeting: half of `GONN_MAX_SESSIONS` sessions on the service have not logged in yet; the connection closes |
| `400` | `Too many sessions waiting for login from your address` | Greeting: `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` sessions from this address (IPv6: its /64) on the service have not logged in yet; the connection closes |
| `101` | `Capability list follows` | `CAPABILITIES` |
| `100` | `Help text follows` | `HELP`: one line per command the session can run now, with its arguments, in UTF-8. Before TLS that is `CAPABILITIES`, `HELP`, `QUIT` and `STARTTLS`; after TLS `AUTHINFO` and the commands that need no login are added and `STARTTLS` goes; after login, every command of the service but `AUTHINFO` and `STARTTLS`. `HELP` with arguments gets `501`. |
| `205` | `Connection closing` | `QUIT` |
| `382` | `Continue with TLS negotiation` | `STARTTLS` accepted |
| `580` | `Cannot initiate TLS` | Data was sent after `STARTTLS` before the handshake; the connection closes |
| `502` | `TLS is already active` | `STARTTLS` on a TLS connection |
| `483` | `Encryption required` | Any command but `CAPABILITIES`, `HELP`, `QUIT` and `STARTTLS` before TLS |
| `381` | `Password required` | `AUTHINFO USER` |
| `281` | `Authentication accepted` | `AUTHINFO PASS` succeeded |
| `481` | `Authentication rejected` | Wrong password, unknown user, disabled reader, or reader service off. Each costs one password check, so the reply and its timing do not tell whether a user exists. Also, at once and without a password check, any login from an address that is locked out after repeated failures; the reply does not tell a lockout from a wrong password. The third failure closes the connection. |
| `482` | `Send AUTHINFO USER first` | `AUTHINFO PASS` without `USER` |
| `502` | `Already authenticated` | `AUTHINFO` after logging in |
| `400` | `Authentication temporarily unavailable` | Four password checks were running on this service until the session's login deadline, 20 seconds after connecting; the login waited for one to finish until then. The connection closes. |
| `480` | `Authentication required` | Command needs a login; also when a reader's login stops being valid mid-session (the session then closes) |
| `500` | `Command unavailable` | Command not supported on this service. Never for the commands every server must have: `CAPABILITIES`, `HEAD`, `HELP`, `QUIT`, `STAT`. |
| `501` | various | Syntax errors: `Command too long` (over 512 bytes), `Invalid command line`, and command-specific texts |

After repeated failed logins from an address or for a name, `AUTHINFO PASS` is answered only after a wait, up to `GONN_LOGIN_MAX_DELAY`; after more, the address is locked out and gets `481` for `GONN_LOGIN_LOCKOUT`. Transit, reader and management count failures together. The wait takes no password check slot, and runs in full even past the login deadline (`login.deadline`, 20 seconds by default); a session that waited past its deadline is closed after the reply unless it logged in. Each failure, refused ones included, is logged. See [login failures](environment.md#login-failures).

A refused connection gets its `400` greeting after the TLS handshake on an implicit TLS listener, and in plain text on a STARTTLS listener. The handshake has the 10 seconds any session has for it, and the greeting 5 seconds to be written; then the connection closes. A refused connection does not hold a session slot. Refusals are logged at `INFO`, at most once per address per minute and service:

```
INFO connection refused service=transit addr=192.0.2.7 reason="Too many connections"
```

The log remembers up to 1024 addresses a minute; refusals from further addresses in that minute are not logged. While 16 refused connections are already being greeted on a service, further refused connections are closed without a greeting. See [environment variables](environment.md#concurrency).

Capabilities advertised: `VERSION 2` always; `STARTTLS` before TLS; `AUTHINFO USER` after TLS and before login; `IHAVE` and `STREAMING` on transit after login; `READER`, `HDR`, `OVER`, `LIST ACTIVE ACTIVE.TIMES COUNTS NEWSGROUPS HEADERS OVERVIEW.FMT MOTD` on the reader service after TLS, and `POST` once a reader with access has logged in.

## Transit

| Code | Text | When |
|---|---|---|
| `203` | `Streaming permitted` | `MODE STREAM` after login |
| `223` | `0 <message-id> Article exists` | `STAT <message-id>` after login, for an article in a carried group |
| `221` | `0 <message-id> Headers follow` | `HEAD <message-id>` after login; the headers are those the reader service gives, with `Xref` listing every carried group |
| `430` | `No article with that Message-ID` | `HEAD` or `STAT` for an article gonn does not have |
| `412` | `No newsgroup selected` | `HEAD` or `STAT` with an article number or no argument: transit has no current group |
| `501` | `Expected an article number or Message-ID` | `HEAD` or `STAT` with an argument that is neither |
| `501` | `Expected a Message-ID` | `CHECK`, `TAKETHIS` or `IHAVE` with a malformed argument ([Message-IDs](#message-ids)); the article after `TAKETHIS` is read and dropped, and the session goes on |
| `403` | `Article temporarily unavailable` | `HEAD` or `STAT`: a local error while reading; try again |
| `400` | `Inbound feed temporarily unavailable` | After login, the peer's inbound direction is paused or removed; also mid-session when it becomes so. The connection closes. |
| `335` | `Send article` | `IHAVE` for an unknown article |
| `435` | `Article not wanted` | `IHAVE` for an article already in history |
| `435` | `<message-id> Article not wanted` | `IHAVE` with a [Message-ID no article may have](#message-ids) |
| `436` | `Article transfer deferred` | `IHAVE` while the same article is in transfer from another peer, while admission is stopped ([admission state](metrics.md#admission-state)), or after the transfer when it could not be filed |
| `235` | `Article transferred` | Stored |
| `437` | `Article rejected: <reason>` | Not stored: `Path already names this site` (see [Path](#path)), `article has no carried newsgroup`, `article is older than the posting cutoff`, `article date is more than 24 hours in the future` (see [Dates](#dates)), `article exceeds the size limit`, a [malformed header](#malformed-headers), or `article Message-ID differs from offer` |
| `238` | `<message-id>` | `CHECK`: send it |
| `438` | `<message-id>` | `CHECK`: already have it, or a [Message-ID no article may have](#message-ids) |
| `431` | `<message-id>` | `CHECK`: in transfer from another peer, admission is stopped ([admission state](metrics.md#admission-state)), or history lookup failed; try later |
| `239` | `<message-id>` | `TAKETHIS`: stored |
| `439` | `<message-id>` | `TAKETHIS`: not stored (already known, a [Message-ID no article may have](#message-ids), its `Path` already names this site, rejected for a `437` reason such as a [malformed header](#malformed-headers) or a [date](#dates) more than 24 hours ahead, or in transfer from another peer at that moment) |
| `400` | `Article transfer temporarily unavailable` | `TAKETHIS` that could not be filed because of a local error; the connection closes and the peer retries |

Before login, `MODE` and the reader commands transit does not offer (`ARTICLE`, `BODY`, `GROUP`, `HDR`, `LAST`, `LISTGROUP`, `NEWNEWS`, `NEXT`, `OVER`, `POST`) get `480`, so a client learns nothing before it logs in; after login they, `MODE READER` and other commands get `500`. Transit's `CAPABILITIES` does not list `HEAD` and `STAT`: every server has them.

Rejected articles are not remembered: the same article offered again is transferred again.

### Message-IDs

`CHECK`, `TAKETHIS` and `IHAVE` look at their argument in two steps:

- It must have the NNTP form of a Message-ID (RFC 3977 section 9.8): `<`, 1 to 248 printable ASCII characters other than space and `>`, then `>`. Anything else, such as `x.y` or a missing argument, gets `501`.
- It must be a Message-ID an article may have (RFC 5536 section 3.1.3), with an `@` between two valid parts. One that is not, such as `<x.y>`, is refused as not wanted: `438` to `CHECK`, `439` to `TAKETHIS` once the article is read, and `435` to `IHAVE`, also while admission is stopped, since a retry cannot succeed. These count as `refused` in the [metrics](metrics.md#decisions).

### Dates

An article whose `Injection-Date`, or `Date` without it, is more than 24 hours after its arrival is refused with `437` to `IHAVE` and `439` to `TAKETHIS` (RFC 5537 section 3.6); exactly 24 hours ahead is accepted. `CHECK` cannot see the date and answers `238`. The refusal counts as `rejected` in the [metrics](metrics.md#decisions) and is logged at `DEBUG` with the Message-ID.

### Path

An article whose `Path` already holds gonn's `path-identity` as a Path identity has passed through this site, and is refused with `437 Article rejected: Path already names this site` to `IHAVE` and `439` to `TAKETHIS` (RFC 5537 section 3.2). The comparison ignores case; the tail entry (`not-for-mail`) and the identities after a `.POSTED` diagnostic do not count. `CHECK` cannot see `Path` and answers `238`. The refusal counts as `refused` in the [metrics](metrics.md#decisions) and is logged at `DEBUG` with the Message-ID; the article is not stored or remembered.

An accepted article is stored with gonn's identity and a Path diagnostic added before the `Path` it arrived with (RFC 5537 section 3.2.1):

- `<path-identity>!!<original>` when the original's leftmost Path identity is one of the sending peer's Path identities (`--path-identity`, or the peer's name without them), compared without case;
- `<path-identity>!.MISMATCH.<peer's first identity>!<original>` otherwise.

Readers get that `Path`, and outbound peers get the stored article as it is, without its `Xref`. A reader post keeps the `Path` it gets at injection, `<path-identity>!.POSTED[.<host>]!...`.

### Malformed headers

`IHAVE` (`437`), `TAKETHIS` (`439`) and `POST` (`441`) refuse an article whose header block has:

- a NUL, a bare CR or a bare LF anywhere, or another control byte or DEL in a field;
- a field name with a byte that is not printable ASCII, or with a blank (space or tab) inside it or between it and the colon, such as `Path : x` or `Xref\t: x`. A blank before the colon is RFC 5322 obsolete syntax, which RFC 5536 does not allow in an article;
- a continuation line as its first line, or a line without a colon.

The reason reads `malformed article headers` or `malformed article header name`. Nothing is filed or relayed.

## Reader

| Code | Text | When |
|---|---|---|
| `200` | `Reader mode, posting permitted` | `MODE READER` for a reader who may post |
| `201` | `Reader mode, posting prohibited` | `MODE READER` before login, or for a reader without access |
| `215` | `List of newsgroups follows`, `Group creation times follow`, `Group descriptions follow`, `Fields follow`, `Overview format follows`, `Message of the day follows` | `LIST`, `LIST ACTIVE`, `LIST ACTIVE.TIMES`, `LIST COUNTS`, `LIST NEWSGROUPS`, `LIST HEADERS`, `LIST OVERVIEW.FMT`, `LIST MOTD`. `LIST HEADERS` with or without `MSGID` or `RANGE` lists `:` (any header), `:bytes` and `:lines`. |
| `231` | `List of new newsgroups follows` | `NEWGROUPS` |
| `211` | `<count> <low> <high> <group>` | `GROUP`, `LISTGROUP` |
| `411` | `No such newsgroup` | Group not carried or not visible to the account |
| `412` | `No newsgroup selected` | Numbered command, `NEXT`, `LAST`, or `HDR` or `XHDR` without a Message-ID, without a current group |
| `224` | `Overview information follows` | `OVER`, `XOVER` |
| `225` | `Headers follow` | `HDR`: one line per article, the number (`0` by Message-ID), a space and the field's contents: the first occurrence of the header, unfolded, each TAB a space, empty if the header is missing; or `:bytes` or `:lines` as `OVER` gives them. Any header works. |
| `221` | `Headers follow` | `XHDR`: as `HDR`, but a line by Message-ID starts with the Message-ID, and an article without the header has no line |
| `503` | `HDR not permitted on <field>`, `XHDR not permitted on <field>` | A metadata item other than `:bytes` and `:lines` |
| `503` | `No message of the day` | `LIST MOTD` when no message is set |
| `420` | `Current article number is invalid` | No current article: the group is empty, or `ARTICLE`, `HEAD`, `BODY`, `STAT`, `OVER`, `XOVER`, `HDR` or `XHDR` without an argument after the current article was withdrawn. `NEXT` and `LAST` still move from a withdrawn current article. `XHDR` (RFC 2980 §2.6) and `XOVER` (§2.8) with a number or range without articles answer `420 No articles in that range`; `HDR` and `OVER` answer `423`. |
| `223` | `<n> <message-id> Article found` | `NEXT` or `LAST` moved the current article to the next higher or lower article of the group, skipping numbers whose article is gone |
| `421` | `No next article in this group` | `NEXT` at the last article; the current article stays |
| `422` | `No previous article in this group` | `LAST` at the first article; the current article stays |
| `111` | `yyyymmddhhmmss` | `DATE`: the server's time in UTC, from the clock that stamps arrival times |
| `423` | `No articles in that range`, `No article with that number` | Nothing at that number or range, also for `OVER` and `HDR` when the second number is lower than the first |
| `220`, `221`, `222`, `223` | `... Article follows`, `Headers follow`, `Body follows`, `Article exists` | `ARTICLE`, `HEAD`, `BODY`, `STAT` |
| `430` | `No article with that Message-ID` | Unknown, unavailable, or not in a visible group |
| `403` | `Article temporarily unavailable`, `Group temporarily unavailable`, `Group list temporarily unavailable`, `Overview temporarily unavailable` | A local error while reading, also in `NEXT`, `LAST`, `NEWGROUPS` and `LIST ACTIVE.TIMES`; try again. The current article stays. |
| `340` | `Send article` | `POST` |
| `240` | `Article received <message-id>` | Post accepted; the ID is the one published |
| `441` | `Posting failed: <reason>` | Post refused, for example for a [malformed header](#malformed-headers); see [chapter 10](../handbook/10-readers.md#posting) and [chapter 17](../handbook/17-troubleshooting.md#posts-are-rejected) for reasons |
| `441` | `Posting temporarily unavailable` | A local error while filing, admission is stopped ([admission state](metrics.md#admission-state)), or the sync round the post waits for failed to sync a buffer or `metadata.sqlite`; try again. The post may still have been filed. |
| `501` | `Unknown LIST keyword`, `Invalid wildmat`, `Invalid group arguments`, `Invalid article range`, `Expected a field name`, `Expected MSGID or RANGE`, `LIST MOTD takes no argument`, `DATE takes no arguments`, `NEXT takes no arguments`, `LAST takes no arguments`, `Invalid date or time`, ... | Syntax errors |

`NEWGROUPS date time [GMT]` lists, in `LIST ACTIVE` format, the groups the account may see that were created at or after the date and time. The date has 8 digits (`yyyymmdd`) or 6 (`yymmdd`, in the current century if `yy` is not after the current year, else in the previous one), the time 6 (`hhmmss`, seconds up to 60). With `GMT` the time is UTC, without it the server's local time. Any other argument gets `501 Invalid date or time`. An empty list is a valid answer.

`LIST MOTD` gives the message of the day that the operator set with `gonn motd set` or in `motd.txt` ([site directory](site-directory.md#the-message-of-the-day)), one line per line, dot-stuffed. An empty message is a `215` with no lines; without a message the answer is `503`, and with any argument `501`.

`LIST ACTIVE.TIMES [wildmat]` gives, for each group the account may see, its name, its creation time in seconds since 1970, and its creator, separated by single spaces. The creator is `operator` for a group added by command, `group apply`, a checkgroups script or a reload; the address of the `Sender`, else the `From`, of an approved `newgroup`; and `gonn` for a group carried before creation times were recorded, or added to `groups.yaml` while the daemon was stopped. Both commands leave out a group without a creation time.

`LIST COUNTS [wildmat]` (RFC 6048 §2.2) gives, for each group the account may see, its name, its high and low water marks and its article count as `GROUP` reports them, and its `LIST ACTIVE` status (`y`, or `n` for a moderated group), separated by single spaces. An empty group has a low water mark one above its high water mark and a count of `0`.

Not supported on the reader service: `NEWNEWS`. It gets `500`, and `480` before login.

## Outbound

When gonn feeds a peer, it reads the peer's replies:

| Peer reply | gonn counts it as | Then |
|---|---|---|
| `200`, `201` greeting | | Continues |
| Other greeting | | Disconnects, retries in 2 seconds |
| `382` to `STARTTLS` | | Starts TLS |
| `235`, `239` | `accepted` | Removes from queue |
| `435`, `437`, `438`, `439` | `refused` | Removes from queue |
| `436`, `431` | `deferred` | Keeps in queue, retries |
| Anything else | | Disconnects, retries in 2 seconds |

## See also

- [Troubleshooting](../handbook/17-troubleshooting.md)
- [Metrics reference](metrics.md)
