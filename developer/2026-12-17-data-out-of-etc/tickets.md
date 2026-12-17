# Data out of `/etc`: tickets

Approved by the operator on 2026-12-17. Derived from the approved [user stories](user-stories.md).

```mermaid
flowchart TB
  T01["T-01: Peer queues in the storage directory"]
  T02["T-02: Readers' databases in the storage directory"]
  T03["T-03: gonn init takes the storage path"]
  T04["T-04: Container, handbook and backup"]
  T05["T-05: Release v0.2.0"]
  T01 --> T04
  T02 --> T04
  T03 --> T04
  T04 --> T05

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03 done
  class T04 inflight
  class T05 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Prerequisites | Merge commit |
|---|---|---|
| 🟢 [T-01: Peer queues in the storage directory](#t-01) | none | `9a5884a` |
| 🟢 [T-02: Readers' databases in the storage directory](#t-02) | none | `90194e7` |
| 🟢 [T-03: `gonn init` takes the storage path](#t-03) | none | `06f9d1b` |
| 🔶 [T-04: Container, handbook and backup](#t-04) | [T-01](#t-01), [T-02](#t-02), [T-03](#t-03) | |
| 🟥 [T-05: Release `v0.2.0`](#t-05) | [T-04](#t-04) | |

## Integration

- Integration branch: `epic/data-out-of-etc`, from the commit that adds this plan. Starting commit: `3c06ebb`.
- T-01, T-02 and T-03 can run in parallel. T-01 and T-02 both change `cmd/gonn/daemon.go`, and all three change `docs/reference/site-directory.md` and `docs/reference/site-yaml.md`, in different lines. The later one to merge resolves the conflict.
- The code review, the demo and the merge to `main` come after T-04 and before T-05, because a release is a tag on `main`.

## What leaves this machine

Approval of this plan covers the first. The others are asked for when they come up.

- **T-04:** running the image on `server.local`, in directories of its own below `/export/gonn`, as for the container-image epic.
- **The merge:** pushing `epic/data-out-of-etc`, a pull request, and the merge to `main`.
- **T-05:** pushing the tag `v0.2.0`, which publishes the image and the release.

## Definition of done, for every ticket

- The acceptance criteria hold, with the evidence the ticket names.
- Go code is written test first, against the behavior named under **Tests**. `make check` passes on the ticket's branch and on the merged result, and takes no longer than before.
- Documentation gets no Go tests of its own; the runs named as evidence verify it.
- T-01, T-02 and T-03 correct the reference pages and help texts for what they change. The handbook's chapters are T-04.
- A report is committed as `reports/T-nn.md` and merged with the work.

<a id="t-01"></a>

## T-01: Peer queues in the storage directory

**Story:** US-01. **Prerequisites:** none.

**Outcome.** All criteria of US-01 hold.

- `outbound.Options.QueueRoot` becomes the directory `queues` in the storage directory, with one file `<peer>.sqlite` for each peer. `internal/outbound` makes the directory when it opens the first queue.
- At the start, gonn compares the files in `queues/` with the registry and logs one warning for each queue without a peer. Only names of the form `<valid peer name>.sqlite` count; other files are ignored.
- Making a peer that the registry does not have discards a queue left under its name before the new registry is published, so nothing can be queued in between. If it cannot be deleted, the command fails and the peer is not made. Changing an existing peer, and a `reload` that brings a peer back, leave the queue alone.
- `peer remove` with a queue that cannot be deleted names the file that is left. Its help and messages no longer say that the rest of the queue is in `peers/.removed/`.
- `explainOldMetadata` lists the files in `queues/`, also those without a peer.
- Reference: site directory, peer files, `site.yaml`, environment (sync round, free space), metrics where it names the file.

**Tests.** Through the running daemon:

- The queue's place and modes, and no database below `peers/`.
- A queued article is delivered after a restart.
- Removing a peer deletes its queue. A queue that cannot be deleted is named.
- Start with a queue without a peer: one warning, the file stays. With the peer's directory back and a `reload`, the waiting article is delivered.
- A new peer under the name of a left queue has 0 waiting.
- The list for an old `metadata.sqlite` has the new paths.

The existing tests of queues, recovery and free space move to the new path and otherwise stay as they are.

**Evidence.** The tests, and `make relay-load` before and after on the same machine, with the numbers in the report.

<a id="t-02"></a>

## T-02: Readers' databases in the storage directory

**Story:** US-02. **Prerequisites:** none.

**Outcome.** All criteria of US-02 hold.

- `userdb.Open` gets the directory `users` in the storage directory. `internal/userdb` itself does not change.
- The rules for deleting stay, with the guard for a missing `readers.yaml`. The comments that explain the guard by a wrong `paths.nnrp` stay true.
- Reference: site directory, `site.yaml` (`paths.nnrp` no longer names databases), reader API where it names the place.

**Tests.** `tests/user_database_test.go` with the new place. One case has `paths.nnrp` and `paths.storage` in two directories outside the site: the database appears only below `paths.storage`, goes with `reader remove`, and stays when `readers.yaml` is missing at the start.

**Evidence.** The tests.

<a id="t-03"></a>

## T-03: `gonn init` takes the storage path

**Story:** US-03. **Prerequisites:** none.

**Outcome.** All criteria of US-03 hold.

- `gonn init` has the flag `--storage`. `site.Init` takes the path, makes it absolute from the current directory, and writes it to `paths.storage`. Without the flag, `site.yaml` has `storage: storage`, as today.
- An empty directory is used as it is, with the mode it has. `init` makes a missing one with `0700`, but not the one above it.
- The errors name the path and the reason: it holds something, it is no directory, or the directory above it is missing. For the last one, the message says that a file system may not be mounted.
- `init` checks the path before it makes anything.
- If a later step fails, `init` removes the buffer and what else it made. A directory that was there before stays, empty.
- Reference: the line for `gonn init` in `cli.md`, `paths.storage` in `site-yaml.md`, the table of files in `site-directory.md`.

**Tests.**

- With the flag, absolute and relative: where the buffer is, what `site.yaml` says, and that the site directory holds no buffer and no `storage/`.
- An empty directory, one with a file in it, a file in place of the directory, and a missing parent. After each refusal, nothing was made.
- A failure after the storage directory is made leaves an existing directory empty and removes a new one.
- Without the flag, the site is as before.
- Through the binary: a site made with the flag starts, takes an article, and has it after a restart.

**Evidence.** The tests.

<a id="t-04"></a>

## T-04: Container, handbook and backup

**Story:** US-04. **Prerequisites:** T-01, T-02, T-03.

**Outcome.** All criteria of US-04 hold.

- **`tests/image_test.go`** makes the site with `init --storage /var/spool/news/gonn`. Before the first stop it has a peer with an article waiting and a web reader who has logged in. It then checks that `/etc/gonn` holds no `*.sqlite*`, `*.cycbuff` or `*.pebble`, and that `queues/` and `users/` are on the other mount. `init` runs with a limited `/etc/gonn` if Podman allows that cheaply; otherwise the test checks only what is there afterwards.
- **Chapter 18:** the layout, creating the site, the reasons why `/etc/gonn` must be writable, the backup, the table of problems and the checklist.
- **Chapter 13:** the table of what to back up, the commands for the settings (without exclusions), the databases and queues, the snapshot, and the restore. A new short part says what happens when settings and data are from different times:
  - an account in the data but not in the settings: gonn deletes its database at the start;
  - a queue without a peer: it stays, with a warning;
  - a buffer in `storage.yaml` that the data lacks, and the other way round: what gonn does is tried, and then written down.
- **Other chapters:** 2, 3, 5, 6, 15, 17, and the steps for going back in 16. Chapter 3 shows `--storage` as a choice. The notes on old upgrades in chapter 16 stay as they are, since they describe what the old versions print.
- **The container files:** the Quadlet example, `Containerfile` and `.dockerignore` are checked. No change is expected in the last two.
- `demo.md` points to chapter 18 and chapter 13, and records the run.

**Verification.** `make image-test` on the Mac and in rootless Podman on `server.local` with XFS. Chapter 18's commands to create the site, and chapter 13's commands for a backup and a restore into empty directories, run as printed. `grep` for `outbound.sqlite`, `nnrp/users` and `mv .*storage` in `docs/`, `cmd/` and `internal/` finds only the old notes in chapter 16.

**Evidence.** The logs of these runs in the report.

<a id="t-05"></a>

## T-05: Release `v0.2.0`

**Story:** US-05. **Prerequisites:** T-04, the code review, and the merge to `main`.

**Outcome.** All criteria of US-05 hold.

- Chapter 18 and the Quadlet example name `0.2.0`, and the upgrade example in chapter 18 goes from there to `0.2.1`. This is committed before the tag.
- `make vulncheck` and `make check` pass on the commit to be tagged.
- With the operator's go-ahead, `v0.2.0` is tagged on `main` and pushed.
- If the release fails halfway, the cause is fixed and the next patch version is tagged. A published version is never replaced.
- `future-work.md` loses the epic.

**Evidence.** Both images pulled without a login, and `gonn version` in each prints `v0.2.0`. The tags `0.2.0`, `0.2` and `latest` name the same image. A site made with the published image by the commands of chapter 18.

## Notes

- **Between the commit of T-05 and the tag**, chapter 18 on `main` names an image that does not exist yet. That lasts as long as the release workflow runs.
- **A queue without a peer is found only at the start**, not on `reload`. A peer whose directory is deleted while gonn runs keeps its open queue until the restart, as today.
- **T-04 is the largest ticket**, but nearly all of it is text about one layout. Splitting it would put two tickets into chapters 13 and 18 at the same time.
