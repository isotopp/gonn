# 13. Backup and recovery

A news site holds two kinds of data. **Configuration and state** (settings, accounts, peer agreements, the metadata database) is small and hard to recreate. **Articles** in cycbuffs are large and, for most sites, replaceable: the feed refills them. Back up the first kind carefully. Decide deliberately about the second.

## What to back up

| Path in the site directory | What | Back up? |
|---|---|---|
| `site.yaml` | Site settings | Yes |
| `groups.yaml` | Carried-group catalogue | Yes |
| `readers.yaml` | Reader accounts and password verifiers | Yes; contains secrets |
| `storage.yaml`, `storage-proposed.yaml` | Cycbuffs, metabufs, and rules, if you have changed storage | Yes |
| `peers/*/identity.yaml` | Peer logins; outbound passwords in plain text | Yes; contains secrets |
| `peers/*/allowed.yaml`, `requested.yaml`, `effective.yaml` | Subscriptions | Yes |
| `peers/*/outbound.sqlite` | Queued deliveries | Optional; useful only for a short outage |
| `storage/metadata.sqlite` | History, article numbers, overview index, post ownership, pending control messages, each metabuf's current member and ring horizon | Yes, if you keep the cycbuffs too (below) |
| `storage/*.cycbuff` | Article bodies | Your decision (below) |
| `tls/` or wherever `tls.certificate` and `tls.key` point | Certificate and key | Yes, unless your ACME client can reissue at once |
| Your metrics token file | Bearer token | Yes, or regenerate |
| `run/`, `.control-address`, `.serve.lock` | Runtime files | No |

Also keep copies of files outside the site directory: the systemd unit and drop-ins, firewall rules, TLS hook scripts, and Prometheus configuration.

The backups contain password verifiers, outbound peer passwords, and the TLS key. Encrypt them, and restrict who can read them.

**(gap: gonn has no backup command.)** The methods below use standard tools.

## Should you back up the cycbuffs?

Arguments against:

- They are large, and change constantly.
- The feed refills them. After a loss, the site carries current articles within hours.
- Old articles are usually available from other sites.

Arguments for:

- Local groups (`local.*`) exist only on your site and its peers.
- Readers lose everything older than the restore.
- Without the cycbuffs, the metadata database is useless: its entries refer to articles in specific buffers.

A common compromise: keep local groups in their own small metabuf (chapter 6) and back up that buffer and the metadata database together, from a snapshot. Treat the large feed buffers as replaceable.

**`metadata.sqlite` and the cycbuffs belong together.** Each buffer has an identity recorded in its header and referenced by the database. A database restored without its buffers, or buffers without their database, cannot be used. Restore both from the same moment, or neither.

## Taking backups

### Configuration only, while running

The configuration files are small and gonn replaces them atomically, so copying them while the daemon runs is safe:

```sh
cd /var/lib/gonn
tar --create --gzip --file /backup/gonn-config-$(date +%F).tar.gz \
    --exclude='peers/*/outbound.sqlite*' \
    site.yaml groups.yaml readers.yaml peers \
    $(ls storage.yaml storage-proposed.yaml 2>/dev/null) tls
```

Adjust `tls` if your certificate lives elsewhere.

### The metadata database, while running

`metadata.sqlite` uses SQLite's write-ahead log, so a plain file copy can be inconsistent. Use SQLite's online backup, which is safe while gonn runs:

```sh
sqlite3 /var/lib/gonn/storage/metadata.sqlite ".backup /backup/metadata-$(date +%F).sqlite"
sqlite3 /backup/metadata-$(date +%F).sqlite 'pragma integrity_check'
```

The same works for a peer's `outbound.sqlite`. Run it as the daemon user or root.

A database copy taken this way is consistent in itself, but the cycbuffs keep changing after it. Pair it with buffers only through one of the next two methods.

### Everything, consistently: a filesystem snapshot

If the site directory is on LVM, ZFS, Btrfs, or a cloud volume with snapshots, take one snapshot of the whole directory while gonn runs. The snapshot looks to gonn like a crash at that instant, from which it recovers as described below. Then copy from the snapshot at leisure.

The site directory, including `storage/`, must be on one volume for the snapshot to be consistent.

### Everything, consistently: a brief stop

```sh
systemctl stop gonn
tar --create --file /backup/gonn-site-$(date +%F).tar -C /var/lib gonn
systemctl start gonn
```

A clean stop records exact buffer positions, so nothing is lost. While gonn is down, peers retry and readers cannot connect. Copying large buffers takes time; a snapshot avoids the wait.

## Crash recovery

After a crash, power loss, or `kill -9`, start gonn as usual. It needs no repair command:

- It removes the stale control socket and takes the site lock.
- The metadata database recovers from its write-ahead log.
- Each cycbuff resumes writing at the position its last cursor update reserved. Articles accepted since the last flush (at most `GONN_SYNC_INTERVAL`, default 1 second, or `GONN_SYNC_BYTES`) can be lost, as with INN. The oldest retained articles covered by the reservation (`GONN_SPOOL_RESERVE`, default 64 MiB per buffer) become unavailable. See chapter 6, [Durability](06-storage.md#durability).
- Peers resend articles whose transfer did not finish, because gonn had not acknowledged them.

After the restart, check:

```sh
gonn stats --site /var/lib/gonn
gonn storage buffer list --site /var/lib/gonn
gonn peer list --site /var/lib/gonn
```

and that `articles accepted` rises again.

## Restoring

### Configuration only, onto a fresh site

Use this after losing the disk when you did not keep the cycbuffs.

1. Install gonn and create the daemon user (chapter 3).
2. Create the site directory and restore the configuration archive into it. Do not restore `storage.yaml`, `storage-proposed.yaml`, `metadata.sqlite`, the cycbuffs, or the outbound queues.
3. The site has no buffer yet, and `gonn init` refuses to run over an existing `site.yaml`. Borrow a fresh buffer from a temporary site:

   ```sh
   install -d -o gonn -g gonn -m 0700 /var/lib/gonn-tmp
   runuser -u gonn -- gonn init --site /var/lib/gonn-tmp
   install -d -o gonn -g gonn -m 0700 /var/lib/gonn/storage
   mv /var/lib/gonn-tmp/storage/default.cycbuff /var/lib/gonn/storage/
   rm -r /var/lib/gonn-tmp
   ```

4. Fix ownership: `chown -R gonn:gonn /var/lib/gonn`.
5. Start gonn. It creates a new metadata database.
6. Recreate your metabufs, cycbuffs, and storage rules with the storage commands (chapter 6), and retire the 1 GiB `default` cycbuff ([Replacing the initial 1 GiB buffer](06-storage.md#replacing-the-initial-1-gib-buffer)).

Everything else is back: groups, accounts, peers, subscriptions. History is empty, so peers' next offers are accepted. Reader post ownership is lost: readers cannot cancel posts made before the restore. Article numbers restart at 1, so newsreaders should reset their read markers for the site.

### Everything, from a snapshot or a stopped copy

Stop gonn, put the whole site directory back as it was, fix ownership, and start. gonn recovers as after a crash. Articles accepted after the backup are gone; peers may offer them again.

### Moving a site to a new host

1. Set up the new host (chapter 3), without starting gonn.
2. Stop gonn on the old host.
3. Copy the whole site directory, keeping permissions: `rsync -aH --numeric-ids /var/lib/gonn/ newhost:/var/lib/gonn/`. The buffers are large; copy them over a fast link, or seed the new host's copy beforehand and let a final `rsync` after the stop transfer only the changes.
4. Install the certificate for the new host's name if it changes, and update `tls.*` paths if they differ.
5. Start gonn on the new host, and move the DNS name or address.
6. Tell peers if the address changed. Outbound peers that verify your certificate by name need no change if the name stayed.

## Checklist

- [ ] Configuration archived daily, encrypted, kept off the host
- [ ] `metadata.sqlite` backed up with `.backup`, if you keep buffers
- [ ] A decision recorded about which buffers are backed up, and how
- [ ] A restore tested on a spare host this quarter

## See also

- [Setting up storage](06-storage.md)
- [Upgrading](16-upgrading.md)
- [Site directory reference](../reference/site-directory.md)
- [Security](15-security.md)
