# Reader API reference

This is the interface behind the newsreader in the browser: JSON over HTTPS, below `/readers/api/v1/` on the [management listener](management-api.md#listener). gonn's own newsreader at `/readers/` uses it. You can use it with `curl` or a program of your own as well. [Chapter 10 of the handbook](../handbook/10-readers.md#the-web-interface-for-readers) says how to switch it on. The calls are there while [`web.enabled` and `web.readers`](site-yaml.md#web-service) are on; otherwise every path answers `404`. `reader.enabled` switches only NNTP.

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
| [`GET /search`](#get-search) | Find articles by subject and author, over all groups |
| [`GET /groups/{group}/articles/{number}/thread`](#get-groupsgrouparticlesnumberthread) | The whole thread of an article, read parts included |
| [`GET /groups/{group}/articles/{number}`](#get-groupsgrouparticlesnumber) | An article, decoded |
| [`GET /articles/{message-id}`](#get-articlesmessage-id) | The same by its Message-ID |
| [`GET /groups/{group}/articles/{number}/parts/{part}`](#get-groupsgrouparticlesnumberpartspart) | An attachment |
| [`GET /groups/{group}/articles/{number}/source`](#get-groupsgrouparticlesnumbersource) | The article as it is stored |
| [`POST /articles`](#post-articles) | Post an article or an answer |
| [`POST /articles/cancel`](#post-articlescancel) | Cancel an own article |
| [`POST /marks`](#post-marks) | Make articles of a group read, unread, selected or later |
| [`GET /later`](#get-later) | The articles kept for later, over all groups |
| [`GET /rules`](#get-rules) | The user's rules, which select and hide threads and authors |
| [`POST /rules`](#post-rules) | Add a rule |
| [`PUT /rules/{id}`](#put-rulesid) | Replace a rule |
| [`DELETE /rules/{id}`](#delete-rulesid) | Delete a rule |
| [`GET /settings`](#get-settings) | The user's settings |
| [`PUT /settings`](#put-settings) | Change some of the user's settings |

The examples below are laid out to be read. gonn sends an answer on one line, and writes `<`, `>` and `&` in it as `\u003c`, `\u003e` and `\u0026`. Each example stands for itself: article 2 of one need not be article 2 of the next. [A visit with `curl`](#a-visit-with-curl) at the end shows the calls together.

## Versions

The `v1` in the path is the version of this interface. What works in `v1` goes on working. Only additions come to it:

- a new call,
- a new field in an answer,
- a new field in a request that may be left out, which then means what it meant before,
- a new error `code` for a case that could not occur before,
- a higher limit.

**So a client must ignore fields that it does not know in answers.** An error with an unknown `code` means what its status says. gonn itself refuses fields that it does not know in requests.

Any other change, such as another name, type or meaning of a field, gets a new version under its own path. The old version then works as before beside the new one, until a release removes it.

## Requests

- `POST` and `PUT` need `Content-Type: application/json`. A body has at most 1 MiB, unless the call says otherwise, and holds one JSON value. Unknown fields are refused.
- A request that changes something is refused when it comes from another site. gonn looks at `Sec-Fetch-Site`, or compares `Origin` with `Host`. Requests without these headers, such as from `curl`, are not from a browser and are accepted.
- `HEAD` works wherever `GET` does.
- Every reply has these headers, unless the call says otherwise: `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` and `Cross-Origin-Resource-Policy: same-origin`. Opened as a page, a reply runs and loads nothing, and pages of other origins cannot embed it.

**Text from strangers.** Subjects, names, header fields and the text of articles are whatever their senders wrote. gonn decodes them and removes control characters, but a `<` in them is only a character. Show them as text and never as HTML. They can also have characters that change the direction of writing: keep each inside its own element with the direction isolated (`<bdi>`).

## Limits

| Limit | Value | Beyond it |
|---|---|---|
| Requests of a user at once, over all his devices | 8 | `429` `too_many_requests` |
| Requests of a user at once, with those whose replies are still being sent | 32 | `429` `too_many_requests` |
| Requests of all users at once | 64 | `503` `busy` |
| The same, for a user who has a request running | 32 | `503` `busy` |
| [Searches](#search) of a user at once, together with `XPAT` and [long ranges](nntp-responses.md#long-ranges) over NNTP | 1 | It waits up to 10 s, then `503` `busy` |
| Searches of all users at once, together with `XPAT` | 4 | The same |
| Size of a body | 1 MiB, unless the call says otherwise | `413` `too_large` |
| Time to send a request | 15 s | The connection ends, or the reply is an error |
| Time to take each 16 KiB of a reply | 15 s | The reply is cut off |

A request counts for its user from the moment its session is found valid, also while its body arrives, and for the site once the body is there. It counts for neither once its answer is ready, except among the 32 of its user. A request without a session and a login do not count.

The second half of the 64 is for users who have no request running, so a few who ask without a pause cannot keep the others out.

gonn refuses a request over the limit at once and does nothing of what it asked. `Retry-After` is 1 second. So an app can send the same request again, also one that changes something.

**What an app should do.** A browser sends many requests at once over HTTP/2, for example when the images of an article load, and does not repeat an `<img>` that got `429` or `503`. An app should therefore

- have at most 4 requests for attachments on their way, and load the next one when one is done, or only those on the screen. This leaves places for what the user does next, and for his other devices,
- wait for the answer to `POST /marks` before it sends the next one. They are carried out one after the other anyway,
- after `429` or `503`, wait for `Retry-After` and a little longer each time, and stop after a few attempts.

A large attachment on a slow line may take minutes. It is cut off only when nothing moves for 15 s.

## Errors

An error has one form. `code` stays the same within a [version](#versions). `text` is for people and may change.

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
| `409` | `too_many_rules` | The user has 1,000 [rules](#post-rules) already |
| `409` | `key_used`, `unconfirmed` | A post [sent again](#sending-a-post-again) |
| `409` | `group_needed` | A [search](#without-the-header-file) can cover only one group now |
| `413` | `too_large` | The body is too large, or has more than the call takes |
| `415` | `not_json` | The content type is missing or not JSON |
| `429` | `post_limit` | The account has reached a limit of posts per hour |
| `429` | `locked_out` | The client's address is locked out after failed logins. `Retry-After` has the length of a lockout in seconds. |
| `429` | `too_many_requests` | The user has [too many requests at once](#limits) |
| `500` | `internal` | An error of the server, or the user's database is damaged. The log has the cause. |
| `503` | `mail_failed` | The mail server for posts to moderators does not work now |
| `503` | `unavailable` | When posting, such as on a full disk. At a login, no password check slot was free within `web.login-wait`. At any call, gonn is stopping. Try again after `Retry-After`. |
| `503` | `busy` | The site has [too many requests at once](#limits), or a [search](#search) waited 10 s for others |

Every call can get `500` and `503`, every one but the login `no_session` and `too_many_requests`, and every one with a body `bad_request`, `too_large` and `not_json`. The calls below name only what they add to this. After an error nothing is changed, with exceptions at [`POST /marks`](#post-marks) and [`POST /articles`](#sending-a-post-again).

## Sessions

### `POST /session`

```json
{"username": "alice", "password": "correct horse"}
```

The username and password are those of the reader account. The body has at most 16 KiB. The reply sets the session's cookie and has the same body as `GET /session`. A login always starts a new session.

Failed logins count together with those on NNTP and in the peers' app, with the same waits and lockouts ([failed logins](../handbook/15-security.md#failed-logins-and-the-lockout)). An unknown username, a disabled account and a wrong password get the same reply, `401` `login_failed`, after the same time. An address that is locked out gets `429` `locked_out`. The log names the service `web-reader`.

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
- when the account is disabled or removed, or gets a new password. It does not come back when the account is enabled again,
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
| `posting` | `open`: posts appear directly. `moderated`: gonn mails them to the moderators. `closed`: the group is moderated and gonn cannot mail posts, so only the moderators can post; or it is a [control group](../handbook/07-groups.md#the-control-groups), where nobody can. |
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
  "through": 6,
  "olderUnread": 0,
  "hidden": 1,
  "hiddenArticles": [[6, 6]],
  "threads": [
    {
      "root": "<tea@example.net>",
      "subject": "Re: Tee für alle",
      "startMissing": true,
      "older": 1,
      "why": {"rule": 1},
      "articles": [
        {"number": 2, "from": "T. Person", "date": "2026-12-16T08:10:00Z", "lines": 1, "depth": 0, "state": "selected"},
        {"number": 4, "from": "Jürgen", "date": "2026-12-16T09:00:00Z", "lines": 2, "depth": 1, "state": "selected", "why": {"rule": 1}}
      ]
    },
    {
      "root": "<go@example.net>",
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
| `hidden` | How many threads are not shown because [rules](#rules) hid all their articles |
| `hiddenArticles` | The unread articles that rules hid, also single ones in threads that are shown, as ranges `[first, last]`. Send them as `read` with the others to [finish the group](#hidden-articles). |
| `threads` | In the order of their oldest article in the answer. Empty if there is nothing to show. |

Each thread has

| Field | Meaning |
|---|---|
| `root` | The Message-ID of the article the thread began with, as far as the references tell. It is the `value` for a [rule](#post-rules) about the thread. |
| `subject` | The decoded subject of the first article in `articles`, with its "Re:" |
| `startMissing` | `true` if the thread began with an article that is not in the answer: it was read, was hidden, is older than the options allow, or is not here. Left out otherwise. |
| `older` | How many articles that those in `articles` name in `References`, or `In-Reply-To` without it, are in this group but not in the answer. Left out if there are none. With `startMissing` and no `older`, nothing of the beginning is here. Read answers that no article in the menu refers to are not counted. |
| `why` | Why articles of the thread are selected: the `why` of the first of them that a rule or a reply selected. If all are hidden, with `show=hidden`, that of the first article. Left out if there is no such article. |
| `articles` | In reading order: each before its answers |

and each article

| Field | Meaning |
|---|---|
| `number` | Its number in this group |
| `from` | The author's name, or the address if there is none. If the name has an `@` and so looks like an address, the whole decoded `From` field. |
| `date` | When it was sent, in UTC. `Date` can be any date if the article has an `Injection-Date`. So `Injection-Date` is used instead if `Date` is more than a day later, or before 1970. |
| `lines` | The lines of the body as it is stored, attachments included |
| `depth` | How many articles in the answer are above it. If the article it answers is missing, the nearest one above that counts. |
| `state` | `unread`, `selected`, `later`, or with `all=1` also `read`. A selected article was marked by the user, or was selected now, and then it has `why`. |
| `why` | Why it is selected or hidden, if the user did not mark it himself. `{"rule": 12}` names the rule. `{"answersOwn": true}` means that it [answers a post of the user](#replies-to-the-users-own-posts); it can have both. |
| `hidden` | `true` for an article that a rule hides. Only with `show=hidden`; left out otherwise. |

Threads follow `References`, and articles without them join by subject (RFC 5256). Articles that were cancelled, have expired or cannot be read are left out, also if that happens while the menu is made. The cancel of an article is an article too, with the subject `cmsg cancel` and the Message-ID, but it is in the group `control.cancel` and not in the menu of the article's group. Subjects are cut at 200 characters and names at 80, with `…` as the last one. Asking changes nothing.

| Option | Meaning |
|---|---|
| `newest=500` | At most so many articles, the newest by number: 1 to 5,000. Without it 5,000. |
| `since=2026-12-16T08:00:00Z` | Of these, only those whose `date` is at this time (RFC 3339) or later. A plus sign in the time is written `%2B`. |
| `all=1` | Read articles too. They count for `newest`, but not for `olderUnread`. |
| `show=hidden` | What the rules hide is in its place too, with `hidden` and `why`. The fields `hidden` and `hiddenArticles` of the menu stay the same. |

Hidden articles count for `newest`, and those left out by the options are not in `hiddenArticles`.

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | An option is unknown, is there twice, or has an invalid value |
| `404` | `not_found` | The group does not exist, or the account may not see it |

## Search

gonn keeps a [file with the subjects and authors](site-yaml.md#search) of all articles, the header file, and searches it. An article can be found about a second after it was filed. A user has one search at a time, on all his devices and over NNTP together. A call for a thread counts as one. Further ones wait. When the client closes the connection, its search ends, so an app should cancel a search that the user no longer wants.

### `GET /search`

For example `/search?subject=helm&count=2`:

```json
{
  "hits": [
    {
      "group": "local.talk",
      "number": 3,
      "groups": [{"group": "local.talk", "number": 3}, {"group": "local.other", "number": 1}],
      "messageId": "<answer@example.net>",
      "subject": "Re: Fahrradhelm für Kinder",
      "from": "T. Person",
      "date": "2026-12-16T11:00:00Z",
      "lines": 2,
      "state": "unread"
    },
    {
      "group": "local.talk",
      "number": 2,
      "groups": [{"group": "local.talk", "number": 2}],
      "messageId": "<helmet@example.net>",
      "subject": "Fahrradhelm für Kinder",
      "from": "Jürgen",
      "date": "2026-12-16T11:00:00Z",
      "lines": 1,
      "state": "read"
    }
  ],
  "next": "ymIDaj2rCX86f6RtwmrXtg"
}
```

The hits come in the order in which gonn filed the articles, the last one first. That is nearly the order of their `date`, but an article can arrive late.

| Option | Meaning |
|---|---|
| `subject=red helmet` | Words that must be in the subject |
| `author=anna` | Words that must be in the author's name or address |
| `groups=comp.lang.*,!comp.lang.c` | The groups to search, as a pattern like that of a [rule](#get-rules), of at most 500 characters. Without it, all that the account may see. |
| `first=2026-12-01` | Only articles whose `date` is on this day or later |
| `last=2026-12-16` | Only articles whose `date` is on this day or earlier |
| `count=20` | At most so many hits: 1 to 100. Without it 50. |
| `page=…` | The page after another one: the `next` of its answer, with the same other options |

All options may be left out, or be empty except for `count` and `page`, but one of `subject` and `author` must have a word. A list of all articles is what the [menu](#the-menu-of-a-group) is for.

**Words.** An app can send what the user typed. Blanks separate words, and all words must be there, in any order. Quotes make a phrase: `"red helmet"` must be there as it is, with one blank or several. A quote always begins or ends a phrase and cannot be searched for, and the last phrase needs no closing quote. The curved quotes that phones write count too. Words match also inside words, whatever the case and accents: `helm` finds `Fahrradhelm`, and `gruße` finds `Grüße`, as `grusse` does. The headers are decoded before. Only subject and author are searched, not the text. Each of the two options has at most 500 bytes, and both together have at most 20 words.

**Days** are days in UTC. An app whose user lives elsewhere adds the zone: `first=2026-12-16%2B01:00` begins at midnight an hour east. A plus sign is written `%2B`.

| Field | Meaning |
|---|---|
| `group`, `number` | Where to open the article: in a group of the pattern `groups`, if possible one that the user subscribes to |
| `groups` | All groups of the article that the account may see |
| `subject`, `from`, `date`, `lines` | As in the [menu of a group](#the-menu-of-a-group) |
| `state` | `unread`, `selected`, `later` or `read`, as the user marked it in `group`. [Rules](#rules) neither hide nor select anything here. |
| `next` | The option `page` for the next page. `null` after the last one. It means nothing to a client, and works only for this account. |
| `onlyGroup` | Only [without the header file](#without-the-header-file) |

**Only `next` tells whether there is more.** Articles that were cancelled, have expired or cannot be read are left out, and others take their place. Only if gonn can read none of many is the answer `500` `internal`. If gonn meets thousands of those, a page can have fewer hits than `count`, or none, and still a `next`. Articles that arrive between two pages do not move the hits of the next one. A new search shows them.

Groups that the account may not see are in no hit. A pattern that covers only such groups gets the same empty answer as one that covers none.

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | An option is unknown, is there twice, or has an invalid value; there is no word, or one with nothing but accents; or `page` is from a search with other options |
| `409` | `group_needed` | See below |

#### Without the header file

The operator can [switch the file off](site-yaml.md#search). gonn also has none while it makes the first one of a site, or replaces one that it cannot use, which can take minutes. Meanwhile a search reads the articles themselves, and covers one group only. If `groups` covers more, the answer is `409` `group_needed`. An app can then ask the user for a group.

Such an answer has the field `onlyGroup` with the name of the group. The hits are the same as with the file. gonn reads at most about 50,000 articles for a page, so in a large group pages with few hits are more common. A search that began so goes on so, and one that began with the file goes on in this way if it covers one group.

### `GET /groups/{group}/articles/{number}/thread`

```json
{
  "thread": {
    "root": "<tea@example.net>",
    "subject": "Re: Tea",
    "articles": [
      {"group": "local.talk", "number": 1, "messageId": "<tea@example.net>", "from": "Anna Sample", "date": "2026-12-16T11:00:00Z", "lines": 1, "depth": 0, "state": "read"},
      {"group": "local.talk", "number": 3, "messageId": "<green@example.net>", "from": "Anna Sample", "date": "2026-12-16T11:02:00Z", "lines": 1, "depth": 1, "state": "read"},
      {"group": "local.other", "number": 2, "messageId": "<moved@example.net>", "from": "Anna Sample", "date": "2026-12-16T11:03:00Z", "lines": 1, "depth": 2, "state": "unread"},
      {"group": "local.talk", "number": 4, "messageId": "<black@example.net>", "from": "Anna Sample", "date": "2026-12-16T11:04:00Z", "lines": 1, "depth": 1, "state": "later"}
    ]
  },
  "more": false
}
```

`thread` has the form of a thread in a [menu](#the-menu-of-a-group), and `root`, `subject`, `startMissing`, `from`, `date`, `lines` and `depth` mean the same. These differ:

| Field | Meaning |
|---|---|
| `group`, `number` | Of each article, as a thread can go over several groups: the group of the path if the article is there too, or else another one, if possible one that the user subscribes to |
| `messageId` | The article's Message-ID |
| `state` | `unread`, `selected`, `later` or `read`, as the user marked it in `group`. Rules do not count here, and hide nothing. |
| `more` | `true` if the thread has more than 1,000 articles, or if gonn stopped looking for more after about 10 seconds, or at 5,000 articles. Then the answer has the article itself, those above it, and those nearest to them. Only a long thread whose articles nearly all arrived before the one that they answer takes so long. |
| `onlyGroup` | Only [without the header file](#without-the-header-file). The answers below were then looked for only in this group, among the 5,000 numbers around the article. |

The articles above are those that `References` names, or `In-Reply-To` without it, and what these name in turn. Below come all answers to any of them, and the answers to those. An answer to an article that is not here is found only if the article asked for, or one above it, names the missing one. Unlike in a menu, a common subject alone joins nothing. An article in no group that the account may see counts as one that is not here.

It answers `404` `not_found` as [the call for the article](#get-groupsgrouparticlesnumber) does.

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
| `level` | The level of a quotation, from 1 to 100. Further marks stay in `text`. Articles from other sites can have more levels than gonn takes in [a post](#post-articles). |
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

The body may have twice the size of the largest article and 64 KiB more, since JSON needs more room. The finished article must fit in [`articles.max-bytes`](site-yaml.md#articles), 128 KiB by default.

**Before the user answers,** show him where the post goes. `Followup-To` is in the `headers` of the [article](#get-groupsgrouparticlesnumber). If it is `poster`, the author wants mail: without `groups`, gonn then refuses the post with `answer_by_mail`.

```json
{"messageId": "<lraeopevyfu5ximbuhghkmbudmo46lvx@news.example>", "result": "filed"}
```

| `result` | Meaning |
|---|---|
| `filed` | The article is on gonn's disk and can be read |
| `mailed` | A group is moderated, and the mail server has taken the post for its moderator. The article appears under this Message-ID if he approves it. |

**What gonn writes.** `From` is the user's [`post-identity`](#put-settings). `References` has those of the answered article and its Message-ID; if the field would have more than 998 characters, IDs after the first one are left out (RFC 5537 section 3.4.4). `User-Agent` is `gonn (https://github.com/isotopp/gonn)`, without a version. `From` and `Subject` get encoded words if they need them. No field can add another one or a second address.

**What becomes of the text.** It is sent as `text/plain; charset=utf-8; format=flowed`. Each line of `text` is a paragraph: gonn folds long ones so that all newsreaders can show them, and newsreaders that know the format join them again. Lines of up to 80 characters below the last line `-- `, the signature, stay whole. gonn adds no signature itself: it is a part of `text`. [Reading the article](#get-groupsgrouparticlesnumber) gives the same text, with these exceptions:

- Blanks at the end of a line and control characters other than tabs are taken out. A line `-- ` with its blank starts the signature.
- `>` at the start of a line marks a quotation, with or without a blank after it: `> > text` and `>> text` are both level 2. A post with more than eight levels is refused with `post_refused`.

The article is 8-bit. It is quoted-printable if a word is too long for a line of 998 bytes, or if a text that is not ASCII goes to a moderator, since not all mail servers take 8-bit text.

#### Errors of a post

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | The key, subject, text or groups are missing or not valid. The text says which. |
| `403` | `no_post_identity` | The user has not set [`post-identity`](#put-settings) |
| `403` | `group_refused` | A group does not exist, or the account may not use it. The text names the group, but not which of the two it is. |
| `403` | `answer_by_mail` | See above |
| `403` | `post_refused` | Any other rule of the site, [the spam filter](nntp-responses.md#posts-and-the-spam-filter) included. The text has the reason, in the words of NNTP. |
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

Posts a cancel for an article that the account posted here, over the web or NNTP. The cancel is an ordinary control article that names the groups of the original and is filed in `control.cancel`, with its `From` and the key to its `Cancel-Lock`, so that other sites accept it too. The reply is `204`. It counts for the limits per hour. Sent again, it gets the same reply, and there is still only one cancel.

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

## Rules

A rule selects or hides articles, by thread, subject or author. Rules are applied when a [menu](#the-menu-of-a-group) is made. They store no marks, so a new, changed or deleted rule counts with the next menu, also for articles that are here already.

### `GET /rules`

```json
{
  "rules": [
    {"id": 1, "effect": "select", "field": "thread", "value": "<tea@example.net>", "groups": "local.talk", "expires": null},
    {"id": 2, "effect": "hide", "field": "subject", "value": "Make money fast", "groups": "*", "expires": null},
    {"id": 3, "effect": "hide", "field": "author", "value": "Loud@example.com", "groups": "local.*,!local.test", "expires": "2027-01-15T00:00:00Z"}
  ]
}
```

They come in the order in which they were added.

| Field | Meaning |
|---|---|
| `id` | Names the rule in paths and in `why`. No later rule gets the ID of a deleted one. |
| `effect` | `select` or `hide` |
| `field` | What is compared with `value`: `thread`, `subject` or `author` |
| `value` | See below |
| `groups` | The groups the rule holds in, as a pattern like that of an account: names, hierarchies such as `comp.lang.*`, `*` for all, with commas between them, and `!` to leave some out. The most specific one counts. |
| `expires` | When the rule ends, in whole seconds. `null` for never. |

An expired rule has no effect. It stays in the list for 30 days and is then deleted.

### `POST /rules`

```json
{"effect": "hide", "field": "author", "value": "Max Loud <Loud@example.com>", "groups": "local.*,!local.test", "expires": "2027-01-15T00:00:00Z"}
```

The answer is the rule as gonn keeps it:

```json
{"id": 3, "effect": "hide", "field": "author", "value": "Loud@example.com", "groups": "local.*,!local.test", "expires": "2027-01-15T00:00:00Z"}
```

`expires` can be missing; all other fields are needed. A rule that differs from a present one only in `expires` is not added. The present one gets the new end, so the call can be sent again after a lost answer.

| `field` | `value` | Matches |
|---|---|---|
| `thread` | A Message-ID with its brackets: the `root` of a thread in the menu | The whole thread, also what arrives later. gonn compares the root, the roots of threads joined to it by their subject, the first article that the menu has of it, and what that article names as its beginning. A reply that names only the article it answers, and not the beginning, is missed if that article is not in the menu any more. |
| `subject` | A subject, which can have "Re:" and can be one that a menu has cut off | Each article with the same base subject: without "Re:", "Aw:", "Fwd:" and labels in brackets before it. Case does not matter. The first 150 characters count. |
| `author` | An address, or a whole `From` field with one, of which the address is kept | Each article whose first author has this address. Case does not matter, and neither does the name. A menu shows only names; the address is in the `From` header of the [article](#get-groupsgrouparticlesnumber). |

gonn compares whole values and never parts of them.

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | A field is missing or not as above, `expires` is not in the future, or `groups` is not valid, selects no group, or has more than 500 characters |
| `409` | `too_many_rules` | The user has 1,000 rules already. Expired ones count until they are deleted. |

A pattern may name groups that do not exist or that the account may not see. The answer is the same for all, so it tells nothing about them.

### `PUT /rules/{id}`

Replaces the rule. The body and the answer are those of `POST /rules`. If there is no rule with this ID, the answer is `404` `not_found`.

### `DELETE /rules/{id}`

The reply is `204`, or `404` `not_found` if there is no rule with this ID.

### Which one wins

For each article, the first of these counts:

1. **What the user marked himself.** An article marked selected or later is never hidden, and a rule does not change its mark.
2. **What selects:** a rule, or that it answers a post of the user. An answer by an author whom a rule hides needs a rule to be selected.
3. **What hides.**

So selecting beats hiding. A rule that hides is often broad, and one that selects is its exception: hide a noisy thread, but not what one author writes in it. And an article shown by mistake costs a glance, while one hidden by mistake is never noticed.

If several rules select an article, `why` names one for the thread before one for the subject and one for the author, and the oldest of each kind. The same holds for rules that hide.

Rules leave read articles read: with `all=1` they are not selected again, but a rule hides them as it hides others. An article that a rule selects is selected in each menu until it is read. `unread` in `POST /marks` does not change that.

### Hidden articles

A rule does not mark anything read. Hidden articles count in `unread` of [`GET /groups`](#get-groups), and come back when the rule ends or is deleted. They become read when the app finishes the group: it sends the ranges of `hiddenArticles` together with the articles the user saw, as `read` in [`POST /marks`](#post-marks).

In a thread of which only some articles are hidden, the others keep their order, and `depth` counts only those that are shown. The hidden ones count in `older` if the others refer to them.

### Replies to the user's own posts

An article that answers a post of the user directly is selected without a rule. Which article it answers is what `answers` says in the [article](#get-groupsgrouparticlesnumber). The user's own answers to himself are not selected. Nor are those of an author whom a rule hides: they stay hidden. Rules that hide a thread or a subject do not hide such an answer.

gonn notes the Message-ID of each post of the account in the user's database when it is posted, here or over NNTP, also one that goes to a moderator. The limits:

- The newest 2,000 posts are noted.
- Posts from before the account's first login here are not known, nor those made at another server.
- If the database cannot be written within five seconds, the post goes out without the note.
- `References` is written by strangers. Who puts the Message-ID of the user's post last into it gets this one article selected, also in a thread that a rule hides. A rule for the author stops it.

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
| `address` | A plain address in ASCII, such as `alice@example.net`: at most 254 characters, 64 of them before the `@`. The domain may be a short host name, as in `joe@intranet`. A dot cannot be first, last or next to another, on either side of the `@`, and no part of the domain begins or ends with a hyphen or has more than 63 characters. Quoted local parts and IP addresses as the domain are refused, and a domain with other letters needs its `xn--` form. gonn does not check that the address exists. |

| Status | `code` | Cause |
|---|---|---|
| `400` | `bad_request` | The body is no JSON object, or `post-identity` breaks a rule |
| `413` | `too_large` | All names and values together would have more than 64 KiB |

## A visit with `curl`

This visit posts two articles and cancels them, so take a group for tests. It needs an account that may post there, and works in Bash and zsh.

Go to a new directory that only you can read, and write the file `login.json` there with an editor, so that your password is not in the shell's history. It is the body of [`POST /session`](#post-session):

```sh
cd "$(mktemp -d)"
```

Set the address of your site and the group. If the site's certificate is self-signed, also `export CURL_CA_BUNDLE=` with a copy of it (`tls/cert.pem` in the site directory).

```sh
api=https://news.example.net:8443/readers/api/v1
group=local.test
```

Log in. The first line makes a command `call` that sends the cookie. Whoever has `cookies.txt` is logged in.

```sh
call() { curl -sS -b cookies.txt -H 'Content-Type: application/json' "$@"; }
curl -sS -c cookies.txt -H 'Content-Type: application/json' --data @login.json "$api/session"
```

Look at all groups and subscribe to one. This replaces the whole list of subscriptions, and needs its version:

```sh
call "$api/groups?all=1"
version=$(call "$api/groups" | sed 's/.*"version":"\([0-9a-f]*\)".*/\1/')
call -X PUT --data '{"version": "'$version'", "groups": ["'$group'"]}' "$api/subscriptions"
call "$api/groups"
```

Set your name and address, and post an article. Each post has a random key of its own. The last line takes the Message-ID out of the answer, without its brackets:

```sh
call -X PUT --data '{"post-identity": {"name": "Alice Example", "address": "alice@example.net"}}' "$api/settings"
key=$(openssl rand -hex 16)
call --data '{"key": "'$key'", "groups": ["'$group'"], "subject": "Tea", "text": "Which tea?"}' "$api/articles" | tee post.json
post=$(sed 's/.*"messageId":"\\u003c\(.*\)\\u003e".*/\1/' post.json)
```

Answer it. The answer goes to the same group:

```sh
key=$(openssl rand -hex 16)
call --data '{"key": "'$key'", "answers": "<'$post'>", "subject": "Re: Tea", "text": "> Which tea?\nGreen."}' "$api/articles" | tee answer.json
answer=$(sed 's/.*"messageId":"\\u003c\(.*\)\\u003e".*/\1/' answer.json)
```

Get the menu, with both in one thread, and read the answer by its Message-ID and by its number. In a path, the Message-ID is escaped:

```sh
call "$api/groups/$group/menu" | tee menu.json
call "$api/articles/%3C$(echo "$answer" | sed 's/@/%40/')%3E" | tee article.json
number=$(sed 's/.*"groups":\[{"group":"'$group'","number":\([0-9]*\)}\],"answers".*/\1/' article.json)
call "$api/groups/$group/articles/$number"
```

Make everything in the menu read, but keep the answer for later:

```sh
through=$(sed 's/.*"through":\([0-9]*\).*/\1/' menu.json)
call --data '{"group": "'$group'", "read": [[1, '$through']], "later": ['$number']}' "$api/marks"
call "$api/later"
```

Cancel both posts. A cancelled article is gone:

```sh
call --data '{"messageId": "<'$answer'>"}' "$api/articles/cancel"
call --data '{"messageId": "<'$post'>"}' "$api/articles/cancel"
call "$api/groups/$group/articles/$number"
```

Log out:

```sh
call -X DELETE "$api/session"
rm cookies.txt login.json
```

An attachment has a number in `parts` of its article. This saves part 3 of article 2 under the name it has; without `--fail`, an error would be saved as a file:

```sh
call --fail -O -J "$api/groups/$group/articles/2/parts/3"
```

## See also

- [Handbook: the web interface for readers](../handbook/10-readers.md#the-web-interface-for-readers), and [behind a reverse proxy](../handbook/05-configuration.md#behind-a-reverse-proxy)
- [Management API reference](management-api.md), for the listener and the peers' interface
