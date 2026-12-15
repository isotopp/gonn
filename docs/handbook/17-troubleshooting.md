# 17. Troubleshooting

Each entry starts from what you see, says how to confirm the cause, and how to fix it. Start with `gonn stats`, `gonn peer status <peer>`, and the journal (`journalctl -u gonn`).

## Administrative commands fail

**`gonn: find the running site in /var/lib/gonn (from GONN_SITE): open /var/lib/gonn/.control-address: no such file or directory`**
The daemon is not running, or the site directory is wrong. The message names the directory and where it came from: `--site`, `GONN_SITE`, or the default, the current directory. gonn removes this file on a clean stop. Check `systemctl status gonn`.

**`... open /var/lib/gonn/.control-address: permission denied`**
You are not the daemon user. Run the command as `gonn`: `runuser -u gonn -- gonn ...` (chapter 3).

**`gonn: connect to the running site in /var/lib/gonn (from --site): dial unix ...: connect: connection refused`**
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
| `buffer changes require storage commands`, `metabuf changes require storage sync` | You edited buffers or metabuf members in `storage.yaml`. Undo, and use `gonn storage` (chapter 6). |
| `storage rule "..." names buffer "..."; rules name a metabuf or trash` | A rule's `to:` names a buffer. Name its metabuf instead. |
| `invalid group pattern`, `has invalid group patterns` | A pattern in `readers.yaml`, a peer's `allowed.yaml` or `requested.yaml`, or a storage rule. The message names the file. Valid forms: chapter 7. |
| `private key does not match public key`, `failed to find any PEM data` | The certificate or key file is wrong or half-written (chapter 4). |
| `bind ... listener: ... address already in use` | A new listener address is taken by another program, or by the other NNTP service. |
| `must be a private regular file` | A peer's `identity.yaml`, `readers.yaml`, the TLS key or the metrics token file is readable by group or others. `chmod 0600` it, owned by the daemon user. |

## The incoming feed stops

`articles accepted` stops rising; `GonnFeedStopped` fires.

1. **Is the peer connecting?** gonn does not log connections. Ask the peer, or check with `ss -tn state established '( sport = :563 )'` (Linux).
2. **Is its inbound direction active?** `gonn peer status <peer>` shows `inbound: paused` or `disabled`. A paused peer gets `400 Inbound feed temporarily unavailable` after logging in. Resume it.
3. **Does its login work?** A wrong password gets `481 Authentication rejected`; the peer's logs show it. Reset it with `gonn peer inbound set` and send the new one.
4. **TLS.** A peer connecting in plain text to the STARTTLS port without sending `STARTTLS` gets `483 Encryption required`. A peer using implicit TLS on the STARTTLS port, or the reverse, fails the handshake. Confirm which port expects which (`gonn stats`).
5. **Session limit.** The peer gets `400 Too many connections` when `GONN_MAX_SESSIONS` transit sessions are open, and `400 Too many sessions waiting for login` or `... from your address` when too many connections have not logged in yet. Each is closed after the greeting, and gonn logs `connection refused` with the address and reason, at most once per address per minute. See [Logins are refused or slow](#logins-are-refused-or-slow).
6. **Lockout.** If the peer's address failed too many logins, every login from it gets `481` for `GONN_LOGIN_LOCKOUT`, even with the right password. The journal shows `login lockout started addr=<address>`.

## Articles arrive but are not accepted

Compare `articles accepted`, `refused`, `rejected`, and `deferred`.

**Mostly `refused`.** gonn already has these articles from another feed. Normal with several upstreams.

**Mostly `rejected`.** A peer that uses `IHAVE` sees `437 Article rejected: <reason>`; a streaming peer sees only `439`:

| Reason | Fix |
|---|---|
| `article has no carried newsgroup` | Add the groups to the catalogue (chapter 7), or ask the upstream to send only what you carry (chapter 9). A new site carries nothing. |
| `article is older than the posting cutoff` | The article is older than `articles.history-window`. Usually a backlog; nothing to do. |
| `article date is more than 24 hours in the future` | Its `Injection-Date`, or `Date` without it, is more than a day ahead of your clock. If many articles are rejected, check your server's clock. Otherwise the clock where the article was posted is wrong; nothing to do. |
| `article exceeds the size limit` | Larger than `articles.max-bytes`. Raise it if you want large articles. |
| `invalid Path tail` | The last entry of `Path` has a dot or another character that is not allowed there, usually from old posting software ([chapter 8](08-peers.md#what-the-two-do-differently)). Nothing to do. |
| `invalid ... header`, `malformed article headers`, `malformed article header name`, `article Message-ID differs from offer` | Malformed article from the peer, for example a control byte in a header, or a blank before a field's colon (`Path : x`) ([malformed headers](../reference/nntp-responses.md#malformed-headers)). Tell its administrator. |

**`deferred`.** gonn could not file the article and told the peer to retry. First look at the `admission:` line of `gonn stats`: anything but `running` defers offers, and [Admission paused or stopped](#admission-paused-or-stopped) explains each state. Otherwise the journal shows `article transfer deferred` with the error. Common causes: no storage rule matches (the last rule must be `*`), or a failed buffer (`failed: cycbuff:<name>` in the `admission:` line).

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
| The peer gets articles back that it sent | The peer is not named after its Path identity, and `--path-identity` does not give it (chapter 8). `gonn peer status` shows the identities gonn looks for. |

After fixing a stuck peer, gonn retries within two seconds and sends the newest waiting articles first.

## Readers see no groups, or empty groups

| What the reader sees | Check |
|---|---|
| No groups at all | `gonn reader list`: the account has no group patterns. Set them with `gonn reader groups`. |
| A group is missing | Is it carried (`gonn group list`)? Do the account's patterns select it (chapter 7)? |
| `411 No such newsgroup` | Same as above: hidden or not carried. |
| The group is listed but empty | Articles have not arrived since the group was added, or the buffer has wrapped past them. Check retention (chapter 12). |
| `430` for an article listed earlier | It has been overwritten or cancelled since. |
| `481 Authentication rejected` | Wrong password, account disabled, `reader.enabled` off, or the reader's address is locked out after repeated failures ([Logins are refused or slow](#logins-are-refused-or-slow)). |
| `480 Authentication required` in the middle of a session | The account was disabled, rotated, or removed. |
| Connection refused | The reader service is off or on another address: `gonn stats` lists its addresses. |

## Posts are rejected

The reader sees `441 Posting failed: <reason>`:

| Reason | Cause |
|---|---|
| `posting is prohibited in one or more destinations` | A group is not carried or not allowed for the account |
| A text about the mail server or a moderator's address | The post names a moderated group and could not be mailed to the moderator ([reasons](../reference/nntp-responses.md#posts-to-moderated-groups)) |
| `post exceeds the crosspost limit` | More groups than `articles.crosspost-limit` |
| `set path-identity to a fully qualified site name ...` | `path-identity` is still the placeholder `gonn` (chapter 5) |
| `post has no retaining storage destination` | The storage rules send these groups to `trash` |
| `target has no active ownership for this account` | A cancel or supersede from another account, or after the ownership window |
| `malformed article headers`, `malformed article header name` | The newsreader sent a control byte, an 8-bit byte or a blank in a field name, or a blank before a colon (`Subject : x`) ([malformed headers](../reference/nntp-responses.md#malformed-headers)) |
| `post contains an existing injection trace` | The client sent `Injection-Info`, `Xref`, or a `.POSTED` path; usually a re-posted article |
| `Posting temporarily unavailable` | Admission is paused or stopped (the `admission:` line of `gonn stats`), a storage error (`local post deferred` in the journal), or the sync round that the post waited for failed to sync a buffer or `metadata.sqlite` (`local post not synced`). In the last case the post was filed but not confirmed, and a retry gets `441 Posting failed: Message-ID is already known`. |

## The management API or web app

| Status | Cause |
|---|---|
| Connection refused | `management.enabled` is off, or the address is not reachable. `gonn stats` shows `management HTTPS`. |
| `400 HTTPS required` or "Client sent an HTTP request to an HTTPS server" | The client used `http://`. |
| `401` | Wrong login, the login was removed, or a reader login was used. |
| `429` | The client's address is locked out after repeated failed logins; `Retry-After` gives the lockout time in seconds. |
| `503` | Four password checks were busy for 20 seconds (`management.login-wait`), or the service is stopping. Retry. |
| `403` | The login belongs to another peer. |
| `412` | Read the subscription again before saving. |

See the [management API reference](../reference/management-api.md) for all codes.

## Logins are refused or slow

Peers or readers report `481` with the right password, logins that take seconds, or `400` greetings. Look in the journal:

```sh
journalctl -u gonn --since '1 hour ago' | grep -E 'login (failed|lockout)'
```

| What you see | Cause and fix |
|---|---|
| `login lockout started addr=<address>` | The address failed `GONN_LOGIN_LOCKOUT_AFTER` logins within `GONN_LOGIN_WINDOW`. Every login from it, on every service, gets `481` (management `429`) until `login lockout ended`, after `GONN_LOGIN_LOCKOUT`. gonn has no command to lift it early; a restart clears all counts. Find the client with the wrong password, often one newsreader behind a shared NAT, and fix it. |
| Many `login failed` lines for one `user=` from many addresses | Someone is guessing that name. Its logins wait up to `GONN_LOGIN_MAX_DELAY`, but are never refused. The real owner's next success clears the count. |
| Logins answered after a few seconds | The address or the name has more than `GONN_LOGIN_DELAY_AFTER` recent failures. |
| `400 Authentication temporarily unavailable` | All four password checks were busy until the session's login deadline. Many logins at once, or a guessing attack. |
| `400 Too many sessions waiting for login from your address` | `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` connections from that address (IPv6: its /64) have not logged in. Many clients behind one address may need a higher value. |

The settings are in chapter 15 and the [environment reference](../reference/environment.md#login-failures).

## Slow filing or syncs

`GonnWriterSaturated` or `GonnSlowSync` fires, peers see slow replies, or reader posts take long.

1. Check the disk: `iostat -x 5` on Linux. High utilisation or latency on the site's disk is the cause.
2. Writer busy near 100 %: the metadata database is the bottleneck. Faster disk; raise `GONN_WRITE_BATCH` (chapter 14).
3. Slow syncs only (`spool <name> sync p99`, `database metadata sync p99`, `sync round p99`): the disk is slow, or another program competes for it. A reader post waits for one sync round, so slow rounds make slow posts; replies to peers do not wait for them. `sync round waiting` (`gonn_sync_round_waiting`) that stays above zero shows posts held up this way; it falls to zero once rounds finish again.
4. On macOS, syncs are much slower than on Linux by design (chapter 14).

## The certificate is not renewed

`GonnCertificateExpiring` fires, or clients report an expired certificate.

1. `openssl s_client ... | openssl x509 -noout -enddate` shows what gonn serves.
2. Check the files at `tls.certificate` and `tls.key`: are they the renewed ones?
3. The journal shows `TLS certificate refresh failed` if gonn could not load them. Fix the files, then `gonn reload`.
4. Check that the renewal hook ran (chapter 4).

## Admission paused or stopped

Offers are deferred (`436`, `431`) and posts get `441 Posting temporarily unavailable`, although the peers and readers did nothing wrong. The `admission:` line of `gonn stats`, and `gonn_admission_state` in Prometheus, say why (chapter 6, [Full and failing disks](06-storage.md#full-and-failing-disks)):

```sh
gonn stats --site /var/lib/gonn | grep '^admission'
```

Readers and delivery of queued articles keep working in every state. Each change of state is logged once, as `admission state changed`.

**`admission: low_space; reason: low free space: <dir> has <n> free, below <min>`.** A filesystem holding `metadata.sqlite` or a peer queue has less than `GONN_MIN_FREE` free. Nothing is lost; gonn paused before the disk filled.

1. `df -h <dir>` shows what gonn sees.
2. Free space: `gonn storage buffer cleanup` deletes retired buffers that have emptied, and `drain` empties one at once (chapter 6); clear long queues of peers that will not return (`gonn peer purge`); `gonn storage expire` clears old history and queue entries. Expiry keeps running while paused.
3. Admission resumes by itself within one sync round of the space returning, and logs `admission state changed state=running reason="enough free space: …"`.
4. On ZFS or Btrfs, the buffers can be what fills the filesystem ([Copy-on-write filesystems](06-storage.md#copy-on-write-filesystems-zfs-and-btrfs)). Give the storage a reservation or a filesystem of its own.

**`admission: disk_full; reason: metadata database out of space: …`.** A commit to `metadata.sqlite` failed for lack of space: the disk filled before the free-space check paused admission, or the check is off (`GONN_MIN_FREE=0`). Each article is deferred while its commit fails, and nothing is lost: the failed commit rolled back. Free space as above; the first commit that succeeds returns the state to `running`.

**`admission: failed; reason: metadata database failed; failed: metadata (<error>)`.** gonn could not sync `metadata.sqlite`, or a write to it failed with an I/O error or on a read-only filesystem. It may have lost data it believed written, so it writes nothing more to the database: admission stops and expiry skips its writes (`gonn storage expire` reports `metadata database failed`). The journal has `ERROR admission state changed state=failed` with the store and the error.

1. Check the disk and the kernel log (`dmesg`, `journalctl -k`) for I/O errors or a filesystem remounted read-only.
2. **If the error is `disk I/O error` and the disk is healthy, look for a quota.** SQLite reports a write refused by a disk quota the same way as an I/O error, and the free-space check does not see user or group quotas. Raise the quota or free space under it.
3. Fix the cause, then restart gonn. Only a restart ends `failed`. gonn recovers as after a power loss (chapter 13).

**`failed: cycbuff:<name> (<error>)` with `admission: running`.** A sync of that buffer failed, or a write to it failed with an I/O error or on a read-only filesystem. The buffer takes no more writes until a restart, and filings to it are deferred. Its articles stay readable. The journal has `ERROR sync failed store=cycbuff:<name>`; for a failed write the error starts `buffer write failed`. Check the disk as above, then restart. A buffer write that fails for lack of space (`ENOSPC`, `EDQUOT`) only defers that filing and does not fail the buffer.

**`failed: queue:<peer> (<error>)` with `admission: running`.** A sync of that peer's queue failed, a write to it failed permanently, or its database is corrupt and cannot be opened. gonn stops queuing articles for that peer until a restart, and logs `outbound queue failed, queuing stopped until a restart` once. Other peers, admission and reader posts are unaffected. The peer gets the articles it missed from its other feeds; `outbound <peer> not queued` in `gonn stats` counts them. Check the disk, then restart. A corrupt queue database has to be moved aside or restored first: gonn does not replace it. If a queue append fails for lack of space instead, gonn logs `append outbound queue after article acceptance` once, keeps accepting articles without queuing them for that peer, and logs `outbound queue appends resumed` when appends succeed again.

**`WARN free space unknown store=… path=…`.** gonn could not read the free space of a store's filesystem. It leaves that store out of the check until the reading succeeds again, so the pause cannot protect it meanwhile.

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
