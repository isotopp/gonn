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
