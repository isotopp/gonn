# Peer files reference

Each peer has a directory `peers/<peer>/` (under `paths.peers`), private to the daemon user. The directory name is the peer's name. gonn reads every subdirectory with a valid peer name and an `identity.yaml` on start and on `gonn reload`. `gonn peer remove` deletes the peer's [queue](#the-queue) and moves its directory to `peers/.removed/<peer>-<UTC time>/`; that name is not a valid peer name, so gonn does not load it.

## `identity.yaml`

The peer's agreements and logins. Written by `gonn peer inbound|outbound set|remove`, `peer legacy inbound|outbound set|remove`, `peer pause|resume`, `peer spam`, and `peer user`. It must be a regular file without group or other permissions, or gonn refuses to load it. Unknown keys are errors.

```yaml
inbound:
  username: upstream-feed
  verifier: $argon2id$v=19$m=65536,t=3,p=1$...
outbound:
  address: downstream.example.com:563
  username: news-example-net
  password: the-password-in-plain-text
  tls-mode: starttls
  tls-ca: peers/downstream-ca.pem
  tls-name: news.downstream.example.com
  queue-window: 48h
  connections: 8
inbound-paused: true
outbound-paused: true
management-users:
  - username: downstream-admin
    verifier: $argon2id$v=19$m=65536,t=3,p=1$...
path-identities:
  - news.downstream.example.com
  - old.downstream.example.com
spam-report-only: true
```

| Key | Meaning | Set by |
|---|---|---|
| `inbound.username` | Login the peer uses to feed you, and to manage its subscription | `peer inbound set` |
| `inbound.verifier` | Argon2id verifier of its password | `peer inbound set` |
| `outbound.address` | `host:port` to connect to | `peer outbound set` |
| `outbound.username`, `outbound.password` | Login to present; the password is stored as given | `peer outbound set` |
| `outbound.tls-mode` | `implicit` (default when absent) or `starttls` | `--tls-mode` |
| `outbound.tls-ca` | PEM file of trusted CAs; relative to the site directory unless absolute. Absent: system CAs. | `--tls-ca` |
| `outbound.tls-name` | Name to verify in the peer's certificate. Absent: the host in `address`. | `--tls-name` |
| `outbound.queue-window` | How long queued articles wait, as a Go duration. Absent: `168h` (7 days). | Hand edit, then `reload` |
| `outbound.connections` | Largest number of connections to open to the peer, 1 to 16. Absent: 4. | `--connections` |
| `legacy` | Feeds without TLS and login, in place of `inbound` and `outbound`; see [below](#a-legacy-peer) | `peer legacy` |
| `inbound-paused`, `outbound-paused` | Direction paused. Ignored without the direction's agreement; gonn drops it when it next writes the file. | `peer pause`, `peer resume`; removing the agreement clears it |
| `management-users` | Subscription-only logins | `peer user` |
| `path-identities` | The names the peer puts in `Path`, lowercase. gonn does not queue an article for the peer when one of them is in its `Path`. Absent: the peer's name is its only identity. | `--path-identity` of `peer inbound set`, `peer outbound set` and the `peer legacy` set commands |
| `spam-report-only` | `true`: [the spam filter](nntp-responses.md#the-spam-filter) drops no article of the peer. Absent: `false`. | `peer spam` |

A peer with neither `inbound`, `outbound` nor `legacy` is listed as `inactive`. An empty file (`{}`) is valid.

Validation on load: usernames 1–255 printable ASCII without spaces or `:`, unique across all peers' inbound and management logins; the outbound address has a host and a port 1–65535; `tls-mode` is `implicit` or `starttls`; `queue-window` is not negative; `connections` is 1–16; each Path identity is one or more dot-separated parts of letters, digits, `-` and `_`. Error messages never include passwords.

### A legacy peer

A peer whose feeds run without TLS and login has `legacy` in place of `inbound` and `outbound`. With both, gonn refuses to load the file.

```yaml
legacy:
  from:
    - news.example.org
    - 192.0.2.0/28
    - 2001:db8:1:2::/64
  outbound:
    host: news.example.org
    port: 119
    queue-window: 48h
    connections: 8
```

| Key | Meaning | Set by |
|---|---|---|
| `legacy.from` | The host names, addresses and networks the peer connects from. Absent: the peer may not feed you. | `peer legacy inbound set` |
| `legacy.outbound` | Where to feed the peer. Absent: you do not feed it. | `peer legacy outbound set` |
| `legacy.outbound.host` | Host name or address to connect to; an IPv6 address without brackets. Its zone may have letters, digits, `.`, `-` and `_`. | `peer legacy outbound set` |
| `legacy.outbound.port` | Port to connect to. Absent: 119. | `peer legacy outbound set` |
| `legacy.outbound.queue-window` | As `outbound.queue-window` | Hand edit, then `reload` |
| `legacy.outbound.connections` | As `outbound.connections` | `--connections` |

gonn checks these on load by the same rules as [the commands](cli.md#legacy-peers): no network wider than a /24 for IPv4 or a /64 for IPv6, no loopback, unspecified, multicast, link-local or broadcast address, and no overlap between two peers. `legacy` needs `from` or `outbound`.

## `allowed.yaml` and `requested.yaml`

The subscription sources: your limit and the peer's request. Created empty when the peer is first configured.

```yaml
groups: comp.*,sci.*,!comp.binaries.*
```

| File | Written by |
|---|---|
| `allowed.yaml` | `peer subscription limit` |
| `requested.yaml` | `peer subscription request`, the management API and web app |

Edit by hand and `gonn reload` to apply. An invalid pattern fails the reload. On start, a missing or invalid source file is replaced, for display, by the matching pattern in `effective.yaml`.

## `effective.yaml`

The patterns in force, written by gonn whenever it applies a subscription. On start, gonn routes by this file, so a half-finished hand edit of the source files cannot change what peers receive until a successful reload. Do not edit it.

```yaml
allowed: comp.*,sci.*,!comp.binaries.*
requested: comp.lang.*,sci.*
```

## The queue

The peer's delivery queue is not in its directory but with the other data, in the directory `queues/<peer>/` in the storage directory (`paths.storage`). gonn makes it, and `queues/`, when the first article is queued for the peer. It holds **segments**:

```console
$ ls /var/lib/gonn/storage/queues/downstream.example.com
1797529009535736000.segment
1797529010265056000.progress
1797529010265056000.segment
$ head -n 2 /var/lib/gonn/storage/queues/downstream.example.com/1797529010265056000.segment
2026-12-17T17:36:50.265056Z cad838f2778c85a28cb6526e5592a53a 11704390 257 <backlog-041182@example.net>
2026-12-17T17:36:50.264845Z cad838f2778c85a28cb6526e5592a53a 11704675 257 <backlog-041154@example.net>
```

| File | What it is |
|---|---|
| `<start>.segment` | One line for each article: when it was queued (UTC), the identity of its buffer, its position and length there, and its Message-ID. `<start>` is the time of the first line, in nanoseconds since 1970, so the names sort by age. The file only grows. gonn starts a new one when the last has reached 4 MiB, about 30,000 articles, or when the times of its first article and the next are an hour apart. |
| `<start>.progress` | Which lines of the segment are done. It is there once the peer has answered something. |

100,000 articles with Message-IDs of 60 characters take about 14 MB. You can read a segment with `less` and count its lines with `wc -l`, also while gonn runs. The lines include articles that are done; `gonn peer status` shows how many wait.

- An article is added when it is accepted and matches the effective subscription.
- Delivery takes the newest segment first, and within a segment the articles in order of arrival. So new articles go out before an older backlog. Articles that wait for another try come last, the one that has waited longest first.
- An entry is done when the peer accepts or refuses the article, when it is older than the queue window, when its article is gone, or when `peer purge` runs. An article the peer defers stays, and is offered again after two seconds or later.
- What was offered without an answer when a connection broke is offered again in the same way, but one article at a time, as one of them may have broken it. So an article that breaks each connection, or whose body cannot be read, does not hold up the others.
- At most about 10,000 articles of a peer wait for another try. Until some of them are done, gonn offers the peer no others.
- gonn deletes a segment when all of it is done. Expiry deletes one in which every entry is past the queue window or its article is gone.
- The number of waiting articles can include some that will not be sent: those past the queue window, for up to an hour, until all of their segment is, and those whose article is gone, until delivery or expiry reaches them.
- The progress is saved in each sync round, but not synced to the disk. If it is lost or damaged, gonn offers the segment again, and the peer refuses what it has. Lines that cannot be read are skipped, with one warning for each file.
- A segment that cannot be read at all does not hold up the others. gonn logs one error with its name, keeps the file, and tries to read it again after a restart. Its articles do not count as waiting. Expiry deletes it when it is past the queue window, and `peer purge` at once.
- Removing the outbound agreement leaves the queue in place.
- `peer remove` deletes the queue. If it cannot, the peer is removed all the same, and the error names the file that is left.

A queue can be without a peer, for example when someone deletes the peer's directory by hand. At the start gonn logs `outbound queue without a peer, it is kept` for each, with its directory, and deletes nothing. If the peer's directory comes back, gonn uses the queue again after a `reload` or a restart. A new peer, made with one of the `set` commands, starts with an empty queue: gonn deletes one left under its name and logs `deleted the queue left by an earlier peer`. If it cannot delete it, the command fails and the peer is not made.

Do not edit the files while gonn runs. The queue survives restarts; back it up only if you want to keep a backlog across a restore ([chapter 13](../handbook/13-backup-and-recovery.md#the-peers-queues-while-running)).

## Other files

Anything else in the directory, such as a CA file you put there for `--tls-ca`, is ignored. A directory whose name is not a valid peer name, or that has no `identity.yaml`, is ignored.

## See also

- [Adding peers](../handbook/08-peers.md)
- [Subscriptions and unsubscriptions](../handbook/09-subscriptions.md)
- [Site directory reference](site-directory.md)
