# Environment variables

`GONN_SITE` selects the site directory for every command; see [Site directory](#site-directory). Every other variable is a daemon setting. Each setting has three forms that take the same syntax: the variable, a key in [`site.yaml`](site-yaml.md), and a `gonn serve` flag named like the key. For the sync interval these are `GONN_SYNC_INTERVAL=500ms`, `sync: {interval: 500ms}` and `gonn serve --sync.interval 500ms`; for the largest article, `GONN_ARTICLES_MAX_BYTES=1048576`, `articles: {max-bytes: 1048576}` and `--articles.max-bytes 1048576`. The variable of a [site configuration](#site-configuration) key is `GONN_` and the key in upper case, with `.` and `-` turned into `_`; the runtime settings have shorter names, such as `GONN_THREADS` for `concurrency.threads`. Only the [`paths`](site-yaml.md#paths) keys have no variable or flag.

The settings come in two groups:

- The [site configuration](#site-configuration): the name, the listeners, the article limits, the TLS files and the mail server, the `site.yaml` keys that `gonn reload` and `gonn config set` apply.
- The runtime settings, which tune concurrency, syncing to disk, the free-space check, the login failure counter, and the list of control messages pending review. They take effect at a restart.

The Change column of each table says how a change of the `site.yaml` key takes effect, as in the [`site.yaml` reference](site-yaml.md#keys): **live** with `gonn config set`, **reload** with `gonn reload`, **restart** only at the next start of `gonn serve`. A variable or flag changes with a restart in every case.

The most specific form wins: the flag, then the variable, then `site.yaml`, then the default. A form that is not set does not count, so `site.yaml` holds a site's own values and a variable or flag overrides one for a run. An empty variable is set: `GONN_MAIL_COMPLAINTS_TO=` clears `mail-complaints-to` for the run, and `GONN_NNTP_STARTTLS=` turns that listener off.

`gonn serve` reads the variables and flags once at start. `gonn reload` reads `site.yaml` again, but a setting a variable or flag gives keeps that value: the changed key in `site.yaml` waits for a start without the variable. `gonn config set` of such a key saves it in `site.yaml`, says which variable or flag still sets the value in use, and changes nothing else; a variable's value is never written to `site.yaml`. `gonn config show` prints the effective values, from all sources, and `gonn config show --sources` gives each setting's value with its source: `flag`, `env`, `site.yaml` or `default`. A key `site.yaml` holds counts as `site.yaml` even at its default value; `default` means no source sets it, and the value shown is the one in use. A changed runtime setting applies at the next start: `reload` keeps its running value and names it in its output and in one `WARN reload kept restart-only settings` log line, unless a variable or flag gives it, whose value stays in use anyway.

An invalid value stops the daemon at start with an error naming the setting as it was given, for example `--sync.interval must be a positive duration such as 1s, not "soon"`, `GONN_SYNC_INTERVAL ...` or `sync.interval in site.yaml ...`. `site.yaml` is also checked by `reload`, which refuses a file with an invalid value. The daemon logs the effective runtime settings in its first log line:

```text
INFO runtime settings threads=8 ingest-workers=64 max-sessions=256 max-login-sessions-per-address=8 write-batch=256 outbound-window=256 sync-interval=1s sync-bytes=67108864 spool-reserve=67108864 storage-metrics-interval=1m0s min-free=1073741824 metadata-check-at-start=true article-cache=268435456 login-window=10m0s login-delay-after=5 login-max-delay=30s login-lockout-after=20 login-lockout=15m0s max-pending-controls=10000 checkgroups-max-bytes=1048576 checkgroups-max-lines=20000 max-pending-checkgroups-bytes=67108864
```

The next line gives the source of every setting, named by its key: `flag`, `env`, `site.yaml` or `default`. The daemon logs it again after each `reload`; the runtime settings keep their sources from the start, since only a restart applies them:

```text
INFO settings sources path-identity=site.yaml mail-complaints-to=default nntp.enabled=site.yaml ... articles.max-bytes=env ... concurrency.threads=default ... sync.interval=flag sync.bytes=default ...
```

Commands other than `gonn serve` ignore these variables, except `GONN_SITE`.

## Site configuration

| Variable | Key and flag | Change | Meaning |
|---|---|---|---|
| `GONN_PATH_IDENTITY` | `path-identity` | live | This site's name in `Path`, and the domain of generated Message-IDs. |
| `GONN_MAIL_COMPLAINTS_TO` | `mail-complaints-to` | live | Abuse address added to `Injection-Info` on local posts. Empty for none. |
| `GONN_NNTP_ENABLED` | `nntp.enabled` | live | Accept NNTP connections from peers and readers. |
| `GONN_NNTP_IMPLICIT_TLS` | `nntp.implicit-tls` | live | NNTP listener with implicit TLS, for peers and readers. Empty for none. As with every listener, `0.0.0.0` as the host means all addresses, those of IPv6 too. |
| `GONN_NNTP_STARTTLS` | `nntp.starttls` | live | NNTP listener with mandatory STARTTLS, for peers and readers, and for [legacy peers](cli.md#legacy-peers) without TLS. Empty for none. |
| `GONN_READER_ENABLED` | `reader.enabled` | live | Let `MODE READER` switch an NNTP session to reader mode, for newsreaders. |
| `GONN_READER_POSTS_PER_HOUR` | `reader.posts-per-hour` | live | Most posts of one reader account in an hour. `0` for no limit. |
| `GONN_READER_MODERATED_POSTS_PER_HOUR` | `reader.moderated-posts-per-hour` | live | Most posts of one reader account forwarded to moderators in an hour. `0` for no limit. |
| `GONN_READER_MAX_SESSIONS_PER_ACCOUNT` | `reader.max-sessions-per-account` | live | NNTP sessions that one reader account may have at once ([shares of the sessions](#shares-of-the-sessions)). |
| `GONN_WEB_ENABLED` | `web.enabled` | live | Serve the web apps, the handbooks and authenticated `/metrics` over HTTPS. |
| `GONN_WEB_ADDRESS` | `web.address` | live | Management HTTPS listener. |
| `GONN_WEB_PEERS` | `web.peers` | live | Offer the peers' app and API at `/peers/`, for their subscription and statistics. |
| `GONN_WEB_READERS` | `web.readers` | live | Offer the newsreader at `/readers/`. |
| `GONN_WEB_ADMIN` | `web.admin` | live | Offer the admin interface at `/admin/`. |
| `GONN_WEB_SHOW_VERSION` | `web.show-version` | live | Show the version of gonn on the welcome page at `/`, which needs no login. |
| `GONN_WEB_LOGIN_WAIT` | `web.login-wait` | live | How long a web login waits for a password check slot before it gets `503`. |
| `GONN_WEB_MAX_CONNECTIONS_PER_ADDRESS` | `web.max-connections-per-address` | live | Web connections that one address may have open at once. IPv6 addresses count by their /64. Loopback and trusted proxies have no such limit. |
| `GONN_WEB_TRUSTED_PROXIES` | `web.trusted-proxies` | live | Reverse proxies whose `X-Forwarded-For` header gives the client's address, as addresses and networks separated by commas. Empty for none. |
| `GONN_SEARCH_ENABLED` | `search.enabled` | live | Keep a file of all subjects and authors, for searches. `false` deletes it. |
| `GONN_METRICS_TOKEN_FILE` | `metrics.token-file` | live | File holding the bearer token for `/metrics` on the management listener. |
| `GONN_METRICS_ENABLED` | `metrics.enabled` | live | Serve metrics over plain HTTP, without authentication. |
| `GONN_METRICS_ADDRESS` | `metrics.address` | live | Plain HTTP metrics listener. |
| `GONN_ARTICLES_MAX_BYTES` | `articles.max-bytes` | live | Largest article accepted, in bytes. |
| `GONN_ARTICLES_HISTORY_WINDOW` | `articles.history-window` | live | How long history remembers a Message-ID, and how old an accepted article may be, by its `Injection-Date`, or `Date` without it. |
| `GONN_ARTICLES_EXPIRE_AT` | `articles.expire-at` | live | Daily expiry time, server-local, as `HH:MM`. |
| `GONN_ARTICLES_CROSSPOST_LIMIT` | `articles.crosspost-limit` | live | Most distinct groups in a reader post. |
| `GONN_ARTICLES_OWNER_WITHDRAWAL_WINDOW` | `articles.owner-withdrawal-window` | live | How long a reader can cancel or supersede their own post. |
| `GONN_ARTICLES_JUNK` | `articles.junk` | live | Keep articles of peers that name no carried group in the group `junk`. |
| `GONN_ARTICLES_STRICT_CANCELS` | `articles.strict-cancels` | live | Cancel and supersede only articles with a `Cancel-Lock`. |
| `GONN_SPAM_EXEMPT_MODERATED` | `spam.exempt-moderated` | live | Leave articles out of the spam filter if all carried groups that they name are moderated. |
| `GONN_SPAM_CROSSPOST` | `spam.crosspost` | live | Check of articles of peers in too many groups: `off`, `report` or `drop`. |
| `GONN_SPAM_CROSSPOST_LIMIT` | `spam.crosspost-limit` | live | Most groups that an article of a peer may name without a hit. |
| `GONN_SPAM_BINARY` | `spam.binary` | live | Check of binaries in groups that do not take them: `off`, `report` or `drop`. |
| `GONN_SPAM_BINARY_GROUPS` | `spam.binary-groups` | live | Group pattern of the groups that take binaries, besides those with `binaries` as a part of their name. |
| `GONN_SPAM_BODY` | `spam.body` | live | Check for the same text again and again: `off`, `report` or `drop`. |
| `GONN_SPAM_BODY_LIMIT` | `spam.body-limit` | live | Most articles with the same text without a hit. |
| `GONN_SPAM_BODY_FOLLOWUP_LIMIT` | `spam.body-followup-limit` | live | Most articles with the same text without a hit, if they are follow-ups. |
| `GONN_SPAM_SENDER` | `spam.sender` | live | Check for many articles with the same sender, subject and number of lines: `off`, `report` or `drop`. |
| `GONN_SPAM_SENDER_LIMIT` | `spam.sender-limit` | live | Most articles with the same sender, subject and number of lines without a hit. |
| `GONN_SPAM_HOST` | `spam.host` | live | Check for many articles with the same posting host and number of lines: `off`, `report` or `drop`. |
| `GONN_SPAM_HOST_LIMIT` | `spam.host-limit` | live | Most articles with the same posting host and number of lines without a hit. |
| `GONN_TLS_CERTIFICATE` | `tls.certificate` | reload | PEM certificate chain, leaf first. |
| `GONN_TLS_KEY` | `tls.key` | reload | PEM private key matching the certificate. |
| `GONN_LOGIN_DEADLINE` | `login.deadline` | live | How long an NNTP session may take from connecting to logging in. Applies to sessions accepted after a change. |
| `GONN_MAIL_SERVER` | `mail.server` | live | Mail server to submit to, as `host` or `host:port`. Empty turns mail off. |
| `GONN_MAIL_USERNAME` | `mail.username` | live | Login name at the mail server. |
| `GONN_MAIL_PASSWORD_FILE` | `mail.password-file` | live | File holding the password for the mail server. There is no variable for the password itself. |
| `GONN_MAIL_FROM` | `mail.from` | live | This site's own mail address, also the envelope sender of every mail. |
| `GONN_MAIL_TIMEOUT` | `mail.timeout` | live | Time limit for submitting one mail. |
| `GONN_MAIL_CA_FILE` | `mail.ca-file` | live | PEM certificates to trust for the mail server in place of the system's. |
| `GONN_CONTROLS_CHECK_SIGNATURES` | `controls.check-signatures` | live | Whether gonn checks the signatures of control messages, `true` or `false`. |

The [`site.yaml` reference](site-yaml.md#keys) gives each key's type, default and rules; a variable or flag takes the same values. A boolean flag alone means `true`: `gonn serve --reader.enabled`. The combined result is checked as `site.yaml` is, so `GONN_WEB_ENABLED=true` with no management address anywhere stops the daemon with `web.address is required when web is enabled`.

## Site directory

| Variable | Default | Meaning |
|---|---|---|
| `GONN_SITE` | `.` | The site directory, for every command, when `--site` is not given. `--site` beats it; empty counts as unset. An error that cannot find the running site names the directory and whether it came from `--site`, `GONN_SITE`, or the default. The script `gonn group control checkgroups` prints uses it too. |

## Concurrency

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_THREADS` | `concurrency.threads` | restart | CPU count, or the container's CPU limit | OS threads running Go code (`GOMAXPROCS`). Also the base for the default of `GONN_INGEST_WORKERS` and of [`GONN_ARTICLE_CACHE`](#memory-of-the-article-store). |
| `GONN_INGEST_WORKERS` | `concurrency.ingest-workers` | restart | 8 × `GONN_THREADS` | Articles being filed at once, across all transit sessions. |
| `GONN_MAX_SESSIONS` | `concurrency.max-sessions` | restart | `256` | Concurrent NNTP sessions, of peers and readers together: one pool for both modes. Nobody can take all of them: see [below](#shares-of-the-sessions). A further connection gets the greeting `400 Too many connections` and is closed; see [NNTP responses](nntp-responses.md). |
| `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` | `login.max-sessions-per-address` | restart | `8` | Concurrent NNTP sessions from one address that have not logged in yet, in either mode. IPv6 addresses count by their /64. A further connection from that address gets a `400` greeting and is closed. A session stops counting here, and against the half of `GONN_MAX_SESSIONS`, once it has logged in. |
| `GONN_WRITE_BATCH` | `concurrency.write-batch` | restart | `256` | Most concurrent article filings that share one commit. |
| `GONN_OUTBOUND_WINDOW` | `transit.outbound-window` | restart | `256` | Most `CHECK` commands awaiting a reply on each streaming connection to a downstream. A connection carries at most this many articles per round trip, and each holds its article in memory until answered. |

All are positive integers.

### Shares of the sessions

`GONN_MAX_SESSIONS` is shared out, so that no account and no network can take all sessions. Each share is rounded down, and at least one session.

| Who | At most | 1 session | 4 | 16 | 256 |
|---|---|---|---|---|---|
| All sessions that have not logged in | half | 1 | 2 | 8 | 128 |
| Each peer, by login or as a [legacy peer](cli.md#legacy-peers) | a quarter | 1 | 1 | 4 | 64 |
| All readers together | three quarters | 1 | 3 | 12 | 192 |
| Each reader account | `GONN_READER_MAX_SESSIONS_PER_ACCOUNT`, and no more than all readers | 1 | 3 | 12 | 16 |

- **A login over a limit gets `400` with the reason, and the connection closes.** The sessions that are open go on.
- **When no place before the login is free,** a newcomer gets the place of another session that has not logged in: the oldest from the network with the most of them, which gonn closes. A network is an IPv4 /24 or an IPv6 /48. A newcomer from that same network is refused, or from another that has as many. This also happens when all sessions are open and some of them have not logged in. A legacy peer always gets such a place, as long as it has fewer sessions than its share.
- **A gonn site opens four connections to a peer by default, and 16 at most** (`--connections`). A quarter of 256 leaves room for that. With fewer than 16 sessions a peer cannot open four. It then feeds over those it has, and logs `additional outbound connection failed`. If a peer uses its whole share, it can have to wait after a broken line until gonn notices that its old connections are gone, three minutes at most. So make `GONN_MAX_SESSIONS` more than four times the number of connections that you have agreed on.

## Storage figures

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_STORAGE_METRICS_INTERVAL` | `metrics.storage-interval` | restart | `1m` | How often the article count of each buffer in `gonn stats` is refreshed. A Go duration. |

## Syncing the stores

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_SYNC_INTERVAL` | `sync.interval` | restart | `1s` | Time between sync rounds. A Go duration such as `500ms`. |
| `GONN_SYNC_BYTES` | `sync.bytes` | restart | `64MiB` | Bytes written to one buffer since its last sync that start a round early. |
| `GONN_SPOOL_RESERVE` | `sync.spool-reserve` | restart | `64MiB` | Positions reserved ahead of the write position by each cursor update. Capped at a sixteenth of each buffer. |

Sizes take a number and a unit: `KiB`, `MiB`, or `GiB` (`K`, `KB`, `M`, `MB`, `G`, and `GB` mean the same binary units).

The stores are written out together, in a sync round. [Chapter 6](../handbook/06-storage.md#the-sync-round) of the handbook explains what a round does and who waits for it, [what a crash or a power loss costs](../handbook/06-storage.md#what-a-crash-or-power-loss-costs), and [when to change these settings](../handbook/06-storage.md#the-settings).

## Free space

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_MIN_FREE` | `disk.min-free` | restart | `1GiB` | Free space below which admission pauses. A size as above, or `0` to turn the check off. |

After every sync round, also one that synced nothing, gonn reads the free space of each filesystem that holds the article store, `metadata.sqlite` or an open peer queue: the space an unprivileged user may still write (`statfs` available blocks), once for each store, keeping the lowest reading for each filesystem. All of them are in the storage directory, so that is one filesystem, unless you mount another one below it. If any of them has less than `GONN_MIN_FREE`, the [admission state](metrics.md#admission-state) becomes `low_space`, unless it is `failed` or `disk_full`. The first round that finds enough space on all of them ends it. **A filesystem that had too little must then have a margin above `GONN_MIN_FREE`: 5 % of it, or 100 MiB if that is more.** With the default of 1 GiB, gonn stops below 1 GiB and goes on at about 1.1 GiB. So free space that goes up and down around the limit does not stop and start it all the time.

**While the free space stays between the two, gonn takes no articles, however long that lasts.** `gonn stats` and the list of what needs attention then say how much is free and at which size gonn goes on. Two things end it: more free space, or a restart, since gonn then compares with `GONN_MIN_FREE` alone. A filesystem that had too little and cannot be read now also keeps gonn stopped until it can be read.

The article store also looks at its own free space, also when `GONN_MIN_FREE` is `0`: with less than 10 MB the state is [`disk_full`](metrics.md#admission-state).

The buffers are not checked on their own: they are preallocated, so on most filesystems they need no more space once created. On copy-on-write filesystems such as ZFS and Btrfs they do, and since they share the storage directory with the article store, the check of that filesystem sees the space they take ([Copy-on-write filesystems](../handbook/06-storage.md#copy-on-write-filesystems-zfs-and-btrfs)). The reading is what `df` reports as available.

## Memory of the article store

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_ARTICLE_CACHE` | `metadata.article-cache` | restart | 16 MiB × `GONN_THREADS`, at least 256 MiB and at most 1 GiB | Memory for the tables of `articles.pebble`. A size such as `512MiB`. |

The article store fills this cache as it reads its tables, and keeps it. Up to 128 MiB for the newest entries come on top. A smaller cache makes filing slower: below 16 MiB for each thread, connections wait for each other. Make it smaller only if the machine has little memory.

## Checking the stores at start

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_METADATA_CHECK_AT_START` | `metadata.check-at-start` | restart | `true` | Check `metadata.sqlite` and the article store for damage before the services start. `true` or `false`. |

A store with a damaged place can still open, and then nobody notices until something reads that place. The check reads both stores as a whole, and logs how long each took:

```
INFO metadata database checked took=2ms
INFO article store checked took=158ms
```

| Store | What is checked | Without the check |
|---|---|---|
| `metadata.sqlite` | Every page (`PRAGMA quick_check`) | Damage is found when a statement reads it |
| `articles.pebble`, tables (`*.sst`) | The checksum of every block | Damage is found when something reads it, such as an offer, a reader or a compaction |
| `articles.pebble`, log (`*.log`) and manifest (`MANIFEST-*`, the list of tables) | That everything is whole that was synced | Checked at every start |

A damaged store stops the start. gonn leaves its files as they are, for you to restore:

```
gonn: metadata database "<path>": database disk image is malformed: <problems>
gonn: check article store "<path>/articles.pebble": damaged: 000018.sst: <problem>
```

Without the check, the second message begins with `open article store`. If another process has the article store open, the message ends with `in use by another process: <error>`.

The check of 10 million articles in history took less than a second on a Mac with an SSD, with the files in memory. From a disk it takes about as long as reading 400 MB. Turn it off if the time of a start matters more, and run `gonn storage check` instead. Damage that is met later fails the store either way ([admission state](metrics.md#admission-state)). gonn can also meet damage while it opens the article store, when it compacts tables. It then does not start, and may have written new files.

**A kill or a power loss is no damage.** It can tear the end of the log, behind the last sync. gonn starts then, with all that was synced. For the same reason it cannot tell damage there from a torn end: what was filed after the last sync round before a crash can be lost without a message. It also does not notice a log that was cut short or deleted, or damage in the last entry of the manifest.

## Login failures

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_LOGIN_WINDOW` | `login.window` | restart | `10m` | How long a failure count lasts after its latest failure. A Go duration. |
| `GONN_LOGIN_DELAY_AFTER` | `login.delay-after` | restart | `5` | Failures of an address or a name after which each further attempt waits. A positive integer. |
| `GONN_LOGIN_MAX_DELAY` | `login.max-delay` | restart | `30s` | Longest wait. A Go duration. A gonn that feeds this site waits a minute for its login, so keep it below that. |
| `GONN_LOGIN_LOCKOUT_AFTER` | `login.lockout-after` | restart | `20` | Failures of an address that lock it out. At most 5 of one name count, except for admins. A positive integer, or `0` to turn the lockout off. |
| `GONN_LOGIN_LOCKOUT` | `login.lockout` | restart | `15m` | How long an address stays locked out. A Go duration. |

[Chapter 15](../handbook/15-security.md#failed-logins-and-the-lockout) of the handbook explains how gonn counts failures, what waits and what is locked out, and [the log lines](../handbook/15-security.md#the-log-lines) for tools such as fail2ban. Behind a reverse proxy, the web needs [`web.trusted-proxies`](site-yaml.md#behind-a-reverse-proxy) to tell the clients apart.

## Control messages

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_MAX_PENDING_CONTROLS` | `controls.max-pending` | restart | `10000` | Most `newgroup`, `rmgroup` and `checkgroups` control messages pending review. A positive integer. |
| `GONN_CHECKGROUPS_MAX_BYTES` | `controls.checkgroups-max-bytes` | restart | `1MiB` | Largest `checkgroups` body that is listed. A size. |
| `GONN_CHECKGROUPS_MAX_LINES` | `controls.checkgroups-max-lines` | restart | `20000` | Most lines in a `checkgroups` body that is listed. A positive integer. |
| `GONN_MAX_PENDING_CHECKGROUPS_BYTES` | `controls.max-pending-checkgroups-bytes` | restart | `64MiB` | Most bytes of group lists, with their scopes and serials, stored for all pending `checkgroups` together. A size. |

A feed's `newgroup` or `rmgroup` that would change the catalogue, and is not [genuine](cli.md#genuine-messages), becomes pending in `metadata.sqlite`, one entry per command and group: a newer one replaces the older. A `checkgroups` becomes pending once per scope, replacing an older one by its serial or `Date`, unless a newer one was applied ([the rules](checkgroups.md#pending-checkgroups)). Once `GONN_MAX_PENDING_CONTROLS` entries are pending, a control message for a new command and group is not listed; one that replaces a pending entry still is, and so is one that is worth more than a pending [`newgroup` or `checkgroups` for groups that are not carried](cli.md#newgroups-for-new-groups), which goes for it. The article is filed and relayed either way. While the list is full, gonn logs at most one warning a minute:

```text
WARN pending control list full, control messages are not listed limit=10000 message-id=<flood@example.net> command=newgroup group=alt.flood
```

If an entry goes for the message, the line has `one that anybody can have made up went for a control message` after the comma.

A `checkgroups` whose body exceeds `GONN_CHECKGROUPS_MAX_BYTES` or `GONN_CHECKGROUPS_MAX_LINES` is not listed, and nothing is logged. The article is filed and relayed. An alt-wide `checkgroups` (about 20,500 lines and 1.07 MB in the ISC newsgroups list) exceeds the defaults, so it is not listed; this is intended. Raise both limits to review one.

The group lists of all pending `checkgroups` together are also capped at `GONN_MAX_PENDING_CHECKGROUPS_BYTES`. A `checkgroups` that would take them past it is not listed, even in place of a pending one; a replacement counts its own size in place of the old one's. But first those without a good signature whose scope has no carried group go for it, if that is enough. The article is filed and relayed either way, and gonn logs at most one warning a minute:

```text
WARN pending checkgroups exceed their size cap, checkgroups are not listed cap-bytes=67108864 message-id=<cg@example.net> scope=de.comp
```

If others go for the message, the line has `one that anybody can have made up went for another` after the comma.

`gonn group control list` shows the number pending and the limit ([CLI reference](cli.md)).
