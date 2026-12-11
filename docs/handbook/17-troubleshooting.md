# 17. Troubleshooting

Each entry starts from what you see, says how to confirm the cause, and how to fix it. Start with `gonn stats`, `gonn peer status <peer>`, and the journal (`journalctl -u gonn`).

## Administrative commands fail

**`gonn: find the running site: open /var/lib/gonn/.control-address: no such file or directory`**
The daemon is not running, or `--site` points to the wrong directory. gonn removes this file on a clean stop. Check `systemctl status gonn`.

**`... open /var/lib/gonn/.control-address: permission denied`**
You are not the daemon user. Run the command as `gonn`: `runuser -u gonn -- gonn ...` (chapter 3).

**`gonn: connect to the running site: dial unix ...: connect: connection refused`**
The daemon crashed or was killed and left its address file behind. Start it; it cleans up.

**`gonn serve` fails with `lock /var/lib/gonn/.serve.lock: resource temporarily unavailable`**
Another `gonn serve` is running on this site. Only one may.

**`gonn serve` fails with `stat .../storage/default.cycbuff: no such file or directory`** or `invalid cycbuff file: invalid header`
A buffer file is missing or damaged. If you restored only the configuration, see chapter 13, [Restoring](13-backup-and-recovery.md#restoring).

**`gonn serve` fails with `unsupported metadata schema version`**
The database was upgraded by a newer gonn. Run the newer binary, or restore the database from before the upgrade (chapter 16).

**`gonn serve` fails with `control socket directory ... must be private and owned by the daemon user`**
The `run/` directory, or the directory of `paths.control-socket`, has the wrong owner or mode. Fix with `chown gonn:gonn` and `chmod 0700`.

## `gonn reload` fails

`reload` checks everything before applying anything. On failure it prints the reason and the running site keeps its old settings (chapter 5):

| Message contains | Cause |
|---|---|
| `changes to site data paths require a daemon restart` | You changed `paths.*`. Restart instead. |
| `buffer changes require storage commands`, `metabuf changes require storage sync` | You edited cycbuffs or metabuf members in `storage.yaml`. Undo, and use `gonn storage` (chapter 6). |
| `storage rule "..." names cycbuff "..."; rules name a metabuf or trash` | A rule's `to:` names a cycbuff. Name its metabuf instead. |
| `invalid group pattern`, `has invalid group patterns` | A pattern in `readers.yaml`, a peer's `allowed.yaml` or `requested.yaml`, or a storage rule. The message names the file. Valid forms: chapter 7. |
| `private key does not match public key`, `failed to find any PEM data` | The certificate or key file is wrong or half-written (chapter 4). |
| `bind ... listener: ... address already in use` | A new listener address is taken by another program, or by the other NNTP service. |
| `must be a private regular file` | A peer's `identity.yaml` or `readers.yaml` is readable by group or others. `chmod 0600` it. |

## The incoming feed stops

`articles accepted` stops rising; `GonnFeedStopped` fires.

1. **Is the peer connecting?** gonn does not log connections. Ask the peer, or check with `ss -tn state established '( sport = :563 )'` (Linux).
2. **Is its inbound direction active?** `gonn peer status <peer>` shows `inbound: paused` or `disabled`. A paused peer gets `400 Inbound feed temporarily unavailable` after logging in. Resume it.
3. **Does its login work?** A wrong password gets `481 Authentication rejected`; the peer's logs show it. Reset it with `gonn peer inbound set` and send the new one.
4. **TLS.** A peer connecting in plain text to the STARTTLS port without sending `STARTTLS` gets `483 Encryption required`. A peer using implicit TLS on the STARTTLS port, or the reverse, fails the handshake. Confirm which port expects which (`gonn stats`).
5. **Session limit.** If `GONN_MAX_SESSIONS` transit sessions are open, new ones are closed at once.

## Articles arrive but are not accepted

Compare `articles accepted`, `refused`, `rejected`, and `deferred`.

**Mostly `refused`.** gonn already has these articles from another feed. Normal with several upstreams.

**Mostly `rejected`.** The peer sees `437 Article rejected: <reason>`:

| Reason | Fix |
|---|---|
| `article has no carried newsgroup` | Add the groups to the catalogue (chapter 7), or ask the upstream to send only what you carry (chapter 9). A new site carries nothing. |
| `article is older than the posting cutoff` | The article is older than `articles.history-window`. Usually a backlog; nothing to do. |
| `article exceeds the size limit` | Larger than `articles.max-bytes`. Raise it if you want large articles. |
| `invalid ... header`, `article Message-ID differs from offer` | Malformed article from the peer. Tell its administrator. |

**`deferred`.** gonn could not file the article and told the peer to retry. The journal shows `article transfer deferred` with the error. Common causes: no storage rule matches (the last rule must be `*`), or a disk error such as a full metadata filesystem.

## A downstream does not receive articles

`gonn peer status <peer>` and the `outbound <peer>` lines of `gonn stats`:

| What you see | Cause and fix |
|---|---|
| `outbound: paused` | Resume with `gonn peer resume <peer> outbound`. |
| `outbound: disabled` | No outbound agreement. Create one (chapter 8). |
| `waiting` grows, `accepted` and `refused` do not move | gonn cannot connect, log in, or verify TLS. **It logs nothing.** Test by hand with `openssl s_client` (chapter 8), check the address, TLS mode, `--tls-name`, `--tls-ca`, and the password, and ask the peer what its logs show. |
| `waiting` stays 0, nothing sent | Nothing matches the subscription. `gonn peer subscription show <peer>`: both limit and request must select the groups. A new peer selects nothing. |
| `refused` rises, `accepted` does not | The peer already has the articles, or does not carry the groups. |
| `deferred` rises | The peer asks to retry later; usually its storage. |
| The peer gets articles back that it sent | The peer is not named after its Path identity (chapter 8). |

After fixing a stuck peer, gonn retries within two seconds and sends the newest waiting articles first.

## Readers see no groups, or empty groups

| What the reader sees | Check |
|---|---|
| No groups at all | `gonn user list`: the account has no group patterns. Set them with `gonn user groups`. |
| A group is missing | Is it carried (`gonn operator group list`)? Do the account's patterns select it (chapter 7)? |
| `411 No such newsgroup` | Same as above: hidden or not carried. |
| The group is listed but empty | Articles have not arrived since the group was added, or the buffer has wrapped past them. Check retention (chapter 12). |
| `430` for an article listed earlier | It has been overwritten or cancelled since. |
| `481 Authentication rejected` | Wrong password, account disabled, or `reader.enabled` off. |
| `480 Authentication required` in the middle of a session | The account was disabled, rotated, or removed. |
| Connection refused | The reader service is off or on another address: `gonn stats` lists its addresses. |
| Errors when checking for new groups | The newsreader uses `NEWGROUPS`, which gonn does not support (chapter 10). |

## Posts are rejected

The reader sees `441 Posting failed: <reason>`:

| Reason | Cause |
|---|---|
| `posting is prohibited in one or more destinations` | A group is not carried, not allowed for the account, or moderated |
| `post exceeds the crosspost limit` | More groups than `articles.crosspost-limit` |
| `set path-identity to a fully qualified site name ...` | `path-identity` is still the placeholder `gonn` (chapter 5) |
| `post has no retaining storage destination` | The storage rules send these groups to `trash` |
| `target has no active ownership for this account` | A cancel or supersede from another account, or after the ownership window |
| `post contains an existing injection trace` | The client sent `Injection-Info`, `Xref`, or a `.POSTED` path; usually a re-posted article |
| `Posting temporarily unavailable` | A storage error; see the journal for `local post deferred` |

## The management API or web app

| Status | Cause |
|---|---|
| Connection refused | `management.enabled` is off, or the address is not reachable. `gonn stats` shows `management HTTPS`. |
| `400 HTTPS required` or "Client sent an HTTP request to an HTTPS server" | The client used `http://`. |
| `401` | Wrong login, the login was removed, or a reader login was used. |
| `403` | The login belongs to another peer. |
| `412` | Read the subscription again before saving. |

See the [management API reference](../reference/management-api.md) for all codes.

## Slow filing or syncs

`GonnWriterSaturated` or `GonnSlowSync` fires, or peers see slow replies.

1. Check the disk: `iostat -x 5` on Linux. High utilisation or latency on the site's disk is the cause.
2. Writer busy near 100 %: the metadata database is the bottleneck. Faster disk; raise `GONN_WRITE_BATCH` (chapter 14).
3. Slow syncs only: the buffers' disk is slow, or another program competes for it.
4. On macOS, syncs are much slower than on Linux by design (chapter 14).

## The certificate is not renewed

`GonnCertificateExpiring` fires, or clients report an expired certificate.

1. `openssl s_client ... | openssl x509 -noout -enddate` shows what gonn serves.
2. Check the files at `tls.certificate` and `tls.key`: are they the renewed ones?
3. The journal shows `TLS certificate refresh failed` if gonn could not load them. Fix the files, then `gonn reload`.
4. Check that the renewal hook ran (chapter 4).

## Disk full

gonn's buffers are preallocated and do not grow; `metadata.sqlite`, its write-ahead log, and peers' queues do. A full disk makes filings fail, and gonn defers articles.

1. Free space: `gonn storage buffer cleanup` deletes retired cycbuffs that have emptied, and `drain` empties one at once (chapter 6); clear long queues of peers that will not return (`gonn peer purge`).
2. Run `gonn operator expire` to clear old history and queue entries.
3. Plan more space (chapter 12).

## Getting help

When you ask for help, include:

- the commit you run (`go version -m /usr/local/bin/gonn | grep vcs.revision`);
- `gonn stats`;
- `gonn peer status` for the peers involved;
- the journal around the time of the problem;
- your `site.yaml` with secrets removed.

## See also

- [Monitoring](11-monitoring.md)
- [NNTP responses reference](../reference/nntp-responses.md)
- [Configuration](05-configuration.md)
