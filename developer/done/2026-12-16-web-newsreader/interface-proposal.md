# Web newsreader: interface and storage

Proposal of 2026-12-16, after the operator's answers to the [research](research.md).

**Decided by the operator (2026-12-16):**

- The app talks to gonn over a REST or RPC interface, not NNRP.
- It works only with its own gonn, not with other news servers.
- gonn stores each user's data (subscriptions, selections and so on) in SQLite, in **one database file per user**, so that users do not wait for each other's locks. The files are in a directory with the other NNRP files.
- There is no installed base, so formats and places may change without migration.

**Approved by the operator on the same day,** from the first version of this proposal: the interface and storage below; threads, rules and MIME on the server; `golang.org/x/text` as a dependency; and the directory `nnrp/`. There is **no import or export of `.newsrc`**. Undo is wanted only if it is cheap, so it is now done [by the app alone](#undo).

## Who does what

With NNRP in the browser, the app would have had to thread, decode and count. With an interface of our own, the server can do it, and should:

| Work | Where | Why |
|---|---|---|
| Unread articles, threads, rules | gonn | It has the articles and the user's data side by side. Every device sees the same. |
| MIME and character sets | gonn | Full-text search needs it there anyway, and it should exist once. The app gets only UTF-8. |
| Access to groups, posting | gonn | The same checks as for NNRP |
| Menu pages, labels, keys, loading ahead, undo button | App | Depends on the window and the user's hands |
| Filter in the open group | App | It has the menu already, so the answer is instant |

The app becomes small: it shows a menu, collects decisions, and sends them back.

NNRP stays for tin, Thunderbird and other newsreaders. They keep their own `.newsrc` and do not see the marks of the web app.

## REST or RPC

| Style | Judgement |
|---|---|
| **JSON over HTTPS: resources for reading, one command for marks** | **Recommended.** Needs nothing but the standard library, works with `curl`, and is like the subscription API gonn has. |
| Pure REST | Fits groups, articles and rules. Does not fit "mark these 140 articles read, keep two for later", which is one action and not 142 resources. |
| Pure RPC (JSON-RPC, all `POST`) | Possible, but gives up caching and simple links for nothing |
| gRPC or Connect, GraphQL | Code generation and dependencies that one app and one server do not need |

## Paths

Decided on 2026-12-16: one listener for everything, with a path for each app. **The JSON endpoints move too**, so that each app has its page, its files and its interface under one prefix.

| Path | Today | Serves |
|---|---|---|
| `/` | The peers' app | A small page with the choice: read news, or manage your feed. It shows only what is switched on. |
| `/readers/v1/`, `/readers/v1/assets/…` | – | The newsreader. `/readers/` leads there. |
| `/readers/api/v1/…` | – | Its [calls](#the-calls) |
| `/peers/v1/`, `/peers/v1/assets/…` | `/`, `/assets/…` | The subscription app. `/peers/` leads there. |
| `/peers/api/v1/{peer}/subscription` | `/api/v1/peers/{peer}/subscription` | The subscription API, unchanged but for the path |
| `/metrics` | `/metrics` | Stays |

- **No redirects from the old paths**, since there is no installed base. The handout for peers, which has `curl` examples, changes in the same commit.
- The listener is no longer only for management. Its settings are `management.*` today; `web.*` would fit better, with a switch for each app, so that a site can offer one without the other.
- The version stays in each interface, so the two can change separately. The apps have one too since [versions, handbooks and a welcome page](../2026-12-17-web-versions-and-handbooks/user-stories.md) (2026-12-17).

**What sharing one address costs.** For the browser, both apps are now one origin. A path does not separate them: a script that got into the newsreader could also act in the peers' app, and read a peer's password while it is typed there. Articles come from strangers, so the rules for [showing them](#an-article) matter more: article text is never HTML, no inline scripts, no foreign sources. A site that wants more can still give the two apps different host names in a reverse proxy.

## The calls

Under `/readers/api/v1`. All need a session except the login.

| Call | Does |
|---|---|
| `POST /session` | Log in with a reader account |
| `GET /session` | Who am I, which address do I post with, message of the day |
| `DELETE /session` | Log out |
| `GET /groups` | The user's groups in order, with unread counts |
| `GET /groups?all=1` | All groups the account may see, with descriptions |
| `PUT /subscriptions` | The groups and their order. `409` if another device changed them since |
| `GET /groups/{group}/menu` | **The menu:** all unread threads, rules applied |
| `GET /groups/{group}/articles/{number}` | One article, decoded |
| `GET /groups/{group}/articles/{number}/parts/{part}` | An attachment |
| `GET /groups/{group}/articles/{number}/source` | The raw article |
| `GET /articles/{message-id}` | The same article by its Message-ID, for a link to it |
| `POST /marks` | **Read, unread, selected, later**, for many articles at once |
| `GET /later` | All articles kept for later, over all groups |
| `GET`, `POST /rules`; `PUT`, `DELETE /rules/{id}` | Kill and select rules |
| `POST /articles` | Post or follow up |
| `POST /articles/cancel` | Cancel an own article |
| `GET /search?q=…` | Full-text search, in a later epic |
| `GET`, `PUT /settings` | Preferences |

### The menu

One call gives all the app needs for the selection phase, so that paging and opening threads never wait:

```json
{
  "group": "comp.lang.go",
  "through": 4831,
  "olderUnread": 0,
  "hidden": 3,
  "hiddenArticles": [[4813, 4814], [4817, 4818]],
  "threads": [
    {
      "root": "<rc@example.net>",
      "subject": "Go 1.28 release candidate",
      "why": {"rule": 12},
      "articles": [
        {"number": 4815, "from": "R. Sample", "date": "2026-12-16T07:55:00Z", "lines": 24, "depth": 0, "state": "selected", "why": {"rule": 12}},
        {"number": 4822, "from": "T. Person", "date": "2026-12-16T08:10:00Z", "lines": 9, "depth": 1, "state": "selected", "why": {"rule": 12}}
      ]
    },
    {
      "root": "<methods@example.net>",
      "subject": "Re: Generic methods",
      "startMissing": true,
      "older": 7,
      "articles": [
        {"number": 4819, "from": "J. Doe", "date": "2026-12-16T08:02:00Z", "lines": 12, "depth": 0, "state": "unread"}
      ]
    }
  ]
}
```

- `through` is the highest article number in this answer. "Mark all read" means up to here, so an article that arrives meanwhile cannot be marked unseen.
- `state` is `unread`, `selected` or `later`, and `read` with `?all=1`. Each article has its own, as the marks do; the app works out that of a thread. `why` names the rule that selected or hid an article, or says that it answers a post of the user; that of a thread is the one of its first selected article.
- `startMissing` says that the thread began with an article that is not in the answer, and `older` how many of its earlier articles are here, such as read ones.
- `olderUnread` counts the unread articles that the options left out.
- `?show=hidden` adds what the rules hid, `?newest=500` limits a large group (5,000 at most), `?since=` gives articles since a time, `?all=1` includes read articles.
- `GET` changes nothing. A lost connection or a reload cannot mark anything read.
- `hidden` counts the threads that rules hid, and `hiddenArticles` has the numbers of their unread articles, so that finishing the group can make them read too. Rules change no marks. `root` is what a rule for the thread compares.
- The [reference](../../../docs/reference/reader-api.md#the-menu-of-a-group) has the menu as built in T-10 and T-15, and says [which rule wins](../../../docs/reference/reader-api.md#which-one-wins).

### Marks

```json
{
  "group": "comp.lang.go",
  "read": [[4813, 4814], [4816, 4821]],
  "later": [4823]
}
```

- **The app sends a change when you leave a menu or finish an article**, not for each key. If the browser closes in between, the articles stay unread.
- Sending the same change twice does no harm: an article that is read stays read. After a lost connection, the app just sends it again.
- gonn is the one authority, so devices have nothing to merge.
- For a crosspost, gonn makes the article read in its other groups too. It knows the numbers. The same holds when an article becomes unread again. The marks *selected* and *later* stay in their group.
- The answer has the new unread count of each group that changed: `{"groups": [{"name": "comp.lang.go", "unread": 12}]}`.

`GET /later` gives the articles with group, number, subject, author, date, and the time they were marked, the last one first. The [reference](../../../docs/reference/reader-api.md#marks) has both calls in full.

### Undo

Undo needs nothing in gonn. The app remembers what it sent last, and which state each article had in the menu. To undo, it sends the opposite with the same call: `"unread": [[4813, 4814]]`, and the old selections again. gonn makes the crossposts unread too, but a selection that an article had in another group is lost.

- It works for the last actions while the page is open, also after going on to the next group. A reload forgets them.
- If another device marked the same articles read in the meantime, undo makes them unread there too. That is rare and does no harm.
- For anything older, open the group with `?all=1`, and mark articles unread by hand.

### An article

The answer has the decoded headers and a list of blocks: text, quotation with its level, signature, and attachments with name, type and size. The app puts text on the page only as text, never as HTML. Attachments go out as downloads, with `Content-Disposition: attachment` and `nosniff`, so that they never run in the app's origin.

### Posting and cancelling

```json
{"key": "kq3Wm0v7Yt5sJx9LrB2cNg", "answers": "<question@example.net>", "subject": "Re: Tea", "text": "> Which tea?\nGreen."}
```

- The app sends plain text and a random `key`. gonn writes all headers. The answer is the Message-ID and whether the article was filed or mailed to a moderator.
- Without `groups`, an answer goes where the answered article asks for it. `followupTo` is optional.
- gonn makes the Message-ID from the key and the account, as an HMAC, so a post that is sent again is the same article. A note in the user's database gives it the first answer, also where the article is not here because a moderator has it. Another text with the same key is refused.
- If it is not known whether a moderator got the mail, gonn says so and does not mail it again by itself.
- A cancel names only the Message-ID. An article in a moderated group cannot be cancelled here, and `canCancel` says so.

The [reference](../../../docs/reference/reader-api.md#posting) has both calls in full, as built in T-16.

### Login and safety

- A cookie with `HttpOnly`, `Secure` and `SameSite=Strict`. The password is sent once and never stored in the browser.
- The cookie holds the account ID and a random secret. The user's database holds only a hash of the secret, so no shared session file is needed.
- Each request checks that the account still exists, is enabled and has the same password, as NNRP sessions do.
- Failed logins count in the guard that NNTP uses.
- Go's `http.CrossOriginProtection` refuses changes that come from other sites.
- The cookie is sent only to `/readers/` (`Path=/readers/`).

## Storage

### The directory

`readers.yaml`, `motd.txt` and `moderators` lie in the site directory today. As nothing needs to stay compatible, put all of it together:

```text
$GONN_SITE/                          the site directory, such as /var/lib/gonn
└── nnrp/                            0700  paths.nnrp
    ├── readers.yaml                 0600  accounts
    ├── motd.txt                     0600
    ├── moderators                   0600
    ├── search.sqlite                0600  full-text index, later; shared, can be rebuilt
    └── users/                       0700
        ├── f6f2859421fa0b73e7ce6e4432b2e1af.sqlite
        └── …                        0600  one per account, named by account-id
```

**The file is named by `account-id`, not by user name.** User names may contain characters that mean something in a path, such as `/`. And a new account with an old name must not get the old one's data. gonn already gives each account such an ID.

### The tables

```sql
CREATE TABLE subscriptions (
    name     TEXT PRIMARY KEY,
    position INTEGER NOT NULL
) STRICT;

-- What .newsrc holds. Ranges of one group never overlap or touch.
CREATE TABLE read_ranges (
    name  TEXT    NOT NULL,
    first INTEGER NOT NULL,
    last  INTEGER NOT NULL CHECK (last >= first),
    PRIMARY KEY (name, first)
) STRICT, WITHOUT ROWID;

CREATE TABLE marks (
    name   TEXT    NOT NULL,
    number INTEGER NOT NULL,
    state  TEXT    NOT NULL CHECK (state IN ('selected', 'later')),
    since  INTEGER NOT NULL,
    PRIMARY KEY (name, number)
) STRICT, WITHOUT ROWID;

CREATE TABLE rules (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,  -- never used again
    effect  TEXT NOT NULL CHECK (effect IN ('select', 'hide')),
    field   TEXT NOT NULL CHECK (field IN ('thread', 'subject', 'author')),
    value   TEXT NOT NULL,
    groups  TEXT NOT NULL,          -- pattern, '*' for all
    expires INTEGER                 -- NULL: permanent
) STRICT;

-- What the user posted, to find the replies; added by T-15.
CREATE TABLE own_posts (
    position   INTEGER PRIMARY KEY,
    message_id TEXT NOT NULL UNIQUE
) STRICT;

CREATE TABLE sessions (
    secret_hash BLOB PRIMARY KEY,
    password    BLOB NOT NULL,      -- mark of the password it was made with
    created     INTEGER NOT NULL,
    last_used   INTEGER NOT NULL
) STRICT;

CREATE TABLE settings (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL             -- JSON
) STRICT;

-- Posts over the web, to recognise one that is sent again. Kept for 30 days.
CREATE TABLE sent_posts (
    message_id TEXT PRIMARY KEY,
    content    BLOB    NOT NULL,    -- SHA-256 of what the user sent
    state      TEXT    NOT NULL CHECK (state IN ('filing', 'mailing', 'filed', 'mailed', 'unconfirmed')),
    changed    INTEGER NOT NULL
) STRICT;
```

What is **not** stored: "seen", which lasts only while a menu is open, and "selected by a rule", which is worked out each time.

Ranges stay few. gonn never uses an article number twice, so a range may run over gaps. What lies below the group's lowest article shrinks to one range.

### How gonn handles the files

- The daemon alone opens them, with the first request of a user, and closes them after some idle minutes. Each open database costs memory and up to three file descriptors, so the number of open ones needs a limit.
- One writing connection per file. Then only devices of the same user can ever wait for each other, for the length of one small write.
- **They stay out of gonn's sync round.** In WAL mode with `synchronous=NORMAL`, a power cut can lose the last marks but does not damage the file. For read marks that is good enough, and filing articles never waits for readers.
- `gonn reader remove` deletes the file. `disable` and `rotate` end the sessions and keep the data.
- The handbook needs a line on backup, and one on privacy: the operator can see what people read.

One file per user also makes backup and deletion of one person's data simple.

## Work in gonn

The demands are in [`gonn-demands.md`](gonn-demands.md). The order matters in one place: **take the reader's access checks out of `internal/nntp` first** (G-10). Today, which groups an account sees, and how an article is read and posted, is private to that package. If the web interface got its own copy, the two would drift apart, and a hidden group would show up in one of them.

```mermaid
flowchart TB
    tin["tin, Thunderbird"] -->|NNRP| nntp["internal/nntp"]
    app["Web app"] -->|"JSON, HTTPS"| web["web interface (new)"]
    nntp --> core["reader core (new): accounts, access, overview, articles, posting"]
    web --> core
    web --> state["user databases (new)"]
    web --> mime["MIME, threads (new)"]
    core --> store["admission, storage, metadata"]
```

**Overview rows can be kept in memory.** Articles do not change, so gonn can keep the decoded overview rows of recently used groups and share them among all users. Then only the first reader of a group waits for the 35 ms per 1,000 articles that were [measured](research.md#speed-of-the-overview).

**One new dependency, approved.** Go's standard library decodes base64, quoted-printable and multipart, but of the character sets only UTF-8, ASCII and ISO 8859-1. For the others, such as Windows-1252, ISO 8859-15 and KOI8-R, gonn uses `golang.org/x/text`, from the Go project and pure Go.

The move of `readers.yaml`, `motd.txt` and `moderators` into `nnrp/` is a ticket of its own, since it touches commands, tests and the handbook.

All decisions so far are listed in the [research](research.md#decided).
