# Reader API reference

The web newsreader talks to gonn through this interface: JSON over HTTPS, below `/readers/api/v1/` on the management listener. It is there while [`web.enabled` and `web.readers`](site-yaml.md#web-service) are on; otherwise every path answers `404`. `reader.enabled` switches only the NNTP service for newsreaders, so an account works for whichever of the two is on.

So far it has the calls for the session. The calls to read and post follow.

## Calls

| Method and path | Session | Purpose |
|---|---|---|
| `POST /readers/api/v1/session` | no | Log in with a reader account |
| `GET /readers/api/v1/session` | yes | Who is logged in |
| `DELETE /readers/api/v1/session` | yes | Log out |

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
curl -b cookies.txt -X DELETE "$api/session"
```

`login.json` holds the username and password, so that they are not in the shell's history. Whoever has `cookies.txt` is logged in. For a self-signed site certificate, add `--cacert cert.pem`.

## See also

- [`site.yaml`: behind a reverse proxy](site-yaml.md#behind-a-reverse-proxy)
- [Management API reference](management-api.md), for the listener and the peers' interface
