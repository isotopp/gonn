# gonn

Build the executable with `go build -mod=vendor -o gonn .`.

Initialize a site and run it in the foreground.

```sh
./gonn init --site ./news
./gonn serve --site ./news
```

Initialization generates a self-signed certificate for localhost. To use an existing PEM certificate chain and private key, pass both `--tls-cert` and `--tls-key` to `gonn init`.

The transit listener defaults to implicit TLS on loopback port 1564 and mandatory STARTTLS on loopback port 1118. A remote peer will need a reachable listen address and TLS credentials it trusts. Use the NNTP port that matches the peer's TLS mode.

Use the same site directory when administering the daemon from another terminal.

```sh
./gonn stats --site ./news
./gonn operator config show --site ./news
./gonn operator config set --site ./news transit.implicit-tls 127.0.0.1:2563
```

`gonn stats` lists the listening addresses, followed by counters since the daemon started, one `name: value` per line:

- Articles accepted, with their bytes, and articles refused as already known, rejected, or deferred. Reader posts count with feed articles.
- The filing writer's batches, the articles they held, and the time it spent running them. If that time grows almost as fast as the uptime, the writer is saturated.
- Syncs of each cycbuff and the time they took.
- For each outbound peer, its accepted, refused, and deferred replies, and the deliveries waiting in its queue.
- The storage section, grouped by metabuf in configuration order. Each metabuf has lines that start with `storage metabuf <name>`: its members in member order, the sum of their article counts, the arrival and posting times of the oldest and newest article across them, its current member (`none` when no member is active), and its ring horizon. The horizon is the history ID of the newest article the ring has overwritten, `0` until it has overwritten one, and `horizon arrived` gives that article's arrival time while its history entry exists, else `none`. After each metabuf come its members, in member order, with lines that start with `storage <cycbuff>`: its state (`active` or `retired`), its capacity in bytes, its fill level, its article count, the arrival and posting times of its oldest and newest article, and `yes` or `no` for whether it is the metabuf's current member, whether it is marked for automatic removal, and whether it is ready for removal (retired with no article references left). Cycbuffs that no metabuf lists come last, sorted by name. Times are RFC 3339 UTC, or `none` when there is no article.

```
storage metabuf ring members: small, large
storage metabuf ring articles: 10
storage metabuf ring oldest arrived: 2026-12-11T06:36:30Z
storage metabuf ring oldest posted: 2026-12-11T05:54:29Z
storage metabuf ring newest arrived: 2026-12-11T06:36:31Z
storage metabuf ring newest posted: 2026-12-11T06:06:29Z
storage metabuf ring current member: large
storage metabuf ring horizon: 17
storage metabuf ring horizon arrived: 2026-12-11T06:36:30Z
storage small state: retired
storage small capacity bytes: 13719
storage small fill: 100.0%
storage small articles: 4
storage small oldest arrived: 2026-12-11T06:36:30Z
storage small oldest posted: 2026-12-11T06:02:29Z
storage small newest arrived: 2026-12-11T06:36:30Z
storage small newest posted: 2026-12-11T06:05:29Z
storage small current: no
storage small auto-remove: yes
storage small ready for removal: no
storage large state: active
...
```

The storage figures are approximate. The article count is the number of article references to the buffer. It includes withdrawn articles until daily expiry and overwritten articles until the wrap sweep clears them. A background task recounts each buffer once a minute, and the count reads `pending` until the first count after start. A metabuf's count is the sum of these cached counts, and reads `pending` while any member's does. The oldest article is the oldest reference whose record is still in the buffer, and the newest is the most recently filed reference. A metabuf's oldest and newest are the earliest and latest filed of its members'. The current member is read from the recorded turn: the member the next article goes to, as far as gonn knows without waiting for filing. The fill level is the share of the buffer's data area that holds articles, and stays at 100% once the buffer has wrapped. After a restart it includes the positions the spool reserved before shutdown.

Use operator commands for routine changes. To apply a manual edit to `site.yaml`, run `gonn reload --site ./news`. A failed reload preserves the running settings. Changes to paths under `paths` take effect after a restart.

Run administrative commands as the daemon's OS user. The default control socket is `run/control.sock` inside the site directory. If you configure a different socket path, its parent directory must exist, belong to the daemon user, and allow access only to that user.

Manage the carried-group catalogue through the running daemon.

```sh
./gonn operator group add --site ./news local.admin --moderated
./gonn operator group moderate --site ./news local.admin false
./gonn operator group list --site ./news
./gonn operator group remove --site ./news local.admin
```

Group policies accept comma-separated exact names such as `comp.test`, hierarchy patterns such as `comp.*`, and an explicit catch-all `*`. A leading `!` excludes matching groups. An empty policy selects no groups. More specific matches take precedence and denying patterns win ties. Storage rules use the first matching rule in configuration order.

Transit accepts authenticated `IHAVE` offers for articles with at least one carried newsgroup. Streaming peers (`CHECK` and `TAKETHIS`) are pipelined: gonn reads further articles while earlier ones are still being filed, and replies in command order. A `TAKETHIS` for an article that another feed is transferring at that moment is refused with `439`, and the session stays open. If that other transfer fails, its sender retries it. The default article size limit is 131,072 bytes and the default posting-age window is 90 days. Set `articles.max-bytes` or `articles.history-window` with `gonn operator config set`. The history window uses Go duration strings such as `2160h`.

Articles are stored in cycbuffs: preallocated files that overwrite their oldest articles when they wrap. Cycbuffs are grouped into metabufs, and storage rules name a metabuf, not a cycbuff. Stage buffers and storage rules through the running daemon. The first matching rule selects the destination metabuf for the whole crosspost, and the final rule must match all groups. `gonn storage buffer add` without `--metabuf` puts the new buffer into the metabuf of the same name, and stages that metabuf too if it does not exist yet, so a new buffer can be named in a rule at once. If a metabuf of that name already exists, the buffer joins it as a new member.

```sh
./gonn storage buffer add --site ./news archive --size 1GiB
./gonn storage rule set --site ./news save-local --groups 'local.*' --to archive
./gonn storage rule list --site ./news
./gonn storage sync --site ./news
```

Storage sync preallocates new buffers before publishing their rules. Staged changes survive a restart and take effect after sync. The active configuration is `storage.yaml`, and staged changes are kept in `storage-proposed.yaml`. If you edit its rules by hand, run `gonn reload` to apply them to the existing buffers and metabufs. Use a rule destination of `trash` to remember an article in history while discarding its body.

The `metabufs:` section lists each metabuf with its ordered member cycbuffs. Each cycbuff belongs to exactly one metabuf. Metabuf and cycbuff names are separate, so a metabuf may share its name with a member:

```yaml
buffers:
  - {name: news1, size: 8 GiB}
  - {name: news2, size: 8 GiB}
metabufs:
  - {name: news, members: [news1, news2]}
rules:
  - {name: default, groups: '*', to: news}
```

To group several buffers, stage an empty metabuf with `gonn storage metabuf add <name>`, then add each buffer with `--metabuf <name>`. The proposal lists members in the order they are added; sync places new members of a running metabuf at its write point, as described below. `--metabuf` must name a metabuf that exists in the staged configuration. `gonn storage metabuf remove <name>` stages the removal of a metabuf that has no members and that no rule names; remove its buffers and redirect its rules first. The sync that removes a metabuf also forgets its current member and ring horizon, so a metabuf added again under the same name starts afresh, with a horizon of zero. Like buffer and rule changes, these take effect on `gonn storage sync`, and they are refused while a sync is in progress.

```sh
./gonn storage metabuf add --site ./news news
./gonn storage buffer add --site ./news news1 --size 8GiB --metabuf news
./gonn storage buffer add --site ./news news2 --size 8GiB --metabuf news
./gonn storage sync --site ./news
```

A metabuf writes sequentially. Every article goes to its current member, whose turn starts at its write position and lasts one capacity of its file. When the next article would not fit in the rest of the turn, the next active member in list order becomes current and continues from its own write position, and the first member follows the last. A turn never overwrites its own articles, so each member overwrites only its oldest articles. Each metabuf thus forms one ring with the combined capacity of its active members, and the oldest articles are overwritten first. The current member and the end of its turn are kept in the metadata database, so writing resumes in the same member after a restart. A member already at the end of its turn, for example after a crash moved its write position past the spool reservation, hands off on its next write. If the recorded state names a member that has left the rotation, for example one retired just before a crash, the next active member in list order takes over, as at retirement. If the state is missing or otherwise invalid, the metabuf starts again with its first active member. That can change which old articles are overwritten next, but never makes a stored article resolve to the wrong bytes. Sync and reload refuse a rule that names an unknown metabuf, a rule that names a cycbuff instead of a metabuf, a rule whose metabuf has no active member, a cycbuff listed in two metabufs, and a member that is not a configured cycbuff. Metabuf membership changes through `storage sync`, not `reload`. A `storage.yaml` written before metabufs existed has no `metabufs:` section. It loads as one metabuf per cycbuff, named after the cycbuff, so its rules keep working, and the next saved storage configuration writes the section out.

Adding a member to a metabuf that already has an active member grows it while the server runs, without touching rules. `gonn storage sync` places the new member directly after the metabuf's current member in its member list, which it saves to `storage.yaml`, and makes it current as soon as the sync activates it. Its turn starts at its write position and lasts one capacity, like any other turn, and is recorded before its first article. Filing continues during the sync, and no article is deferred because of it: the article after the sync goes to the new member. No retained article is overwritten until the new member has been filled once. The previous current member's unwritten rest waits for its next turn, so until then its last articles outlive newer articles in the members after it. Several members added to one metabuf in the same sync keep their staged order, and the first of them becomes current. A metabuf without an active member, for example a new one or one whose members are all retired, keeps the staged order and starts with its first new member.

`gonn storage buffer list` shows the active buffers grouped by metabuf: one line per member with its metabuf, name, capacity, write state, and retained article count, with metabufs and members in configuration order. A metabuf without members still gets a line, with dashes in the other columns. The write state is `active` or `retired`. A retired buffer's state adds `auto-remove` when it is marked for automatic removal, and `ready for removal` once no article references it, for example `retired, auto-remove, ready for removal`. The retained article count is the number of articles a reader can still retrieve from the buffer. List a buffer's articles and posting cutoffs with `gonn storage buffer list <name>`. `gonn storage buffer retire <name>` takes a member out of its metabuf's rotation without touching the rules that name the metabuf. Retirement closes the buffer to new writes but keeps its articles in place; nothing is copied to another member. If the retired buffer was the current member, its turn ends at once: the next active member in list order becomes current, for one capacity from its write position, and the switch is recorded before the command returns. An article being filed when its member is retired is filed in the metabuf's new current member instead of being deferred. Before retiring the last active member of a metabuf, redirect every active rule that names the metabuf and sync; until then, gonn refuses the retirement. A retired member drains passively, in step with the rest of its metabuf. Each metabuf records its ring horizon: the newest article, in filing order, that its members have overwritten. The wrap sweep and expiry raise it whenever they clear references to overwritten articles, including those a member overwrote before it was retired, and it survives restarts. An article in a retired member becomes unavailable as soon as it was filed before the ring horizon, since the ring would have overwritten it by then had its buffer stayed in the rotation, or when its posting timestamp passes the posting cutoff, whichever comes first. The wrap sweep, which runs every ten seconds, applies the horizon to every retired member on each pass, so a retired buffer shrinks as fast as the ring moves. While the ring has not overwritten anything yet, the horizon is zero and only the posting cutoff applies. When a metabuf has no active member left, its horizon stops moving and the posting cutoff empties the rest. Draining a retired buffer does not move the horizon. Use `gonn storage buffer drain <name>` to expire those articles immediately instead: the drain also clears their article references, so `gonn storage buffer remove <name>` can delete the retired buffer right afterwards. Without a drain, remove the retired buffer once the wrap sweep or expiry has cleared its remaining article references, or mark it for automatic removal. Drained articles stay in history, and are refused as duplicates, until their posting cutoff, like any other expired article.

A retired buffer is ready for removal once no article references it. `gonn storage buffer remove <name>` deletes a ready buffer and refuses one that is still active or still referenced, giving the number of remaining references. `gonn storage buffer remove --automatic <name>` deletes a ready buffer at once. For a retired buffer that still has references, it instead records `auto-remove: true` in the buffer's `storage.yaml` entry, and in a pending proposal. The mark takes effect immediately and survives restarts. Gonn then deletes the buffer, and logs it, as soon as it becomes ready: it checks after each wrap-sweep pass, each expiry run, and each drain, whose output lists the buffers it removed. `gonn storage buffer cleanup` deletes every ready retired buffer at once and reports each removal, and each retired buffer it keeps with the number of references that remain. All removals use the same crash-safe path, and all are refused while a storage sync is in progress; automatic removal waits for the next check instead. A metabuf whose last member is removed stays configured, without members, until `gonn storage metabuf remove` removes it.

Gonn does not sync a cycbuff after every article. A background flush makes stored articles durable every second, or after 64 MiB of writes to a buffer, whichever comes first. A crash can lose articles accepted since the last flush, as with INN. To change these limits, set environment variables before `gonn serve`:

| Variable | Meaning | Default |
|---|---|---|
| `GONN_SYNC_INTERVAL` | Longest time between flushes, as a Go duration such as `500ms` | `1s` |
| `GONN_SYNC_BYTES` | Bytes written to one buffer that trigger an early flush | `64MiB` |
| `GONN_SPOOL_RESERVE` | Positions reserved ahead of the write position by each cursor update | `64MiB` |

The reservation is capped at a sixteenth of each buffer. A larger reservation means fewer cursor syncs. After a crash, writing resumes at the reserved position, and the oldest retained articles that the reservation covers become unavailable. A clean shutdown records the exact position and loses nothing.

Other environment variables set the daemon's concurrency:

| Variable | Meaning | Default |
|---|---|---|
| `GONN_THREADS` | OS threads running Go code (`GOMAXPROCS`) | CPU count, or the container's CPU limit |
| `GONN_INGEST_WORKERS` | Articles being filed at once, across all transit sessions | 8 × `GONN_THREADS` |
| `GONN_MAX_SESSIONS` | Concurrent NNTP sessions per service, transit and reader each | `128` |
| `GONN_METADATA_READERS` | Metadata database connections for queries alongside the writer | `GONN_THREADS` |
| `GONN_WRITE_BATCH` | Most concurrent article filings, or queue appends for one peer, that share a database transaction | `256` |
| `GONN_OUTBOUND_WINDOW` | Most `CHECK` commands awaiting a reply on each streaming downstream. A link carries at most this many articles per round trip, and each holds its article in memory until answered. | `256` |
| `GONN_STORAGE_METRICS_INTERVAL` | How often the article count of each cycbuff in `gonn stats` is refreshed, as a Go duration | `1m` |

Concurrent filings and queue appends commit together, so a busy feed needs far fewer database transactions. A single filing still commits at once. The daemon logs the effective settings when it starts, and refuses to start if a value is invalid.

Run `gonn operator expire` to remove unavailable body references, old history, and stale delivery work. Gonn also runs expiry daily at 03:14 server-local time. Change the schedule with `gonn operator config set articles.expire-at HH:MM`. A retired buffer's bodies expire when they were filed before their metabuf's ring horizon or pass the posting cutoff, whichever comes first. History for unavailable bodies stays until the posting timestamp falls strictly before that cutoff.

Incoming cancels and superseding articles follow ordinary transit admission and relay rules. Gonn uses INN `auth` behavior for local withdrawal. If the target's headers are available, gonn withdraws an unlocked target or a locked target with a matching RFC 8315 SHA-256 or SHA-512 key. If the headers are unavailable, gonn discards the withdrawal request. A later arrival of the target follows ordinary admission.

Gonn files an admitted `Supersedes` article under its own Message-ID regardless of the local withdrawal outcome. On upgrade, gonn discards previously queued withdrawals and held replacements. Already-filed articles and ordinary delivery queues keep their existing state. Gonn ignores the retired `withdrawal` section in existing site files and omits it when saving configuration.

Configure each peer's inbound and outbound feed agreements independently. Use lowercase names for peers.

```sh
./gonn peer inbound set --site ./news upstream upstream-login
./gonn peer outbound set --site ./news downstream news.example.net:563 gonn
./gonn peer status --site ./news downstream
```

The `set` commands prompt for a password without echoing it. For scripts, pass `--password-file PATH` or `--password-file -` to read from standard input. Run the same command again to rotate credentials. Use `peer inbound remove <peer>` or `peer outbound remove <peer>` to remove one agreement without changing the other.

Peer identities are stored in separate directories under the configured peers path. The identity file holds an Argon2id verifier for inbound authentication and the password the daemon needs to log in to an outbound server. Keep the peer directory and its credentials accessible to the daemon user only.

Set each peer's requested subscription and its operator-imposed limits through the running daemon.

```sh
./gonn peer subscription limit --site ./news downstream 'comp.*,!comp.test'
./gonn peer subscription request --site ./news downstream 'comp.*,kiel.*'
./gonn peer subscription show --site ./news downstream
```

An outbound subscription selects a crosspost when at least one of its groups matches both policies. The request keeps patterns outside the current limit, so widening that limit can make more groups effective for future articles.

Each peer directory contains `identity.yaml`, `allowed.yaml`, `requested.yaml`, and `effective.yaml`. The first two subscription files each use a `groups` field. The daemon publishes both expressions together in `effective.yaml` and uses that complete file on startup. Run `gonn reload` to validate and apply hand edits to the source subscription files. On startup, a missing or invalid source file uses the corresponding expression from `effective.yaml` for display. Reload validates certificates and prepares changed listeners before replacing any effective subscription file. Each peer’s effective file is replaced atomically.

### Peer subscription API

Use HTTP Basic authentication over the management HTTPS listener with the peer's inbound credentials. Requests use `/api/v1/peers/{peer}/subscription`.

`GET` returns the current expressions and a strong `ETag` header. For example:

```json
{
  "allowed": "comp.*,!comp.test",
  "requested": "comp.*,kiel.*",
  "effective": {
    "allowed": "comp.*,!comp.test",
    "requested": "comp.*,kiel.*"
  },
  "effectiveGroups": ["comp.lang.go", "comp.lang.python"]
}
```

Send `PUT` with `Content-Type: application/json` and a single `If-Match` header containing the exact quoted ETag from `GET`. The body contains just the requested expression.

```json
{"requested":"comp.lang.*"}
```

A successful save returns `200` with the current representation and its ETag. A missing `If-Match` returns `428 Precondition Required`. An outdated tag, weak tag, wildcard, or list returns `412 Precondition Failed`. Fetch the subscription again before retrying a stale edit. The ETag changes when the active expressions or selected carried groups change. A saved subscription applies to newly arriving articles. Previously queued articles retain their existing queue entries.

## Prometheus metrics

The counters that `gonn stats` prints are also available in the Prometheus text format, as `gonn_*` metrics, in two ways. Use either or both.

- **On the management HTTPS listener**, at `/metrics`, when that listener is enabled. Write a token to a file in the site directory, readable only by the daemon user, and point `metrics.token-file` at it. Requests must send the token as a bearer token. Peer logins cannot read metrics, because they cover every peer. The file is read for each request, so you can replace the token without a reload. Without a token file, `/metrics` does not exist.
- **On a separate plain-HTTP listener**, for a Prometheus on the same host or network. It has no authentication: anyone who can reach its address can read the metrics. It is off by default.

```sh
./gonn operator config set --site ./news metrics.token-file metrics.token
./gonn operator config set --site ./news metrics.address 127.0.0.1:9564
./gonn operator config set --site ./news metrics.enabled true
```

In Prometheus, scrape the HTTPS endpoint with `scheme: https` and `authorization: {credentials_file: ...}`, or the plain listener with the default settings. `gonn stats` lists the plain listener's address as `metrics HTTP`.

## Reader accounts

The separate reader service is disabled by default. Enable it with `gonn operator config set reader.enabled true`. Its default listeners are implicit TLS on loopback port 1563 and mandatory STARTTLS on loopback port 1119. Set `reader.implicit-tls` or `reader.starttls` to change the addresses, and use an empty address to omit one mode. Readers use the site's TLS certificate and dedicated `AUTHINFO USER/PASS` credentials.

```sh
./gonn user add --site ./news reader --groups 'comp.*,!comp.test'
./gonn user list --site ./news
./gonn user groups --site ./news reader 'comp.*,!comp.test,local.news'
./gonn user disable --site ./news reader
./gonn user enable --site ./news reader
```

`user add` and `user rotate <username>` prompt without echo and accept `--password-file PATH` or `--password-file -` for scripts. Group patterns default to an empty policy, which selects no groups. Use `user remove <username>` to revoke an account. The daemon stores reader group policies, disabled accounts, and Argon2id verifiers in the private `readers.yaml` file.

Reader discovery uses the carried catalogue and each account's group patterns. `LIST ACTIVE` lists visible groups. `GROUP` and `LISTGROUP` report article counts and number bounds, and `OVER` returns overview in article-number order. When a cycbuff wraps, the daemon clears overwritten articles from the counts and listings within about 10 seconds. A few filed out of order can remain until daily expiry. Overview uses the retained article for complete headers and skips a record whose article is already gone. Numbers follow successful local filing order, including across buffers.

Authenticated readers can submit ordinary posts with `POST`. Every destination must be carried, allowed by the account's group patterns, and unmoderated. The default crosspost limit is five distinct groups. Change it with `gonn operator config set articles.crosspost-limit <count>`. The site preserves MIME content, supplies missing injection headers, and relays accepted articles to matching peers. Set `path-identity` to a fully qualified site name to generate a missing Message-ID or replace a loopback or RFC 1918 IPv4 suffix supplied by the reader. A replacement keeps the part before `@`, and the `240` response reports the published ID. Readers can cancel or supersede their own posts while the ownership records are retained. Gonn adds the matching site key and relays the request. A replacement must pass the ordinary posting destination rules and receives its own Message-ID and site lock.

Local posts publish the reader connection's hostname and IP address in `Injection-Info` and include the hostname in the `Path` posting diagnostic. If reverse DNS supplies no usable qualified hostname, both headers use the numeric address. Set an optional complaints mailbox with `gonn operator config set --site ./news mail-complaints-to abuse@example.net`. Pass an empty value to clear it.

Locally injected posts carry a site-generated `Cancel-Lock` alongside valid client locks. The site retains ownership information for 30 days from injection. Set the window for new posts with `gonn operator config set articles.owner-withdrawal-window 720h`. Ownership has its own deadline and can outlast the article body and history. The site reserves the Message-ID while ownership remains. Password rotation preserves account ownership, and a recreated login starts with a new account identity. Earlier posts retain their original ownership state.

## Rotate TLS certificates

Replace the certificate chain and key at the paths in `site.yaml`, then run `gonn reload --site ./news` as the daemon user. New TLS connections use a valid replacement. Existing connections continue with the TLS session they negotiated. A missing, expired, malformed, or mismatched replacement leaves the last valid pair in service. The daemon also checks the active paths every 12 hours.

### Apache mod_md

Apache's `installed` event runs after the updated certificate is activated at server startup or reload. On Unix, the hook runs as root and can read the active key in Apache's store. Point the hook at the installed files under `domains`. [Apache MDMessageCmd documentation](https://httpd.apache.org/docs/2.4/mod/mod_md.html#mdmessagecmd)

This Linux example assumes a managed domain named `news.example.com`, an Apache `MDStoreDir` of `/etc/apache2/md`, an RSA certificate, and a daemon user and group both named `gonn`. For other key types or installations, use the actual certificate and key filenames in the store. [Apache certificate store filename code](https://github.com/apache/httpd/blob/2.4.x/modules/md/md_store.c)

Set this directive in Apache's server configuration. If an existing hook handles other events, add the gonn copy to that hook.

```apache
MDMessageCmd /usr/local/sbin/gonn-md-message
```

Save this executable script as `/usr/local/sbin/gonn-md-message`, owned by root. It stages both files on the same filesystem before replacing the published paths. The Apache key remains in Apache's store, and the daemon reads the dedicated copy.

```sh
#!/bin/sh
set -eu

[ "${1:-}" = installed ] || exit 0
[ "${2:-}" = news.example.com ] || exit 0

source_dir=/etc/apache2/md/domains/news.example.com
tls_dir=/etc/gonn/tls
site_dir=/var/lib/gonn
install -d -o root -g gonn -m 0750 "$tls_dir"
tmp_dir=$(mktemp -d "$tls_dir/.rollover.XXXXXXXX")
trap 'rm -f "$tmp_dir/cert.pem" "$tmp_dir/key.pem"; rmdir "$tmp_dir"' 0

install -o root -g gonn -m 0640 "$source_dir/pubcert.pem" "$tmp_dir/cert.pem"
install -o root -g gonn -m 0640 "$source_dir/privkey.pem" "$tmp_dir/key.pem"
mv -f "$tmp_dir/cert.pem" "$tls_dir/cert.pem"
mv -f "$tmp_dir/key.pem" "$tls_dir/key.pem"

if [ -S "$site_dir/run/control.sock" ]; then
    if ! /usr/sbin/runuser -u gonn -- /usr/local/bin/gonn reload --site "$site_dir"; then
        printf '%s\n' 'gonn reload failed; its scheduled TLS check will retry' >&2
    fi
fi
```

For the initial copy, run the hook manually as root after Apache has installed its first certificate. Then initialize gonn as its daemon user, passing the copied paths. For an existing site, set both paths together under `tls` in `site.yaml` and reload.

```sh
/usr/local/sbin/gonn-md-message installed news.example.com
install -d -o gonn -g gonn -m 0700 /var/lib/gonn
/usr/sbin/runuser -u gonn -- /usr/local/bin/gonn init --site /var/lib/gonn \
    --tls-cert /etc/gonn/tls/cert.pem --tls-key /etc/gonn/tls/key.pem
```

### Outbound queues

Gonn queues each retained article once per matching outbound peer at acceptance. Later subscription edits apply to new arrivals. Name each peer after its Netnews Path identity so the daemon can avoid sending an article back to a site that already handled it.

Queues live in separate `outbound.sqlite` files in peer directories. They select newest eligible arrivals first and keep seven days of work by default. To change one peer's window, set `outbound.queue-window` in its `identity.yaml` to a Go duration such as `48h`, then reload. Failed queue writes are logged per peer, and the daemon continues to queue for other peers.

### Review group control messages

A `newgroup` or `rmgroup` article received through a carried group follows
the ordinary transit rules. Proposals that would change your site appear
in the review list. To apply a proposal to your local catalogue or dismiss
it, use the exact Message-ID shown in the list.

```sh
gonn --site "$site" operator controlmsg list
gonn --site "$site" operator controlmsg approve '<newgroup@example.net>'
gonn --site "$site" operator controlmsg ignore '<rmgroup@example.net>'
```

### Outbound TLS and delivery

Outbound feeds use implicit TLS by default. Set `--tls-mode starttls` for a peer that upgrades via STARTTLS. The server name in the certificate must match the address host, or the name supplied by `--tls-name`. For a private CA or a self-signed peer, set `--tls-ca` to a PEM file relative to the site directory or use an absolute path. Gonn authenticates only after verifying TLS.

```sh
./gonn peer outbound set --site ./news downstream 127.0.0.1:8563 gonn \
    --tls-ca downstream-ca.pem --tls-name news.example.net
./gonn operator config set --site ./news path-identity relay.example.net
```

Set `path-identity` to the local site's Netnews name. Outbound articles prepend that identity to `Path` and omit the incoming site-local `Xref`. Other headers and the body keep their original bytes.

Gonn uses streaming when the authenticated downstream supports it and falls back to `IHAVE` for other peers. It keeps one connection open per downstream while there is work to send, and new arrivals are sent right away. An idle connection closes after 30 seconds. A streaming connection offers up to `GONN_OUTBOUND_WINDOW` articles ahead and sends each one as soon as the downstream wants it, so throughput holds up over long round trips.

Temporary failures remain queued and retry within the peer's queue window. Delivery to other peers continues during a downstream outage.

#### Pausing and clearing a peer's queue

Use `gonn peer status <peer>` to see each direction's state, the waiting queue size, and the number of transfers taking place. Use `gonn peer pause <peer> inbound` or `gonn peer pause <peer> outbound` to pause one direction. Leaving out the direction pauses both. `gonn peer resume` accepts the same arguments.

Pausing allows already-started transfers to finish within their deadlines and preserves queued work across a restart. An outbound pause stops delivery while qualifying arrivals can still be queued. To clear waiting work, run `gonn peer purge <peer>`. It reports how many waiting IDs it removed and lets transfers already in flight finish.

### Peer subscription management over HTTPS

Enable the management listener and set its address under `management` in `site.yaml`, or use the running site's operator commands.

```sh
./gonn operator config set --site ./news management.address 127.0.0.1:8443
./gonn operator config set --site ./news management.enabled true
./gonn peer user add --site ./news downstream subscription-operator
```

A peer's primary inbound login and its dedicated management users can read `GET /api/v1/peers/{peer}/subscription` using HTTP Basic over verified HTTPS. The response contains `allowed`, `requested`, the committed `effective` patterns, and `effectiveGroups`, the sorted list of carried groups that match both committed patterns. Management logins can access only their peer, and dedicated logins have subscription access only.

Use `gonn peer user list <peer>`, `gonn peer user rotate <peer> <username>`, and `gonn peer user remove <peer> <username>` to manage dedicated users. Provisioning and rotation accept the same password file and non-echoing prompt options as other peer credential commands. HTTPS uses the site's TLS certificate and reload schedule.

Open the site's management HTTPS address in a browser to use the bundled app. Sign in with the peer name, username, and password. The editor shows the peer's requested patterns, the active local operator limit, and the carried groups selected by both policies. Crossposts can also match groups outside the local catalogue. If a change to the subscription or selected groups makes your draft stale, the app keeps your draft visible until you choose **Reload subscription** to load the current version.

The executable embeds the Vite production build in `web/dist`. A vendored Go build uses those committed assets, and the installed binary serves them alongside the REST API.

After changing the app source, regenerate and commit the production assets. The pinned toolchain was verified with Node.js 26.13.1.

```sh
cd web
npm ci
npm test
npm run build
cd ..
CGO_ENABLED=0 go build -mod=vendor -o gonn .
```
