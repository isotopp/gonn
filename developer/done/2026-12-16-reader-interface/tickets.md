# Tickets: reader interface

Approved by the operator on 2026-12-16. Derived from the approved [user stories](user-stories.md). The calls, their answers and the tables are in the [interface proposal](../2026-12-16-web-newsreader/interface-proposal.md), called "the proposal" here.

**Integration branch:** `epic/reader-interface`, started at `211121b` (2026-12-16).

| Ticket | Status | Merge |
|---|---|---|
| T-01 | merged, verified ([report](reports/T-01.md)) | `ae5886a` |
| T-02 | merged, verified ([report](reports/T-02.md)) | `8a37afa` |
| T-09 | merged, verified ([report](reports/T-09.md)) | `c8caf21` |
| T-05 | merged, verified ([report](reports/T-05.md)) | `c97f57d` |
| T-08 | merged, verified ([report](reports/T-08.md)) | `567c41d` |
| T-04 | merged, verified ([report](reports/T-04.md)) | `7175ba8` |
| T-03 | merged, verified; INN comparison still to run ([report](reports/T-03.md)) | `9c2bab5` |
| T-06 | merged, verified ([report](reports/T-06.md)) | `4a9ed91` |
| T-07 | merged, verified ([report](reports/T-07.md)) | `2421c30` |
| T-11 | merged, verified ([report](reports/T-11.md)) | `bf2c7ab` |
| T-12 | merged, verified ([report](reports/T-12.md)) | `9b4e7a0` |
| T-10 | merged, verified ([report](reports/T-10.md)) | `345ddb6` |
| T-13 | merged; to be measured again on the new article store ([report](reports/T-13.md), [numbers](menu-load.md)) | `6b4ee08` |
| T-14 | merged, verified ([report](reports/T-14.md), [review](review-first-merge.md)); the merge into `main` waits for the article store | `4b7bfe3` |
| T-17 | merged, verified ([report](reports/T-17.md)) | `54fb709` |
| T-15 | merged, verified ([report](reports/T-15.md)) | `9e21fcf` |
| T-16 | merged, verified ([report](reports/T-16.md)) | `a22516d` |
| T-19 | merged, verified ([report](reports/T-19.md), [demo](demo.md)) | `d89d67f` |
| T-18 | merged, verified ([report](reports/T-18.md), [numbers](load.md)) | `5e44417` |

The epic `article-store` runs at the same time and changes how `internal/nntp` and the daemon reach article metadata. T-03 moves the same code. This branch contains that epic up to its T-06 (`ad8e770`), the interface in front of the metadata, and merges into `main` only after that epic. Decisions made while the operator is away are in [`decisions.md`](decisions.md). Worktrees and branches are kept.

```mermaid
flowchart TB
    T01["T-01 Directory nnrp/"] --> T03["T-03 Reader core"]
    T02["T-02 Paths and settings"] --> T06
    T04["T-04 Decode articles"]
    T05["T-05 User databases"]
    T01 --> T05
    T03 --> T06["T-06 Login and sessions"]
    T05 --> T06
    T06 --> T07["T-07 Groups and subscriptions"]
    T05 --> T08["T-08 Marks in the database"]
    T09["T-09 Build threads"]
    T04 --> T10
    T07 --> T10["T-10 The menu"]
    T08 --> T10
    T09 --> T10
    T04 --> T11["T-11 Read an article"]
    T06 --> T11
    T07 --> T12["T-12 Marks over HTTPS"]
    T08 --> T12
    T10 --> T13["T-13 Speed of the menu"]
    T11 --> T14
    T12 --> T14
    T13 --> T14["T-14 A visit with curl; first merge"]
    T14 --> T15["T-15 Rules"]
    T14 --> T16["T-16 Post and cancel"]
    T14 --> T17["T-17 Limits and metrics"]
    T15 --> T18["T-18 Load"]
    T16 --> T18
    T17 --> T18
    T18 --> T19["T-19 Documentation"]
```

## Definition of done

For every ticket, on top of the one in the stories:

- Built test first, through the public way in that its evidence names. `make check` passes on the ticket's branch and again after the merge.
- New packages are in the layering test. A new setting, call, command or metric is in its reference page.
- A short report `reports/T-nn.md`: what was built, what differs from the ticket, the added test time.
- *Race* after the prerequisites: `make test-race` too. *Load*: `make load` against the baseline before the merge.

**New packages**, by layer ([ADR 0001 of the package split](../../done/2026-12-11-package-split/adr/0001-package-layering.md)):

| Package | Layer | Holds |
|---|---|---|
| `internal/reader` | New, below `nntp` | Accounts, access, finding articles, posting |
| `internal/readerapi` | New, beside `nntp`; they do not import each other | The calls below `/readers/api/v1/` |
| `internal/articletext` | Leaf | Decoding |
| `internal/weblogin` | Leaf | What the web logins share: hash slots, waits, lockouts, the client's address (added by T-06) |
| `internal/threads` | Leaf | Threads from headers |
| `internal/userdb` | Leaf | The users' databases |

`internal/management` keeps the listener and the peers' interface, and mounts `readerapi`.

## T-01 · Directory `nnrp/`

US-01. Prerequisites: none.

- `readers.yaml`, `motd.txt` and `moderators` are in `nnrp/`, mode `0700`, created by `gonn init`. `paths.nnrp` moves it and needs a restart, as the other paths do.
- Commands, `reload` and mode checks use the new place. Nothing reads the old one.
- Site directory reference, handbook and handouts name the new places.

**Evidence.** The existing tests for accounts, message and moderators on the new paths. A daemon test with `paths.nnrp` elsewhere. A search finds no old path outside `developer/done/`.

## T-02 · Paths and settings

US-02. Prerequisites: none. Shares `internal/site` with T-01: merge one, then update the other.

- `web.enabled`, `web.address`, `web.login-wait`, `web.peers` and `web.readers` replace `management.*`, with the environment variables that go with them. All apply on `reload`.
- The peers' app and its interface are at `/peers/`. `/readers/` has a placeholder page. `/` offers what is switched on. An app that is off, and every old path, answers `404`.
- `/peers` and `/readers` without the slash lead to the form with it.
- `web/` holds both apps with a build for each. Headers and caching are as today, for both.

**Evidence.** Package tests for every combination of the switches, the headers and the old paths. The daemon tests for subscriptions on the new path. The peers' app saves a subscription in a browser. A search finds no old setting or path.

## T-03 · Reader core

US-03. Prerequisites: T-01. One refactoring, since the parts use each other's types. *Race.*

- `internal/reader` takes from `internal/nntp`: accounts and their commands, message of the day, settings and access, the login check, the visible groups, finding an article by group and number or by Message-ID, and posting with its limits and the mail to moderators.
- Its interface knows nothing of sessions or reply codes. A refusal is a typed error with the text for the poster; `nntp` makes `441` from it.
- The post policy lock, the early release of it before a mail is sent, and the wait for the sync round move unchanged.
- NNRP behaves as before. No test changes what it expects, only where it finds a name.

**Evidence.** All existing tests, and the conformance harness with the same result as before. Package tests of `internal/reader` for access and for a post, without a connection.

## T-04 · Decode articles

US-04. Prerequisites: none. *Vendors `golang.org/x/text`.*

- `articletext.Decode(raw, charset)` gives headers and parts as the proposal shows, and never an error. A second function gives the bytes of one part by its number.
- Transfer encodings, character sets, encoded words, RFC 2231 names, flowed text, quotation levels, signature, HTML to text: as in the [research](../2026-12-16-web-newsreader/research.md#mime).
- Limits: depth 10, 100 parts, 1 MiB of text. What was cut off is said in the result. An encoded body is never unpacked beyond the limit.
- Control characters other than tab and line end are removed. Characters that change the writing direction stay, and the result says so, since the app must keep them inside their line.

**Evidence.** The collection in `testdata/`, each article with its expected result as JSON. `go test -fuzz` for ten minutes, with the seeds kept. The collection is also used by the app.

## T-05 · User databases

US-05. Prerequisites: T-01.

- `userdb.Open(dir)` gives a set of databases; a caller borrows one by account ID and gives it back. The set opens, shares, closes after ten idle minutes, and keeps at most 64 open. When all are in use, a further caller waits, until its request ends.
- The schema of the proposal, with a version number in the file. An unknown version is refused like a damaged file.
- Settings: read and change, at most 64 KiB.
- `remove` deletes the file and its WAL, also while it is in use. Files without an account are deleted at the start of the daemon.
- The handbook's backup command copies `nnrp/` whole since T-01. It must leave out the live databases and name a safe way to copy them, as it does for `outbound.sqlite`.
- A database error concerns one user: logged with the account ID, at most once a minute.

**Evidence.** Package tests with a test clock: sharing, the limit, idle closing, removal in use, a damaged and a too new file. One holds a user's lock while another user writes.

## T-06 · Login and sessions

US-06. Prerequisites: T-02, T-03, T-05. *Race.*

- `POST`, `GET` and `DELETE /readers/api/v1/session` as the proposal says. The frame for all later calls: session, JSON, sizes, errors in one form, and the refusal of requests from other sites.
- Session secrets have 256 random bits; the database holds the SHA-256. The time of last use is written at most once an hour.
- A session holds the account ID and a mark of the password it was made with. So a changed password ends it without a list of sessions.
- Login uses the existing guard and the slots for password checks. `web.trusted-proxies` takes addresses and networks; the address counts from the right of `X-Forwarded-For`, up to the first that is not trusted.
- The cookie carries the account ID beside the secret, so gonn opens only that user's database. An unknown ID opens and creates nothing. After the database is borrowed at login, the account is checked again, since it may have been removed in between.

**Evidence.** Package tests through HTTPS: login, each way a session ends, other sites, forged and repeated proxy headers, invented cookies. Daemon test: a session survives a restart; failed logins over NNTP and the web lock together.

## T-07 · Groups and subscriptions

US-07. Prerequisites: T-06.

- `GET /groups` with and without `all=1`, and `PUT /subscriptions` as the proposal says, and `GET` and `PUT /settings`.
- The unread count comes from ranges and the group's numbers, without reading articles.
- `PUT /subscriptions` sends the whole list and the version it is based on. If another device changed it since, the answer is `409` with the present list. Subscribed groups that the account may not see now are left out of answers and kept when the list is replaced.

**Evidence.** Package tests for order, counts, changed patterns, a deleted group, and two devices.

## T-08 · Marks in the database

US-10. Prerequisites: T-05.

- In `userdb`: one transaction takes a list of changes (read, unread, selected, later) for a group and its crossposts. Ranges are joined and cut as the story says.
- Marks of articles below the group's low number are removed with the next change in that group.

**Evidence.** A property test compares 10,000 random changes with a plain set. Package tests for the rules between read, selected and later, and for a broken transaction that leaves nothing.

## T-09 · Build threads

US-08. Prerequisites: none.

- `threads.Build(articles)` takes number, Message-ID, references, decoded subject and date, and gives threads in the order of the story. It knows nothing of users or storage.
- The steps of RFC 5256 `REFERENCES`. Loops and repeated IDs do no harm. The base of a subject is that of RFC 5256, plus "Aw:" and "Re[2]:".

**Evidence.** Package tests for lost parents, loops, changed and equal subjects. The order does not depend on the order of the input. 5,000 articles in less than 50 ms.

## T-10 · The menu

US-08. Prerequisites: T-04, T-07, T-08, T-09.

- `GET /groups/{group}/menu` as the proposal says, with its options for the limit, the time, and read articles.
- `through` is fixed before the first article is read. Cancelled and expired articles are left out.
- An article without a usable `Date` counts with its time of arrival.
- A thread whose beginning is read or gone says so, with the number of its older articles.

**Evidence.** Package tests through HTTPS on a test spool: articles that arrive during the call, crossposts, encoded subjects, 5,001 articles, a hidden group (`404`).

## T-11 · Read an article

US-09. Prerequisites: T-04, T-06.

- The calls for an article by group and number or by Message-ID, for a part, and for the raw article, as the proposal says.
- A part goes out with `Content-Disposition: attachment`, `nosniff` and a policy that allows nothing. `?inline=1` works for PNG, JPEG, GIF and WebP whose first bytes fit the type.
- The text of one character set can be asked for. Answers are kept by the browser only, for that user (`private`).

**Evidence.** Package tests for an article in a visible and a hidden group, in hidden ones only, gone between two calls, HTML and SVG as an attachment, and a hostile file name.

## T-12 · Marks over HTTPS

US-10. Prerequisites: T-07, T-08.

- `POST /marks` and `GET /later` as the proposal says. The answer has the new unread counts of the groups it changed.
- Read marks go to the crossposts the account may see. Looking them up for a large range does not hold the user's database. If the crossposts need more ranges than one call of `userdb` takes, they are split over several, the group itself first. `GET /later` leaves out articles that are gone and groups that are hidden.

**Evidence.** Package tests: the same call twice, a range beyond the newest article, a crosspost with a hidden group, 5,000 articles in one call, undo with `unread`.

## T-13 · Speed of the menu

US-14. Prerequisites: T-10.

- An opt-in measurement, `make menu-load`: menus of 1,000 and 5,000 articles in a group of 100,000, with a warm and a cold file cache, for 1 and 20 users.
- If the times of the story are missed, decoded rows are kept in memory: shared, at most 64 MiB, newest use first; a cancelled article leaves at once.
- The operator gets the numbers with a proposal for or against an overview store.

**Evidence.** `menu-load.md` with the numbers, before and after. With a cache: a package test that a cancelled article is gone from the next menu.

## T-14 · A visit with `curl`

US-07 to US-10. Prerequisites: T-11, T-12, T-13. *Load, race.*

- `docs/reference/reader-api.md`: every call so far, its errors, an example. The examples are files that gonn's tests compare with real answers, and that the app will use as test data.
- One daemon test makes a whole visit: log in, subscribe, menu, select, read, mark, and the same state on a second device.
- **First merge into `main`**, after a review of T-01 to T-14. `web.readers` is off by default.

**Evidence.** The test, the review's findings with what became of them, and `make load` and `make relay-load` against the baseline.

## T-15 · Rules

US-11. Prerequisites: T-14.

- The calls for rules, and their effect in the menu, as the proposal says. A rule for a thread holds the Message-ID of its root; one for an author compares the address, one for a subject its base. A rule for a thread compares `Root` and `Joined` of `internal/threads` and also the Message-ID of the thread's first article, since a forged reference list can put an invented root above it.
- Selected articles and replies to the user's own posts are found when the menu is made; nothing happens when articles arrive.
- At most 1,000 rules for a user. Expired ones are deleted after 30 days.

**Evidence.** Package tests for each kind, both effects at once, a pattern of groups, expiry, replies to own posts, and finishing a group with hidden threads. The menu's measurement with 1,000 rules.

## T-16 · Post and cancel

US-12. Prerequisites: T-14. *Race.*

- `POST /articles` and `POST /articles/cancel` as the proposal says, through `internal/reader`. A cancel is an ordinary control article with the post's `Cancel-Key`.
- The app sends a random key with each post. gonn makes the Message-ID from it and the account, so a repeated post is the same article, and the answer is the first one's.
- Text goes out as `text/plain; charset=utf-8; format=flowed`, as 8-bit or quoted-printable when lines are too long. `From` and `Subject` have encoded words.
- The end of the HTTP request does not end a post: otherwise a moderator may get the mail without gonn knowing.
- `References` is cut as RFC 5537 section 3.4.4 allows.

**Evidence.** Package tests that read back with T-04's decoder; each refusal of NNRP with its reason; the repeated post; a name with a line break. Daemon test: a web post reaches an NNRP reader and a peer, and is cancelled.

## T-17 · Limits and metrics

US-13. Prerequisites: T-14.

- At once: 8 requests for a user and 64 for the site, then `429` and `503`. A body has at most 1 MiB, a post the site's article size.
- Metrics and `gonn stats` as in the story. `docs/reference/metrics.md` has them.
- Slow clients are cut off by the server's times; no answer is written while a database is borrowed.

**Evidence.** Package tests for each limit, and a client that stops reading while another request of the same user goes through.

## T-18 · Load

US-13, US-14. Prerequisites: T-15, T-16, T-17. *Load, race.*

- `make load` and `make relay-load` with 50 simulated web readers beside them, against the baseline without.
- A loss outside the usual spread is repaired here or brought to the operator.

**Evidence.** `load.md` with the numbers.

## T-19 · Documentation

US-15. Prerequisites: T-18. Documentation, no tests.

- Handbook chapters for configuration, readers, monitoring, backup, security and troubleshooting, with an example for a reverse proxy, which must pass `%2F` in a path on unchanged. The readers' handout says what the operator can see.
- The rest of `reader-api.md`. The demands in `gonn-demands.md` are marked as done.

**Evidence.** The demo follows the handbook on a fresh site.

## At the same time

| Wave | Tickets | Watch |
|---|---|---|
| 1 | T-01, T-02, T-04, T-09 | T-01 and T-02 both change `internal/site` and the handbook |
| 2 | T-03, T-05 | Both follow T-01 |
| 3 | T-06, T-08 | |
| 4 | T-07, T-11 | |
| 5 | T-10, T-12 | Both register calls in `readerapi` |
| 6 | T-13, then T-14 | Alone |
| 7 | T-15, T-16, T-17 | T-16 and T-17 both touch `readerapi`'s frame |
| 8 | T-18, then T-19 | Alone |

## Questions answered

The proposals below were approved with the tickets.

1. **Limits chosen here** (64 open databases, 8 and 64 requests, 1,000 rules, 1 MiB of text). *Decided: accept them as constants, not settings,* until a site needs another value.
2. **A cookie with the account ID in it:** *decided: yes.* Otherwise gonn would need one more database to find the user of a session. The ID is random and tells nothing.

## Notes

- **T-03 is the riskiest ticket** and the one without anything to show. The unchanged tests are its safety.
- **Changed from the stories:** nothing. Added in detail: `409` when two devices change the list of groups (T-07), and the key that makes a repeated post one article (T-16).
- **T-04 and T-09 are free-standing** and could go to other sessions at once.
