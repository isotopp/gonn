# 5. Configuration

This chapter explains where gonn keeps its configuration, how to change it on a running site, and which changes need a restart. It describes the settings that shape the whole site. For a complete list of keys, see the [`site.yaml` reference](../reference/site-yaml.md) and the [environment variable reference](../reference/environment.md).

## Where configuration lives

| File (in the site directory) | Holds | Changed with |
|---|---|---|
| `site.yaml` | Site name, listeners, article limits, expiry time, TLS paths, data paths, runtime settings | `gonn config set`; runtime settings by editing |
| `storage.yaml` | Buffers, metabufs, and storage rules | `gonn storage ...` (chapter 6) |
| `storage-proposed.yaml` | Staged storage changes, waiting for `gonn storage sync` | `gonn storage ...` |
| `groups.yaml` | Carried groups. Control messages waiting for review are in `metadata.sqlite`. | `gonn group ...` (chapter 7) |
| `junk-groups.txt` | The unknown groups that you decided against | `gonn group unknown ...`, `gonn group junk ...` ([chapter 7](07-groups.md#the-junk-list)) |
| `spam-rules.yaml` | Your own rules of the spam filter | `gonn spam rule ...` ([chapter 19](19-spam-filter.md#rules-of-your-own)) |
| `control-keys.yaml`, `control-keys.gpg` | The keys that sign control messages, and their groups | `gonn group control key ...` ([chapter 7](07-groups.md#the-keys)) |
| `nnrp/readers.yaml` | Reader accounts, their group patterns and limits, password verifiers | `gonn reader ...` (chapter 10) |
| `admins.yaml` | The accounts of the [admin interface](20-admin-interface.md#who-gets-in), with password verifiers | `gonn admin ...` (chapter 20) |
| `nnrp/moderators` | The mail addresses for posts to moderated groups | `gonn moderators ...` (chapter 10) |
| `nnrp/motd.txt` | The message of the day | `gonn motd ...` (chapter 10) |
| `peers/<peer>/identity.yaml` | A peer's credentials, or the addresses of a [legacy peer](08-peers.md#legacy-peers), outbound address and TLS settings, queue window, number of outbound connections | `gonn peer inbound set`, `gonn peer outbound set`, `gonn peer legacy ...` (chapter 8) |
| `peers/<peer>/allowed.yaml`, `requested.yaml`, `effective.yaml` | A peer's subscription | `gonn peer subscription ...` (chapter 9) |
| Environment variables `GONN_*` and `serve` flags | Any `site.yaml` setting outside `paths`, for one run; they beat `site.yaml` | The service manager; read at start |

`init` writes `site.yaml`, `storage.yaml`, the keys and `nnrp/moderators`. The other files appear the first time you make a change that needs them. Until then gonn uses built-in defaults: no carried groups, no readers, no admins and no peers.

## Changing settings on a running site

The usual way to change a setting is through the daemon:

```sh
gonn config set --site /var/lib/gonn articles.max-bytes 1048576
```

The daemon checks the new value, applies it, and saves `site.yaml`, in that order. If the value is invalid or cannot be applied, for example because a listener address is already in use, the command fails and nothing changes:

```console
$ gonn config set --site /var/lib/gonn articles.history-window 30d
gonn: articles.history-window must be a positive duration such as 2160h, not "30d"
```

Changes take effect at once. A listener change opens the new address before closing the old one, so a failure leaves the old listener in place. Sessions in transit mode that arrived on a closed address carry on until they end. Sessions in reader mode on a closed address are disconnected.

**In the browser,** the page **Settings** of the [admin interface](20-admin-interface.md#settings-what-is-in-use-and-from-where) shows every setting with its value and source, and changes most of them. It says beforehand whom a change cuts off. Some settings [only the command changes](15-security.md#what-an-admin-session-cannot-do).

**gonn remembers each change.** `gonn admin log` lists what was changed, when, and whether it worked ([the journal](20-admin-interface.md#the-journal)).

To see what is in effect:

```sh
gonn config show --site /var/lib/gonn
```

This prints the daemon's active settings, which can differ from `site.yaml` if someone has edited the file without reloading.

To see where each value comes from, add `--sources`. Every setting gets one line with the value in use and its source: `flag`, `env`, `site.yaml` or `default`:

```console
$ GONN_ARTICLES_MAX_BYTES=200000 gonn serve --site /var/lib/gonn --sync.interval 5s &
$ gonn config show --site /var/lib/gonn --sources
SETTING                                 VALUE           SOURCE
path-identity                           gonn            site.yaml
mail-complaints-to                      ""              default
nntp.enabled                            true            site.yaml
...
articles.max-bytes                      200000          env
...
sync.interval                           5s              flag
sync.bytes                              67108864        default
...
```

A key in `site.yaml` counts as `site.yaml` even when it holds the default value; `default` means no source sets it. The value is the one in use, which for a key `site.yaml` omits is not always what `gonn init` writes: without `nntp.enabled`, the NNTP listeners are off. After a `reload` the sources follow the reloaded `site.yaml`. The runtime settings keep the values and sources they had at start, since only a restart applies them. The daemon also logs the sources at start and after each `reload`, in a line beside the runtime settings:

```text
INFO settings sources path-identity=site.yaml mail-complaints-to=default ... articles.max-bytes=env ... sync.interval=flag sync.bytes=default ...
```

### Value formats

| Kind | Format | Examples |
|---|---|---|
| Boolean | `true` or `false` (also `1`, `0`, `t`, `f`) | `true` |
| Address | `host:port`, numeric port. Empty turns the listener off. | `[::]:563`, `192.0.2.10:119`, `''` |
| Duration | Go duration: hours, minutes, seconds. No days. | `2160h` (90 days), `720h` (30 days), `90m` |
| Byte count | Plain integer | `131072` |
| Time of day | `HH:MM`, 24-hour, server-local, two digits each | `03:14` |

## Editing files by hand

You can edit any of the files above with a text editor, then tell the daemon to read them again:

```sh
gonn reload --site /var/lib/gonn
```

With systemd, `systemctl reload gonn` does the same, and so does **Reload the files…** on the page **Settings** in the browser, which first lists the settings that will change.

`reload` reads `site.yaml`, `groups.yaml`, `junk-groups.txt`, `spam-rules.yaml`, `control-keys.yaml`, `control-keys.gpg`, `admins.yaml`, `nnrp/readers.yaml`, `nnrp/moderators`, `nnrp/motd.txt`, `storage.yaml`, every peer's files, the TLS certificate, and the mail password. It checks all of them before applying any. If anything is wrong, it reports the error and the daemon carries on with the settings it had:

```console
$ gonn reload --site /var/lib/gonn
gonn: /var/lib/gonn/site.yaml: articles.max-bytes and articles.history-window must be positive
```

Fix the file and run `reload` again. Until you do, the file on disk and the running site disagree, and the next restart will fail on the same error. Treat a failed reload as something to fix now.

Things to know about hand edits:

- **Unknown keys are errors.** A misspelled key is reported, not ignored.
- **Leave `version` at the top of `site.yaml` as it is.** It is the format of the file, `2` for this gonn, not a setting, and gonn writes it on every save. A file without it is an older format, version 1, which `gonn serve` migrates on start and keeps as `site.yaml.v1` ([chapter 16](16-upgrading.md#what-happens-on-start)).
- **gonn saves the files again, but keeps your notes.** The next `config set`, `storage`, `group`, `reader`, `admin`, or `peer` command saves the file it changes from the daemon's settings. It changes only the values that differ and keeps your comments (above, beside and below a key) and the order of keys. Entries in a list keep their comments by `name` (groups, buffers, metabufs, rules, admins) or `username` (reader logins), so adding one does not move another's notes. A value the command changes, a rotated password's verifier for instance, replaces the old one. Every save writes two-space indentation, list dashes indented under their key; a file indented otherwise is re-indented on its first save, with its comments. Blank lines between keys are dropped. Comments you add to `storage-proposed.yaml` stay until `storage sync`, which keeps those of `storage.yaml` instead. `peers/<peer>/effective.yaml` is generated and rewritten whole.
- **Buffers and metabufs cannot be changed by hand.** `reload` applies changes to storage *rules* in `storage.yaml`, but rejects changes to the buffers with `buffer changes require storage commands` and to metabuf membership with `metabuf changes require storage sync`. Use the commands in chapter 6.
- **Load an edit before the next command.** A command never overwrites an edit that is not loaded. It changes nothing, and names the file:

  ```text
  gonn: /var/lib/gonn/groups.yaml has changes that are not loaded yet; run gonn reload, or undo them
  ```

  The same holds for `nnrp/motd.txt`, `nnrp/moderators`, `junk-groups.txt` and `spam-rules.yaml`, and for what gonn saves by itself. An edit of comments only does not count, since those are kept. If you delete a file, the next command that saves it writes it again.
- **Do not write `drop` for the spam filter by hand.** It works, but makes no buffer for the copies of dropped articles. Use [`gonn spam mode`](19-spam-filter.md#switch-a-check-to-drop) or `gonn spam rule`.

Write a hand-edited file through a temporary file and a rename, keeping it private to the daemon user, so the daemon never reads half a file:

```sh
install -m 0600 -o gonn -g gonn groups.yaml.new /var/lib/gonn/groups.yaml
```

## What needs a restart

Almost everything applies at once or on `reload`. Two kinds of setting need a restart of `gonn serve`:

- **Data paths** under `paths` in `site.yaml`: `storage`, `peers`, `nnrp`, and `control-socket`. `config set` does not accept them. Edit `site.yaml` and restart; a `reload` with changed paths fails with `changes to site data paths require a daemon restart`.
- **Runtime settings**: the sections `concurrency`, `sync`, `disk`, `metadata`, `controls` and `login` (except `login.deadline`, which `reload` applies), and `transit.outbound-window` and `metrics.storage-interval`, whether set in `site.yaml`, as a `GONN_*` variable or as a `serve` flag. They are read once at start; a `reload` does not apply them. The daemon logs the values it uses:

  ```text
  INFO runtime settings threads=8 ingest-workers=64 max-sessions=256 max-login-sessions-per-address=8 write-batch=256 outbound-window=256 sync-interval=1s ...
  ```

  An invalid value stops the daemon at start with an error naming the setting as it was given: the flag, the variable, or the key in `site.yaml`.

A variable or flag also needs a restart to change: `gonn serve` reads them once. Any setting outside `paths` can be given that way (`GONN_ARTICLES_MAX_BYTES`, `--articles.max-bytes`), and it then beats `site.yaml` until the next start, also across `reload` and `config set`. `config set` of such a key saves it to `site.yaml` and says which variable or flag still sets the value in use. `gonn config show` prints the values in use, and `gonn config show --sources` where each comes from.

A restart closes every connection. Peers reconnect and resend; queued outbound work survives.

## Settings that shape the site

### Site identity

`path-identity` is your site's name in the `Path` header of every article you relay. Set it to your fully qualified Netnews name before exchanging articles, and do not change it afterwards: peers record it, and other sites use it to detect loops. A new site has the placeholder `gonn`.

```sh
gonn config set --site /var/lib/gonn path-identity news.example.net
```

It is also used to generate Message-IDs for reader posts that lack one.

`mail-complaints-to` is an optional abuse address added to the `Injection-Info` header of posts made by your readers. Set it if you have readers:

```sh
gonn config set --site /var/lib/gonn mail-complaints-to abuse@example.net
```

Set it to the empty string to remove it.

### Listeners

Each service has an `enabled` switch and one or more addresses:

| Service | Keys | Defaults |
|---|---|---|
| NNTP, for peers and readers | `nntp.enabled`, `nntp.implicit-tls`, `nntp.starttls` | on, `127.0.0.1:1563`, `127.0.0.1:1119` |
| Reader mode | `reader.enabled` | off |
| Management | `web.enabled`, `web.address`, `web.peers`, `web.readers`, `web.admin`, `web.show-version`, `web.trusted-proxies` | off, `127.0.0.1:8443`, on, off, off, on, none |
| Metrics | `metrics.enabled`, `metrics.address`, `metrics.token-file` | off, `127.0.0.1:9564`, none |

The NNTP service can listen in both TLS modes at once. Set one address to the empty string to offer only the other. An enabled service needs at least one address.

**Peers and readers share the two NNTP listeners.** Every session starts in transit mode, for peers. `MODE READER` switches it to reader mode while `reader.enabled` is on; while it is off, `MODE READER` gets `502` and the connection closes. Turning `reader.enabled` off ends the sessions in reader mode and leaves the peers' sessions running. The session limits, `concurrency.max-sessions`, `login.max-sessions-per-address`, `login.deadline` and the lockout keys under `login`, count the sessions of both modes together. The settings of one mode keep its prefix: `transit.outbound-window` for peers, `reader.posts-per-hour` and `reader.moderated-posts-per-hour` for readers.

The management listener has a switch for each of its web apps. `web.peers` offers the peers' subscription app at `/peers/` ([chapter 9](09-subscriptions.md#letting-the-peer-manage-its-own-request)), and `web.readers` the [web interface for readers](10-readers.md#the-web-interface-for-readers) at `/readers/`, a newsreader in the browser. `web.admin` offers the [admin interface](20-admin-interface.md) at `/admin/`. An app that is off answers `404`. Each app has its version in its path, such as `/peers/v1/`. `/peers/`, `/readers/` and `/admin/` lead to the current one, so give people those addresses.

`/` is a welcome page in two parts: the web interfaces that are on, each with whom it is for and which login it wants, and below them the documentation. If no interface is on, the page has only the documentation. At its end it shows the version of gonn; `gonn config set web.show-version false` takes that away. **The handbooks need no login and have no switch:** whoever reaches the listener can read this documentation at `/handbooks/operator/`, the [handbook for peers](../peer/README.md) at `/handbooks/peer/`, and the [handbook for readers](../reader/README.md) at `/handbooks/reader/`. They are the same on every site and show nothing of yours. [Chapter 15](15-security.md#network-exposure) says how to keep them from the public all the same.

The conventional NNTP ports are 563 for implicit TLS and 119 for STARTTLS. On Linux, ports below 1024 need `CAP_NET_BIND_SERVICE` (chapter 3). Peers and readers use the same ports, so a site needs only these two. A [legacy peer](08-peers.md#legacy-peers), which feeds without TLS, needs `nntp.starttls`: gonn looks at addresses only there.

### Behind a reverse proxy

The management listener can stand behind a web server, for example to share port 443 with other sites. Any reverse proxy will do that passes requests on as they are. It must do what the table says:

| The proxy must | Otherwise | Apache |
|---|---|---|
| call gonn over HTTPS | `400` | `SSLProxyEngine`, and `https://` in `ProxyPass` |
| leave paths as they are, above all `%2F` | Articles with a `/` in their Message-ID are not found | `AllowEncodedSlashes NoDecode`, `nocanon` |
| pass on `Host` as the browser sent it | Changes, and logins of admins, from some browsers get `403` `other_site` | `ProxyPreserveHost On` |
| add the client's address to `X-Forwarded-For`, after what the client sent or in its place | All users share one count of failed logins, and posts name the proxy | It does so by itself |
| wait up to 150 seconds for a reply. gonn can work for two minutes, for example while a mail server takes a post. | The user sees an error, although the post goes out | `timeout=150` |
| take bodies of 1 MiB, or twice `articles.max-bytes` and 64 KiB more if that is larger | `413` from the proxy for a long post | Its default limit is far higher |
| give up a connection to gonn that was idle for less than 60 seconds, when gonn closes it | Now and then an error for a request that met the closing | `ttl=30` |
| pass on `Cookie`, `Set-Cookie`, `Authorization` and `Retry-After` | Nobody can log in, or stay so | It does so by itself |

Offer browsers HTTP/2: the interface has many small requests. Between the proxy and gonn, HTTP/1.1 is enough.

[`examples/proxy/apache.conf`](../examples/proxy/apache.conf) is a virtual host for Apache 2.4 that does all this:

```apache
AllowEncodedSlashes NoDecode
ProxyPreserveHost On
SSLProxyEngine On
SSLProxyVerify require
SSLProxyCACertificateFile "/etc/ssl/certs/ca-certificates.crt"
ProxyPass "/" "https://127.0.0.1:8443/" nocanon timeout=150 ttl=30
```

Apache checks gonn's certificate against the name in `Host`, since it passes that on. So give gonn a certificate for the public name too, such as the one Apache uses (chapter 4). Apache with LibreSSL, as on macOS, does not accept the certificate that `gonn init` makes; it needs one from a CA.

Then tell gonn the address from which the proxy connects:

```sh
gonn config set --site /var/lib/gonn web.trusted-proxies 127.0.0.1
```

From then on `login failed` lines and posts have the address of the client. Check it: log in with a wrong password through the proxy from another computer, and look for the line in the log. The [`site.yaml` reference](../reference/site-yaml.md#behind-a-reverse-proxy) says how gonn reads the header, and whom not to trust.

**To keep the [admin interface](20-admin-interface.md) to known addresses,** let the proxy refuse `/admin` to all others. The example has the lines, commented out, and [chapter 20](20-admin-interface.md#limit-it-to-some-addresses) explains them.

An access log of the proxy shows which address read which article ([what you can see of a reader](15-security.md#what-you-can-see-of-a-reader)). The example therefore leaves `/readers/` out of it.

### Article limits

These apply to everything the site accepts: articles from peers and posts from readers.

| Key | Default | Meaning |
|---|---|---|
| `articles.max-bytes` | `131072` (128 KiB) | Largest article accepted. gonn rejects a larger one when it arrives. Raise it if you carry binaries. |
| `articles.history-window` | `2160h` (90 days) | How long a Message-ID is remembered at least; up to eight days longer. Also the oldest posting date accepted. |
| `articles.crosspost-limit` | `5` | Most distinct groups a reader post may name. Does not apply to peer feeds. |
| `articles.owner-withdrawal-window` | `720h` (30 days) | How long readers can cancel or supersede their own posts. |
| `articles.expire-at` | `03:14` | When daily expiry runs, server-local time. |

The history window does two jobs. History keeps the Message-ID of every article gonn accepted or [rejected](../reference/nntp-responses.md#rejected-articles) for at least this long after it arrived, so that the same article is refused if it is offered again. gonn forgets history by the week, so it keeps an ID for up to eight days longer. And an article whose `Injection-Date`, or `Date` without it, is older than the window is rejected, so an old article cannot slip back in after history has forgotten it. A longer window means a larger article store, but filing does not get slower. A shorter one refuses more late or re-injected articles. A change takes effect at the next expiry. 90 days is a common choice. Do not set it shorter than the time articles take to propagate to you, which is usually days at most.

Expiry runs daily at `expire-at`. Pick a quiet time that does not collide with backups. Chapter 12 covers what expiry does.

### TLS

`tls.certificate` and `tls.key` are the paths to the site's certificate chain and key, relative to the site directory or absolute. Change them together by editing `site.yaml` and reloading; setting one at a time with `config set` fails because the pair would not match. Chapter 4 covers certificates.

### GnuPG for signed control messages

gonn has GnuPG 1.4 check the signatures of the messages that create and remove groups ([chapter 7](07-groups.md#control-messages)). `controls.gpg` names the program: a name to look up in `PATH`, or a path. The default is `gpg1`; `off` checks nothing.

**It must be GnuPG 1.4.** `de.*` signs with a key of 1996 in the format of PGP 2, and with MD5. GnuPG 2.1 and later cannot check that, so gonn refuses them. 1.4 can be installed beside the `gpg` your system has; it does not replace it.

| System | How to get it |
|---|---|
| Debian 11 to 13 | `apt install gnupg1` |
| Enterprise Linux 8 and 9 | `dnf install gnupg1`, from the EPEL repository, which you have to enable first |
| Enterprise Linux 10 | We know of no package. Take the program from gonn's container image, as below. |
| gonn's container image | It [has the program](18-containers.md#gnupg-in-the-image). Nothing to do. |

The Debian package calls the program `gpg1`, so the default finds it. On Enterprise Linux, `rpm -ql gnupg1` shows its path. The one in the image (of versions after 0.6.0) is linked statically and needs nothing else from the image. With Podman, copy it out as root, on a machine of the same architecture:

```sh
podman create --name gonn-gpg1 ghcr.io/isotopp/gonn:<version>
podman cp gonn-gpg1:/usr/local/bin/gpg1 /usr/local/bin/gpg1
podman rm gonn-gpg1
```

For a program with another name or place, set the path. It takes effect at once:

```sh
gonn config set --site /var/lib/gonn controls.gpg /opt/gnupg1/bin/gpg
```

**See that it works:**

```console
$ gonn stats --site /var/lib/gonn | grep 'control message check'
control message check: ready; GnuPG 1.4.23
```

Otherwise the line gives the reason, for example `not ready; reason: exec: "gpg1": executable file not found in $PATH`. The log has the same as `signatures of control messages are checked`, or `are not checked`, and Prometheus has [`gonn_control_check_ready`](../reference/metrics.md#control-messages). While the program does not work, gonn looks again every minute, so you need no reload after you have installed it.

**Until it works, signed messages have no effect.** Those that name a group you carry wait for review. The others are rejected, and do not come again. So install GnuPG before you connect the first peer.

### Data paths

| Key | Default | Holds |
|---|---|---|
| `paths.storage` | `storage` | All data: buffers, `articles.pebble`, `metadata.sqlite`, the peers' queues (`queues/`) and the web readers' databases (`users/`) |
| `paths.peers` | `peers` | One directory per peer, with credentials and subscriptions |
| `paths.nnrp` | `nnrp` | Reader accounts, the message of the day, and the moderators list |
| `paths.control-socket` | `run/control.sock` | The control socket |

Relative paths are relative to the site directory. Changing a path does not move anything: stop the daemon, move the files, edit `site.yaml`, and start it. If you move the control socket, its directory must exist, belong to the daemon user, and be inaccessible to anyone else.

## Runtime tuning

The runtime settings set concurrency, how often the stores are synced to disk, the free space below which gonn stops taking articles, the login failure counter, and the control messages pending review. The defaults suit most sites; change them only when monitoring shows a reason. The [environment variable reference](../reference/environment.md) lists them all. Chapter 6 explains the sync and free-space settings and chapter 14 the concurrency settings.

Each has three forms, which take the same syntax: a key in `site.yaml`, a variable, and a `gonn serve` flag named like the key. The most specific wins: the flag, then the variable, then `site.yaml`, then the default. For example, these all set the sync interval:

```yaml
sync:
  interval: 500ms
```

```sh
GONN_SYNC_INTERVAL=500ms gonn serve
gonn serve --sync.interval 500ms
```

`site.yaml` keeps them with the rest of the configuration. The file `gonn init` writes lists every runtime setting commented out, with its default and a line describing it, so you can see what exists:

```yaml
# sync:
#   # Time between sync rounds.
#   interval: 1s
```

To change one, remove the `# ` before the section and the key, set the value, and restart. `config set` keeps these commented lines when it saves the file. With systemd you can also set variables in a drop-in:

```sh
systemctl edit gonn
```

```ini
[Service]
Environment=GONN_THREADS=8
Environment=GONN_SYNC_INTERVAL=500ms
```

Either way, restart to apply:

```sh
systemctl restart gonn
```

## Keeping configuration under version control

Tracking the configuration in git makes changes reviewable and reversible. Not every file is safe to commit.

| Safe to commit | Do not commit |
|---|---|
| `site.yaml`, `storage.yaml`, `groups.yaml`, `junk-groups.txt`, `spam-rules.yaml`, `nnrp/moderators`, `nnrp/motd.txt` | `nnrp/readers.yaml` (password verifiers) |
| `peers/*/allowed.yaml`, `requested.yaml` | `peers/*/identity.yaml` (outbound passwords in clear, inbound verifiers) |
| | `admins.yaml` (password verifiers) |
| | `tls/key.pem`, the metrics token file, the mail password file |
| | `storage/` (data, not configuration; it also shows what people read) |

Because gonn saves the files itself, commit after each change you make, from a copy rather than by putting the site directory itself under git. Never point git at a live site directory: a checkout can replace a file the daemon is writing.

## See also

- [`site.yaml` reference](../reference/site-yaml.md)
- [Environment variable reference](../reference/environment.md)
- [Setting up storage](06-storage.md)
- [TLS certificates](04-tls.md)
