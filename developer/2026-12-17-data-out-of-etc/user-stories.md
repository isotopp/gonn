# Data out of `/etc`

Approved by the operator on 2026-12-17.

## Problem statement

In the container, the site directory is `/etc/gonn/site`, and `/etc` should hold no data. `paths.storage` already puts the buffers, the article store and `metadata.sqlite` on `/var/spool/news`, but two kinds of data stay among the settings: the queues of the peers (`peers/<peer>/outbound.sqlite`) and the databases of the web readers (`nnrp/users/`). `gonn init` also creates the storage directory in the site directory, and the operator has to move it by hand.

This costs the operator three things:

- `/etc` needs 1 GiB for a moment, because `init` makes the first buffer there.
- Once a peer has a queue, gonn takes no articles while the file system of `/etc` has less than `GONN_MIN_FREE` free.
- Both directories need a backup of data, and no snapshot covers all data at one moment.

The production site is not set up yet and no other site exists, so the layout can change now without a migration.

Sources: the entry in `developer/future-work.md` at `3c06ebb`, the discussion with the operator on 2026-12-17.

## The layout

The storage directory, `paths.storage`, holds all data. The site directory holds what the operator sets, and gonn's runtime files.

```text
/etc/gonn/site/              the site directory
├── site.yaml  groups.yaml  storage.yaml  storage-proposed.yaml
├── tls/
├── peers/<peer>/*.yaml      without outbound.sqlite
├── nnrp/                    readers.yaml, motd.txt, moderators; without users/
├── run/                     control socket
└── .control-address  .serve.lock

/var/spool/news/gonn/        paths.storage
├── *.cycbuff  articles.pebble/  metadata.sqlite
├── queues/<peer>.sqlite     new place
└── users/<account-id>.sqlite    new place
```

Without `--storage`, `init` still makes `storage/` in the site directory, so a site outside a container is one directory, as today.

## Decisions

By the operator, 2026-12-17:

- **`paths.storage` keeps its name** and becomes the one directory for all data. There is no new key under `paths`, and queues and databases have no path of their own.
- **Runtime files stay in the site directory:** `run/`, `.control-address` and `.serve.lock`. They hold no data, commands find the daemon through them, and the site directory must be writable anyway, because gonn saves its settings there.
- **A queue without a peer is kept, with a warning** (US-01).
- **The epic ends with the release `v0.2.0`** (US-05).

## Out of scope

- Moving the files of an existing site, reading the old places, and notes for such an upgrade. No site needs them.
- A read-only `/etc/gonn`. gonn goes on saving settings, accounts and peers there.
- Moving `readers.yaml`, the peers' YAML files or the certificate. They are settings and secrets, not data.
- Placing queues, databases or buffers on file systems of their own.
- A backup command.
- Setting up the production host.

## US-01 · Peer queues in the storage directory

As an operator, I find the queues of my peers with the other data, and the file system of my settings no longer decides whether gonn takes articles.

- A peer's queue is `queues/<peer>.sqlite` in the storage directory. gonn makes `queues/` with mode `0700` and the files with `0600` when the first article is queued. It writes no database under `paths.peers`.
- Delivery, retention, `peer purge`, `peer status`, the metrics, and the recovery after a crash work as before.
- Once a peer has a queue, the free space of the site directory's file system has no effect on admission, if the storage directory is on another one.
- `gonn peer remove` deletes the queue and moves the peer's settings to `peers/.removed/`, as today. If the queue cannot be deleted, the peer is removed all the same, and the error names the queue file that is left.
- **A queue without a peer** can be left when someone deletes a peer's directory by hand, or starts gonn with an incomplete site directory. At the start gonn logs one warning for each, with the file's name, and deletes nothing. If the peer's directory comes back, its queue is used again.
- A new peer, made with `peer inbound set` or `peer outbound set`, always starts with an empty queue, also if a queue with its name was left. gonn logs that it deleted the old one.
- The message for a `metadata.sqlite` from an older gonn names the queues in their new place.

**Completion evidence.** Daemon tests for the place and the modes of the file, delivery after a restart, removal, a queue without a peer at the start, its peer restored, and a new peer with that name. `make relay-load` before and after, on the same machine.

## US-02 · Web readers' databases in the storage directory

As an operator, I find what my web readers stored with the other data, and only their accounts among the settings.

- A web reader's database is `users/<account-id>.sqlite` in the storage directory. gonn makes `users/` with mode `0700` when it is first needed. It writes no database under `paths.nnrp`.
- gonn deletes a database with its account as today: on `reader remove`, on `reload`, and at the start. It still deletes none when `readers.yaml` is missing.
- Files in `users/` with other names stay, as today.

**Completion evidence.** The existing tests of the databases pass in the new place, also with `paths.nnrp` and `paths.storage` outside the site directory.

## US-03 · `gonn init` takes the storage path

As an operator, I create a site with its data where it belongs, in one command.

- `gonn init --storage <path>` makes the storage directory and the first buffer at that path, and writes the path to `paths.storage`. A relative path counts from the current directory, and `site.yaml` gets the absolute one, as with `--tls-cert`.
- Nothing large is written to the site directory, not even for a moment.
- The directory may exist if it is empty, for example as the mount point of a file system. If it holds anything, `init` refuses and changes nothing.
- The directory above it must exist. If it does not, `init` refuses and says so, since the file system is probably not mounted.
- If `init` fails, it removes what it made, and leaves a directory that was there before.
- Without `--storage`, the result is the same as today.

**Completion evidence.** Tests for each point, and a site made this way that takes an article and is started again.

## US-04 · The container, the handbook and the backup follow the layout

As an operator, I set up a container and its backup by the handbook, without a step that moves files.

- Chapter 18 creates the site with one `init --storage /var/spool/news/gonn`. The `mv` and the `sed` are gone. It no longer says that `/etc/gonn` needs 1 GiB, or that its free space counts. It still says that `/etc/gonn` must be writable, and why.
- The image test makes its site in the same way. It shows that no database or buffer is below `/etc/gonn`, also after an article was queued for a peer and a web reader has logged in.
- **Backup.** Chapter 13 separates the two directories. The settings can be copied with `tar` while gonn runs, without exclusions. One snapshot of the storage directory's file system has all data from one moment. The text says what it means when the two copies are from different times: for accounts and their databases, for peers and their queues, and for `storage.yaml` and the buffers.
- Every other place that names the old paths is corrected: the references for the site directory, `site.yaml`, peer files, the command line and the environment, the chapters, the examples and the help texts.
- The Quadlet example, `Containerfile` and `.dockerignore` are checked, and changed only where they are wrong.

**Completion evidence.** `make image-test` in Podman on macOS and in rootless Podman on Linux with XFS. A log of chapter 18's section on creating the site, and of chapter 13's commands for a backup and a restore, run as printed. A search for the old paths finds nothing outside finished epics and the notes on old upgrades in chapter 16.

## US-05 · Release `v0.2.0`

As an operator, I can set up the production site with a published image that has the new layout.

- The version is `v0.2.0`, by the rule in chapter 16: a site made with `v0.1.0` would need a step from its operator.
- Chapter 18 and the Quadlet example name the image `0.2.0`.
- The tag is made on `main`, after the code review and the merge, and only with the operator's go-ahead.
- `future-work.md` no longer lists the epic.

**Completion evidence.** Both images pulled without a login, and `gonn version` in each prints `v0.2.0`. The site from chapter 18 made with the published image.

## Shared definition of done

- `make check` passes on the merged result, and takes no longer than before.
- Reference and handbook agree with the change.
- `/peers/api/v1/` and `/readers/api/v1/` do not change.

## Notes

- **The name `storage` gets a wider meaning.** Until now it stood for buffers, metabufs and rules, as in `gonn storage` and `storage.yaml`. The references have to say clearly that `paths.storage` holds all data.
- **The free-space check needs no change.** It looks at the file system of each store. With all of them in one directory, that is one file system, unless somebody mounts another one below it.
- **A peer's directory deleted by hand** took its queue with it until now. That is why US-01 has rules for queues without a peer.
- **The queues are not on the ingest path in the strict sense**, but filing an article writes to them. Their place changes, not how they are written. One run of `make relay-load` is enough to confirm that.
- **The image sets no variable for the storage path.** Whoever forgets `--storage` in a container gets the data in `/etc/gonn/site/storage`, as with `v0.1.0`. A variable would beat `site.yaml`, which the image avoids on purpose.
- The order: US-01, US-02 and US-03 in any order, then US-04, then US-05.
