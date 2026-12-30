# Management HTTPS API reference

The management listener serves the peers' subscription app and its API, the newsreader, the handbooks, and optionally authenticated Prometheus metrics. [Chapter 9](../handbook/09-subscriptions.md#letting-the-peer-manage-its-own-request) of the handbook says how to offer the subscription part, and the [client guide](../peer/client/README.md) how to write a program for it. This page lists every endpoint and response.

## Listener

| Setting | Default | Notes |
|---|---|---|
| `web.enabled` | `false` | Turning it off closes the listener and rejects requests still in progress at their next check. |
| `web.address` | `127.0.0.1:8443` | Host and port. Use `[::]:8443` for all addresses. |
| `web.peers` | `true` | Offers the subscription app and its API at `/peers/`. Turning it off rejects requests still in progress at their next check. |
| `web.readers` | `false` | Offers the newsreader and its [API](reader-api.md) at `/readers/`. |
| `web.admin` | `false` | Offers the [admin interface](#the-admin-interface) at `/admin/`. Turning it off ends its sessions and rejects requests still in progress at their next check. |
| `web.show-version` | `true` | Shows the version of gonn on the welcome page. |
| `web.login-wait` | `20s` | How long a login waits for a password check slot; see [below](#authentication-for-subscription-endpoints). |
| `web.trusted-proxies` | none | Reverse proxies whose `X-Forwarded-For` gives the client's address; see [`site.yaml`](site-yaml.md#behind-a-reverse-proxy). |

The listener serves HTTPS only, with the site's TLS certificate (TLS 1.2 or later), HTTP/1.1 and HTTP/2. A plain HTTP request gets `400`. Timeouts: 5 s to read headers, 15 s to read a request, 60 s idle. A client must take each 16 KiB of a response within 15 s, so a long one may take longer on a slow line, while a client that stops reading is cut off. Headers are limited to 16 KiB.

`gonn stats` shows the bound address as `management HTTPS`.

## Endpoints

| Method and path | Authentication | Purpose |
|---|---|---|
| `GET /` | none | The welcome page: a part with links to the apps that are on, left out if none is, a part with a link to each handbook, and the version of gonn unless `web.show-version` is off |
| `GET /style.css` | none | The stylesheet of that page and of the handbooks |
| `GET /handbooks/` | none | The list of the handbooks (HTML) |
| `GET /handbooks/operator/…` | none | This documentation: pages (HTML), and its pictures and example files |
| `GET /handbooks/peer/…` | none | The [handbook for peers](../peer/README.md), in the same way |
| `GET /handbooks/reader/…` | none | The [handbook for readers](../reader/README.md), in the same way |
| `GET /peers/` | none | Redirects to the current version of the subscription web app, `/peers/v1/` |
| `GET /peers/v1/` | none | The subscription web app, version 1 (HTML) |
| `GET /peers/v1/assets/{name}` | none | Its scripts and styles |
| `GET /peers/api/v1/{peer}/subscription` | peer login | Read a peer's subscription |
| `PUT /peers/api/v1/{peer}/subscription` | peer login | Change the peer's request |
| `GET /readers/` | none | Redirects to the current version of the newsreader, `/readers/v1/` |
| `GET /readers/v1/` | none | The newsreader, version 1 (HTML) |
| `GET /readers/v1/assets/{name}` | none | Its scripts and styles |
| `/readers/api/v1/…` | reader session | The newsreader's calls; see the [reader API reference](reader-api.md) |
| `GET /admin/` | none | Redirects to the current version of the admin app, `/admin/v1/` |
| `GET /admin/v1/` | none | The admin app, version 1 (HTML) |
| `GET /admin/v1/assets/{name}` | none | Its scripts and styles |
| `/admin/api/…` | admin session | The calls of the admin app, [private to it](#the-admin-interface) |
| `GET /metrics` | metrics token | Prometheus metrics. Exists only when `metrics.token-file` is set; otherwise `404`. See [metrics](metrics.md). |

Every path under `/peers/` answers `404` while `web.peers` is off, every path under `/readers/` while `web.readers` is off, and every path under `/admin/` while `web.admin` is off. An app can have several versions side by side. `/peers/`, `/readers/` and `/admin/` lead to the current one, so links and bookmarks should use them. `/peers`, `/readers` and `/admin` do the same, and `/peers/v1`, `/readers/v1` and `/admin/v1` lead to the form with the slash. All these redirects are temporary (`307`, `Cache-Control: no-cache`), so a browser asks again at each visit.

The handbooks have no switch of their own: they are there whenever `web.enabled` is on, for everybody. They are part of the program and show nothing of the site. A page has the path of its Markdown file without `.md`, such as `/handbooks/operator/handbook/05-configuration`, and a `README.md` is the page of its directory. Example files keep their names and are sent as plain text. `/handbooks` and a directory without its last slash redirect like `/peers`. Every other path below `/handbooks/` answers `404`.

A path with `..` in it answers `404` on the whole listener.

The pages and their files load nothing from other hosts and have no inline scripts or styles. They are sent with `X-Content-Type-Options: nosniff` and this `Content-Security-Policy`:

```text
default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'
```

A browser checks the pages, `/style.css` and the files of the handbooks again on each visit (`Cache-Control: no-cache`). Each has a strong `ETag`, so the answer is a short `304` if nothing has changed. It keeps the files under `assets/` for a year, since a changed file gets a new name.

## Versions of the interface

The `v1` in `/peers/api/v1/` is the version of the peers' interface. It has nothing to do with that of the [reader API](reader-api.md#versions), which changes by itself. What works in `v1` goes on working. Only additions come to it:

- a new call,
- a new field in an answer,
- a new field in a request that may be left out, which then means what it meant before,
- a new error for a case that could not occur before,
- a higher limit.

**So a client must ignore fields that it does not know in answers.** gonn itself refuses fields that it does not know in requests.

Any other change, such as another name, type or meaning of a field, or another status or text in the [table of status codes](#status-codes), gets a new version under its own path. The old version then works as before beside the new one, until a release removes it.

`/metrics` has no version, since its format belongs to Prometheus.

## The admin interface

The calls below `/admin/api/` belong to the admin app, which is part of the program. **They have no version, and any release may change or remove them without notice.** Do not write a program for them: for scripts there are the [`gonn` commands](cli.md), some with [JSON output](json-output.md).

An [admin account](cli.md#admin-accounts) logs in with its name and password. Its session ends after an hour without use, after 12 hours in any case, when gonn stops, when `web.admin` is turned off, and at once when the account is disabled, removed or gets another password. An account has at most 20 sessions; one more ends its oldest. A read-only account sees only the statistics: of the peers, their names, which feeds they have, whether these are paused, and the numbers, but no address, login or other setting. No account sees a stored password. Failed logins count together with those of [all other logins](#authentication-for-subscription-endpoints), and are in the log with `service=admin`.

The app lists what needs attention, by the rules of the [example alerts](../handbook/11-monitoring.md#alerts) and with the same limits. It adds free space below twice `disk.min-free`, control messages that wait for review, and unknown groups that wait for a decision. A rule about a time, such as an hour without articles, needs the [history of metrics](metrics.md#the-history-of-metrics) for that time first. A read-only account sees this list too. It has names of peers and buffers, but none of groups, and no text of an error.

The interface does not change every setting. Those that name a file or a program, `mail.server`, `mail.username`, `mail.from` and `web.trusted-proxies` stay with `gonn config set` and `site.yaml`, so that a stolen session gets no further than the news site; gonn refuses them whatever the browser sends. Settings that need a restart stay there too. [`gonn config show --sources --output json`](json-output.md#gonn-config-show) says for each setting whether the web may change it.

Each change that an account makes is in the [journal](cli.md#gonn-admin) under its name. A change that has begun goes on if the browser goes away.

What takes long runs as a job in the background: at most 4 at once, and only one of each kind. A job goes on if the browser goes away, and everybody with full access sees it, and for an hour what became of it. It is in the journal when it ends, under the name of whoever started it, also if somebody stopped it. Expiry and the check of the stores can be stopped. When gonn stops, all jobs end.

## Authentication for subscription endpoints

HTTP Basic, with either:

- the peer's inbound feed username and password, or
- a dedicated management user created with `gonn peer user add <peer> <username>`.

Usernames are unique across all peers. A login can access only the peer it belongs to. Every login with credentials costs one password check, also when the username is unknown, so the reply and its timing do not tell whether a username exists. At most four password checks run at once, for the logins of peers and of web readers together. A further login waits up to 20 seconds (`web.login-wait` in `site.yaml`) for one to finish, and then gets `503` with `Retry-After: 1`.

Failed logins count together with those on NNTP and of web readers. After repeated failures a login is answered only after a wait, and after more the address is locked out ([chapter 15](../handbook/15-security.md#failed-logins-and-the-lockout) of the handbook). It then gets `429` at once, without a password check, with `Retry-After` set to `GONN_LOGIN_LOCKOUT` in seconds, an upper bound on the time left.

Every subscription response carries `Cache-Control: no-store`. A `401` carries `WWW-Authenticate: Basic realm="gonn peer subscriptions", charset="UTF-8"`.

## `GET /peers/api/v1/{peer}/subscription`

Returns `200` with `Content-Type: application/json` and a strong `ETag`:

```json
{
  "allowed": "comp.*,!comp.binaries.*",
  "requested": "comp.lang.*,sci.*",
  "effective": {
    "allowed": "comp.*,!comp.binaries.*",
    "requested": "comp.lang.*,sci.*"
  },
  "effectiveGroups": ["comp.lang.c", "comp.lang.go"]
}
```

(The server sends it on one line.)

| Field | Meaning |
|---|---|
| `allowed` | The operator's limit, from `allowed.yaml` |
| `requested` | The peer's request, from `requested.yaml` |
| `effective.allowed`, `effective.requested` | The patterns in force, from `effective.yaml`. They differ from the fields above only after an unapplied or failed hand edit. |
| `effectiveGroups` | Carried groups matched by both effective patterns, sorted |

The ETag is a SHA-256 of the response body. It changes when any pattern changes or when the catalogue changes which groups are selected.

## `PUT /peers/api/v1/{peer}/subscription`

Request headers:

- `If-Match`: exactly one header, containing the exact quoted ETag from the last `GET`. Weak tags, `*`, and lists are refused.
- `Content-Type: application/json`

Body: a JSON object with exactly one field, at most 64 KiB:

```json
{"requested":"comp.lang.*,sci.math"}
```

On success, the request is saved to `requested.yaml` and `effective.yaml`, applies to articles arriving from then on, and the response is `200` with the new representation and ETag, as for `GET`. The limit cannot be changed through the API.

## Status codes

| Status | Body text | Cause |
|---|---|---|
| `200` | JSON | Success |
| `400` | `Client sent an HTTP request to an HTTPS server.` | Plain HTTP request |
| `400` | `expected a JSON object containing only a requested string` | Malformed body |
| `400` | `requested groups: invalid group pattern "..."` | Invalid pattern |
| `401` | `Authentication required` | Missing or wrong credentials, or the login was removed, or the listener or `web.peers` was turned off during the request |
| `403` | `Forbidden` | The login belongs to another peer |
| `404` | `404 page not found` | Invalid peer name in the path, unknown path, or an app that is off |
| `405` | `method not allowed` | Method other than `GET` or `PUT`; `Allow: GET, PUT` |
| `412` | `reload the subscription before saving` | `If-Match` stale, weak, `*`, a list, or repeated |
| `413` | `http: request body too large` | Body larger than 64 KiB |
| `415` | `Content-Type must be application/json` | Wrong or missing content type |
| `428` | `If-Match is required` | `PUT` without `If-Match` |
| `429` | `Too many failed logins` | The client's address is locked out after repeated failed logins; `Retry-After` gives `GONN_LOGIN_LOCKOUT` in seconds |
| `500` | `Could not process peer subscription` | Server error; logged as `manage peer subscription` |
| `503` | `Authentication temporarily unavailable` | Four password checks were running for the whole time the login waited (`web.login-wait`, 20 seconds by default), or the daemon began to stop while the login waited |
| `503` | `Management service stopping` | Daemon shutting down |

## See also

- [Client guide](../peer/client/README.md): how to use these calls, with examples in `curl` and Python
- [Subscriptions and unsubscriptions](../handbook/09-subscriptions.md)
- [Feed subscription handout](../handouts/peers/feed-subscription.md)
- [Metrics reference](metrics.md)
- [Reader API reference](reader-api.md)
