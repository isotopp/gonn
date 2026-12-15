# 16. Upgrading

gonn is one executable. Upgrading means replacing it and restarting the daemon. On start, the new version updates the site's databases and files if it needs to. This chapter covers the steps, what changes on start, and how to go back.

## Before you upgrade

**Find out what is running.** `gonn version` prints the version, the commit, and the Go version it was built with. It needs no site or running daemon:

```console
$ gonn version
gonn ad6166d
commit ad6166d24f6ef5d49bbc6b48ea9a8557086ee5bd
go1.27.5
```

`make build` sets the version from `git describe`; a binary built with plain `go build` says `devel`. A commit followed by `(modified)` means the build had uncommitted changes. The Go toolchain reads the same build information:

```console
$ go version -m /usr/local/bin/gonn | grep vcs
	build	vcs=git
	build	vcs.revision=ad6166d24f6ef5d49bbc6b48ea9a8557086ee5bd
	build	vcs.time=2026-12-10T19:20:15Z
	build	vcs.modified=false
```

`vcs.modified=true` means the build had uncommitted changes. Keep a note of the revision you deploy.

**Read what changed.** **(gap: there is no changelog yet.)** Read the commit log between the running revision and the new one, and look for changes to configuration, storage, and the metadata database:

```sh
git log --oneline <running revision>..<new revision>
git diff --stat <running revision>..<new revision> -- '*.go' README.md docs/
```

**Back up** the configuration and `metadata.sqlite` (chapter 13). Database upgrades cannot be undone, so this copy is your way back.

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

- **Upgrade the metadata database schema.** The version is stored in the database. Each upgrade runs in one transaction; if it fails, nothing changes and gonn does not start.
- **Upgrade each peer's queue database** when gonn next opens it.
- **Rewrite `readers.yaml`** to add account identities to accounts that lack them.
- **Drop retired settings.** For example, gonn ignores the old `withdrawal` section of `site.yaml` and leaves it out the next time it saves the file.
- **Discard work an older version left that the new one no longer uses.** For example, the upgrade that changed cancel handling discarded queued withdrawals and held replacements.

Read the commit log for anything else.

## Notes for particular upgrades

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

An older binary refuses a database that a newer one has upgraded:

```text
gonn: open metadata database "/var/lib/gonn/storage/metadata.sqlite": unsupported metadata schema version 9
```

To go back after a schema upgrade:

1. Stop gonn.
2. Restore `storage/metadata.sqlite` (and peers' `outbound.sqlite`, if you backed them up) from the copy taken before the upgrade. Remove the `metadata.sqlite-wal` and `metadata.sqlite-shm` files next to it first.
3. Put the old binary back: `mv /usr/local/bin/gonn.old /usr/local/bin/gonn`.
4. Start gonn.

Articles accepted while the new version ran are still in the buffers, but the restored database does not know them. Readers cannot see them, and peers may offer them again; they are accepted as new. Reader posts made since the backup lose their ownership.

If the upgrade did not change the schema, the old binary starts on the same database, and step 2 is not needed. Try starting the old binary first; it refuses cleanly if it cannot use the database.

A buffer can refuse the old binary too. After a crash, gonn records which of a buffer's articles it still has to check, until the ring overwrites them. While it does, releases from before 2026-12-13 refuse that buffer with `invalid cursors`. Run the new release until the ring has written past those articles, or go back without that buffer.

## See also

- [Installing a server](03-installing.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Troubleshooting](17-troubleshooting.md)
