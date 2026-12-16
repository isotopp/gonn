# What the web newsreader needs from gonn

Recorded 2026-12-16 with the [research](research.md), for later sessions to implement. **Status: proposed.** None of it is approved or started. Some demands depend on the [open questions](research.md#open-questions); each says which. Once approved, they become user stories and tickets under the usual workflow.

The IDs are stable. Add new demands at the end, and mark dropped ones instead of deleting them.

| ID | Demand | Needed for | Waits for question |
|---|---|---|---|
| [G-01](#g-01--serve-the-app) | Serve the app | Step 1 | 8 |
| [G-02](#g-02--nntp-over-a-websocket) | NNTP over a WebSocket | Step 1 | 1 |
| [G-03](#g-03--stay-logged-in) | Stay logged in | Step 2 | – |
| [G-04](#g-04--other-news-servers) | Other news servers | Step 5 | 3 |
| [G-05](#g-05--store-for-read-marks-and-settings) | Store for read marks and settings | Step 2 | 2 |
| [G-06](#g-06--xref-in-the-overview) | `Xref` in the overview | Step 2 | – |
| [G-07](#g-07--full-text-search) | Full-text search | Step 4 | 6 |
| [G-08](#g-08--limits-for-many-browser-sessions) | Limits for many browser sessions | Step 2 | – |
| [G-09](#g-09--fast-overview-for-large-groups) | Fast overview for large groups | Measure in step 1 | – |

G-06 stands alone and helps every newsreader. It can be done at any time.

```mermaid
flowchart LR
    G01["G-01 Serve the app"] --> G02["G-02 WebSocket"]
    G02 --> G03["G-03 Stay logged in"]
    G03 --> G05["G-05 Marks and settings"]
    G02 --> G04["G-04 Other servers"]
    G03 --> G07["G-07 Search"]
    G02 --> G08["G-08 Limits"]
    G06["G-06 Xref"]
    G09["G-09 Overview speed"]
```

## G-01 · Serve the app

**Need.** gonn serves the built newsreader over HTTPS from its one executable.

**Today.** The management listener serves the peers' subscription app at `/`, from `web/dist`, with a strict content security policy (`internal/management/app.go`).

**Wanted.**

- A listener that can be switched on by itself, off by default. A site that offers the newsreader need not open its management interface to the same people.
- The same rules for assets, caching and headers as today. The policy must allow the app's own WebSocket.
- Two apps in `web/` that are built and embedded without mixing.

**Done when** an enabled site shows the app at its address, and a disabled one opens no port.

## G-02 · NNTP over a WebSocket

**Need.** The app holds NNTP sessions with the reader service. A browser has no other way to a lasting two-way connection.

**Today.** `nntp.Service` serves a `net.Conn` and takes the encryption either from implicit TLS or from `STARTTLS`.

**Wanted.**

- An endpoint on the listener of G-01 that upgrades to a WebSocket and gives the byte stream to the reader service in the same process. Binary messages; their borders mean nothing.
- A third way to start a session: already encrypted by HTTPS. The session then offers neither `STARTTLS` nor a second handshake.
- **The browser's address must reach the session.** The login guard, the limit per address and the `Injection-Info` of posts use it. Behind a reverse proxy it comes from a header, which gonn may believe only from proxies the operator named.
- Check `Origin` on the upgrade, since browsers do not restrict WebSockets to the same site.
- The read and write timeouts of the HTTP server (15 seconds on the management listener today) must not end a WebSocket.
- A documented name for the subprotocol. None is registered for NNTP.
- Access rules, limits and replies are those of the reader service, with no second set.

**To decide.** gonn has no WebSocket code, and neither has Go's standard library. Either a small vendored library, pure Go, or our own server side of RFC 6455. A dependency needs the operator's approval.

**Done when** a test client logs in, reads an overview and an article, and posts, all through the WebSocket; a wrong `Origin` is refused; and the post shows the client's address.

## G-03 · Stay logged in

**Need.** The app opens connections again and again: after the three idle minutes, after the laptop slept, on a page reload, and several at once to load ahead. The user types the password once.

**Today.** Each NNTP session needs `AUTHINFO USER/PASS`, and each checks an Argon2id hash, which is slow on purpose and limited to four at a time. The app would have to keep the password.

**Wanted.**

- A login over HTTPS that gives a session in a cookie the page's scripts cannot read (`HttpOnly`, `Secure`, `SameSite`).
- A WebSocket with a valid session starts logged in.
- The session ends on logout, after a time, and when the account is disabled, removed or gets a new password, as open NNTP sessions do today.
- Failed logins count in the existing guard, together with the other services.
- G-05 and G-07 use the same session, with protection against requests forged by other sites.

**Done when** a reload and a lost connection need no password, and `gonn reader disable` ends the session.

## G-04 · Other news servers

**Need.** The app reads from a news server that is not this gonn, which speaks only NNTP over TCP.

**Wanted.**

- The operator lists the servers: name, host, port, TLS. The app offers only these.
- gonn opens the connection, checks the certificate, and passes the bytes on. It does not interpret NNTP.
- Only for users with a session (G-03). Without both limits gonn is an open proxy into other networks, also into the operator's own.
- The user's login for the other server passes through gonn. gonn does not log or store it.
- Limits on connections for each user and server, and counters.

**To decide.** Whether users may enter servers of their own. The recommendation is no.

**Done when** the app reads a group on a second, independent news server, and an address outside the list is refused.

## G-05 · Store for read marks and settings

**Need.** A user finds the same marks, rules and subscriptions on every device.

**Today.** gonn keeps nothing for a reader account except its login, its group patterns and its post ownership.

**Wanted.**

- For each account and news server: read ranges for each group, *later* and *selected* marks, rules, the order of the groups, preferences. The server treats rules and preferences as opaque data with a size limit.
- Reading and changing over HTTPS, with changes in groups. Two devices that change different groups do not disturb each other; on the same group ranges are merged, and an undo can take a range back.
- The ranges in a form from which the app can write and read `.newsrc`.
- Marks follow the account: removed with it, and not taken over by a new account of the same name.
- **No load on the ingest path.** SQLite is gonn's bottleneck there, so the marks belong in a file of their own, not in `metadata.sqlite`.
- A place in the backup chapter and in the handbook's text on privacy: the marks show what somebody reads.

**Size.** A marked range takes a few bytes, so 100 groups for one user should take kilobytes. Not measured.

**Done when** a mark set on one device shows on another, two devices at once lose no mark, and an undo on one is not brought back by the other.

## G-06 · `Xref` in the overview

**Need.** An article read in one group is read in the others it was posted to. The app needs its group names and numbers while it builds the menu.

**Today.** `OVER` gives the seven standard fields. `HDR Xref` gives the missing one, with a second command over the same range, and gonn reads each article again for it.

**Wanted.** `OVER` and `XOVER` end each line with the full `Xref` field, and `LIST OVERVIEW.FMT` names it as `Xref:full` (RFC 3977 section 8.4 allows extra fields). It lists only the groups the account may see, as `ARTICLE` and `HDR` do.

**Take care.** A hidden group must not show. Compare the line with INN's in the protocol fixture. Update `nntp-responses.md`.

**Done when** the overview of a crosspost names both groups, and only one for an account that may not see the other.

## G-07 · Full-text search

**Need.** Find articles by words in their text, over all groups the user may see.

**Today.** NNTP has no standard command for it, and gonn has none. The metadata has shortened copies of some headers, without an index.

**Wanted.**

- A query with words, author, group pattern and time, over HTTPS with the session of G-03. The answer has Message-IDs, groups, numbers, and the overview fields.
- Only articles in groups the account may see. A hidden group must not show in the number of hits either.
- The index follows the articles: what wraps, expires or is cancelled disappears from the results.
- **Filing does not wait for the index.** It is built afterwards, in its own file, and can lag, be switched off, or be rebuilt.
- Decoded text: MIME, character sets, encoded headers.

**Starting point.** The vendored SQLite has FTS5, its full-text index (tried: creating a table and a search work), so it may need no new dependency. Its size on disk and its speed at gonn's article rate are not measured, and must be before a decision.

**Done when** a search over a full buffer answers in a time the operator accepts, and `make load` and `make relay-load` show no loss against the baseline.

## G-08 · Limits for many browser sessions

**Need.** Each open tab holds one or two sessions for a long time, mostly idle.

**Today.** 128 reader sessions at once for all users, idle ones closed after three minutes. 8 sessions from one address may wait for login, which a school or company behind one address can reach.

**Wanted.** A view on the numbers once G-02 exists: how much an idle session costs, whether browser sessions count apart from newsreaders, a limit for each account, and counters that tell the two apart.

The app does its part: it closes idle connections, opens them again without a word (G-03), and keeps to two per tab.

**Done when** the handbook says how many users a site with the default settings serves, from a measurement.

## G-09 · Fast overview for large groups

**Need.** The menu of a group appears at once, also with thousands of new articles.

**Today.** `OVER` reads every article from its buffer. [Measured](research.md#speed-of-the-overview) with a warm cache: 35 ms for 1,000 articles and 0.7 seconds and 4.3 MB for 20,000. That is good enough to start with.

**Wanted.** First a measurement with a cold cache, on the disks of the production site. Only if it is too slow: an overview store, written with the article. This would touch the ingest path and needs the load check. Compression on the WebSocket is the cheaper step for slow lines.

**Done when** the measurement is recorded and the operator has decided.

## Not needed

- **Threads on the server.** The overview has what the app needs.
- **MIME decoding.** gonn passes articles on unchanged, and the app [decodes them](research.md#mime). Only the index of G-07 has to decode on the server; `internal/article/entity.go` has a start.
- **`XPAT`.** The app filters the overview itself.
- **Push of new articles.** Asking with `LIST COUNTS` or `GROUP` now and then is enough.
- **Changes to posting, cancels and moderation.** `POST` does all of it.
