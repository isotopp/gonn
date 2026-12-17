# Peer files reference

Each peer has a directory `peers/<peer>/` (under `paths.peers`), private to the daemon user. The directory name is the peer's name. gonn reads every subdirectory with a valid peer name and an `identity.yaml` on start and on `gonn reload`. `gonn peer remove` deletes the peer's [queue](#the-queue) and moves its directory to `peers/.removed/<peer>-<UTC time>/`; that name is not a valid peer name, so gonn does not load it.

## `identity.yaml`

The peer's agreements and logins. Written by `gonn peer inbound|outbound set|remove`, `peer pause|resume`, and `peer user`. It must be a regular file without group or other permissions, or gonn refuses to load it. Unknown keys are errors.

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
| `inbound-paused`, `outbound-paused` | Direction paused | `peer pause`, `peer resume` |
| `management-users` | Subscription-only logins | `peer user` |
| `path-identities` | The names the peer puts in `Path`, lowercase. gonn does not queue an article for the peer when one of them is in its `Path`. Absent: the peer's name is its only identity. | `--path-identity` of `peer inbound set` or `peer outbound set` |

A peer with neither `inbound` nor `outbound` is listed as `inactive`. An empty file (`{}`) is valid.

Validation on load: usernames 1–255 printable ASCII without spaces or `:`, unique across all peers' inbound and management logins; the outbound address has a host and a port 1–65535; `tls-mode` is `implicit` or `starttls`; `queue-window` is not negative; `connections` is 1–16; each Path identity is one or more dot-separated parts of letters, digits, `-` and `_`. Error messages never include the file's contents, because it holds passwords.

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

The peer's delivery queue is not in its directory but with the other data, in `queues/<peer>.sqlite` in the storage directory (`paths.storage`). It has one row per queued Message-ID, with its arrival time and retry state. gonn creates it, and `queues/`, when the first article is queued for the peer. SQLite with a write-ahead log (`-wal`, `-shm` files while open).

- Entries are added when an article is accepted and matches the effective subscription.
- Delivery takes the newest eligible entries first.
- An entry leaves when the peer accepts or refuses the article, when `peer purge` or `peer remove` runs, or when expiry finds it older than the queue window or its article gone.
- Removing the outbound agreement leaves the file in place.
- `peer remove` deletes the file. If it cannot, the peer is removed all the same, and the error names the file that is left.

A queue can be without a peer, for example when someone deletes the peer's directory by hand. At the start gonn logs `outbound queue without a peer, it is kept` for each, with the file's name, and deletes nothing. If the peer's directory comes back, gonn uses the queue again after a `reload` or a restart. A new peer, made with `peer inbound set` or `peer outbound set`, starts with an empty queue: gonn deletes one left under its name and logs `deleted the queue left by an earlier peer`. If it cannot delete it, the command fails and the peer is not made.

Do not edit it. It survives restarts; back it up only if you want to keep a backlog across a restore (chapter 13).

## Other files

Anything else in the directory, such as a CA file you put there for `--tls-ca`, is ignored. A directory whose name is not a valid peer name, or that has no `identity.yaml`, is ignored.

## See also

- [Adding peers](../handbook/08-peers.md)
- [Subscriptions and unsubscriptions](../handbook/09-subscriptions.md)
- [Site directory reference](site-directory.md)
