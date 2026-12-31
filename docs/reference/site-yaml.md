# `site.yaml` reference

`site.yaml` in the site directory holds the site-wide settings. `gonn config show --sources` lists every key below with its value in use, except the [`paths`](#paths) keys. `gonn config show` prints the settings in the form of the file, `paths` included, and leaves out optional keys that are not set. Keys marked **live** can be changed with

```sh
gonn config set --site /var/lib/gonn <key> <value>
```

and take effect at once; `gonn config set --help` lists them. The others are changed by editing the file: **reload** keys with `gonn reload`, **restart** keys with a restart of `gonn serve`. The [runtime settings](#runtime-settings) are restart keys. `config set` refuses a key that is not a setting and a restart key.

Every key outside [`paths`](#paths) also has a variable and a `gonn serve` flag, named like the key: `articles.max-bytes` has `GONN_ARTICLES_MAX_BYTES` and `--articles.max-bytes`. Only the variables of the runtime settings have other names. The flag beats the variable, which beats `site.yaml`, also after a `reload`; `gonn config show` prints the effective values, and `config set` saves the key to the file without making it the value in use while a flag or variable sets it. The [environment variable reference](environment.md) lists the variables.

The file must contain exactly one YAML document. Unknown keys are errors. `config set` saves only the values that changed and keeps comments and key order, writing two-space indentation; it refuses to save over a file that does not parse. A key it adds goes at the end of its section, after the commented-out defaults `init` wrote, which stay. The handbook chapter on [configuration](../handbook/05-configuration.md) explains how changes are applied.

## Example

The file `gonn init` writes. Every setting it does not set appears as a commented-out key with its default, after a line describing it, under its section; a section it leaves out, such as `login`, is commented out as a whole. To set one, remove the `# ` before its key, and before its section line if the section is commented out:

```yaml
version: 3
path-identity: gonn
# Abuse address added to Injection-Info on local posts; empty for none.
# mail-complaints-to: ""
nntp:
  enabled: true
  implicit-tls: 127.0.0.1:1563
  starttls: 127.0.0.1:1119
# transit:
#   # Most CHECK commands awaiting a reply on each streaming connection to a downstream.
#   outbound-window: 256
reader:
  enabled: false
  posts-per-hour: 60
  moderated-posts-per-hour: 10
  # NNTP sessions of one reader account at once.
  # max-sessions-per-account: 16
web:
  enabled: false
  address: 127.0.0.1:8443
  peers: true
  readers: false
  admin: false
  show-version: true
  # How long a web login waits for a password check slot before it gets 503.
  # login-wait: 20s
  # Web connections from one address (IPv6 by /64) at once; loopback and trusted proxies have no such limit.
  # max-connections-per-address: 100
  # Reverse proxies whose X-Forwarded-For gives the client's address, as addresses and networks separated by commas; empty for none.
  # trusted-proxies: ""
search:
  enabled: true
metrics:
  # File holding the bearer token for /metrics on the management listener; empty for none.
  # token-file: ""
  enabled: false
  address: 127.0.0.1:9564
  # How often the article count of each buffer in gonn stats is refreshed.
  # storage-interval: 1m
articles:
  max-bytes: 131072
  history-window: 2160h0m0s
  expire-at: "03:14"
  crosspost-limit: 5
  owner-withdrawal-window: 720h0m0s
  junk: true
  strict-cancels: false
spam:
  exempt-moderated: true
  crosspost: report
  crosspost-limit: 14
  binary: report
  body: report
  body-limit: 5
  body-followup-limit: 10
  sender: report
  sender-limit: 20
  host: report
  host-limit: 20
tls:
  certificate: tls/cert.pem
  key: tls/key.pem
paths:
  storage: storage
  peers: peers
  nnrp: nnrp
  control-socket: run/control.sock
# concurrency:
#   # OS threads running Go code (GOMAXPROCS); defaults to the CPU count or the container's CPU limit.
#   threads:
#   # Articles being filed at once across all transit sessions; defaults to 8 per thread.
#   ingest-workers:
#   # Concurrent NNTP sessions, of peers and readers together.
#   max-sessions: 256
#   # Most article filings that share one commit.
#   write-batch: 256
# sync:
#   # Time between sync rounds.
#   interval: 1s
#   # Bytes written to one buffer since its last sync that start a round early.
#   bytes: 64MiB
#   # Positions reserved ahead of the write position by each cursor update, at most a sixteenth of each buffer.
#   spool-reserve: 64MiB
# disk:
#   # Free space below which admission pauses; 0 turns the check off.
#   min-free: 1GiB
# metadata:
#   # Check both stores for damage at start, every page of metadata.sqlite and every block of articles.pebble. It takes longer as they grow.
#   check-at-start: true
#   # Memory for the tables of the article store; defaults to 16 MiB per thread, at least 256 MiB and at most 1 GiB.
#   article-cache:
# controls:
#   # Check the signatures of control messages, so that genuine ones take effect at once; false to check none.
#   check-signatures: true
#   # Most newgroup, rmgroup and checkgroups control messages pending review.
#   max-pending: 10000
#   # Largest checkgroups body that is listed.
#   checkgroups-max-bytes: 1MiB
#   # Most lines in a checkgroups body that is listed.
#   checkgroups-max-lines: 20000
#   # Most bytes of group lists stored for all pending checkgroups together.
#   max-pending-checkgroups-bytes: 64MiB
# login:
#   # How long an NNTP session may take from connecting to logging in; a reload applies to sessions accepted after it.
#   deadline: 20s
#   # Concurrent NNTP sessions from one address (IPv6 by /64) that have not logged in.
#   max-sessions-per-address: 8
#   # How long a login failure count lasts after its latest failure.
#   window: 10m
#   # Failures of an address or a name after which each further login attempt waits.
#   delay-after: 5
#   # Longest wait before a login attempt.
#   max-delay: 30s
#   # Failures of an address that lock it out; 0 turns the lockout off.
#   lockout-after: 20
#   # How long an address stays locked out.
#   lockout: 15m
# mail:
#   # Mail server to submit to, as host or host:port, port 587 by default; empty turns mail off.
#   server: ""
#   # Login name at the mail server.
#   username: ""
#   # File holding the password for the mail server; private to the daemon user.
#   password-file: ""
#   # This site's own mail address, also the envelope sender of every mail.
#   from: ""
#   # Time limit for submitting one mail, from the wait for a free place to the server's answer.
#   timeout: 30s
#   # PEM certificates to trust for the mail server in place of the system's; empty for the system's.
#   ca-file: ""
```

## Version

`version` is the format of the file, a whole number at the top: `version: 3` in the files this gonn writes. It is not a setting: `gonn config show --sources` does not list it, and `config set` and the variables don't change it. `gonn init` and every save write the current version.

| Version | Format |
|---|---|
| 1 | No `version` key. Separate listeners for transit, `transit.implicit-tls` and `transit.starttls`, and for readers, `reader.implicit-tls` and `reader.starttls`, and `transit.enabled`. |
| 2 | One NNTP listener pair, `nntp.enabled`, `nntp.implicit-tls` and `nntp.starttls`, for peers and readers. `concurrency.max-sessions` counts the sessions of both. |
| 3 | `controls.check-signatures` in place of `controls.gpg`: `off` became `false`, and the name of a program is gone. |

A file without `version` is version 1. `gonn serve` migrates an older file on start: it writes the current version, keeps the original as `site.yaml.v1` or `site.yaml.v2`, by its version, unless that file is there already, and logs each change. `gonn config set` does the same, and `gonn reload` reads an older file as if it had been migrated and writes nothing. A version gonn does not know, or one that is not a whole number, is refused with the version in the message, and nothing changes. The handbook chapter on [upgrading](../handbook/16-upgrading.md#what-happens-on-start) has the details and how to go back.

## Keys

Up to the [runtime settings](#runtime-settings), the Default column gives the value `gonn init` writes. A key left out of the file has the same value, except `nntp.enabled`, which is then `false`; the listener addresses `nntp.implicit-tls`, `nntp.starttls`, `web.address` and `metrics.address`, which are then empty (no listener); and `tls.certificate` and `tls.key`, which are required. `gonn config show --sources` gives the value in use.

### Site

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `path-identity` | Netnews site name | `gonn` | live | This site's name in `Path`, and the domain of generated Message-IDs. Set it to a fully qualified name before exchanging articles. |
| `mail-complaints-to` | mailbox | none | live | Abuse address added to `Injection-Info` on local posts. Empty removes it. |

### NNTP listeners

Peers and readers use the same listeners. A session starts in transit mode, for peers, and `MODE READER` switches it to reader mode.

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `nntp.enabled` | boolean | `true` | live | Accept NNTP connections from peers and readers. |
| `nntp.implicit-tls` | address | `127.0.0.1:1563` | live | Implicit TLS listener. Empty: none. |
| `nntp.starttls` | address | `127.0.0.1:1119` | live | Mandatory STARTTLS listener. Only [legacy peers](cli.md#legacy-peers) may feed on it without TLS. Empty: none. |

When enabled, at least one address is required. `transit.outbound-window` is a [runtime setting](#runtime-settings).

The keys `transit.enabled`, `transit.implicit-tls`, `transit.starttls`, `reader.implicit-tls` and `reader.starttls` are gone. gonn migrates a version 1 file that has them ([version](#version)). A version 2 file that has one is refused, and the message names the `nntp` key that replaces it. So is `gonn config set` of one. `gonn serve` refuses to start while one of their variables is set, such as `GONN_READER_IMPLICIT_TLS`, and names the variable that replaces it.

### Reader mode

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `reader.enabled` | boolean | `false` | live | Let `MODE READER` switch an NNTP session to reader mode, for newsreaders. Turning it off ends the sessions in reader mode. |
| `reader.posts-per-hour` | integer or `0` | `60` | live | Most posts of one account in an hour. `0`: no limit. |
| `reader.moderated-posts-per-hour` | integer or `0` | `10` | live | Most posts of one account forwarded to moderators in an hour. `0`: no limit. |
| `reader.max-sessions-per-account` | integer | `16` | live | NNTP sessions that one account may have at once; at least 1. A further login gets `400 Too many connections of this account`. A change holds for the next login. See [the shares of the sessions](environment.md#shares-of-the-sessions). |

#### Post limits

Both limits count the posts of an account in any 60 minutes, over all its sessions and addresses. A post forwarded to a moderator counts for both. `gonn reader limit` gives an account its own limits, higher or lower ([CLI reference](cli.md#gonn-reader)).

A post over a limit gets `441`, naming the limit and when the next post is possible. A post that is refused for another reason does not count, but one gonn tried to mail to a moderator does, also if that failed. A changed limit applies at once, also to the posts of the last hour; posts made while there was no limit are not counted later. The counts are kept in memory and start again at a restart.

Each refusal is counted in [`gonn_posts_over_limit_total`](metrics.md#prometheus-series). It is logged with the account ID, as in `nnrp/readers.yaml`, at most once a minute for each account:

```
WARN post limit reached account=5f0c3f0e8d1b4a7c9e2d6b8a1c3e5f70 limit=posts per-hour=60 next=2026-12-15T14:05:08.123+01:00
```

`limit` is `posts` or `moderated`.

### Web service

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `web.enabled` | boolean | `false` | live | Open the management listener, which serves the web apps, the handbooks and authenticated `/metrics` over HTTPS. See the [management API reference](management-api.md). |
| `web.address` | address | `127.0.0.1:8443` | live | HTTPS listener. Required when enabled. |
| `web.peers` | boolean | `true` | live | Offer the peers' app and its API at `/peers/`, for their subscription and the statistics of their feed. |
| `web.readers` | boolean | `false` | live | Offer the [web interface for readers](../handbook/10-readers.md#the-web-interface-for-readers), a newsreader in the browser, and its [API](reader-api.md) at `/readers/`. |
| `web.admin` | boolean | `false` | live | Offer the [admin interface](../handbook/20-admin-interface.md) at `/admin/`, for the [admin accounts](cli.md#admin-accounts). Turning it off ends all its sessions. |
| `web.show-version` | boolean | `true` | live | Show the version of gonn, as `gonn version` prints it, at the end of the welcome page. The page needs no login, so everybody who reaches the listener can read it. |
| `web.login-wait` | duration | `20s` | live | How long a login waits for one of the four password check slots before it gets `503`. |
| `web.max-connections-per-address` | integer | `100` | live | Connections to the web listener that one address (IPv6: one /64) may have open at once; at least 1. A further one is closed at once. Loopback and the addresses in `web.trusted-proxies` have no such limit. See [the limits](management-api.md#limits-for-connections). |
| `web.trusted-proxies` | addresses and networks | none | live | Reverse proxies whose `X-Forwarded-For` header gives the client's address. See [below](#behind-a-reverse-proxy). |

An app that is off answers `404` for its pages and its API. `/` offers the apps that are on, and the handbooks, which have no setting of their own: they are there while `web.enabled` is on. `/metrics` does not depend on `web.peers`, `web.readers` and `web.admin`. While `web.peers` or `web.admin` is on with `web.enabled`, gonn keeps the [history of its metrics](metrics.md#the-history-of-metrics).

#### Behind a reverse proxy

For gonn, every request through a reverse proxy comes from the proxy's address. Without `web.trusted-proxies`, all its users share one count of failed logins, and one of them can lock out all. They also share the connections of one address (`web.max-connections-per-address`), unless the proxy is on gonn's own host. [Chapter 5 of the handbook](../handbook/05-configuration.md#behind-a-reverse-proxy) lists what the proxy must do, with an example for Apache. When it does, name it in `web.trusted-proxies`:

```yaml
web:
  trusted-proxies: 192.0.2.10, 2001:db8:5::/64
```

The value is a list of addresses and networks, separated by commas. Host names and networks of all addresses (`/0`) are refused. gonn reads `X-Forwarded-For` only on connections from these addresses, and from the right: the first address there that is not a trusted proxy's is the client's. What stands further left may be forged and does not count. With several proxies in a row, name all of them. From any other address the header has no effect.

Name only addresses where nothing but the proxy runs. With a proxy on gonn's own host, that is everybody who can log in to the host. Whoever can connect from a trusted address can give any address as his own, and so avoid lockouts or lock out others.

The client's address counts for [failed logins](../handbook/15-security.md#failed-logins-and-the-lockout) of readers, peers and admins, is in their log lines, and is in the `Injection-Info` of posts.

### Search

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `search.enabled` | boolean | `true` | live | Keep a file of all subjects and authors in [`storage/headers/`](site-directory.md#files), for searches. gonn writes it beside its other work, a second or so after each article is filed. `false` deletes it; when it is turned on again, gonn makes it from the stored articles. [`gonn search enable` and `disable`](cli.md#gonn-search) set it too, and `gonn search status` shows the file. See [chapter 12](../handbook/12-maintenance.md#the-header-file-for-searches). |

### Metrics

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `metrics.enabled` | boolean | `false` | live | Serve metrics over plain HTTP, without authentication. The output names every peer; see the [metrics reference](metrics.md#endpoints) for what it reveals. |
| `metrics.address` | address | `127.0.0.1:9564` | live | Plain HTTP listener. Required when enabled. gonn logs a warning at start, on `reload` and on `config set` while the listener is bound to an address other than loopback. |
| `metrics.token-file` | path | none | live | File holding the bearer token for `/metrics` on the management listener. Without it, that endpoint does not exist. The file is read on each request. It must be a regular file that group and others cannot read; see [below](#secret-files). gonn warns if the token has fewer than 32 characters. |

`metrics.storage-interval` is a [runtime setting](#runtime-settings).

### Articles

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `articles.max-bytes` | integer, bytes | `131072` | live | Largest article accepted from peers or readers. |
| `articles.history-window` | duration | `2160h` | live | How long history remembers a Message-ID at least, and how old an accepted article may be, by its `Injection-Date`, or `Date` without it. Also the posting cutoff for retired buffers. History is forgotten by the week of arrival, so a Message-ID is remembered for up to eight days longer. |
| `articles.expire-at` | `HH:MM` | `03:14` | live | Daily expiry time, server-local. |
| `articles.crosspost-limit` | integer | `5` | live | Most distinct groups in a reader post. |
| `articles.owner-withdrawal-window` | duration | `720h` | live | How long a reader can cancel or supersede their own post. Applies to posts made after the change. |
| `articles.junk` | boolean | `false` | live | Keep articles of peers that name no carried group in [the group `junk`](nntp-responses.md#articles-for-unknown-groups), instead of rejecting them. It needs a metabuf `junk` with an active buffer, which no storage rule uses, and the site must not carry a group called `junk`. Otherwise `config set` refuses `true`, and the articles are rejected with a warning in the log at the start and at a reload. [`gonn group junk enable`](cli.md#the-group-junk) makes the buffer and sets the key. `init` writes `true`; without the key, it is `false`. |
| `articles.strict-cancels` | boolean | `false` | live | Articles without a `Cancel-Lock` cannot be cancelled or superseded by others. With `false`, anybody can do that ([chapter 15](../handbook/15-security.md#strict-cancels)). |

All numbers and durations must be positive.

### Spam

These are the settings of [the spam filter](nntp-responses.md#the-spam-filter), which looks at the articles of peers. `body` and `binary` hold for the [posts of readers](nntp-responses.md#posts-and-the-spam-filter) too. The mode of a check is `off`, `report` or `drop`. `report` leaves the article alone. [`gonn spam mode`](cli.md#gonn-spam) sets a mode too. `config set` refuses `drop` while [the group `spam`](cli.md#the-group-spam) has no buffer; `gonn spam mode` makes it.

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `spam.exempt-moderated` | boolean | `true` | live | Leave an article or post out of the filter if all carried groups that it names are moderated. |
| `spam.crosspost` | mode | `report` | live | Check for articles in too many groups. |
| `spam.crosspost-limit` | integer | `14` | live | Most groups that an article may name without a hit, carried or not. Must be positive. |
| `spam.binary` | mode | `report` | live | Check for binaries in groups that do not take them. |
| `spam.binary-groups` | group pattern | none | live | Groups that take binaries, besides those with `binaries` as a part of their name. |
| `spam.body` | mode | `report` | live | Check for articles with the same text, by their arrival. |
| `spam.body-limit` | integer | `5` | live | Most articles with the same text without a hit. The count starts again after 2 hours without one. Must be positive. |
| `spam.body-followup-limit` | integer | `10` | live | The same limit for a follow-up, which has `References`. Must be positive. |
| `spam.sender` | mode | `report` | live | Check for articles with the same sender, subject and number of lines, by their date. |
| `spam.sender-limit` | integer | `20` | live | Most of them without a hit. The count starts again after 30 minutes without one. Must be positive. |
| `spam.host` | mode | `report` | live | Check for articles with the same posting host or account and number of lines, by their date. |
| `spam.host-limit` | integer | `20` | live | Most of them without a hit. The count starts again after an hour without one. Must be positive. |

### TLS

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `tls.certificate` | path | `tls/cert.pem` | reload | PEM certificate chain, leaf first. |
| `tls.key` | path | `tls/key.pem` | reload | PEM private key matching the certificate. It must be a regular file that group and others cannot read; see [below](#secret-files). |

`config set` accepts these keys, but changing one alone fails because the pair no longer matches. Edit both in the file and reload. gonn re-reads the files on `reload` and every 12 hours.

### Login deadline

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `login.deadline` | duration | `20s` | live | How long an NNTP session may take from connecting to logging in. A session that has not logged in by then is closed; a login still waiting for a password check slot gets `400`. A change applies to sessions accepted after it. |

`gonn init` writes `login.deadline` and `web.login-wait` commented out, and a site without them uses the defaults. The other `login` keys are [runtime settings](#runtime-settings).

### Mail

gonn mails [posts to moderated groups](nntp-responses.md#posts-to-moderated-groups) to their moderators.

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `mail.server` | host with optional port | none | live | Mail server to submit to. Without a port it is 587. Empty turns mail off. With it, `mail.username`, `mail.password-file` and `mail.from` are required. |
| `mail.username` | string | none | live | Login name at the mail server. |
| `mail.password-file` | path | none | live | File with the password for the mail server as its only line, 1 to 1024 bytes of UTF-8. It must be a regular file that group and others cannot read; see [below](#secret-files). |
| `mail.from` | mail address | none | live | This site's own address, also the envelope sender, which gets the bounces. A plain address such as `news@example.net`, without a display name. Its domain is the name gonn gives in `EHLO`. |
| `mail.timeout` | duration | `30s` | live | Time limit for submitting one mail, from the wait for one of the four places to the server's answer. |
| `mail.ca-file` | path | none | live | PEM certificates to trust for the mail server, for a private CA. They replace the system's. |

gonn connects without TLS, requires `STARTTLS`, verifies the server's certificate and that it is valid for the host in `mail.server`, and then logs in with `AUTH PLAIN`. No setting turns this off. A server that takes TLS only from the first byte (port 465) does not work.

`config set` checks the keys together, so set `mail.server` last:

```sh
gonn config set mail.username gonn
gonn config set mail.password-file mail.password
gonn config set mail.from news@example.net
gonn config set mail.server mail.example.net
gonn mail check
```

The password and CA files are read at start, on `reload` and on every `config set`. After changing one, run `gonn reload`. [`gonn mail check`](cli.md#gonn-mail) tests the settings in use.

### Runtime settings

These keys tune the daemon. `gonn init` writes them commented out, with their defaults, and a site without them uses the defaults. Like the other keys, each has a variable and a `gonn serve` flag named like the key (`--sync.interval`), but the variables keep their older names, such as `GONN_THREADS` for `concurrency.threads`. The [environment variable reference](environment.md) gives the variables and explains each setting.

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `concurrency.threads` | integer | CPU count | restart | OS threads running Go code (`GOMAXPROCS`). |
| `concurrency.ingest-workers` | integer | 8 × threads | restart | Articles being filed at once, across all transit sessions. |
| `concurrency.max-sessions` | integer | `256` | restart | Concurrent NNTP sessions, of peers and readers together. A further connection gets `400 Too many connections` and is closed. Peers, readers and sessions before their login have [shares](environment.md#shares-of-the-sessions) of it. |
| `concurrency.write-batch` | integer | `256` | restart | Most article filings that share one commit. |
| `transit.outbound-window` | integer | `256` | restart | Most `CHECK` commands awaiting a reply on each streaming connection to a downstream. |
| `sync.interval` | duration | `1s` | restart | Time between sync rounds. |
| `sync.bytes` | size | `64MiB` | restart | Bytes written to one buffer since its last sync that start a round early. |
| `sync.spool-reserve` | size | `64MiB` | restart | Positions reserved ahead of the write position by each cursor update, at most a sixteenth of each buffer. |
| `disk.min-free` | size or `0` | `1GiB` | restart | Free space below which admission pauses. `0` turns the check off. |
| `metadata.check-at-start` | boolean | `true` | restart | Check both stores for damage at start: every page of `metadata.sqlite` (`PRAGMA quick_check`) and every block of `articles.pebble`. A damaged store stops the start. The check reads all the files, so it takes longer as they grow ([details](environment.md#checking-the-stores-at-start)). |
| `metadata.article-cache` | size | 16 MiB × threads, 256 MiB to 1 GiB | restart | Memory for the tables of the article store ([details](environment.md#memory-of-the-article-store)). |
| `metrics.storage-interval` | duration | `1m` | restart | How often the article count of each buffer in `gonn stats` is refreshed. |
| `controls.check-signatures` | bool | `true` | live | Whether gonn checks the signatures of control messages with the [keys](site-directory.md#the-keys-of-control-messages). With `false`, none takes effect by itself. |
| `controls.max-pending` | integer | `10000` | restart | Most control messages pending review. |
| `controls.checkgroups-max-bytes` | size | `1MiB` | restart | Largest `checkgroups` body that is listed. |
| `controls.checkgroups-max-lines` | integer | `20000` | restart | Most lines in a `checkgroups` body that is listed. |
| `controls.max-pending-checkgroups-bytes` | size | `64MiB` | restart | Most bytes of group lists stored for all pending `checkgroups` together. |
| `login.max-sessions-per-address` | integer | `8` | restart | Concurrent NNTP sessions from one address (IPv6 by /64) that have not logged in. |
| `login.window` | duration | `10m` | restart | How long a login failure count lasts after its latest failure. |
| `login.delay-after` | integer | `5` | restart | Failures of an address or a name after which each further login attempt waits. |
| `login.max-delay` | duration | `30s` | restart | Longest wait before a login attempt. |
| `login.lockout-after` | integer or `0` | `20` | restart | Failures of an address that lock it out. At most 5 of one name count, except for admins. `0` turns the lockout off. |
| `login.lockout` | duration | `15m` | restart | How long an address stays locked out. |

Integers, sizes and durations must be positive, except where `0` is allowed. `config set` refuses these keys; edit the file and restart. A `reload` checks them and refuses an invalid value, but applies none: each keeps its running value, and `reload` names in its output and in one log line every one whose value `site.yaml` now changes, for example

```text
reloaded site configuration
restart-only settings kept at their running value until the next start: sync.interval
```

and `WARN reload kept restart-only settings until the next start settings=sync.interval` in the log. A key a flag or variable gives is not named, since that value stays in use. `config show` and `config show --sources` give the running value until the restart.

### Secret files

`tls.key`, `metrics.token-file` and `mail.password-file` name files that hold secrets. Like the peer files, `admins.yaml` and `nnrp/readers.yaml`, each must be a regular file with no permission bits for group or others (mode `0600` or `0400`, owned by the daemon user). A symbolic link is judged by the file it names. Otherwise gonn refuses with `<path> must be a private regular file`. For the token and the password file, the error has `the file of <setting>` in place of the path, since somebody may have put the secret itself there:

- `gonn serve` does not start;
- `gonn reload` and `config set` fail and keep the running configuration;
- the 12-hour certificate check keeps the certificate in use and logs `TLS certificate refresh failed` with the same error at each check until the key is private again;
- a token file that becomes readable while gonn runs makes `/metrics` on the management listener answer `503` (see the [metrics reference](metrics.md#endpoints)).

A missing token file is not refused; the endpoint answers `503` until it exists. A missing mail password file is refused only while `mail.server` is set. The `tls-ca` files of outbound peers hold public certificates and are not checked.

### Paths

| Key | Type | Default | Change | Meaning |
|---|---|---|---|---|
| `paths.storage` | path | `storage`, or the path from `gonn init --storage` | restart | Directory for all data: the buffers, the article store (`articles.pebble`), `metadata.sqlite`, the peers' queues (`queues/`), the header file for searches (`headers/`) and the web readers' databases (`users/`). |
| `paths.peers` | path | `peers` | restart | Directory with one subdirectory per peer, for its settings. |
| `paths.nnrp` | path | `nnrp` | restart | Directory for readers: accounts, message of the day, moderators list. |
| `paths.control-socket` | path | `run/control.sock` | restart | Control socket. Its directory must be owned by the daemon user and private to it. |

All are required. Unlike the runtime settings, a changed path makes `reload` fail with `changes to site data paths require a daemon restart`, and nothing is applied; so restart after changing one.

## Types

| Type | Format |
|---|---|
| boolean | `true` or `false`. `config set`, variables and flags also accept `1`, `0`, `t`, `f`. |
| address | `host:port` with a numeric port. IPv6 hosts in brackets: `[::]:563`. Empty for none where the key allows it. |
| integer | A whole number such as `256`. |
| size | A number and a unit: `KiB`, `MiB` or `GiB`, such as `64MiB`. `K`, `KB`, `M`, `MB`, `G` and `GB` mean the same binary units. At most 64 bytes long. |
| duration | Go duration with units `h`, `m`, `s`, `ms`. No days: 90 days is `2160h`. |
| path | Relative to the site directory, or absolute. |
| mailbox | An RFC 5322 address in printable ASCII, such as `abuse@example.net`. |

## Retired keys

A `withdrawal` section from older versions is accepted and ignored, and is dropped the next time gonn saves the file.
