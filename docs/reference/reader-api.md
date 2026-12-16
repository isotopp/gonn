# Reader API reference

The web newsreader talks to gonn through this interface: JSON over HTTPS, below `/readers/api/v1/` on the management listener. It is there while [`web.enabled` and `web.readers`](site-yaml.md#web-service) are on; otherwise every path answers `404`. `reader.enabled` switches only the NNTP service for newsreaders, so an account works for whichever of the two is on.

## Calls

| Method and path | Session | Purpose |
|---|---|---|
| `POST /readers/api/v1/session` | no | Log in with a reader account |
| `GET /readers/api/v1/session` | yes | Who is logged in |
| `DELETE /readers/api/v1/session` | yes | Log out |
| `GET /readers/api/v1/groups/{group}/articles/{number}` | yes | [An article](#articles), decoded |
| `GET /readers/api/v1/articles/{message-id}` | yes | The same by its Message-ID |
| `GET /readers/api/v1/groups/{group}/articles/{number}/parts/{part}` | yes | An attachment |
| `GET /readers/api/v1/groups/{group}/articles/{number}/source` | yes | The article as it is stored |

### `POST /session`

```json
{"username": "alice", "password": "correct horse"}
```

The username and password are those of a [reader account](cli.md#gonn-reader). The body has at most 16 KiB. The reply sets the session's cookie and has the same body as `GET /session`. A login always starts a new session.

Failed logins count together with those on NNTP and in the peers' app, with the same waits and lockouts ([login failures](environment.md#login-failures)). An unknown username, a disabled account and a wrong password get the same reply after the same time. The log names the service `web-reader`.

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
| `postIdentity` | The name and address the user posts with, from the user's setting `post-identity`. `null` until one with an address is set. |
| `motd` | The message of the day, or `null` without one |

### `DELETE /session`

Ends the session and deletes the cookie. The reply is `204`. Other sessions of the account go on.

## Groups, subscriptions and settings

| Method and path | Session | Purpose |
|---|---|---|
| `GET /readers/api/v1/groups` | yes | The subscribed groups in the user's order, with unread counts |
| `GET /readers/api/v1/groups?all=1` | yes | All groups the account may see |
| `PUT /readers/api/v1/subscriptions` | yes | Replace the list of subscribed groups |
| `GET /readers/api/v1/settings` | yes | The user's settings |
| `PUT /readers/api/v1/settings` | yes | Change some of the user's settings |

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
| `404` | `not_found` | The list has a group that does not exist or that the account may not see. The reply does not tell which of the two, nor which group. |
| `409` | `changed` | The present list has another version. `present` has it: |

```json
{
  "error": {"code": "changed", "text": "The subscriptions were changed since."},
  "present": {"version": "6a3932af790b41ba0d70070e9a43deef", "groups": ["local.talk", "local.announce"]}
}
```

After an error the list is as it was.

**Hidden groups.** A subscribed group that the account may not see now, or that the site no longer carries, is in no answer. gonn keeps the subscription, also when the list is replaced, and the read articles. When the group can be seen again, it comes after the group it followed before, or the nearest one before that if that subscription has ended, or else at the beginning. The version is that of the visible list. So it also changes when a group is hidden or comes back, and a client that has not seen this yet gets `409`.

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

Changes the settings that the body names, and keeps all others. `null` removes a setting. The reply is `204`. After an error nothing is changed.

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
| `400` | `bad_request` | The body is no JSON object, or `post-identity` breaks a rule. The text says which. |
| `413` | `too_large` | All names and values together would have more than 64 KiB, or the body has more than 1 MiB |

## Articles

An article that has expired, was cancelled, never existed, or is only in groups the account may not see gets the same `404` from each of these calls.

### `GET /groups/{group}/articles/{number}`

```json
{
  "messageId": "<answer@example.net>",
  "groups": [{"group": "local.open", "number": 2}, {"group": "local.other", "number": 2}],
  "answers": {
    "messageId": "<question@example.net>",
    "groups": [{"group": "local.open", "number": 1}]
  },
  "canCancel": false,
  "headers": [
    {"name": "Path", "value": "news.example!!upstream.example!not-for-mail"},
    {"name": "From", "value": "Jürgen <juergen@example.net>"},
    {"name": "Newsgroups", "value": "local.open,local.other"},
    {"name": "Date", "value": "Wed, 16 Dec 2026 08:00:00 +0000"},
    {"name": "Message-ID", "value": "<answer@example.net>"},
    {"name": "Subject", "value": "Re: Tea für alle"},
    {"name": "References", "value": "<question@example.net>"},
    {"name": "MIME-Version", "value": "1.0"},
    {"name": "Content-Type", "value": "multipart/mixed; boundary=b"},
    {"name": "Xref", "value": "news.example local.open:2 local.other:2"}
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
| `canCancel` | The account posted this article here and may still cancel it. `false` once [`articles.owner-withdrawal-window`](site-yaml.md) is over, since gonn then no longer knows the poster. |
| `headers` | The header fields in their order, decoded. A value is one line. |
| `parts` | What to show, in order. See below. |
| `cut` | Only if a limit kept something out: a list with `text` (1 MiB in all), `parts` (100 body parts), `depth` (10 levels; what is deeper is an attachment) or `headers` (1,000 fields, 256 KiB) |

**Everything in `headers` and `parts` is text from strangers.** Show it as text and never as HTML. A `<` in it is only a character.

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
| `bidi` | The text or name has characters that change the direction of writing. Keep their effect inside. Header fields have it too. |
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

## Marks

| Method and path | Session | Purpose |
|---|---|---|
| `POST /readers/api/v1/marks` | yes | Make articles of a group read, unread, selected or later |
| `GET /readers/api/v1/later` | yes | The articles kept for later, over all groups |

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
| `413` | `too_large` | More than 99,999 numbers and ranges, more than 10,000 articles marked selected or later, or a body of more than 1 MiB |

After one of these errors nothing is changed.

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

The call has no errors of its own.

## The menu of a group

| Method and path | Session | Purpose |
|---|---|---|
| `GET /readers/api/v1/groups/{group}/menu` | yes | The unread threads of a group |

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

Threads follow `References`, and articles without them join by subject (RFC 5256). Articles that were cancelled, have expired or cannot be read are left out, also if that happens while the menu is made. Asking changes nothing.

Subjects are cut at 200 characters and names at 80, with `…` as the last one. Both are text from strangers, without control characters. Show them as text and never as HTML, and keep each inside its own element with the direction isolated (`<bdi>`), since they can have characters that change the direction of writing.

| Option | Meaning |
|---|---|
| `newest=500` | At most so many articles, the newest by number: 1 to 5,000. Without it 5,000. |
| `since=2026-12-16T08:00:00Z` | Of these, only those whose `date` is at this time (RFC 3339) or later. A plus sign in the time is written `%2B`. |
| `all=1` | Read articles too. They count for `newest`, but not for `olderUnread`. |

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | An option is unknown, is there twice, or has an invalid value. The text says which. |
| `404` | `not_found` | The group does not exist, or the account may not see it |

## Sessions

The cookie is named `__Secure-gonn-session` and has the attributes `HttpOnly`, `Secure`, `SameSite=Strict` and `Path=/readers/`. It holds the account ID and a random secret of 256 bits. gonn keeps only the SHA-256 of the secret, in the user's database. So a session survives a restart of gonn.

A session ends

- when the user logs out,
- after 30 days without use. gonn writes the time of use at most once an hour, so it can be up to an hour less,
- with the next request after the account was disabled or removed, or got a new password. It does not come back when the account is enabled again after that request,
- when the account has 50 sessions and starts one more. The one unused for the longest time ends.

A session works only here, and not for NNTP. A request with two cookies of this name is refused, since one of them is not gonn's.

## Requests

- `POST` and `PUT` need `Content-Type: application/json`. A body has at most 1 MiB, unless the call says otherwise, and holds one JSON value. Unknown fields are refused.
- A request that changes something is refused when it comes from another site. gonn looks at `Sec-Fetch-Site`, or compares `Origin` with `Host`. Requests without these headers, such as from `curl`, are not from a browser and are accepted.
- Every reply has `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`, unless the call says otherwise.

## Errors

An error has one form. `code` stays the same between versions. `text` is for people and may change.

```json
{"error": {"code": "no_session", "text": "Log in first."}}
```

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | The body is not the JSON the call takes. The text says what is wrong. |
| `400` | `unknown_charset` | gonn does not know the character set in `?charset=` |
| `400` | `not_an_image` | `?inline=1` for an attachment that is not an image to show |
| `401` | `no_session` | No cookie, or its session has ended |
| `401` | `login_failed` | Unknown username, wrong password, or disabled account |
| `403` | `other_site` | A changing request from another site |
| `404` | `not_found` | It does not exist, is gone, or the account may not see it. The reply does not tell which. Also an unknown path. |
| `405` | `wrong_method` | `Allow` has the methods the path takes |
| `413` | `too_large` | The body is too large |
| `415` | `not_json` | The content type is missing or not JSON |
| `429` | `locked_out` | The client's address is locked out after failed logins. `Retry-After` has the length of a lockout in seconds. |
| `500` | `internal` | An error of the server, or the user's database is damaged. The log has the cause. |
| `503` | `unavailable` | No password check slot was free within `web.login-wait`, or gonn is stopping. Try again after `Retry-After`. |

## Example

```sh
api=https://news.example.net:8443/readers/api/v1
curl -c cookies.txt -H 'Content-Type: application/json' --data @login.json "$api/session"
curl -b cookies.txt "$api/session"
curl -b cookies.txt "$api/groups/local.open/articles/2"
curl -b cookies.txt "$api/articles/%3Canswer%40example.net%3E"
curl -b cookies.txt -O -J "$api/groups/local.open/articles/2/parts/3"
curl -b cookies.txt -X DELETE "$api/session"
```

`login.json` holds the username and password, so that they are not in the shell's history. Whoever has `cookies.txt` is logged in. For a self-signed site certificate, add `--cacert cert.pem`.

## See also

- [`site.yaml`: behind a reverse proxy](site-yaml.md#behind-a-reverse-proxy)
- [Management API reference](management-api.md), for the listener and the peers' interface
