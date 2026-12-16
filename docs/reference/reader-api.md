# Reader API reference

The web newsreader talks to gonn through this interface: JSON over HTTPS, below `/readers/api/v1/` on the [management listener](management-api.md#listener). It is there while [`web.enabled` and `web.readers`](site-yaml.md#web-service) are on; otherwise every path answers `404`. `reader.enabled` switches only the NNTP service for newsreaders, so an account works for whichever of the two is on.

A user logs in with a [reader account](cli.md#gonn-reader). What he sees of groups and articles is what the account may see over NNTP. His subscriptions, marks and settings are kept by gonn, so they are the same on all his devices.

## Calls

All paths are below `/readers/api/v1`. Every call but the login needs a [session](#sessions).

| Method and path | Purpose |
|---|---|
| [`POST /session`](#post-session) | Log in |
| [`GET /session`](#get-session) | Who is logged in |
| [`DELETE /session`](#delete-session) | Log out |
| [`GET /groups`](#get-groups) | The subscribed groups in the user's order, with unread counts |
| [`GET /groups?all=1`](#get-groups) | All groups the account may see |
| [`PUT /subscriptions`](#put-subscriptions) | Replace the list of subscribed groups |
| [`GET /groups/{group}/menu`](#the-menu-of-a-group) | The unread threads of a group |
| [`GET /groups/{group}/articles/{number}`](#get-groupsgrouparticlesnumber) | An article, decoded |
| [`GET /articles/{message-id}`](#get-articlesmessage-id) | The same by its Message-ID |
| [`GET /groups/{group}/articles/{number}/parts/{part}`](#get-groupsgrouparticlesnumberpartspart) | An attachment |
| [`GET /groups/{group}/articles/{number}/source`](#get-groupsgrouparticlesnumbersource) | The article as it is stored |
| [`POST /articles`](#post-articles) | Post an article or an answer |
| [`POST /articles/cancel`](#post-articlescancel) | Cancel an own article |
| [`POST /marks`](#post-marks) | Make articles of a group read, unread, selected or later |
| [`GET /later`](#get-later) | The articles kept for later, over all groups |
| [`GET /settings`](#get-settings) | The user's settings |
| [`PUT /settings`](#put-settings) | Change some of the user's settings |

The examples below are laid out to be read. gonn sends an answer on one line, and writes `<`, `>` and `&` in it as `\u003c`, `\u003e` and `\u0026`. Each example stands for itself: article 2 of one need not be article 2 of the next. [A visit with `curl`](#a-visit-with-curl) at the end shows the calls together.

## Requests

- `POST` and `PUT` need `Content-Type: application/json`. A body has at most 1 MiB, unless the call says otherwise, and holds one JSON value. Unknown fields are refused.
- A request that changes something is refused when it comes from another site. gonn looks at `Sec-Fetch-Site`, or compares `Origin` with `Host`. Requests without these headers, such as from `curl`, are not from a browser and are accepted.
- `HEAD` works wherever `GET` does.
- Every reply has `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`, unless the call says otherwise.

**Text from strangers.** Subjects, names, header fields and the text of articles are whatever their senders wrote. gonn decodes them and removes control characters, but a `<` in them is only a character. Show them as text and never as HTML. They can also have characters that change the direction of writing: keep each inside its own element with the direction isolated (`<bdi>`).

## Errors

An error has one form. `code` stays the same between versions. `text` is for people and may change.

```json
{"error": {"code": "no_session", "text": "Log in first."}}
```

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | The body or an option is not what the call takes. The text says what is wrong. |
| `400` | `unknown_charset` | gonn does not know the character set in [`?charset=`](#get-groupsgrouparticlesnumber) |
| `400` | `not_an_image` | [`?inline=1`](#get-groupsgrouparticlesnumberpartspart) for an attachment that is not an image to show |
| `401` | `no_session` | No cookie, or its session has ended |
| `401` | `login_failed` | Unknown username, wrong password, or disabled account |
| `403` | `other_site` | A changing request from another site |
| `403` | `no_post_identity`, `group_refused`, `answer_by_mail`, `moderated`, `post_refused` | A [post](#errors-of-a-post) or [cancel](#post-articlescancel) that gonn does not take |
| `404` | `not_found` | What the path or the body names does not exist, is gone, or the account may not see it. The reply does not tell which. Also an unknown path. |
| `405` | `wrong_method` | `Allow` has the methods the path takes |
| `409` | `changed` | Another device has [changed the subscriptions](#put-subscriptions) |
| `409` | `key_used`, `unconfirmed` | A post [sent again](#sending-a-post-again) |
| `413` | `too_large` | The body is too large, or has more than the call takes |
| `415` | `not_json` | The content type is missing or not JSON |
| `429` | `post_limit` | The account has reached a limit of posts per hour |
| `429` | `locked_out` | The client's address is locked out after failed logins. `Retry-After` has the length of a lockout in seconds. |
| `500` | `internal` | An error of the server, or the user's database is damaged. The log has the cause. |
| `503` | `mail_failed` | The mail server for posts to moderators does not work now |
| `503` | `unavailable` | When posting, such as on a full disk. At a login, no password check slot was free within `web.login-wait`. At any call, gonn is stopping. Try again after `Retry-After`. |

Every call can get `500` and `503`, every one but the login `no_session`, and every one with a body `bad_request`, `too_large` and `not_json`. The calls below name only what they add to this. After an error nothing is changed, with exceptions at [`POST /marks`](#post-marks) and [`POST /articles`](#sending-a-post-again).

## Sessions

### `POST /session`

```json
{"username": "alice", "password": "correct horse"}
```

The username and password are those of the reader account. The body has at most 16 KiB. The reply sets the session's cookie and has the same body as `GET /session`. A login always starts a new session.

Failed logins count together with those on NNTP and in the peers' app, with the same waits and lockouts ([login failures](environment.md#login-failures)). An unknown username, a disabled account and a wrong password get the same reply, `401` `login_failed`, after the same time. An address that is locked out gets `429` `locked_out`. The log names the service `web-reader`.

### `GET /session`

```json
{
  "username": "alice",
  "postIdentity": {"name": "Alice Example", "address": "alice@example.net"},
  "motd": "Welcome.\n"
}
```

| Field | Meaning |
|---|---|
| `username` | The account's name |
| `postIdentity` | The name and address the user posts with, from the [setting `post-identity`](#put-settings). `null` until it is set. |
| `motd` | The message of the day, or `null` without one |

### `DELETE /session`

Ends the session and deletes the cookie. The reply is `204`. Other sessions of the account go on.

### The cookie

The cookie is named `__Secure-gonn-session` and has the attributes `HttpOnly`, `Secure`, `SameSite=Strict` and `Path=/readers/`. It holds the account ID and a random secret of 256 bits. gonn keeps only the SHA-256 of the secret, in the user's database. So a session survives a restart of gonn.

A session ends

- when the user logs out,
- after 30 days without use. gonn writes the time of use at most once an hour, so it can be up to an hour less,
- with the next request after the account was disabled or removed, or got a new password. It does not come back when the account is enabled again after that request,
- when the account has 50 sessions and starts one more. The one unused for the longest time ends.

A session works only here, and not for NNTP. A request with two cookies of this name is refused, since one of them is not gonn's.

## Groups and subscriptions

### `GET /groups`

```json
{
  "version": "6a3932af790b41ba0d70070e9a43deef",
  "groups": [
    {"name": "local.talk", "description": "Anything at all", "posting": "open", "unread": 6},
    {"name": "local.announce", "description": "News of the site", "posting": "moderated", "unread": 0}
  ]
}
```

| Field | Meaning |
|---|---|
| `version` | Stands for these groups in this order. `PUT /subscriptions` needs it. |
| `description` | Empty for a group without one. Bytes that are not UTF-8 become `U+FFFD`. |
| `posting` | `open`: posts appear directly. `moderated`: gonn mails them to the moderators. `closed`: the group is moderated and gonn cannot mail posts, so only the moderators can post. |
| `unread` | How many article numbers of the group are not marked read. Numbers of articles that were cancelled count too, so it can be too high. It is never zero when something is unread. |

With `all=1` the answer has every group the account may see, by name, with `subscribed` in place of `unread`, and no version:

```json
{
  "groups": [
    {"name": "local.announce", "description": "News of the site", "posting": "moderated", "subscribed": true},
    {"name": "local.talk", "description": "Anything at all", "posting": "open", "subscribed": true},
    {"name": "local.test", "description": "", "posting": "open", "subscribed": false}
  ]
}
```

Any other value of `all` is an error, `400` `bad_request`.

### `PUT /subscriptions`

The body is the whole list in its new order, and the version the change is based on:

```json
{"version": "e3b0c44298fc1c149afbf4c8996fb924", "groups": ["local.talk", "local.announce"]}
```

The answer has the same form, with the new version. An empty list ends all subscriptions. A list can be sent again when its answer was lost: one that equals the present list is accepted with any version.

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | `groups` is missing, has a group twice, or has too many. An account has at most 10,000 subscriptions, with those that are hidden now. |
| `404` | `not_found` | The list has a group that does not exist or that the account may not see. The reply does not tell which group. |
| `409` | `changed` | The present list has another version. `present` has it: |

```json
{
  "error": {"code": "changed", "text": "The subscriptions were changed since."},
  "present": {"version": "6a3932af790b41ba0d70070e9a43deef", "groups": ["local.talk", "local.announce"]}
}
```

**Hidden groups.** A subscribed group that the account may not see now, or that the site no longer carries, is in no answer. gonn keeps the subscription, also when the list is replaced, and the read articles. When the group can be seen again, it comes after the group it followed before, or the nearest one before that if that subscription has ended, or else at the beginning. The version is that of the visible list. So it also changes when a group is hidden or comes back, and a client that has not seen this yet gets `409`.

## The menu of a group

### `GET /groups/{group}/menu`

```json
{
  "group": "local.talk",
  "through": 5,
  "olderUnread": 0,
  "threads": [
    {
      "subject": "Re: Tee für alle",
      "startMissing": true,
      "older": 1,
      "articles": [
        {"number": 2, "from": "T. Person", "date": "2026-12-16T08:10:00Z", "lines": 1, "depth": 0, "state": "selected"},
        {"number": 4, "from": "Jürgen", "date": "2026-12-16T09:00:00Z", "lines": 2, "depth": 1, "state": "unread"}
      ]
    },
    {
      "subject": "Go 1.28",
      "articles": [
        {"number": 5, "from": "r.sample@example.net", "date": "2026-12-16T08:30:00Z", "lines": 3, "depth": 0, "state": "later"}
      ]
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `through` | The group's highest article number when the menu was begun. Nothing above it is in the menu, so "mark all read" means up to here. |
| `olderUnread` | How many unread articles the options `newest` and `since` left out. Like `unread` in the list of groups, it can be too high by articles that are gone. It is `0` if nothing was left out. |
| `threads` | In the order of their oldest article in the answer. Empty if there is nothing to show. |

Each thread has

| Field | Meaning |
|---|---|
| `subject` | The decoded subject of the first article in `articles`, with its "Re:" |
| `startMissing` | `true` if the thread began with an article that is not in the answer: it was read, is older than the options allow, or is not here. Left out otherwise. |
| `older` | How many articles that those in `articles` name in `References`, or `In-Reply-To` without it, are in this group but not in the answer. Left out if there are none. With `startMissing` and no `older`, nothing of the beginning is here. Read answers that no article in the menu refers to are not counted. |
| `articles` | In reading order: each before its answers |

and each article

| Field | Meaning |
|---|---|
| `number` | Its number in this group |
| `from` | The author's name, or the address if there is none. If the name has an `@` and so looks like an address, the whole decoded `From` field. |
| `date` | When it was sent, in UTC. `Date` can be any date if the article has an `Injection-Date`. So `Injection-Date` is used instead if `Date` is more than a day later, or before 1970. |
| `lines` | The lines of the body as it is stored, attachments included |
| `depth` | How many articles in the answer are above it. If the article it answers is missing, the nearest one above that counts. |
| `state` | `unread`, `selected`, `later`, or with `all=1` also `read` |

Threads follow `References`, and articles without them join by subject (RFC 5256). Articles that were cancelled, have expired or cannot be read are left out, also if that happens while the menu is made. Subjects are cut at 200 characters and names at 80, with `…` as the last one. Asking changes nothing.

| Option | Meaning |
|---|---|
| `newest=500` | At most so many articles, the newest by number: 1 to 5,000. Without it 5,000. |
| `since=2026-12-16T08:00:00Z` | Of these, only those whose `date` is at this time (RFC 3339) or later. A plus sign in the time is written `%2B`. |
| `all=1` | Read articles too. They count for `newest`, but not for `olderUnread`. |

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | An option is unknown, is there twice, or has an invalid value |
| `404` | `not_found` | The group does not exist, or the account may not see it |

## Articles

An article that has expired, was cancelled, never existed, or is only in groups the account may not see gets the same `404` `not_found` from each of these calls.

### `GET /groups/{group}/articles/{number}`

```json
{
  "messageId": "<answer@example.net>",
  "groups": [{"group": "local.talk", "number": 2}, {"group": "local.other", "number": 2}],
  "answers": {
    "messageId": "<question@example.net>",
    "groups": [{"group": "local.talk", "number": 1}]
  },
  "canCancel": false,
  "headers": [
    {"name": "Path", "value": "news.example!!upstream.example!not-for-mail"},
    {"name": "From", "value": "Jürgen <juergen@example.net>"},
    {"name": "Newsgroups", "value": "local.talk,local.other"},
    {"name": "Date", "value": "Wed, 16 Dec 2026 08:00:00 +0000"},
    {"name": "Message-ID", "value": "<answer@example.net>"},
    {"name": "Subject", "value": "Re: Tea für alle"},
    {"name": "References", "value": "<question@example.net>"},
    {"name": "MIME-Version", "value": "1.0"},
    {"name": "Content-Type", "value": "multipart/mixed; boundary=b"},
    {"name": "Xref", "value": "news.example local.talk:2 local.other:2"}
  ],
  "parts": [
    {"kind": "quote", "level": 1, "text": "Which tea?"},
    {"kind": "text", "text": "Grüner."},
    {"kind": "signature", "text": "Jürgen"},
    {"kind": "attachment", "number": 3, "name": "tea.png", "type": "image/png", "size": 8}
  ]
}
```

| Field | Meaning |
|---|---|
| `messageId` | The article's Message-ID |
| `groups` | The groups the article is in, with its number in each. Groups that the account may not see are left out. |
| `answers` | The article this one answers: the last Message-ID in `References`, or without one the first in `In-Reply-To`. `null` if there is none. Its `groups` are as above, so its number in the same group is there if it has one. They are empty if it is not here or the account may not see it; the reply does not tell which. |
| `canCancel` | The account posted this article here and can [cancel it](#post-articlescancel). `false` once [`articles.owner-withdrawal-window`](site-yaml.md#articles) is over, since gonn then no longer knows the poster, and while a cancel would be refused: the account has lost one of the article's groups, or one of them is moderated. |
| `headers` | The header fields in their order, decoded. A value is one line. |
| `parts` | What to show, in order. See below. |
| `cut` | Only if a limit kept something out: a list with `text` (1 MiB in all), `parts` (100 body parts), `depth` (10 levels; what is deeper is an attachment) or `headers` (1,000 fields, 256 KiB) |

The headers are those that `ARTICLE` gives over NNTP. `Xref` is gonn's own and names the visible groups only. `Newsgroups` and `Followup-To` are the poster's and stay as they are, so they can name groups the account may not see, or that the site does not carry. Use `groups` for links.

Fields of a part that are empty, zero or false are left out:

| Field | Meaning |
|---|---|
| `kind` | `text`, `quote`, `signature`, `attachment`, or `article` for an article inside this one, such as a forwarded one |
| `level` | The level of a quotation, from 1 |
| `text` | Lines with a line feed between them |
| `number` | The number of an attachment, for the call below |
| `name`, `type`, `size` | The file name and the media type an attachment claims, and its size in bytes |
| `headers`, `parts` | Those of an article inside this one |
| `bidi` | The text or name has characters that change the direction of writing. Header fields have it too. |
| `signed` | The part was inside a signed one. Nobody checked the signature. |
| `unknownCharset` | A character set the article names that gonn does not know. The text was read without it. |

`?charset=koi8-r` names the character set for text that does not say its own. Without it, such text is read as UTF-8 if it is valid as that, and otherwise as Windows-1252. An unknown name gets `400` `unknown_charset`.

### `GET /articles/{message-id}`

The same reply, with the same `?charset=`. The Message-ID has its angle brackets and is escaped as one part of a path, as JavaScript's `encodeURIComponent` does it: `<a/b@example.net>` is `%3Ca%2Fb%40example.net%3E`. A reverse proxy must pass `%2F` on as it is.

### `GET /groups/{group}/articles/{number}/parts/{part}`

The bytes of an attachment, with its transfer encoding undone. `{part}` is its `number`. A part that is not an attachment gets `404`.

The reply is a download, with `Content-Disposition: attachment` and `Content-Type: application/octet-stream`, whatever type the attachment claims. The file name is the sender's without control characters and those that change the direction of writing, or `part-` with the number if there is none. A name with special characters is there twice, as `filename` and `filename*` (RFC 6266). `?charset=` applies to a name in undeclared 8-bit text.

`?inline=1` asks for an image to show. It works if the attachment claims to be `image/png`, `image/jpeg`, `image/gif` or `image/webp` and its first bytes fit that type. The reply then has this type and `Content-Disposition: inline`. Anything else, such as SVG or HTML, gets `400` `not_an_image`.

### `GET /groups/{group}/articles/{number}/source`

The article as `ARTICLE` gives it over NNTP, as `text/plain; charset=utf-8`. Nothing is decoded, so bytes that are not UTF-8 look broken in a browser, but are right in a saved file.

### Headers of these replies

| Header | Value | Purpose |
|---|---|---|
| `Content-Security-Policy` | `default-src 'none'; sandbox; frame-ancestors 'none'` | Opened as a page, the reply runs and loads nothing, and is in no frame |
| `X-Content-Type-Options` | `nosniff` | The browser does not guess another type |
| `Cross-Origin-Resource-Policy` | `same-origin` | Pages of other origins cannot embed it |
| `Cache-Control` | `private, no-cache` | The browser may keep the reply, but asks before each use |
| `ETag` | A hash of the body | With `If-None-Match`, an unchanged reply is `304` without a body |

An article does not change, but it can be cancelled, and the account can lose its access. So gonn checks both each time, and a copy saves only the transfer. Ranges are not supported.

## Posting

A post follows the same rules as one over NNTP: the groups of the account, the limits per hour (which count both together), moderators, crossposts, size and free space. The article names the client's address in `Injection-Info`, as there.

### `POST /articles`

```json
{
  "key": "kq3Wm0v7Yt5sJx9LrB2cNg",
  "answers": "<question@example.net>",
  "groups": ["local.talk", "local.other"],
  "followupTo": ["local.talk"],
  "subject": "Re: Tee für alle",
  "text": "> Which tea?\nGrüner.\n-- \nJürgen"
}
```

| Field | Meaning |
|---|---|
| `key` | A random text that the app makes for each post: 22 to 64 letters, digits, `_` and `-`, such as 16 random bytes in base64url. [A post sent again](#sending-a-post-again) has the same. |
| `answers` | The Message-ID of the article this one answers, or missing. The account must be able to see it. |
| `groups` | Where to post. Each must be visible to the account. In an answer it can be missing: then the post goes to the groups in `Followup-To` of the answered article, or without that field to those in its `Newsgroups`. |
| `followupTo` | Groups for the answers, or `["poster"]` for answers by mail. Can be missing. |
| `subject` | One line of at most 500 characters. gonn does not add "Re:". |
| `text` | The text as the user sees it, with line feeds |

The body has at most 1 MiB, but the finished article must fit in [`articles.max-bytes`](site-yaml.md#articles), 128 KiB by default.

**Before the user answers,** show him where the post goes. `Followup-To` is in the `headers` of the [article](#get-groupsgrouparticlesnumber). If it is `poster`, the author wants mail: without `groups`, gonn then refuses the post with `answer_by_mail`.

```json
{"messageId": "<lraeopevyfu5ximbuhghkmbudmo46lvx@news.example>", "result": "filed"}
```

| `result` | Meaning |
|---|---|
| `filed` | The article is on gonn's disk and can be read |
| `mailed` | A group is moderated, and the mail server has taken the post for its moderator. The article appears under this Message-ID if he approves it. |

**What gonn writes.** `From` is the user's [`post-identity`](#put-settings). `References` has those of the answered article and its Message-ID; if the field would have more than 998 characters, IDs after the first one are left out (RFC 5537 section 3.4.4). `From` and `Subject` get encoded words if they need them. No field can add another one or a second address.

**What becomes of the text.** It is sent as `text/plain; charset=utf-8; format=flowed`. Each line of `text` is a paragraph: gonn folds long ones so that all newsreaders can show them, and newsreaders that know the format join them again. [Reading the article](#get-groupsgrouparticlesnumber) gives the same text, with these exceptions:

- Blanks at the end of a line and control characters other than tabs are taken out. A line `-- ` with its blank starts the signature.
- `>` at the start of a line marks a quotation, with or without a blank after it: `> > text` and `>> text` are both level 2.

The article is 8-bit. It is quoted-printable if a word is too long for a line of 998 bytes, or if a text that is not ASCII goes to a moderator, since not all mail servers take 8-bit text.

#### Errors of a post

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | The key, subject, text or groups are missing or not valid. The text says which. |
| `403` | `no_post_identity` | The user has not set [`post-identity`](#put-settings) |
| `403` | `group_refused` | A group does not exist, or the account may not use it. The text names the group, but not which of the two it is. |
| `403` | `answer_by_mail` | See above |
| `403` | `post_refused` | Any other rule of the site. The text has the reason, in the words of NNTP. |
| `404` | `not_found` | The article in `answers` is gone or hidden, or never was here |
| `409` | `key_used` | [Another post](#sending-a-post-again) had this key |
| `409` | `unconfirmed` | It is not known whether the moderator [got the post](#sending-a-post-again) |
| `413` | `too_large` | The article would be larger than `articles.max-bytes` |
| `429` | `post_limit` | The limit of posts per hour. `Retry-After` and the text say when the next one is possible. |
| `503` | `mail_failed` | The mail server cannot be reached or used now |
| `503` | `unavailable` | gonn cannot file articles now, such as on a full disk, or is stopping |

After `429` and `503`, send the same post again later, with the same key. After the others, something must change first.

#### Sending a post again

If no answer came, or a temporary error, send the same body with the same key. The post goes out once. gonn makes the Message-ID from the key and the account, so it is the same article, also after a restart of gonn, and the answer is that of the first time, also if the article was cancelled meanwhile. This does not count for the limits per hour. Nobody can tell from the Message-ID which account it is.

- **The end of the connection does not end a post.** A second request with the same key waits for the first one. Only a stop of gonn ends both, as for NNTP.
- **A refused post frees its key.** It can be corrected and sent with the same one. After `unavailable` the post may be filed already; then the key stays in use.
- **Another post with a used key** gets `409` `key_used`, also if only a letter was changed. gonn neither posts it nor drops it silently. Use a new key to post it too.
- **`unconfirmed`** means that the mail to the moderator went out but the mail server did not confirm it, or that gonn ended in between. gonn does not mail it again by itself: the same key gets the same answer. The user can ask the moderator, or post again with a new key.

gonn keeps a note of each post for 30 days in the user's database. After that, or if a power failure takes the last notes, a filed article is still recognised by its Message-ID for as long as gonn remembers it ([`articles.history-window`](site-yaml.md#articles)), but not another text with the same key. A post to a moderator is then mailed a second time, under the same Message-ID.

### `POST /articles/cancel`

```json
{"messageId": "<lraeopevyfu5ximbuhghkmbudmo46lvx@news.example>"}
```

Posts a cancel for an article that the account posted here, over the web or NNTP. The cancel is an ordinary control article in the groups of the original, with its `From` and the key to its `Cancel-Lock`, so that other sites accept it too. The reply is `204`. It counts for the limits per hour. Sent again, it gets the same reply, and there is still only one cancel.

Besides `post_refused`, `post_limit` and `unavailable`, as for a post:

| Status | `code` | Cause |
|---|---|---|
| `403` | `group_refused` | The account has lost one of the article's groups |
| `403` | `moderated` | One of the groups is moderated. gonn does not mail a cancel to a moderator. |
| `404` | `not_found` | The article is somebody else's, is hidden, gone or unknown, or the time to cancel it is over. The reply does not tell which. |

## Marks

### `POST /marks`

```json
{"group": "local.talk", "read": [[1, 2], [4, 5]], "later": [3]}
```

The lists are `read`, `unread`, `selected` and `later`, and each can be missing. An element is an article number, or a range as `[first, last]`, both included. They can be in any order and overlap.

- A read article has no mark. One that is marked selected or later is unread. `unread` takes a mark away too.
- An article in several lists gets the last of these states: read, unread, selected, later. So one call can finish a group except for what it keeps.
- The same call can be sent again, such as after a lost answer. An article that has its mark already keeps the time of it.

**Send only what the user saw**, up to the highest number the app showed. gonn cuts ranges at the group's highest number at the time of the call. An article that arrives later stays unread, but gonn cannot know which of those before the call the user has not seen.

The answer has the new unread counts, as in [`GET /groups`](#get-groups), of the group itself and then of each other group that changed, by name:

```json
{
  "groups": [
    {"name": "local.talk", "unread": 2},
    {"name": "local.other", "unread": 1}
  ]
}
```

A call that is sent again changes no other groups, so it has the count of the group itself only.

**Crossposts.** Whether an article is read is the same in all its groups that the account may see. When it becomes read in one, it becomes read in the others and loses its marks there. When it becomes unread again, also by `selected` or `later`, it becomes unread in the others. The marks themselves stay in the group they were made in. So `unread` undoes a `read` in all groups, but does not bring back a mark that `read` took away in another group. Groups that the account may not see are neither changed nor named.

gonn looks only for the crossposts of articles whose state changes: of at most the newest 100,000 numbers that become read, and as many that become unread. If there are more, older crossposts stay as they are in their other groups.

The group itself changes as a whole or not at all, and so do the crossposts with it, as long as all of it together has at most 100,000 ranges. If there are more, the rest of the crossposts follows in further steps. Then only the change of the group itself is sure to be whole: if gonn stops or fails between the steps, some crossposts stay as they were, and sending the call again does not find them.

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | An element is no number from 1 and no range, or a range ends before it begins. The text names the list. |
| `404` | `not_found` | The group does not exist, or the account may not see it |
| `413` | `too_large` | More than 99,999 numbers and ranges, or more than 10,000 articles marked selected or later |

### `GET /later`

```json
{
  "articles": [
    {
      "group": "local.other",
      "number": 1,
      "subject": "Grüße",
      "from": "Jürgen",
      "date": "2026-12-16T07:10:00Z",
      "since": "2026-12-16T08:05:00Z"
    },
    {
      "group": "local.talk",
      "number": 2,
      "subject": "Go 1.28 release candidate",
      "from": "sample@example.net",
      "date": "2026-12-16T06:55:00Z",
      "since": "2026-12-16T08:00:00Z"
    }
  ],
  "more": false
}
```

The last one marked comes first. Articles that are gone and those in groups the account may not see are left out.

| Field | Meaning |
|---|---|
| `subject`, `from`, `date` | As in the [menu of a group](#the-menu-of-a-group) |
| `since` | When it was marked |
| `more` | The list was cut off: it has at most 500 articles, and gonn tries at most 10,000 marks for them. Older ones come up when newer ones are read. |

## Settings

### `GET /settings`

All settings of the user, each a name with any JSON value. A new account has none.

```json
{
  "font-size": 14,
  "post-identity": {"name": "Alice Example", "address": "alice@example.net"},
  "theme": "dark"
}
```

### `PUT /settings`

Changes the settings that the body names, and keeps all others. `null` removes a setting. The reply is `204`.

```json
{
  "post-identity": {"name": "Alice Example", "address": "alice@example.net"},
  "theme": "dark",
  "old-setting": null
}
```

There is no version: if two devices change the same setting, the last one wins.

gonn uses only `post-identity` itself, for the `From` header of posts. The other names belong to the app, and gonn does not check their values. `post-identity` has these two fields and no others:

| Field | Rule |
|---|---|
| `name` | At most 128 characters, without line breaks and control characters. May be empty or missing. |
| `address` | A plain address in ASCII, such as `alice@example.net`: at most 254 characters, 64 of them before the `@`. Quoted local parts and IP addresses as the domain are refused, and a domain with other letters needs its `xn--` form. gonn does not check that the address exists. |

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | The body is no JSON object, or `post-identity` breaks a rule |
| `413` | `too_large` | All names and values together would have more than 64 KiB |

## A visit with `curl`

Replace the address, the group and the article numbers by those of your site. Write the body of [`POST /session`](#post-session) with your username and password into a file `login.json` that only you can read, so that they are not in the shell's history.

Log in. The second line makes a command `call` that sends the cookie. If the site's certificate is self-signed, add `--cacert` with a copy of it (`tls/cert.pem` in the site directory) in both places.

```sh
api=https://news.example.net:8443/readers/api/v1
call() { curl -sS -b cookies.txt -H 'Content-Type: application/json' "$@"; }
curl -sS -c cookies.txt -H 'Content-Type: application/json' --data @login.json "$api/session"
```

Whoever has `cookies.txt` is logged in. Look at all groups and subscribe to one. This replaces the whole list of subscriptions, and needs its version:

```sh
call "$api/groups?all=1"
version=$(call "$api/groups" | sed 's/.*"version":"\([0-9a-f]*\)".*/\1/')
call -X PUT --data '{"version": "'$version'", "groups": ["local.talk"]}' "$api/subscriptions"
call "$api/groups"
```

Get the menu, and keep article 3 for later:

```sh
call "$api/groups/local.talk/menu"
call --data '{"group": "local.talk", "later": [3]}' "$api/marks"
```

Read an article by its number and by its Message-ID, and save its attachment under the name it has:

```sh
call "$api/groups/local.talk/articles/2"
call "$api/articles/%3Canswer%40example.net%3E"
call --fail -O -J "$api/groups/local.talk/articles/2/parts/3"
```

Set your name and address, and answer the article. The second line makes a random key:

```sh
call -X PUT --data '{"post-identity": {"name": "Alice Example", "address": "alice@example.net"}}' "$api/settings"
key=$(openssl rand -hex 16)
call --data '{"key": "'$key'", "answers": "<answer@example.net>", "subject": "Re: Tea", "text": "Thank you."}' "$api/articles"
```

Make the others read, up to `through` of the menu. The new counts show groups with crossposts too:

```sh
call --data '{"group": "local.talk", "read": [[1, 2], [4, 5]]}' "$api/marks"
call "$api/later"
```

Log out:

```sh
call -X DELETE "$api/session"
rm cookies.txt login.json
```

## See also

- [`site.yaml`: behind a reverse proxy](site-yaml.md#behind-a-reverse-proxy)
- [Management API reference](management-api.md), for the listener and the peers' interface
