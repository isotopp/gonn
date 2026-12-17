# What the web newsreader needs from gonn

Recorded 2026-12-16 with the [research](research.md), for later sessions to implement. Revision 2 of the same day follows the operator's decisions: a REST or RPC interface instead of NNRP, only this gonn's own server, one SQLite file per user. The [interface proposal](interface-proposal.md) has the details.

**Status:** gonn's side is done but for [what is open](#what-is-open). The epic [reader interface](../2026-12-16-reader-interface/user-stories.md) built it, and counts where the two differ. It is in `main` since 2026-12-17. The texts below are the demands as they were written; "Today" in them means before the epic.

The IDs are stable. Add new demands at the end, and mark dropped ones instead of deleting them.

| ID | Demand | State | Where |
|---|---|---|---|
| [G-01](#g-01--serve-the-app) | Serve the app | Done, with a placeholder page; the app is the next epic | `web/readers`, [T-02](../2026-12-16-reader-interface/reports/T-02.md) |
| [G-02](#dropped) | NNTP over a WebSocket | **Dropped** | |
| [G-03](#g-03--login-and-session) | Login and session | Done | [Sessions](../../docs/reference/reader-api.md#sessions), [T-06](../2026-12-16-reader-interface/reports/T-06.md) |
| [G-04](#dropped) | Other news servers | **Dropped** | |
| [G-05](#g-05--one-database-per-user) | One database per user | Done | `internal/userdb`, [T-05](../2026-12-16-reader-interface/reports/T-05.md), [T-08](../2026-12-16-reader-interface/reports/T-08.md) |
| [G-06](#dropped) | `Xref` in the overview | **Dropped** | |
| [G-07](#g-07--full-text-search) | Full-text search | **Not done: an epic of its own** | |
| [G-08](#g-08--limits-for-the-web-interface) | Limits for the web interface | Done | [Limits](../../docs/reference/reader-api.md#limits), [T-17](../2026-12-16-reader-interface/reports/T-17.md) |
| [G-09](#g-09--fast-overview-for-large-groups) | Fast overview for large groups | Measured and decided: no cache, no overview store. To be measured again on the new article store | [Numbers](../2026-12-16-reader-interface/menu-load.md), [T-13](../2026-12-16-reader-interface/reports/T-13.md) |
| [G-10](#g-10--one-reader-core-for-nnrp-and-web) | One reader core for NNRP and web | Done | `internal/reader`, [T-03](../2026-12-16-reader-interface/reports/T-03.md) |
| [G-11](#g-11--the-reading-interface) | The reading interface | Done, with rules and posting | [Reference](../../docs/reference/reader-api.md), `internal/readerapi` |
| [G-12](#g-12--decode-mime-and-character-sets) | Decode MIME and character sets | Done | `internal/articletext`, [T-04](../2026-12-16-reader-interface/reports/T-04.md) |
| [G-13](#g-13--one-directory-for-nnrp) | One directory for NNRP | Done | [Site directory](../../docs/reference/site-directory.md), [T-01](../2026-12-16-reader-interface/reports/T-01.md) |
| [G-14](#g-14--a-path-for-each-app) | A path for each app | Done | [Paths](../../docs/reference/management-api.md#endpoints), [T-02](../2026-12-16-reader-interface/reports/T-02.md) |

## What is open

- **G-05, G-08:** T-18 measured 50 readers in a hurry beside a feed: none was refused, and they cost the feed about a tenth ([numbers](../2026-12-16-reader-interface/load.md#on-the-article-store)). How many more a site serves was not measured.
- **G-07:** full-text search.
- **G-09:** Measured on the new article store: one reader is within the targets ([numbers](../2026-12-16-reader-interface/menu-load.md#on-the-article-store)). The disks of the production site are still to be measured.
- **G-11:** a test that the TypeScript types of the app fit the JSON. The examples are files that gonn's tests use (`internal/readerapi/testdata/`), for the app to use too.

The demands depended on each other like this:

```mermaid
flowchart LR
    G10["G-10 Reader core"] --> G11["G-11 Interface"]
    G12["G-12 MIME"] --> G11
    G13["G-13 Directory"] --> G05["G-05 User databases"]
    G05 --> G03["G-03 Login"]
    G14["G-14 Paths"] --> G01["G-01 Serve the app"]
    G01 --> G03
    G03 --> G11
    G11 --> G08["G-08 Limits"]
    G11 --> G09["G-09 Overview speed"]
    G11 --> G07["G-07 Search"]
    G12 --> G07
```

G-10, G-12, G-13 and G-14 do not depend on each other.

## G-01 · Serve the app

**Need.** gonn serves the built newsreader over HTTPS from its one executable.

**Today.** The management listener serves the peers' subscription app at `/`, from `web/dist`, with a strict content security policy (`internal/management/app.go`).

**Wanted.**

- Under `/readers/` on the shared listener (G-14), with a switch of its own, off by default.
- The same rules for assets, caching and headers as today.
- Two apps in `web/` that are built and embedded without mixing.

**Done when** an enabled site shows the app at `/readers/`, and a site that has it off answers `404` there and does not offer it at `/`.

## G-03 · Login and session

**Need.** The user types the password once, and stays logged in over reloads and restarts of gonn.

**Today.** An NNTP session logs in with `AUTHINFO`, and each login checks an Argon2id hash, which is slow on purpose.

**Wanted.**

- Login with a reader account over HTTPS. The session is a cookie with `HttpOnly`, `Secure` and `SameSite=Strict`; the user's database keeps a hash of its secret.
- The session ends on logout, after a time without use, and when the account is disabled, removed or gets a new password.
- Failed logins count in the existing guard, together with the other services.
- Changes that come from other sites are refused (`http.CrossOriginProtection`).
- **The browser's address must be right.** The login guard and the `Injection-Info` of posts use it. Behind a reverse proxy it comes from a header, which gonn may believe only from proxies the operator named.

**Done when** a reload and a restart need no password, `gonn reader disable` ends the session with the next request, and a post shows the browser's address.

## G-05 · One database per user

**Need.** A user finds the same subscriptions, read articles, selections and rules on every device, and users do not wait for each other's locks.

**Today.** gonn keeps nothing for a reader account except its login, its group patterns, its limits and its post ownership.

**Wanted.** One SQLite file per account, named by `account-id`, with the tables of the [proposal](interface-proposal.md#the-tables).

- Opened by the daemon with the first request, closed after some idle time, with a limit on open files.
- Not part of gonn's sync round, so filing never waits for it.
- Marking an article twice does no harm, and a mark can be taken back (`unread`). gonn keeps no record for undo; the [app does it](interface-proposal.md#undo).
- Removed with the account. A new account of the same name starts empty.
- A place in the backup chapter, and in the handbook's text on privacy: the operator can see what people read.

**Done when** a mark set on one device shows on another; two users writing at once do not wait for each other; and `make load` shows no loss against the baseline while users mark articles.

## G-07 · Full-text search

Decided on 2026-12-16: not in this epic. Recorded here for the one that takes it up.

**Need.** Find articles by words in their text, over all groups the user may see.

**Today.** gonn has none. The metadata has shortened copies of some headers, without an index.

**Wanted.**

- A query with words, author, group pattern and time.
- Only articles in groups the account may see. A hidden group must not show in the number of hits either.
- The index follows the articles: what wraps, expires or is cancelled disappears from the results.
- **Filing does not wait for the index.** It is built afterwards, in a file of its own shared by all users, and can lag, be switched off, or be rebuilt.
- It indexes the decoded text of G-12.

**Starting point.** The vendored SQLite has FTS5, its full-text index (tried: creating a table and a search work), so it may need no new dependency. Its size on disk and its speed at gonn's article rate are not measured, and must be before a decision.

**Done when** a search over a full buffer answers in a time the operator accepts, and `make load` and `make relay-load` show no loss against the baseline.

## G-08 · Limits for the web interface

**Need.** One user or one broken client must not slow the site down.

**Today.** NNRP has limits on sessions (128) and logins. They do not cover HTTP requests.

**Wanted.** Limits on requests running at once for each user and for the site, on the size of requests, and on open user databases. Post limits count posts from the web and from NNRP together. Counters for the metrics.

**Done when** the handbook says how many users a site with the default settings serves, from a measurement.

## G-09 · Fast overview for large groups

**Need.** The menu of a group appears at once, also with thousands of new articles.

**Today.** Every overview reads every article from its buffer. [Measured](research.md#speed-of-the-overview) with a warm cache: 35 ms for 1,000 articles and 0.7 seconds for 20,000. Building threads, decoding and applying rules come on top and are not measured.

**Wanted.** In this order, each only if the one before is not enough:

1. A measurement of the menu call, with a cold cache on the disks of the production site.
2. Decoded overview rows of recently used groups in memory, shared by all users.
3. An overview store, written with the article. This touches the ingest path and needs the load check.

**Done when** the measurement is recorded and the operator has decided.

## G-10 · One reader core for NNRP and web

**Need.** The web interface applies the same rules as NNRP: who sees which group, how an article is read, what may be posted.

**Today.** Accounts, access, the view of the groups, reading and posting are mostly private to `internal/nntp` (`readerView`, `readerAccess`, `commitReaderPost`).

**Wanted.** A package below `internal/nntp` that both interfaces use, without a change in NNRP's behaviour. The layering test gets the new package.

**Done when** the existing NNTP tests pass unchanged, and no access rule exists twice.

## G-11 · The reading interface

**Need.** Groups, menu, article, marks, rules and posting over HTTPS with JSON, as in [the calls](interface-proposal.md#the-calls).

**Wanted.**

- gonn builds threads, works out what is unread, and applies the rules.
- `GET` never changes anything.
- A crosspost read in one group is read in the others.
- A reference page like [`management-api.md`](../../docs/reference/management-api.md), and tests that keep the Go and TypeScript types of the JSON the same.

**Done when** a whole visit works with `curl`: log in, open a menu, read, mark read and unread again, post; and a hidden group shows in no answer.

## G-12 · Decode MIME and character sets

**Need.** The app gets readable text in UTF-8. The [list of what to decode](research.md#mime) is in the research.

**Today.** `internal/article/entity.go` finds one part of a given type and undoes its transfer encoding, for control messages.

**Wanted.** A package that turns a raw article into decoded headers and a list of parts, never fails on broken articles, and has limits on depth and number of parts. NNRP goes on sending articles unchanged.

**Approved.** `golang.org/x/text` as a dependency, for character sets other than UTF-8, ASCII and ISO 8859-1.

**Done when** a collection of real and broken articles gives the expected text, and a fuzz test finds no crash.

## G-13 · One directory for NNRP

**Need.** The files of the reader service lie together, with a place for the user databases.

**Today.** `readers.yaml`, `motd.txt` and `moderators` are in the site directory.

**Wanted.** The directory `nnrp/` as in the [proposal](interface-proposal.md#the-directory), with a `paths.nnrp` setting like the other paths. No migration, as there is no installed base.

**Done when** `gonn init` and all commands use the new places, and the handbook and reference name them.

## G-14 · A path for each app

**Need.** The newsreader and the peers' app share one listener.

**Today.** The peers' app is at `/` and `/assets/`, its API at `/api/v1/peers/{peer}/subscription`.

**Wanted.** The [paths](interface-proposal.md#paths) of the proposal: `/peers/` and `/readers/`, each with its assets and its JSON interface, and a page at `/` that offers what is switched on. `/metrics` stays. No redirects. Two apps in `web/` whose builds know their prefix. Consider `web.*` as the new name of the `management.*` settings for the listener.

**Touches.** `internal/management`, `web/`, the daemon tests for subscriptions and logins, `management-api.md`, `site-yaml.md`, handbook chapter 9, and the handout `feed-subscription.md`.

**Done when** the peers' app works at its new place in a browser, the old paths answer `404`, and no document names them.

## Dropped

Dropped on 2026-12-16 by the operator's decisions.

- **G-02, NNTP over a WebSocket.** The app uses an interface of its own (G-11).
- **G-04, other news servers.** The app works only with its own gonn.
- **G-06, `Xref` in the overview.** It was for the app, which no longer reads overview lines. gonn knows the numbers of a crosspost itself. It could still help other newsreaders.

## Not needed

- **Import and export of `.newsrc`.** Decided by the operator on 2026-12-16.
- **`XPAT`.** The app filters the open menu itself.
- **Push of new articles.** Asking for the group list now and then is enough.
- **Changes to the rules for posting, cancels and moderation.** They are the same as for NNRP.
