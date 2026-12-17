# Updating Pebble

The article store (`internal/articles`) is a database of the library Pebble, v2.1.7 at the time of writing. gonn promises more than Pebble alone gives: no article is lost that a sync round covered, a full disk does no harm, and damage is found before anything is written. `internal/pebblefs` adds this by standing between Pebble and the disk. It relies on how Pebble works inside, and not only on its interface. So a new version can break a promise while everything compiles and every ordinary test passes.

Change the version of Pebble in a commit of its own, and do the following before you merge it.

## What to run

On macOS and on Linux, from the root of the source tree:

```sh
# Simulated power losses and real kills of the process, for the layer and for the store
GONN_POWER_LOSSES=50000 GONN_KILLS=12 go test -mod=vendor -count=1 -v \
    -run 'TestPowerLoss$|TestKill' ./internal/pebblefs
GONN_POWER_LOSSES=5000 GONN_KILLS=12 go test -mod=vendor -count=1 -v \
    -run 'TestPowerLoss$|TestKill' ./internal/articles

# A full filesystem. This fills the filesystem of the directory for about a
# minute, so use a small volume of its own: 200 MB is enough.
# GONN_FULL_VOLUME_REST is the space to leave for the test in MiB, 512 unless set.
GONN_FULL_VOLUME=/mnt/test go test -mod=vendor -count=1 -v \
    -run 'TestFullVolume$' ./internal/articles

make check
make test-race
make vulncheck

# Speed, old revision against new, on an idle machine
tests/load-compare.sh <old revision> HEAD
```

Nobody has tested a real power loss, neither with a virtual machine nor with real power. Section 7 of `developer/done/2026-12-13-durability/demo.md` shows how to do it with a virtual machine.

`GONN_PEBBLE_ALONE=1` with the first command shows what Pebble does without the layer. It must fail. If it passes, the test no longer finds the fault it was written for.

## Why the format is fixed

`format` in `internal/pebblefs/options.go` is `pebble.FormatColumnarBlocks`. Do not raise it with the library. From the next format on (`FormatWALSyncChunks`), Pebble notes in its log how far it has synced it. The layer skips most syncs of the log, because one for each commit would be far too slow, and Pebble notes a skipped sync as a made one. After a power loss it would then take the missing end of the log for damage, and refuse to open the database.

Three things depend on the format:

- **The layer**, as above.
- **The check at start.** `internal/pebblefs/damage.go` reads the log and the manifest itself, with their chunks and checksums. If Pebble changes how it writes them, the check either refuses sound stores or finds nothing.
- **Going back.** A database in a newer format cannot be opened by an older gonn.

If a later Pebble drops this format, the layer needs a new design before the update, not a larger number.

## What the layer takes for granted

Read the code of the new version for each of these. The tests cover the first three only in part.

| Property | Where in Pebble | Without it |
|---|---|---|
| One goroutine for each log writes, syncs and acknowledges | `record/log_writer.go`, `flushLoop` | A commit could be acknowledged that no sync round covers |
| A log is closed and synced before the next is created, and the directory is synced before the next is used | `db.go`, `rotateWAL`; `wal/standalone_manager.go`, `Create` | A power loss could lose a log in the middle |
| A log is deleted or used again only after the tables and the manifest that replace it are synced | | A power loss could lose articles that were safe |
| Pebble's lock `d.mu` is not held during file operations while the database is open | | A write that waits for space would block readers too |
| Names of logs end in `.log`, those of markers begin with `marker.` | | Every commit would be synced, which is slow; or the marker would lose its protection |
| Files are created with the categories `pebble-wal`, `pebble-memtable-flush` and `pebble-compaction` | | Compactions would wait on a full disk instead of giving up, and the metrics would count nothing. `TestStatisticsAgreeWithPebble` finds this |
| A compaction that gets an error is given up and tried again later | | A full disk would end the process |

The layer names every method of Pebble's `vfs.FS` instead of embedding the interface. A method that a new version adds therefore stops the build. Decide for each new method whether it writes, and whether it must wait for space or can return an error.

Some calls of Pebble, among them `DB.Metrics` and closing a snapshot, can block while a write to the manifest waits for space. Look for new ones, if you use more of Pebble in `internal/articles`.

## Dependencies

Pebble is vendored, and brings modules of its own. Check that the update does not lower a version that `go.mod` raises on purpose: `github.com/klauspost/compress` is at v1.20.2 because of the vulnerability GO-2026-6865. gonn is built without cgo, so look also for new packages that need it.
