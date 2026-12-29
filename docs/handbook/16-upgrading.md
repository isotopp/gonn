# 16. Upgrading

gonn is one executable. Upgrading means replacing it and restarting the daemon. On start, the new version updates the site's databases and files if it needs to. This chapter covers the steps, what changes on start, and how to go back. In a container you change the image instead of the binary: [chapter 18](18-containers.md#upgrade) has the steps, and the rest of this chapter holds there too.

## Before you upgrade

**Find out what is running.** `gonn version` prints the version, the commit, and the Go version it was built with. It needs no site or running daemon:

```console
$ gonn version
gonn v0.1.0
commit ad6166d24f6ef5d49bbc6b48ea9a8557086ee5bd
go1.27.5
```

`make build` sets the version from the git tags ([below](#version-numbers)); a binary built with plain `go build` says `devel`. A commit followed by `(modified)` means the build had uncommitted changes. The Go toolchain reads the same build information:

```console
$ go version -m /usr/local/bin/gonn | grep vcs
	build	vcs=git
	build	vcs.revision=ad6166d24f6ef5d49bbc6b48ea9a8557086ee5bd
	build	vcs.time=2026-12-10T19:20:15Z
	build	vcs.modified=false
```

`vcs.modified=true` means the build had uncommitted changes. Keep a note of the revision you deploy.

**Read what changed.** [`CHANGELOG.md`](../../CHANGELOG.md) has a section for each release, and for each finished epic that is not yet released. Read every section between the running revision and the new one, and do the steps under **⚠️ Action required** first. For a build from a revision between releases, also read the commit log, and look for changes to configuration, storage, the article store and the databases:

```sh
git log --oneline <running revision>..<new revision>
git diff --stat <running revision>..<new revision> -- '*.go' README.md docs/
```

**Back up** the configuration, and the article store with `metadata.sqlite` ([chapter 13](13-backup-and-recovery.md#the-article-store-after-a-brief-stop)). An upgrade of a store cannot be undone, so this copy is your way back.

## Upgrade

1. Build the new binary (chapter 3), on the server or elsewhere:

   ```sh
   git -C gonn pull
   cd gonn && CGO_ENABLED=0 go build -mod=vendor -o gonn ./cmd/gonn && cd ..
   ```

2. Install it beside the running one, then swap it in. Installing to a new name and renaming keeps the running process's file intact:

   ```sh
   install -m 0755 gonn/gonn /usr/local/bin/gonn.new
   cp -p /usr/local/bin/gonn /usr/local/bin/gonn.old
   mv /usr/local/bin/gonn.new /usr/local/bin/gonn
   ```

3. Restart:

   ```sh
   systemctl restart gonn
   ```

   A clean stop takes a moment while gonn finishes transfers and records buffer positions. Peers retry during the restart.

4. Check:

   ```sh
   journalctl -u gonn --since '5 min ago'
   gonn stats --site /var/lib/gonn
   ```

   The journal shows the `runtime settings` line and no errors. `articles accepted` rises again, and outbound `waiting` counts fall.

## What happens on start

The new version may:

- **Refuse a store it cannot use.** The stores hold the version of their format. If gonn cannot use one, it does not start, changes nothing, and says why. See the notes below.
- **Migrate `site.yaml`.** The file has a format version in its top-level key `version`; a file without one is version 1. The version describes the file's format, not gonn's release, and changes only when keys move. On start, `gonn serve` brings an older file to the current version step by step, writes the result, and keeps the original next to it as `site.yaml.v1` (for version 1). If that copy is already there, gonn never overwrites it. Your comments and the order of the keys stay; a removed key's comments move to the key that replaces it. The journal has one `site.yaml migrated` line per change, key by key, and one that names the copy. `gonn config set` does the same if it finds an older file; `gonn reload` reads one as if it had been migrated and writes nothing. If a step can't decide something, gonn does not start, changes nothing, and says what you have to choose. A file with a version this gonn doesn't know, such as one a newer gonn wrote, is refused with the version in the message.
- **Rewrite `nnrp/readers.yaml`** to add account identities to accounts that lack them.
- **Drop retired settings.** For example, gonn ignores the old `withdrawal` section of `site.yaml` and leaves it out the next time it saves the file.
- **Discard work an older version left that the new one no longer uses.** For example, the upgrade that changed cancel handling discarded queued withdrawals and held replacements.

Read the commit log for anything else.

## Notes for particular upgrades

### Signed control messages (2026-12-29)

gonn now checks the signatures of `newgroup`, `rmgroup` and `checkgroups`, and genuine ones take effect without a review ([chapter 7](07-groups.md#control-messages)). **On an existing site this is off until you install the keys.** Until then all messages wait for review as before.

To switch it on:

1. Decide what you want from the Big 8 and `de.*`. **The first genuine `checkgroups` adds every group of its hierarchy, and removes yours that are not on its list.** If you carry only a part, or have groups of your own there, you need [another pattern](07-groups.md#carry-only-a-part-of-a-hierarchy).
2. [Install GnuPG 1.4](05-configuration.md#gnupg-for-signed-control-messages). The container image has it.
3. Install the keys, and change them at once if you decided so in step 1:

   ```sh
   gonn group control key defaults --site /var/lib/gonn
   gonn group control key pattern --site /var/lib/gonn D3033C99 'de.comp.*'
   ```

4. Check that `gonn stats` says `control message check: ready`.

If you leave it off, the log has the warning `signatures of control messages are not checked` at each start. With `gonn config set controls.gpg off` it is only an `INFO` line.

**These things change for every site:**

- **Going back needs your backup.** `metadata.sqlite` gets schema version 16 at the first start, and an older gonn refuses it (see [Going back](#going-back)). Nothing in it is lost on the way up, from version 0.2.0 on.
- **Cancels and group control messages are filed in [control groups](07-groups.md#the-control-groups)**, no longer in the groups they name. Those already filed stay where they are. Accounts that may see every group (`*`) see the four new groups; add `!control.*` to hide them.
- **Programs that fetch articles with `NEWNEWS`** need `control.*` to get cancels ([chapter 10](10-readers.md#fetching-new-articles-with-a-program)). Peers need no change.
- **Scripts that read `gonn group control list`:** the third field is now the state, and the description is the fourth. Lines of applied `checkgroups` can end in `signed <time>`. Messages that waited before the upgrade are `not checked`.
- **Alerts.** `examples/prometheus/alerts.yml` has a new rule, `GonnControlChecksOff`. Leave it out if you do not want the check.

### One NNTP listener pair (2026-12-20)

Peers and readers now share one listener for implicit TLS and one for STARTTLS: a session starts in transit mode, and `MODE READER` switches it to reader mode ([chapter 5](05-configuration.md)). `site.yaml` becomes version 2, and gonn migrates it on the first start:

| Version 1 | Version 2 |
|---|---|
| `transit.implicit-tls`, `reader.implicit-tls` | `nntp.implicit-tls`: the one that is set. If both are set and differ, the reader's address, and the journal names the transit address that is no longer used. |
| `transit.starttls`, `reader.starttls` | `nntp.starttls`, by the same rule |
| `transit.enabled` | `nntp.enabled`: on if `transit.enabled` or `reader.enabled` is on, since readers need the listeners too |
| `concurrency.max-sessions` | Twice the old value, since there used to be one pool per service. Unset stays unset. |

Readers keep their address because there are many of them, and a peer is told about a new port in one message. If your peers used the transit ports, tell them the new ones before you upgrade, or put the old ports on a firewall redirect until they have moved.

**Check the four addresses before you upgrade.** `gonn stats` on the old binary lists them. If transit and reader listened on different hosts, not only on different ports, the one listener pair gets the reader's host, and peers may no longer reach it. A common case is readers on `127.0.0.1`, behind stunnel or a proxy, and peers on a public or LAN address. The journal names the transit address that is no longer used. Decide on one address that both peers and readers can reach, often `[::]`, and set it after the first start:

```sh
gonn config set --site /var/lib/gonn nntp.implicit-tls '[::]:563'
gonn config set --site /var/lib/gonn nntp.starttls '[::]:119'
```

**Readers must now send `MODE READER`.** Every session starts in transit mode. Thunderbird, slrn, tin and Pan send `MODE READER` on their own; Python's `nntplib` only with `readermode=True`. A newsreader that doesn't gets `481` for a correct password, and the journal logs `login failed` with `service=transit` ([chapter 10](10-readers.md#newsreaders-must-send-mode-reader)).

**Variables can't be migrated.** `gonn serve` refuses to start while `GONN_TRANSIT_ENABLED`, `GONN_TRANSIT_IMPLICIT_TLS`, `GONN_TRANSIT_STARTTLS`, `GONN_READER_IMPLICIT_TLS` or `GONN_READER_STARTTLS` is set, and names the variable that replaces it: `GONN_NNTP_ENABLED`, `GONN_NNTP_IMPLICIT_TLS` or `GONN_NNTP_STARTTLS`. Change the unit or the container's environment before the restart. `GONN_MAX_SESSIONS` is not doubled; it now counts peers and readers together, so double it yourself if you set it.

A commented-out `max-sessions` in a `site.yaml` that `gonn init` wrote shows the old default of 128 and the old description; the new default is 256.

### The article store (2026-12-17)

**All stored articles are lost to readers in this upgrade, and article numbers begin at 1 again.** History, article numbers and post ownership moved from `metadata.sqlite` to the new article store, `storage/articles.pebble` ([chapter 6](06-storage.md#the-article-store)), and gonn cannot convert the old data. The new binary refuses to start on an old `metadata.sqlite`, changes nothing, and lists what to delete:

```text
gonn: metadata database "/var/lib/gonn/storage/metadata.sqlite" is from an older gonn: it has schema version 14, and this gonn needs 15
The history, articles and article numbers in it cannot be used. gonn did not start, and nothing was changed.
To start with an empty history, delete these files and start gonn again:
  /var/lib/gonn/storage/metadata.sqlite
Leave the buffers (*.cycbuff). New articles overwrite the old ones, which can no longer be read.
Article numbers begin at 1 again. Posts waiting for peers and control messages waiting for review are lost.
```

1. Wait until the peers' queues are empty (`waiting` in `gonn stats`), and review the pending control messages (chapter 7). Both are lost otherwise.
2. Stop gonn, install the new binary, and delete the files in the list. If you may want to go back, move them away instead.
3. Start gonn. It creates an empty article store and an empty `metadata.sqlite`.

Groups, accounts, peers, subscriptions and settings stay. The buffers stay too; new articles overwrite the old ones in them in time. Peers may offer articles again that you had before, and gonn takes those within the history window as new. Readers cannot cancel posts they made before the upgrade, and newsreaders should reset their read markers for the site.

Also check:

- **Disk space.** The filesystem should stay below 80 % full, buffers included ([chapter 6](06-storage.md#disk-space)).
- **Memory.** gonn now keeps a cache of 256 MiB to 1 GiB ([chapter 6](06-storage.md#the-article-store)).
- **`concurrency.metadata-readers` is gone.** With this key in `site.yaml`, gonn does not start: remove it. It ignores the variable `GONN_METADATA_READERS`.
- **Backups.** A copy of `metadata.sqlite` no longer covers the articles. Change your backup jobs ([chapter 13](13-backup-and-recovery.md#taking-backups)).
- **Alerts.** `examples/prometheus/alerts.yml` has two new rules, `GonnCompactionBehind` and `GonnDiskFilling`.

### Commands under their nouns

The site commands moved: `operator group` is now `group`, `operator controlmsg` is `group control`, `operator expire` is `storage expire`, `operator config` is `config`, and `user` is `reader`. The old paths still work for one release. Each prints one line to standard error, such as

```text
gonn: gonn operator group add is deprecated and goes in the next release; use gonn group add
```

and then does what the new path does. Update scripts, cron jobs and systemd units before the next release; the [command reference](../reference/cli.md#deprecated-paths) lists every old path. A `checkgroups` script printed by an older binary uses the old paths and still runs.

### *Buffer* in log lines and messages

Help, command output, errors and log lines now say *buffer* where they said *cycbuff*; the files are still `*.cycbuff`. Three log lines also changed their attribute key from `cycbuff=` to `buffer=`:

```text
INFO removed buffer marked for automatic removal buffer=<name>
WARN remove buffer marked for automatic removal buffer=<name> error=…
WARN cleared references to damaged buffer records buffer=<name>
```

Error text inside `error=` values changed the same way, for example `buffer write failed:` for `cycbuff write failed:`. A log filter or alert that matches `cycbuff` in these lines needs updating. The store label value `cycbuff:<name>` in `gonn_store_failed`, `sync failed store=…` and the `admission:` line is unchanged, so dashboards keep working.

### Secret file modes, login limits and pending controls (2026-12-14)

**The TLS key and the metrics token file must be private.** From this release on, gonn refuses a `tls.key` or `metrics.token-file` that group or others can read, with `<path> must be a private regular file`: `gonn serve` does not start, `reload` and `config set` fail, and the 12-hour certificate check keeps the old certificate. Earlier versions of chapter 4 and of the hooks in `docs/examples/tls/` installed the key as `root:gonn`, mode `0640`. Before you restart on the new binary, find the two files:

```sh
gonn operator config show --site /var/lib/gonn | grep -E '^ *(key|token-file):'
```

Relative paths are relative to the site directory. Then, as root, make each the daemon user's own:

```sh
chown gonn:gonn /etc/gonn/tls/key.pem /var/lib/gonn/metrics.token
chmod 0600 /etc/gonn/tls/key.pem /var/lib/gonn/metrics.token
```

The key must belong to `gonn`: with mode `0600`, nobody else may read it, and the daemon must. Reinstall the certbot or `mod_md` hook from `docs/examples/tls/`, or the next renewal writes the key as `0640` again and gonn keeps serving the old certificate until it expires (chapter 4). The certificate file may stay `root:gonn 0640`.

**New warnings.** gonn now logs `plain metrics listener is not on loopback` when `metrics.address` is not a loopback address (chapter 15), and `login failed` for every failed login.

**Logins are throttled.** Failed logins are delayed and repeated failures lock out the address (chapter 15). If many readers share one address, review the `GONN_LOGIN_*` settings before the upgrade. A burst of logins now waits for a password-check slot instead of failing at once, and connections refused for too many sessions get a `400` greeting instead of a bare close.

**Pending control messages move.** The first start moves the `newgroup` and `rmgroup` entries waiting in `groups.yaml` into `metadata.sqlite`, rewrites `groups.yaml` once without them, and logs `moved pending control messages from groups.yaml to metadata.sqlite count=<n>`. The metadata schema changes too, so an older binary refuses the database afterwards (see [Going back](#going-back)).

**Header fields with a blank before the colon are refused** (`Path : x`), on transit and on posts. Articles filed before the upgrade that have such a field are not relayed; they stay readable until they expire.

### Group creation times and Path (2026-12-15)

**The metadata schema rises from 11 to 14**, so an older binary refuses the database afterwards (see [Going back](#going-back)).

**Groups get creation times.** gonn now records when each carried group was created and by whom. Groups you carry already get the time of the first start and the creator `gonn`. A newsreader that asks for new groups since its last visit may therefore show all of them as new once.

**gonn adds itself to `Path` when it accepts an article**, no longer when it sends one. Articles stored before the upgrade are not rewritten: readers see them, and peers get them, without your Path identity. If a peer's name in gonn is not the name it puts in `Path`, set `--path-identity`, or its articles are marked `.MISMATCH.` (chapter 8).

**Print pending `checkgroups` scripts again.** A script printed by an older binary still runs, but does not record the serial (chapter 7).

## Going back

An older binary refuses a database that a newer one has made or upgraded:

```text
gonn: open metadata database "/var/lib/gonn/storage/metadata.sqlite": unsupported metadata schema version 15
```

To go back after a schema upgrade:

1. Stop gonn.
2. Move `storage/articles.pebble`, `storage/metadata.sqlite`, and the `metadata.sqlite-wal` and `metadata.sqlite-shm` files next to it out of the site. Restore `articles.pebble` and `metadata.sqlite` (and the peers' queues in `storage/queues/`, if you backed them up) from the copy taken before the upgrade. A copy from before 2026-12-17 has no `articles.pebble`, and the old binary needs none.
3. Put the old binary back: `mv /usr/local/bin/gonn.old /usr/local/bin/gonn`.
4. Start gonn.

Articles accepted while the new version ran are still in the buffers, but the restored stores do not know them. Readers cannot see them, and peers may offer them again; they are accepted as new. Reader posts made since the backup lose their ownership.

**`site.yaml` goes back too.** An older binary refuses a key it doesn't know, `version` included (and `gpg` below `controls`, before 2026-12-29), so a site whose file was migrated needs the original: after step 1, `mv /var/lib/gonn/site.yaml.v1 /var/lib/gonn/site.yaml`. Changes made since the upgrade, such as with `gonn config set`, are lost with it; make them again in the restored file. Remove the old variables from the environment again, if you replaced them. Without the copy, remove `version` and write the old keys back by hand, with the table of the upgrade's note read from right to left.

If the upgrade did not change the schema, the old binary starts on the same stores, and step 2 is not needed. Try starting the old binary first; it refuses cleanly if it cannot use one of them.

A buffer can refuse the old binary too. After a crash, gonn records which of a buffer's articles it still has to check, until the ring overwrites them. While it does, releases from before 2026-12-13 refuse that buffer with `invalid cursors`. Run the new release until the ring has written past those articles, or go back without that buffer.

## Version numbers

A release is a git tag on `main` with the form `vMAJOR.MINOR.PATCH`, such as `v0.1.0`. The tag is the only place that holds the number. `gonn version` shows how a binary relates to the releases:

| It prints | The binary is |
|---|---|
| `v0.1.0` | that release |
| `v0.1.0-14-ga7d503b` | built 14 commits after it, at commit `a7d503b` |
| `a7d503b` | built before the first release |
| one of these with `-dirty` | built with uncommitted changes |
| `devel` | built without `make` or without the repository |

While the major version is 0:

- **A new patch version** (`v0.1.0` to `v0.1.1`) needs nothing but the new binary and a restart.
- **A new minor version** (`v0.1.1` to `v0.2.0`) needs something from you besides. Read what changed first.

### Making a release

For whoever maintains gonn. On an up-to-date `main` with no uncommitted changes:

1. Run the checks. GitHub runs the first only on Linux, so do this on a Mac if you can. The second needs network access:

   ```sh
   make check
   make vulncheck
   ```

2. See what is new since the last release, and choose the number by the rule above:

   ```sh
   git log --oneline "$(git describe --tags --match 'v[0-9]*' --abbrev=0)"..
   ```

3. Give the release its section in [`CHANGELOG.md`](../../CHANGELOG.md), headed `## v0.2.0 (<date>)`, and commit it on `main`. An epic writes its own entry when it closes; rename that heading to the version. Write one for changes without an epic. The release page shows the section, with its links pinned to the tag, and the release is refused without it.

4. Tag the commit and push the tag:

   ```sh
   git tag -a v0.2.0 -m 'gonn v0.2.0'
   git push origin v0.2.0
   ```

   GitHub then runs the checks again, builds the container image for `linux/amd64` and `linux/arm64`, and tries both. If all of that passes, it publishes the image as `ghcr.io/isotopp/gonn` with the tags `0.2.0`, `0.2` and `latest`, and makes a release page with the section of `CHANGELOG.md`. If a check fails, it publishes nothing. If the publishing itself breaks off, part of the release may be out; a second try then refuses, and you make the next patch version. A tag of another form, or one that is not on `main`, is refused.

5. Watch it finish, and try the image:

   ```sh
   gh run watch "$(gh run list --workflow release --limit 1 --json databaseId --jq '.[0].databaseId')"
   podman run --rm ghcr.io/isotopp/gonn:0.2.0 version
   ```

To try all this without publishing, start the workflow by hand on a branch: `gh workflow run release --ref <branch>`.

Never move or reuse a tag that was pushed: two different binaries would claim the same version. If a release is bad, make the next patch version.

## See also

- [Installing a server](03-installing.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Troubleshooting](17-troubleshooting.md)
