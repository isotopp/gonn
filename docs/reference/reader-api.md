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
| `subject` | Decoded, at most 500 bytes. Empty without one. |
| `from` | The author's name, or the address if there is no name, at most 500 bytes. The sender chooses it, so it proves nothing. |
| `date` | When the article was written, as the sender says. `null` if it cannot be read. |
| `bidi` | `true` if the subject or the name has characters that change the direction of writing. The app must keep their effect inside. Otherwise the field is missing. |
| `since` | When it was marked |
| `more` | The list was cut off: it has at most 500 articles, and gonn tries at most 10,000 marks for them. Older ones come up when newer ones are read. |

The call has no errors of its own.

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
