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
| `GONN_NNTP_IMPLICIT_TLS` | `nntp.implicit-tls` | live | NNTP listener with implicit TLS, for peers and readers. Empty for none. |
| `GONN_NNTP_STARTTLS` | `nntp.starttls` | live | NNTP listener with mandatory STARTTLS, for peers and readers, and for [legacy peers](cli.md#legacy-peers) without TLS. Empty for none. |
| `GONN_READER_ENABLED` | `reader.enabled` | live | Let `MODE READER` switch an NNTP session to reader mode, for newsreaders. |
| `GONN_READER_POSTS_PER_HOUR` | `reader.posts-per-hour` | live | Most posts of one reader account in an hour. `0` for no limit. |
| `GONN_READER_MODERATED_POSTS_PER_HOUR` | `reader.moderated-posts-per-hour` | live | Most posts of one reader account forwarded to moderators in an hour. `0` for no limit. |
| `GONN_WEB_ENABLED` | `web.enabled` | live | Serve the web apps, the handbooks and authenticated `/metrics` over HTTPS. |
| `GONN_WEB_ADDRESS` | `web.address` | live | Management HTTPS listener. |
| `GONN_WEB_PEERS` | `web.peers` | live | Offer the peers' subscription app and API at `/peers/`. |
| `GONN_WEB_READERS` | `web.readers` | live | Offer the newsreader at `/readers/`. |
| `GONN_WEB_SHOW_VERSION` | `web.show-version` | live | Show the version of gonn on the welcome page at `/`, which needs no login. |
| `GONN_WEB_LOGIN_WAIT` | `web.login-wait` | live | How long a web login waits for a password check slot before it gets `503`. |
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
| `GONN_TLS_CERTIFICATE` | `tls.certificate` | reload | PEM certificate chain, leaf first. |
| `GONN_TLS_KEY` | `tls.key` | reload | PEM private key matching the certificate. |
| `GONN_LOGIN_DEADLINE` | `login.deadline` | live | How long an NNTP session may take from connecting to logging in. Applies to sessions accepted after a change. |
| `GONN_MAIL_SERVER` | `mail.server` | live | Mail server to submit to, as `host` or `host:port`. Empty turns mail off. |
| `GONN_MAIL_USERNAME` | `mail.username` | live | Login name at the mail server. |
| `GONN_MAIL_PASSWORD_FILE` | `mail.password-file` | live | File holding the password for the mail server. There is no variable for the password itself. |
| `GONN_MAIL_FROM` | `mail.from` | live | This site's own mail address, also the envelope sender of every mail. |
| `GONN_MAIL_TIMEOUT` | `mail.timeout` | live | Time limit for submitting one mail. |
| `GONN_MAIL_CA_FILE` | `mail.ca-file` | live | PEM certificates to trust for the mail server in place of the system's. |
| `GONN_CONTROLS_GPG` | `controls.gpg` | live | GnuPG 1.4, which checks the signatures of control messages, as a name in `PATH` or a path; `off` to check none. |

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
| `GONN_MAX_SESSIONS` | `concurrency.max-sessions` | restart | `256` | Concurrent NNTP sessions, of peers and readers together: one pool for both modes. Sessions that have not logged in yet may use at most half of them (at least one), and each [legacy peer](cli.md#legacy-peers) a quarter (at least one). A further connection gets the greeting `400 Too many connections` and is closed; see [NNTP responses](nntp-responses.md). |
| `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` | `login.max-sessions-per-address` | restart | `8` | Concurrent NNTP sessions from one address that have not logged in yet, in either mode. IPv6 addresses count by their /64. A further connection from that address gets a `400` greeting and is closed. A session stops counting here, and against the half of `GONN_MAX_SESSIONS`, once it has logged in. |
| `GONN_WRITE_BATCH` | `concurrency.write-batch` | restart | `256` | Most concurrent article filings that share one commit. |
| `GONN_OUTBOUND_WINDOW` | `transit.outbound-window` | restart | `256` | Most `CHECK` commands awaiting a reply on each streaming connection to a downstream. A connection carries at most this many articles per round trip, and each holds its article in memory until answered. |

All are positive integers.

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

The daemon writes its stores out together in one sync round. Each round syncs, in this order, every buffer written to since the last round (active and retired ones), then the article store (`articles.pebble`), then `metadata.sqlite`, then every peer queue (`queues/<peer>/`) with new articles since the last round. A store without writes is skipped, so an idle site syncs no file. A round runs every `GONN_SYNC_INTERVAL`, and early when one buffer has taken `GONN_SYNC_BYTES` since its last sync; an early round syncs every store, not only that buffer. Replies to peers do not wait for a round. A reader post does: once it is filed and queued for delivery, it starts a round at once, and gonn answers `240` only after that round has finished, so a confirmed post survives a power loss. Posts that arrive while a round runs share the next one. If the round fails to sync a buffer, the article store or `metadata.sqlite`, the post gets `441 Posting temporarily unavailable` and is not confirmed, although it stays filed and a later round may still write it out. A failed peer queue does not refuse the post: the post is durable without its delivery entries, and that peer gets it from another feed. This holds for cancels and supersedes sent with `POST` too. A clean shutdown ends with a final round. `gonn stats` counts the rounds and times them and the sync of each store; see the [metrics reference](metrics.md).

A sync of `metadata.sqlite` in a round also copies the database's write-ahead log into the database file (a checkpoint), so commits never wait for one. If rounds stall, a commit checkpoints itself once the log reaches about 64 MiB. A round also saves which queued articles are done, without syncing that to the disk. The article store writes its tables in the background, apart from the rounds. While a round syncs its log, new articles wait to be filed, for as long as the disk takes for that one sync.

Apart from the rounds, each buffer syncs itself whenever it writes a new cursor reservation, before it writes beneath it.

A process crash (`kill -9`, the OOM killer, a panic) loses nothing gonn acknowledged, because the kernel still writes out what gonn wrote. Peers may be offered again what they answered since the last round. An OS crash or a power loss can lose what was written since the last round, in each store, apart from reader posts already answered with `240`. After an unclean stop, writing resumes at the reserved position, and the oldest articles in the reserved stretch become unavailable. See [Setting up storage](../handbook/06-storage.md#durability).

## Free space

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_MIN_FREE` | `disk.min-free` | restart | `1GiB` | Free space below which admission pauses. A size as above, or `0` to turn the check off. |

After every sync round, also one that synced nothing, gonn reads the free space of each filesystem that holds the article store, `metadata.sqlite` or an open peer queue: the space an unprivileged user may still write (`statfs` available blocks), once for each store, keeping the lowest reading for each filesystem. All of them are in the storage directory, so that is one filesystem, unless you mount another one below it. If any of them has less than `GONN_MIN_FREE`, the [admission state](metrics.md#admission-state) becomes `low_space`, unless it is `failed` or `disk_full`: offers are deferred (`436` for `IHAVE`, `431` for `CHECK`, and `400` for `TAKETHIS`, which closes the connection), and reader posts get `441 Posting temporarily unavailable`. Readers, delivery and expiry go on, so expiry can free space. The first round that finds enough space on all of them returns the state to `running`.

Entering and leaving the pause are each logged once, naming each filesystem by the directory of a store on it, with its free space:

```text
WARN admission state changed state=low_space reason="low free space: /srv/news/storage has 812 MiB free, below 1 GiB" from=running
INFO admission state changed state=running reason="enough free space: /srv/news/storage has 1.4 GiB free, minimum 1 GiB" from=low_space
```

The article store also looks at its own free space, twice a second and also when `GONN_MIN_FREE` is `0`. Below 10 MB the state becomes `disk_full`, and gonn takes no more articles, so that expiry has room to work. It ends by itself when at least 20 MB are free. See [Admission state](metrics.md#admission-state).

```text
WARN admission state changed state=disk_full reason="out of space: article store: no space left on device" from=low_space error="article store: no space left on device"
WARN admission state changed state=low_space reason="low free space: /srv/news/storage has 600 MiB free, below 1 GiB" from=disk_full
```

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
| `GONN_LOGIN_MAX_DELAY` | `login.max-delay` | restart | `30s` | Longest wait. A Go duration. |
| `GONN_LOGIN_LOCKOUT_AFTER` | `login.lockout-after` | restart | `20` | Failures of an address that lock it out. A positive integer, or `0` to turn the lockout off. |
| `GONN_LOGIN_LOCKOUT` | `login.lockout` | restart | `15m` | How long an address stays locked out. A Go duration. |

gonn counts failed logins in memory, per source address and per login name. An IPv4 address is counted on its own; an IPv6 address is counted with the rest of its /64. After `GONN_LOGIN_DELAY_AFTER` failures, each further attempt from that address or for that name waits 1 s, then twice as long for each further failure, up to `GONN_LOGIN_MAX_DELAY`; when both the address and the name have a wait, the longer one applies. After `GONN_LOGIN_LOCKOUT_AFTER` failures, the address is locked out for `GONN_LOGIN_LOCKOUT`, and counting starts again from nothing when the lockout ends. A name is never locked out, so nobody can keep a reader or a peer from logging in by guessing at its name. A successful login clears the counts of its address and its name. A count ends `GONN_LOGIN_WINDOW` after its latest failure. The counts are lost on restart, and at most 100,000 addresses and 100,000 names are counted; when a table is full, the entry whose latest failure is oldest is dropped.

Transit, reader, and the peers' and the readers' logins on the web share the counts. Behind a reverse proxy, the web needs [`web.trusted-proxies`](site-yaml.md#behind-a-reverse-proxy) to tell the clients apart. An attempt that must wait does so before its password is checked and without taking one of the service's password check slots; on NNTP the wait runs in full even past the session's login deadline (`login.deadline`). A locked-out address gets `481` on NNTP and `429` on the web, without a password check ([NNTP responses](nntp-responses.md), [management API](management-api.md#authentication-for-subscription-endpoints), [reader API](reader-api.md#errors)).

Each failed login, a locked-out one included, logs one line, for tools such as fail2ban. The name is cut to 64 bytes, and quoted when it holds a blank, a quote, an equals sign or a control character, so a name cannot forge a log line:

```
WARN login failed service=reader user=alice addr=192.0.2.7
WARN login failed service=management user="a b" addr=2001:db8::7
WARN login failed service=web-reader user=alice addr=192.0.2.7
```

`service` is `transit`, `reader`, `management` for the peers' API, or `web-reader` for the web newsreader.

`addr` is the client's address, not its /64. Each lockout logs its start and its end once, with the address as counted. The daemon checks for lockouts that have ended once a minute, so an end is logged within a minute even if the address does not come back:

```
WARN login lockout started addr=2001:db8:1:2::/64 until=2026-12-14T12:15:00.000+01:00
INFO login lockout ended addr=2001:db8:1:2::/64
```

## Control messages

| Variable | Key and flag | Change | Default | Meaning |
|---|---|---|---|---|
| `GONN_MAX_PENDING_CONTROLS` | `controls.max-pending` | restart | `10000` | Most `newgroup`, `rmgroup` and `checkgroups` control messages pending review. A positive integer. |
| `GONN_CHECKGROUPS_MAX_BYTES` | `controls.checkgroups-max-bytes` | restart | `1MiB` | Largest `checkgroups` body that is listed. A size. |
| `GONN_CHECKGROUPS_MAX_LINES` | `controls.checkgroups-max-lines` | restart | `20000` | Most lines in a `checkgroups` body that is listed. A positive integer. |
| `GONN_MAX_PENDING_CHECKGROUPS_BYTES` | `controls.max-pending-checkgroups-bytes` | restart | `64MiB` | Most bytes of group lists, with their scopes and serials, stored for all pending `checkgroups` together. A size. |

A feed's `newgroup` or `rmgroup` that would change the catalogue, and is not [genuine](cli.md#genuine-messages), becomes pending in `metadata.sqlite`, one entry per command and group: a newer one replaces the older. A `checkgroups` becomes pending once per scope, replacing an older one by its serial or `Date`, unless a newer one was applied ([CLI reference](cli.md#pending-checkgroups)). Once `GONN_MAX_PENDING_CONTROLS` entries are pending, a control message for a new command and group is not listed; one that replaces a pending entry still is, and so is one that is worth more than a pending [`newgroup` for a new group](cli.md#newgroups-for-new-groups), which goes for it. The article is filed and relayed either way. While the list is full, gonn logs at most one warning a minute:

```text
WARN pending control list full, control messages are not listed limit=10000 message-id=<flood@example.net> command=newgroup group=alt.flood
```

If an entry goes for the message, the line has `a newgroup for a group that is not carried went for a control message` after the comma.

A `checkgroups` whose body exceeds `GONN_CHECKGROUPS_MAX_BYTES` or `GONN_CHECKGROUPS_MAX_LINES` is not listed, and nothing is logged. The article is filed and relayed. An alt-wide `checkgroups` (about 20,500 lines and 1.07 MB in the ISC newsgroups list) exceeds the defaults, so it is not listed; this is intended. Raise both limits to review one.

The group lists of all pending `checkgroups` together are also capped at `GONN_MAX_PENDING_CHECKGROUPS_BYTES`. A `checkgroups` that would take them past it is not listed, even in place of a pending one; a replacement counts its own size in place of the old one's. The article is filed and relayed either way, and gonn logs at most one warning a minute:

```text
WARN pending checkgroups exceed their size cap, checkgroups are not listed cap-bytes=67108864 message-id=<cg@example.net> scope=de.comp
```

`gonn group control list` shows the number pending and the limit ([CLI reference](cli.md)). Entries moved from an older `groups.yaml` at the upgrade are kept even beyond the limit.
