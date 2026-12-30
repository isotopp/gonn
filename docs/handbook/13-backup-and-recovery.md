# 13. Backup and recovery

A news site holds two kinds of data. **Configuration and state** (settings, accounts, peer agreements) is small and hard to recreate. **Articles** in buffers are large and, for most sites, replaceable: the feed refills them. Between the two is the **article store**, which knows where each article is. Back up the first kind carefully. Decide deliberately about the others.

## What to back up

The site directory has the settings, and the storage directory (`paths.storage`) has all data. By default the storage directory is `storage/` in the site directory, as in this chapter's examples. With `gonn init --storage` it is elsewhere: use that path in place of `/var/lib/gonn/storage`.

**Settings:**

| Path in the site directory | What | Back up? |
|---|---|---|
| `site.yaml` | Site settings | Yes |
| `groups.yaml` | Carried-group catalogue | Yes |
| `control-keys.yaml`, `control-keys.gpg` | Keys that sign control messages, and their groups | Yes |
| `junk-groups.txt` | The unknown groups that you decided against, if any | Yes |
| `spam-rules.yaml` | Your rules of the spam filter, if any | Yes |
| `nnrp/readers.yaml` | Reader accounts and password verifiers | Yes; contains secrets |
| `admins.yaml` | Accounts of the [admin interface](20-admin-interface.md) with password verifiers, if any | Yes; contains secrets |
| `nnrp/moderators`, `nnrp/motd.txt` | Addresses for posts to moderated groups, message of the day, if set | Yes |
| Your mail password file | Password for the mail server in plain text | Yes; a secret. While `mail.server` is set, gonn does not start without it |
| `storage.yaml`, `storage-proposed.yaml` | Buffers, metabufs, and rules | Yes |
| `peers/*/identity.yaml` | Peer logins; outbound passwords in plain text | Yes; contains secrets |
| `peers/*/allowed.yaml`, `requested.yaml`, `effective.yaml` | Subscriptions | Yes |
| `tls/` or wherever `tls.certificate` and `tls.key` point | Certificate and key | Yes, unless your ACME client can reissue at once |
| Your metrics token file | Bearer token | Yes, or regenerate |
| `run/`, `.control-address`, `.serve.lock` | Runtime files | No |

**Data:**

| Path | What | Back up? |
|---|---|---|
| `storage/articles.pebble` | The article store: history, article numbers, where each article is, post ownership, each metabuf's current member and ring horizon | Worth it, also without the buffers: it saves their articles when only the store is damaged ([below](#a-damaged-article-store)). Needs a [snapshot or a stop](#the-article-store-after-a-brief-stop) |
| `storage/metadata.sqlite` | Group creation times, pending control messages, which control messages were applied last, counts of unknown groups, what the spam filter has counted and found, and the [journal](20-admin-interface.md#the-journal) of who changed what | Yes; it is small |
| `storage/users/*.sqlite` | One database for each web reader: groups, read articles, rules, the Message-IDs of their posts, settings, sessions, notes of posts | Yes, with [its own command](#the-readers-databases-while-running); shows what each person reads |
| `storage/queues/` | Queued deliveries, one directory for each peer | Optional; without them, peers miss what was waiting for them ([below](#the-peers-queues-while-running)) |
| `storage/headers/`, `storage/headers.new/` | The [header file](12-maintenance.md#the-header-file-for-searches) that searches read | No; gonn makes it again from the articles ([below](#the-header-file-after-a-restore)) |
| `storage/metrics-history.sqlite` | The [past of the metrics](../reference/site-directory.md#the-history-of-metrics), for the charts in the web interfaces | No. If it is lost, the charts begin anew, and nothing else changes |
| `storage/*.cycbuff` | Article bodies | Your decision (below) |

Also keep copies of files outside the site directory: the systemd unit and drop-ins, firewall rules, TLS hook scripts, and Prometheus configuration.

The backups contain password verifiers, outbound peer passwords, the mail password, and the TLS key. Encrypt them, and restrict who can read them.

gonn has no backup command of its own. The methods below use standard tools. For a site in a container, also see [chapter 18](18-containers.md#backup).

## Should you back up the buffers?

Arguments against:

- They are large, and change constantly.
- The feed refills them. After a loss, the site carries current articles within hours.
- Old articles are usually available from other sites.

Arguments for:

- Local groups (`local.*`) exist only on your site and its peers.
- Readers lose everything older than the restore.
- If the buffers are lost, a backup of the article store does not bring the articles back: its entries refer to articles in specific buffers.

A common compromise: keep local groups in their own small metabuf (chapter 6) and back up that buffer and the article store together, from a snapshot. Treat the large feed buffers as replaceable.

**The article store and the buffers belong together.** Each buffer has an identity recorded in its header and referenced by the store. A store restored without its buffers, or buffers without their store, cannot be used. **When you restore buffers, restore the article store from the same moment. Never put older buffers under a newer article store.**

The reason is how articles are found. The store records, for each article, its buffer and its position there. A buffer restored from an earlier moment than the store has its write position rolled back with it. gonn then writes new articles at positions that the store still records for older ones, and an older Message-ID can return a newer article: a reader asking for one article gets another. gonn does not detect this at start. A power loss cannot cause it, because gonn syncs each write position before it writes beneath it; only a restore can.

The opposite case is safe: an older copy of the article store beside the current buffers. gonn finds that newer articles have overwritten some of those the store names, and answers `430` for them. So if only the article store is lost or damaged, restore it alone ([below](#a-damaged-article-store)).

`metadata.sqlite` depends on neither. A copy from any day fits.

## Taking backups

### Configuration only, while running

The configuration files are small and gonn replaces them atomically, so copying them while the daemon runs is safe:

```sh
umask 077
cd /var/lib/gonn
tar --create --gzip --file /backup/gonn-config-$(date +%F).tar.gz \
    site.yaml peers nnrp tls \
    $(ls groups.yaml storage.yaml storage-proposed.yaml \
        control-keys.yaml control-keys.gpg junk-groups.txt spam-rules.yaml admins.yaml \
        mail.password metrics.token 2>/dev/null)
```

`umask 077` keeps other users of the machine from reading the copy, which has passwords and the TLS key. `storage/` is not in the list: gonn writes to its files while `tar` reads, so such a copy can be damaged. The next sections copy them safely. The `ls` leaves out files your site does not have. Adjust `tls`, `mail.password` and `metrics.token` if your certificate, mail password or metrics token lives elsewhere.

### The metadata database, while running

`metadata.sqlite` uses SQLite's write-ahead log, so a plain file copy can be inconsistent. Use SQLite's online backup, which is safe while gonn runs:

```sh
umask 077
sqlite3 /var/lib/gonn/storage/metadata.sqlite ".backup /backup/metadata-$(date +%F).sqlite"
sqlite3 /backup/metadata-$(date +%F).sqlite 'pragma integrity_check'
```

Run it as the daemon user or root.

**This copy does not contain the articles, their history or their numbers.** Those are in the article store.

### The article store, after a brief stop

`articles.pebble` is a directory of files that gonn writes and deletes all the time. Never copy it while gonn runs: the copy can lack files, or look sound and lack articles. Take it from a [filesystem snapshot](#everything-consistently-a-filesystem-snapshot), or stop gonn for the copy. For ten million articles in history it is about 400 MB, so the stop is short:

```sh
umask 077
systemctl stop gonn
tar --create --file /backup/gonn-articles-$(date +%F).tar \
    -C /var/lib/gonn/storage articles.pebble metadata.sqlite
systemctl start gonn
```

This copy is enough to repair a site whose buffers are intact ([A damaged article store](#a-damaged-article-store)). To back up buffers as well, use one of the next two methods, which take everything from the same moment.

### The peers' queues, while running

The queues are text files that only grow, so a plain copy is good while gonn runs:

```sh
umask 077
tar --create --file /backup/gonn-queues-$(date +%F).tar -C /var/lib/gonn/storage queues
```

`tar` may report a file that changed or is gone. That is harmless: gonn appends to the files, and deletes one when all of it is delivered. Without any queued article yet, there is no `queues`.

To restore the queues, stop gonn, move `storage/queues` away if it is there, and unpack the copy as root:

```sh
systemctl stop gonn
mv /var/lib/gonn/storage/queues /var/lib/gonn/storage/queues.old
tar --extract --file /backup/gonn-queues-2026-12-17.tar -C /var/lib/gonn/storage
systemctl start gonn
```

An older queue does no harm. gonn offers again what was delivered since the copy, and the peer refuses it. It skips articles that are gone. Articles queued after the copy are missing, and the peers get them only from other feeds. The same holds for all waiting articles if you restore no queue: gonn starts an empty one with the next article.

### The readers' databases, while running

Each web reader has a database in `storage/users/`, named by the `account-id` in `nnrp/readers.yaml`. The directory does not exist before the first one. Copy each database with the same online backup:

```sh
cd /var/lib/gonn/storage/users &&
copies=/backup/gonn-users-$(date +%F) &&
mkdir -m 0700 "$copies" &&
for db in *.sqlite; do
    [ -e "$db" ] && sqlite3 "$db" ".backup $copies/$db"
done
```

Run it as the daemon user or root. Save `nnrp/readers.yaml` at the same time, as the command for the configuration does: the databases are of no use without their accounts.

These databases need `sqlite3` 3.37 or newer, because their tables are `STRICT`. An older one, such as 3.34 of Enterprise Linux 9, refuses them with `malformed database schema (subscriptions) - near "STRICT": syntax error`; `sqlite3 --version` tells. `metadata.sqlite` works with older versions. Where the system has no newer `sqlite3`, take one from a container, as the daemon user:

```sh
copies=/backup/gonn-users-$(date +%F) &&
mkdir -m 0700 "$copies" &&
podman run --rm --security-opt label=disable \
    -v /var/lib/gonn/storage/users:/users -v "$copies":/copies \
    docker.io/library/alpine sh -c 'apk add -q sqlite && cd /users &&
        for db in *.sqlite; do [ -e "$db" ] && sqlite3 "$db" ".backup /copies/$db"; done'
```

Two options of the mount matter. Without `:ro`: in WAL mode, a reader also writes the `-shm` file beside the database, so a read-only mount fails with `unable to open database file (14)`. Without `:z` or `:Z`, and with `label=disable` instead: `:Z` gives the directory to this one container, and a gonn in a container of its own can no longer open its readers' databases until it is restarted. To look into one database, `sqlite3 -readonly` reads it while gonn runs and changes nothing.

The copies show [what each person reads](15-security.md#what-you-can-see-of-a-reader). Encrypt them like the rest. When you remove an account, gonn deletes its database but not your copies: delete them too, or let them go with the age of the backup, and tell your readers how long that takes.

### Everything, consistently: a filesystem snapshot

If the storage directory is on LVM, ZFS, Btrfs, or a cloud volume with snapshots, take one snapshot of its filesystem while gonn runs. It has all data. The snapshot looks to gonn like a power loss at that instant, from which it recovers as described below: it may lack the last moments before the snapshot, but its stores come from one moment. Then copy from the snapshot at leisure.

Mount no other filesystem below the storage directory, or the snapshot lacks what is on it.

If the settings are on another filesystem, copy them [with `tar`](#configuration-only-while-running) right before the snapshot, and keep the two copies together.

### Everything, consistently: a brief stop

```sh
umask 077
systemctl stop gonn
tar --create --file /backup/gonn-site-$(date +%F).tar -C /var/lib gonn
systemctl start gonn
```

If the storage directory is elsewhere, add it to the command: for example `-C / etc/gonn/site var/spool/news/gonn`.

A clean stop runs a final sync round and records exact buffer positions, so nothing is lost. While gonn is down, peers retry and readers cannot connect. Copying large buffers takes time; a snapshot avoids the wait.

### Settings and data from different times

The two copies need not be from the same second. What differs if you restore settings and data that are further apart:

| Difference | What gonn does |
|---|---|
| A reader's account is missing in the settings, but their database is there | Deletes the database at the start, as for an account you removed. If you have newer settings, restore them **before** you start gonn |
| A reader's account is there, but no database | Makes an empty one at the next web login |
| A peer is missing in the settings, but its queue is there | Keeps the queue and logs `outbound queue without a peer, it is kept`. The queue is used again when the peer's directory is back ([reference](../reference/peer-files.md#the-queue)) |
| A peer is there, but no queue | Makes an empty one with the next article |
| `storage.yaml` lists a buffer that is missing | Does not start: `open buffer file "…": no such file or directory` |
| A buffer is there that `storage.yaml` does not list | Starts, without a message, and leaves the file alone. Its articles cannot be read, until you restore the newer `storage.yaml` and restart. `storage buffer add` refuses the name while the file is there |

So **after each change of your buffers, take both copies again.** `storage.yaml` and the buffers must fit together.

## Crash recovery

After a crash, start gonn as usual. It needs no repair command. What the crash cost depends on its kind:

- **A process crash** (`kill -9`, the OOM killer, a panic) loses no article gonn acknowledged. The kernel still writes out everything gonn wrote.
- **An OS crash or a power loss** can lose what each store took since the last sync round, about the last second (`GONN_SYNC_INTERVAL`), as with INN. Reader posts answered with `240` are not lost. The stores were synced together, so they agree up to the last round and can disagree only about the writes since. See chapter 6, [Durability](06-storage.md#durability).

On start:

- It removes the stale control socket and takes the site lock.
- The article store and the databases recover from their logs. For the article store this takes a second or so.
- The queues open as they are. gonn cuts off a line that is only half written, and offers again what a peer answered since the last sync round.
- gonn checks `metadata.sqlite` and the article store, and logs `metadata database checked` and `article store checked` with the time it took. It reads all the files, so a large history delays the start by as long as reading it takes. Damage stops the start ([article store](#a-damaged-article-store), [metadata database](#a-damaged-metadata-database)). What a crash leaves at the end of the log is no damage.
- Each buffer resumes writing at the position its last cursor update reserved. The oldest retained articles covered by the reservation (`GONN_SPOOL_RESERVE`, default 64 MiB per buffer) become unavailable. This happens after a process crash too.
- Peers resend articles whose transfer did not finish, because gonn had not acknowledged them.

After an OS crash or a power loss, the stores may disagree in these ways, and gonn handles each one:

| Disagreement | What gonn does |
|---|---|
| A history entry whose body is missing or damaged | The checksum check makes the article unavailable: readers get `430`, and delivery skips it. Daily expiry clears the reference and logs `cleared references to damaged buffer records` once. History still knows the Message-ID, so a peer's new offer of it is refused until the history window ends. |
| A queue entry whose article is missing or unavailable | Delivery settles the entry without offering the article, and the queue empties. |
| A body without a history entry | Harmless. Readers cannot reach it, the ring overwrites it in time, and a peer's later offer of the article is accepted and filed again. |
| A queue with lines that cannot be read | gonn skips these lines, logs `outbound queue has lines that cannot be read, they are skipped` once for each file, and delivers the rest. |
| A file of a queue that cannot be read at all | gonn logs `outbound queue cannot read a file, its articles wait there until a restart` once, keeps the file, and delivers the rest. If the file can be read again after a restart, its articles go out. |
| The record of what a peer has answered is lost or damaged | gonn offers that part of the queue again, and the peer refuses what it has. |
| A history entry without its delivery entries | Accepted. The downstream peer gets the article from another feed. |
| The article store lost commits that the buffers kept | Filing continues. Article numbers can be handed out again, so a newsreader that saw the old number of a group's article may skip the new article with that number. Accepted, not prevented. |
| A metabuf's current member, turn or ring horizon older than its buffers | A stale current member hands off safely to the next member, and a lost ring horizon starts again at zero. Every article the article store knows stays retrievable. |
| The ownership record of a reader post lost | Cannot happen for a post answered with `240`. An unconfirmed post may be lost entirely; its reader did not see it confirmed. |

A restart starts with the [admission state](../reference/metrics.md#admission-state) `running`, also if a store had failed before it. If the cause remains, the state changes again within a round or at the next write.

After the restart, check:

```sh
gonn stats --site /var/lib/gonn
gonn storage buffer list --site /var/lib/gonn
gonn peer list --site /var/lib/gonn
```

that the `admission:` line reads `running`, and that `articles accepted` rises again.

### A damaged article store

A failing disk, or a program that changed files of the store, can damage `storage/articles.pebble`. gonn checks the store at each start, before it opens it. If it finds damage, it does not start and changes nothing. The message names the file:

```text
gonn: check article store "/var/lib/gonn/storage/articles.pebble": damaged: 000041.sst: pebble: file 000000: block 783130/1600: crc32c checksum mismatch e11720a != 95caf0d4
gonn: check article store "/var/lib/gonn/storage/articles.pebble": damaged: 000039.log is not valid at byte 224769, but was synced up to byte 450359
gonn: check article store "/var/lib/gonn/storage/articles.pebble": damaged: MANIFEST-000038 is not valid at byte 0
```

A table that is cut short or missing is reported with `object size mismatch` or `file does not exist`. **`in use by another process` is no damage**: another gonn, or a copy of one, has the store open. Stop that one.

A running gonn finds damage when it reads the damaged place, or when you run `gonn storage check`. It then takes no articles until a restart (`admission: failed`), and the start refuses the store.

Check the disk first (`dmesg`, `journalctl -k`, `smartctl -a`). Then stop gonn if it runs, and choose by what you have. `cd /var/lib/gonn/storage` first, and keep what you move away until the site works again.

**You have a backup of the store.** This works for any damage. Leave the buffers as they are.

```sh
mv articles.pebble /var/lib/gonn/articles.damaged
tar --extract --file /backup/gonn-articles-2026-12-17.tar articles.pebble
chown -R gonn:gonn articles.pebble
systemctl start gonn
```

Lost: the articles filed since the backup, for readers; they get `430`. History does not know them either, so gonn takes them as new if a peer offers them again. Their article numbers are given out again, so newsreaders may skip some articles. Readers cannot cancel posts they made since the backup. Everything older is there, as far as the buffers still hold it.

**The message names a `.log` file, and you have no backup, or an old one.** You can do without the log. Move it away, **with every `.log` file that has a higher number**, and leave the rest:

```sh
mkdir /var/lib/gonn/articles.logs
mv articles.pebble/000039.log /var/lib/gonn/articles.logs/
systemctl start gonn
```

Lost: every article whose entry was only in these logs, as above. **That can be much more than the last second.** gonn writes entries from the log to tables only when there are 64 MiB of them, which is about 150,000 articles, and at each start. So on a busy site you lose up to some 300,000 articles, and on a quiet one everything since gonn was last started. A clean stop does not empty the log.

**The message names a `.sst` file or the manifest, and you have no backup.** The store cannot be repaired. Move all of it away; gonn creates an empty one:

```sh
mv articles.pebble /var/lib/gonn/articles.damaged
systemctl start gonn
```

Lost: all stored articles, for readers, though the buffers still hold them; history, so peers may offer old articles again and gonn takes them as new; the ownership of reader posts, so readers cannot cancel them; and the article numbers, which begin at 1 again, so newsreaders should reset their read markers. Articles waiting in the queues of peers can no longer be read, and gonn drops those entries. Groups, accounts, peers and pending control messages stay. The databases of web readers in `storage/users/` stay too, but they name read articles by number, so new articles with old numbers would look read. Move that directory away before you start gonn; the web readers then choose their groups again.

`metadata.check-at-start: false` leaves out the check of the tables, not that of the log and the manifest ([reference](../reference/site-yaml.md#runtime-settings)). gonn then starts with a damaged table, if it does not need it at once, and takes no more articles as soon as it meets the damage. While it opens the store it may already write new files, so copy the store first. Use this only to read what is still readable.

Three kinds of damage go unnoticed: a log that was cut short or deleted, damage behind the last sync before a crash, and damage in the last entry of the manifest.

### A damaged metadata database

A failing disk can damage pages inside `metadata.sqlite`. gonn then does not start:

```text
gonn: metadata database "/var/lib/gonn/storage/metadata.sqlite": database disk image is malformed: *** in database main ***
```

Up to ten lines with the damaged places follow. A running daemon finds damage when it uses a damaged page, or when you run `gonn storage check`; admission is then `failed` until a restart. Check the disk first, then:

1. Stop gonn, if it runs, and move `metadata.sqlite`, `metadata.sqlite-wal` and `metadata.sqlite-shm` out of `storage/`. Leave the buffers and the article store where they are.
2. Copy your latest backup of the database to `storage/metadata.sqlite`, owned by `gonn`, mode `0600`. Without a backup, leave the file out: gonn creates an empty one.
3. Start gonn.

No article is lost, whether you have a backup or not. With an empty database, the journal of changes, the control messages waiting for review and the counts of unknown groups are gone. The log still has the changes, as [`site changed`](../reference/log-messages.md#changes-of-the-site). gonn also no longer knows which control messages were applied last, so an old genuine message within `articles.history-window` could take effect again. All groups count as created at this start, by `gonn`, so `NEWGROUPS` reports them all as new to newsreaders.

### If one of the two is missing

gonn creates what is missing, without a message. It does not notice that the other store is there:

| Deleted while gonn was stopped | Still there | What happens |
|---|---|---|
| `metadata.sqlite` | `articles.pebble` | As with an [empty metadata database](#a-damaged-metadata-database): no article is lost |
| `articles.pebble` | `metadata.sqlite` | As with an [empty article store](#a-damaged-article-store): no stored article can be read, numbers begin at 1. Pending control messages and the creation times of groups stay |

So if a site suddenly has empty groups, look whether `storage/articles.pebble` is the old directory before you let it run on.

### What has been tested

The tests below are part of gonn's source tree. You need them only if you want to check the durability on your own hardware. They need Go and the source tree.

| Test | Command | Run so far |
|---|---|---|
| Simulated power losses and real `kill -9` of the article store | `GONN_POWER_LOSSES=5000 GONN_KILLS=12 go test -mod=vendor -count=1 -v ./internal/articles` | Yes, on macOS and on Linux with XFS |
| A full filesystem. It fills the filesystem for about a minute, so use a small one that nothing else needs | `GONN_FULL_VOLUME=/mnt/test go test -mod=vendor -count=1 -v -run 'TestFullVolume$' ./internal/articles` | Yes: on macOS with APFS, on Linux with XFS |
| **A real power loss** | By hand: cut the power while a feed runs, start gonn again, and compare with what it had acknowledged. `developer/done/2026-12-13-durability/demo.md`, section 7, does this with a virtual machine | **No.** The virtual machine was reset with the older store in SQLite. Nobody has tried it with the article store, neither with a virtual machine nor with real power |

### A damaged user database

A damaged file in `storage/users/` concerns one reader, who gets an error in the web reader. gonn serves everyone else, and logs the account and the file, at most once a minute:

```text
ERROR user database failed account=f6f2859421fa0b73e7ce6e4432b2e1af file=/var/lib/gonn/storage/users/f6f2859421fa0b73e7ce6e4432b2e1af.sqlite error="file is not a database (26)"
```

`account-id` in `nnrp/readers.yaml` tells whose it is. gonn never repairs or overwrites such a file. It treats a file with an `unsupported user database version`, from a newer gonn, in the same way. An error such as `database or disk is full` is not damage: make room first.

1. Stop gonn.
2. Move `<account-id>.sqlite`, and `-wal` and `-shm` beside it if they exist, out of `storage/users/`.
3. Copy your latest backup of that database to `storage/users/<account-id>.sqlite`, owned by `gonn`, mode `0600`. Without a backup, leave the file out: the reader's next web login creates an empty one.
4. Start gonn.

With a backup, the reader finds some articles unread again. Sessions come back too: a device that logged out after the backup is logged in again, unless the password has changed since. If that matters, give the reader a new password with `gonn reader rotate`. With an empty database, the reader has lost their groups, read articles, rules and settings. The account, its password and its posts stay in either case. The same steps bring a reader's data back after a mistake, such as a group marked read that was not.

## Restoring

### Configuration only, onto a fresh site

Use this after losing the disk when you did not keep the buffers.

1. Install gonn and create the daemon user (chapter 3).
2. Create the site directory and restore the configuration archive into it. Do not restore `storage.yaml`, `storage-proposed.yaml`, or any data except `metadata.sqlite`. In particular, leave out the readers' databases: they name read articles by number, and the numbers start again at 1. You may restore `metadata.sqlite` into `storage/` after step 3; it keeps the pending control messages, the creation times of the groups, the counts and hits of the spam filter, and the journal of changes.
3. The site has no buffer yet, and `gonn init` refuses to run over an existing `site.yaml`. Borrow a fresh buffer from a temporary site:

   ```sh
   install -d -o gonn -g gonn -m 0700 /var/lib/gonn-tmp
   runuser -u gonn -- gonn init --site /var/lib/gonn-tmp
   install -d -o gonn -g gonn -m 0700 /var/lib/gonn/storage
   mv /var/lib/gonn-tmp/storage/default.cycbuff /var/lib/gonn/storage/
   rm -r /var/lib/gonn-tmp
   ```

   If `paths.storage` in the restored `site.yaml` names another directory, use that one in place of `/var/lib/gonn/storage`.

4. Fix ownership: `chown -R gonn:gonn /var/lib/gonn`.
5. Start gonn. It creates an empty article store, and `metadata.sqlite` if you did not restore it.
6. Recreate your metabufs, buffers, and storage rules with the storage commands (chapter 6), and retire the 1 GiB `default` buffer ([Replacing the initial 1 GiB buffer](06-storage.md#replacing-the-initial-1-gib-buffer)).
7. If `junk` was on, run `gonn group junk enable`, which makes its buffer. Until then the log has the warning `articles for unknown groups are rejected although articles.junk is true`.
8. If a check or a rule of the spam filter was set to `drop`, set it again with `gonn spam mode <check> drop` or `gonn spam rule set <name> --action drop`. That makes the buffer for the [copies](19-spam-filter.md#the-copies-in-spam). Until then gonn drops articles without keeping one. The files in the backup have the modes and the rules, so once is enough.

Everything else is back: groups, accounts, peers, subscriptions. History is empty, so peers' next offers are accepted. Reader post ownership is lost: readers cannot cancel posts made before the restore. Web readers start empty and choose their groups again. Article numbers restart at 1, so newsreaders should reset their read markers for the site.

### Everything, from a snapshot or a stopped copy

Stop gonn, put the whole site directory and the storage directory back as they were, fix ownership, and start. gonn recovers as after a power loss. Articles accepted after the backup are gone; peers may offer them again.

### The header file after a restore

Leave `storage/headers/` out when you restore. gonn makes it at the next start from the articles that are there, beside its other work, and until it is complete searches in the web newsreader cover [one group at a time](10-readers.md#searching). [Chapter 14](14-performance.md#the-header-file-for-searches) says how long that takes.

If you restore only the article store, you need not delete the file. gonn compares the two at the start, and makes the file again if it is newer than the store.

A copy of everything from one moment, as from a snapshot, may contain the file. It then fits, and gonn goes on with it.

### Moving a site to a new host

1. On the new host, install gonn, the daemon user and the systemd unit (chapter 3). Do not run `gonn init`, and do not start gonn.
2. Stop gonn on the old host.
3. Copy the whole site directory, keeping permissions: `rsync -aH --numeric-ids /var/lib/gonn/ newhost:/var/lib/gonn/`. Do the same with the storage directory if it is elsewhere. The buffers are large; copy them over a fast link, or seed the new host's copy beforehand and let a final `rsync` after the stop transfer only the changes. If the `gonn` user has another number on the new host, run `chown -R gonn:gonn /var/lib/gonn` there.
4. Install the certificate for the new host's name if it changes, and update `tls.*` paths if they differ.
5. Start gonn on the new host, and move the DNS name or address.
6. Tell peers if the address changed. Peers that feed you verify your certificate by name, so they need no change if the name stayed.

## Checklist

- [ ] Configuration archived daily, and after each change of the buffers; encrypted, kept off the host
- [ ] `metadata.sqlite` backed up with `.backup`, or together with the article store
- [ ] The article store backed up from a snapshot or a stopped gonn, or a decision recorded to do without
- [ ] The readers' databases backed up, if you offer the web interface, and the age at which the copies are deleted
- [ ] A decision recorded about which buffers are backed up, and how
- [ ] A restore tested on a spare host this quarter

## See also

- [Setting up storage](06-storage.md)
- [Upgrading](16-upgrading.md)
- [Site directory reference](../reference/site-directory.md)
- [Security](15-security.md)
