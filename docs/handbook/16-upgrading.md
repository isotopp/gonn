# 16. Upgrading

gonn is one executable. Upgrading means replacing it and restarting the daemon. On start, the new version updates the site's databases and files if it needs to. This chapter covers the steps, what changes on start, and how to go back.

## Before you upgrade

**Find out what is running.** **(gap: gonn has no `version` command.)** If the binary was built from a git checkout, the Go toolchain can read the commit it was built from:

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

A cycbuff can refuse the old binary too. After a crash, gonn records which of a cycbuff's articles it still has to check, until the ring overwrites them. While it does, releases from before 2026-12-13 refuse that cycbuff with `invalid cursors`. Run the new release until the ring has written past those articles, or go back without that cycbuff.

## See also

- [Installing a server](03-installing.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Troubleshooting](17-troubleshooting.md)
