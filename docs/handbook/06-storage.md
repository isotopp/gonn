# 6. Setting up storage

gonn keeps article bodies in **buffers**, grouped into **metabufs**, and what it knows about articles in the **article store**. This chapter explains how they work, how to size storage for the retention you want, how to send different groups to different places, and how to grow, shrink, and retire storage on a running site.

## How buffers and metabufs work

A **buffer** is a single file of fixed size, allocated in full when it is created. A **metabuf** is an ordered group of one or more buffers, its **members**. Storage rules send articles to a metabuf, never to a buffer directly.

A metabuf writes its members in turn. Every article goes to the **current member**, after the previous article. When the next article would not fit in the rest of the member's turn, which lasts one capacity of its file, the next member in the list becomes current, and the first follows the last. Each member overwrites only its own oldest articles, so the metabuf behaves as one ring with the combined capacity of its members: the oldest articles are always overwritten first.

So a metabuf always holds the most recent articles that fit, and retention is a matter of size and volume:

```text
retention (days) = total size of the metabuf's active members / bytes stored per day
```

There is no age limit on active members. An article stays readable until the ring comes round and overwrites it.

When a member wraps, gonn notices within about 10 seconds and removes the overwritten articles from group counts and listings. A few filed out of order can stay listed until daily expiry. Their history entries stay for the full history window, so the articles are still refused if offered again.

The current member is recorded in the article store, so writing resumes in the same member after a restart.

A new site has the metabuf `default` with one member, the buffer `default` of 1 GiB in `storage/default.cycbuff`. That is enough to try gonn out but will wrap within hours on a real feed. It also has the metabuf `junk` with a [buffer of 256 MiB](#the-buffer-for-junk), and the metabuf `spam` with a [buffer of 64 MiB](#the-buffer-for-spam).

## The article store

The directory `storage/articles.pebble` holds:

- **history**: the Message-ID of every accepted or rejected article, kept for at least the history window (90 days by default) and up to eight days longer;
- **article numbers** for each carried group;
- **where each article is**: its buffer and the position there;
- **ownership records** for reader posts, which allow cancel and supersede;
- each metabuf's current member and **ring horizon** (see [Retiring a member](#retiring-a-member)).

It does not hold subjects or authors. gonn makes the overview lines that readers browse from the headers in the buffers. For searches it keeps subjects and authors in the [header file](12-maintenance.md#the-header-file-for-searches), beside the store.

The store is a database of the library Pebble, which is part of the gonn executable, so there is nothing to install. It has three kinds of files that you may meet in a message:

- **The log** (`*.log`). gonn writes every change there first, and syncs it once a second.
- **Tables** (`*.sst`). gonn keeps the newest entries in memory as well. When there are 64 MiB of them, it writes them out as sorted tables. In the background it merges tables into larger ones; this is called **compaction**.
- **The manifest** (`MANIFEST-*`), the list of the tables.

The files belong together. Do not delete, change or copy single ones, except as [chapter 13](13-backup-and-recovery.md#a-damaged-article-store) says. Only one process can open the store, so no other program can look into it while gonn runs. `gonn stats` shows its size and what it writes.

What it needs:

| | |
|---|---|
| Disk | About 100 MB for each million articles in history, and 1 GB for logs and tables being rewritten ([measurements](14-performance.md#size-of-the-article-store)). It grows until the history window is full, so watch it during the first months |
| Spare room | Compaction writes new tables before it deletes the old ones. Keep the filesystem [below 80 % full](#disk-space) |
| Memory | A cache of 16 MiB for each thread, at least 256 MiB and at most 1 GiB ([`metadata.article-cache`](../reference/environment.md#memory-of-the-article-store)), and up to 128 MiB for the newest entries |
| Open files | Up to about 1,000. The systemd unit in `docs/examples` allows gonn 65,536 |
| Speed | SSD or NVMe. gonn files no articles while it syncs the log, about once a second |

Beside it is `storage/metadata.sqlite`, the **metadata database**. It is small and changes rarely. It holds the creation time and creator of each carried group, which `NEWGROUPS` and `LIST ACTIVE.TIMES` give readers, the control messages waiting for review, which control messages were applied last, and the counts of [unknown groups](07-groups.md#unknown-groups) (chapter 7).

## Sizing storage

### Measure your volume

The only reliable figure is your own feed. Run for a week, since weekdays and weekends differ, then read the accepted bytes counter:

```sh
gonn stats --site /var/lib/gonn | grep 'articles accepted'
```

Divide `articles accepted bytes` by the uptime to get bytes per day. With Prometheus, `increase(gonn_accepted_bytes_total[1d])` gives the same figure directly (chapter 11).

If you plan several metabufs, run with one rule per class for a while and compare what each receives. `gonn stats` shows, for each metabuf and each member, the article count and the arrival time of the oldest and newest article:

```sh
gonn stats --site /var/lib/gonn | grep '^storage metabuf'
```

Once a metabuf has wrapped, the time between its `oldest arrived` and now is the retention it achieves. The [stats lines](#storage-in-gonn-stats) are explained below.

### Work out the size

```text
metabuf size = bytes per day × retention days × 1.2
```

The extra 20% absorbs growth and busy days. For example, a text-only feed of 3 GiB a day, kept for 60 days:

```text
3 GiB × 60 × 1.2 = 216 GiB
```

Split that into members of a convenient size, for example four of 54 GiB or one of 216 GiB. A buffer cannot be resized, but a metabuf can: add a member to grow it, retire one to shrink it. Several smaller members make later changes cheaper, because each step adds or frees one member's worth of space.

### Disk space

Buffers are allocated in full when created: a 216 GiB buffer takes 216 GiB at once. On Linux, gonn reserves the space with `fallocate`, so creation is fast, and on ext4 and XFS a buffer never needs more space later. ZFS and Btrfs are different; see [Copy-on-write filesystems](#copy-on-write-filesystems-zfs-and-btrfs). Leave room for:

- the article store (see [above](#the-article-store)) and the small metadata database,
- the header file for searches, about 130 MB for each million articles, and a second one while gonn makes it again ([measurements](14-performance.md#the-header-file-for-searches)),
- the [peers' queues](../reference/peer-files.md#the-queue), about 14 MB for each 100,000 waiting articles,
- the next member you add, and the members you retire until they have emptied (see [Retiring a member](#retiring-a-member)),
- the free-space margin `GONN_MIN_FREE` (1 GiB by default), below which gonn stops taking articles (see [Full and failing disks](#full-and-failing-disks)).

**Choose the filesystem so that all of this takes less than 80 % of it.** Compaction needs the rest: it writes new tables before it deletes the old ones, and how much room that takes at its worst has not been measured. Since the buffers never grow, only the article store, the header file and the queues move the number. An [alert](11-monitoring.md#alerts) should tell you when it passes 80 %. Then delete a retired buffer, or enlarge the filesystem.

All buffers live in the storage directory (`paths.storage`, default `storage` in the site directory), next to the article store and all other data. To spread storage across disks, mount a volume, RAID set, or LVM volume at that directory. Individual buffers cannot be placed on different filesystems.

### Copy-on-write filesystems: ZFS and Btrfs

On a copy-on-write filesystem, preallocating a file does not set its blocks aside for good, because every overwrite goes to new blocks. A buffer is a ring that overwrites itself all the time, so on these filesystems it keeps needing free space after its creation:

- **ZFS.** OpenZFS on Linux answers `fallocate` by checking that enough space is free at that moment and making a sparse file of the requested size; it reserves nothing. Releases without `fallocate` support make gonn write zeroes instead, which compression stores as almost nothing. Either way, a new buffer takes space only as articles fill it, and a buffer that has wrapped needs fresh blocks for each overwrite until the old ones are freed.
- **Btrfs.** `fallocate` reserves extents, but only for the first write to each block. Once the ring wraps, every overwrite is written to new space.
- **Snapshots**, on either filesystem, keep the blocks that the ring has overwritten, so the storage grows by everything written between a snapshot and its deletion.

So on ZFS or Btrfs, a successful `storage sync` does not mean the space is there. If the filesystem fills later, a buffer write fails with `ENOSPC`. gonn treats that as temporary: that filing is deferred, the peer offers the article again later, and the next filing tries again. The buffer is not marked failed. Because the article store is on the same filesystem as the buffers, the free-space check usually pauses admission first, once less than `GONN_MIN_FREE` is left (see [Full and failing disks](#full-and-failing-disks)). That pause protects the article store, but while the buffers are still growing into the free space, it lasts until you make room.

Give the storage a guarantee instead:

- On ZFS, put the storage directory in its own dataset and give it a reservation of at least the total size of its buffers, plus the article store, its spare room and the margin: `zfs set reservation=250G tank/gonn`. Do not keep snapshots of it longer than you need them.
- On Btrfs, which has no reservations, put the storage directory on its own filesystem, or limit the other subvolumes on the filesystem with quota groups. Alternatively, mark the empty storage directory no-copy-on-write before creating any buffer (`chattr +C /var/lib/gonn/storage`). Files created in it afterwards are overwritten in place, without Btrfs checksums or compression; gonn checks its own records. The attribute has no effect on files that already have data.

## Storage rules

A **storage rule** sends articles to a metabuf by group. Each rule has a name, a group pattern, and a destination. gonn checks the rules in order and uses the **first** rule whose pattern matches **any** of the article's groups. The whole article, with all its groups, goes to that one destination.

The last rule must match everything, with the pattern `*`. A new site has a single rule:

```text
default	*	default
```

The destination `default` is the metabuf, not the buffer of the same name. Names of metabufs and buffers are separate, so a metabuf may share its name with one of its members. A rule that names a buffer which is not also a metabuf is refused.

Group patterns use the same syntax everywhere in gonn: exact names, `hierarchy.*`, `*`, and `!` to exclude. Chapter 7 explains them in full.

Because the first match wins and any group can match, order matters for crossposts. An article posted to both `local.test` and `comp.lang.go` goes wherever the first matching rule says. Put the rules for the groups you care most about first.

### Trash

The destination `trash` accepts an article and records its Message-ID in history, but discards the body. The article is not stored, not shown to readers, and **not relayed** to downstream peers: gonn only queues articles it keeps. A reader post that would go to trash is rejected.

Use trash for articles a peer sends you that you have no use for, when you would rather accept and forget them than reject them. History refuses the same article next time, as it does for a rejected one; the difference is that the peer sees it accepted.

If you do not want a hierarchy at all, do not carry it (chapter 7), and ask the upstream not to send it: that alone saves the transfer. If you relay a hierarchy to downstream peers, you must store it, at least in a small metabuf.

### Control messages

Cancels and the messages that create and remove groups are filed in the [control groups](07-groups.md#the-control-groups), but your rules store them as before: by the groups they name. Only a rule whose pattern names a control group, such as `control.cancel` or `control.*`, goes by the control group. The pattern `*` does not name one.

To keep cancels in a small buffer of their own, put such a rule before the others. The first of yours may be `default`:

```sh
gonn storage buffer add --site /var/lib/gonn cancels --size 1GiB
gonn storage rule set --site /var/lib/gonn cancels --groups control.cancel --to cancels --before default
gonn storage sync --site /var/lib/gonn
```

**Do not send `control.cancel` to `trash` if you have readers or feed peers.** gonn would still act on the cancels of peers, but no longer relay them, and it would refuse those of your readers.

### The buffer for `junk`

Articles that name only [unknown groups](07-groups.md#unknown-groups) go to the metabuf `junk`. **No storage rule applies to them,** and no rule may use this metabuf: with such a rule, `junk` is off, since strangers could otherwise push out the articles of your groups.

A new site has the buffer, with 256 MiB. An older one gets it from `gonn group junk enable`, which takes another size with `--size`. It is allocated in full, like every buffer. How long an article stays depends on how much your peers send that you do not carry. gonn needs none of these articles for its proposals, since it counts them when they arrive. So the buffer only has to be large enough for you to look at a few.

It is a metabuf like the others: [grow it](#growing-a-metabuf) with another member, or replace a member. To give the space back, run `gonn group junk disable` and then the three commands that it prints:

```console
$ gonn group junk disable --site /var/lib/gonn
updated articles.junk
kept buffer junk of 256 MiB; to delete it and its articles:
  gonn storage buffer retire junk
  gonn storage buffer drain junk
  gonn storage buffer remove junk
```

### The buffer for `spam`

Copies of what the [spam filter](19-spam-filter.md) dropped go to the metabuf `spam`. As with `junk`, no storage rule applies to them, and no rule may use this metabuf: with such a rule, gonn keeps no copies.

A new site has the buffer, with 64 MiB. An older one gets it from the first command that sets a check or a rule to `drop`. It only has to hold the copies until you have looked at them. If a flood overwrites them sooner, add a member. This makes room for 256 MiB more:

```sh
gonn storage buffer add --site /var/lib/gonn spam2 --metabuf spam --size 256MiB
gonn storage sync --site /var/lib/gonn
```

To give the space back, set everything to `report` first, and then retire, drain and remove the buffer `spam` with the same three commands as for `junk`. gonn does not refuse if something is still set to `drop`. It then drops articles without copies.

### An example layout

A site that keeps its own groups for a long time, relays binaries with short retention, and keeps everything else as long as space allows:

| Rule | Groups | Metabuf | Members |
|---|---|---|---|
| `local` | `local.*` | `local` | `local` (10 GiB: years of a small hierarchy) |
| `binaries` | `alt.binaries.*` | `bin` | `bin1`, `bin2` (sized for a day or two) |
| `default` | `*` | `main` | `main1` … `main5`, 100 GiB each |

Binaries need `articles.max-bytes` raised well above the 128 KiB default (chapter 5). An article larger than a member can hold is rejected.

## Changing storage

Changes to buffers, metabufs, and rules are made in two steps. You **stage** changes, then **sync** them. Staged changes are kept in `storage-proposed.yaml` and survive a restart. Nothing changes for incoming articles until you sync.

Retiring and removing buffers, and draining them, are not staged: they act at once.

**In the browser,** the page **Storage** of the [admin interface](20-admin-interface.md#storage-does-the-disk-keep-up-and-is-there-room) does all of this in the same two steps, and estimates how long each metabuf keeps its articles. What you stage there and what you stage with a command are the same, so one can go on where the other stopped.

**The order is: metabuf, buffer, rule, sync.** Each needs the one before it, at least staged.

**`a power failure may undo it`:** the change is done and saved, but the disk did not confirm the save. gonn goes on with the new state, also after a restart. Look for a failing disk, and after a power failure compare `storage rule list` and `storage buffer list` with what you expect.

### Look at the current layout

```console
$ gonn storage buffer list --site /var/lib/gonn
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	48211
junk	junk	256 MiB	active	310
spam	spam	64 MiB	active	12

$ gonn storage rule list --site /var/lib/gonn
active
default	*	default
```

`buffer list` shows one line per member, grouped by metabuf in configuration order. `Retained articles` counts the articles still readable in each buffer. Listing large buffers takes a while, because gonn checks each article. The write state is `active` or `retired`; a retired member adds `auto-remove` once it is [marked for automatic removal](#removing-retired-members), and `ready for removal` once nothing refers to it. A metabuf without members still gets a line, with dashes in the other columns.

### Add a buffer on its own

```console
$ gonn storage buffer add --site /var/lib/gonn local --size 10GiB
local	10 GiB	member of metabuf local	awaiting sync
```

Without `--metabuf`, the buffer joins the metabuf of its own name, and that metabuf is staged too if it does not exist yet. So a rule can name `local` straight away. If a metabuf called `local` already exists, the new buffer becomes its next member instead.

Names start with a letter or digit and may contain letters, digits, `.`, `_`, and `-`. Sizes take `KiB`, `MiB`, or `GiB`; `KB`, `MB`, and `GB` mean the same binary units. The buffer is created as `storage/local.cycbuff` when you sync.

### Create a metabuf with several members

Stage an empty metabuf, then add each buffer to it with `--metabuf`:

```sh
gonn storage metabuf add --site /var/lib/gonn main
gonn storage buffer add --site /var/lib/gonn main1 --size 100GiB --metabuf main
gonn storage buffer add --site /var/lib/gonn main2 --size 100GiB --metabuf main
```

Members are written in the order you add them. `--metabuf` must name a metabuf that exists in the staged configuration; otherwise the command fails with `unknown metabuf "main"; stage it with storage metabuf add`.

### Add or change a rule

A rule's metabuf must exist, at least staged. `local` and `main` are staged above; stage `bin` in the same way, then set the rules:

```sh
gonn storage metabuf add --site /var/lib/gonn bin
gonn storage buffer add --site /var/lib/gonn bin1 --size 50GiB --metabuf bin
gonn storage buffer add --site /var/lib/gonn bin2 --size 50GiB --metabuf bin
gonn storage rule set --site /var/lib/gonn local --groups 'local.*' --to local
gonn storage rule set --site /var/lib/gonn binaries --groups 'alt.binaries.*' --to bin
```

A new rule goes just before the final catch-all, unless you place it with `--before <rule>`. Setting an existing rule changes its pattern or destination in place; with `--before`, it also moves. To change the catch-all's destination, set the rule named `default` again:

```sh
gonn storage rule set --site /var/lib/gonn default --groups '*' --to main
```

To remove a rule, name it (not part of this example, which keeps its three rules):

```sh
gonn storage rule remove --site /var/lib/gonn <rule>
```

### Review and apply

`rule list` shows the active rules and, if they differ, the staged ones:

```console
$ gonn storage rule list --site /var/lib/gonn
active
default	*	default
proposed (awaiting sync)
local	local.*	local
binaries	alt.binaries.*	bin
default	*	main
```

Apply everything staged:

```sh
gonn storage sync --site /var/lib/gonn
```

Sync allocates any new buffers first, which can take some time for large ones on filesystems without fast preallocation, then switches to the new configuration in one step. Articles keep arriving and are filed under the old rules until the switch. If sync fails, for example because the disk is full, nothing changes; the staged changes remain for you to fix and sync again. It does not begin if the new buffers would leave less than [`disk.min-free`](../reference/environment.md#free-space) on the disk, since gonn would then stop taking articles:

```console
$ gonn storage buffer add --site /var/lib/gonn huge --size 900GiB
huge	900 GiB	member of metabuf huge	awaiting sync
$ gonn storage sync --site /var/lib/gonn
gonn: too little space: the new buffers take 900 GiB, and the disk has room for 389.2 GiB above disk.min-free (GONN_MIN_FREE)
```

Sync refuses a rule that names an unknown metabuf or a buffer, a rule whose metabuf has no active member, and a buffer listed in two metabufs.

Sync writes the result to `storage.yaml`. You can also edit the rules in `storage.yaml` by hand and run `gonn reload`. Buffers and metabuf membership can only be changed with the commands or in the browser: `reload` refuses changes to them with `buffer changes require storage commands` or `metabuf changes require storage sync`.

In the browser, **Apply…** does the sync. It first shows what will be made and how much space that takes. If somebody changes what is staged, or the storage, before you answer, gonn does nothing, and you look at it again.

### Drop what is staged

If you do not want the staged changes any more, drop them all. The storage in effect stays as it is:

```console
$ gonn storage discard --site /var/lib/gonn
dropped the staged changes
```

**This also helps if `storage-proposed.yaml` cannot be read,** for example after an edit by hand. All other storage commands then only say so:

```console
$ gonn storage rule list --site /var/lib/gonn
gonn: /var/lib/gonn/storage-proposed.yaml: yaml: did not find expected key
```

In the browser, this is **Drop…**.

## Growing a metabuf

To give a metabuf more space, add a member to it and sync. The rules stay as they are:

```sh
gonn storage buffer add --site /var/lib/gonn main3 --size 100GiB --metabuf main
gonn storage sync --site /var/lib/gonn
```

Sync puts the new member directly after the current member and makes it current at once, so the next article goes to it. Filing continues during the sync and nothing is deferred. No retained article is overwritten until the new member has been filled once, so retention grows from the moment of the sync. `storage.yaml` records the new member order.

Several members added in one sync keep the order you staged them in, and the first becomes current.

## Retiring a member

To shrink a metabuf, or to replace a member, **retire** it:

```sh
gonn storage buffer retire --site /var/lib/gonn main1
```

Retirement takes effect at once; it is not staged. It closes the buffer to new writes and takes it out of the metabuf's rotation, without changing any rule. If it was the current member, the next active member becomes current immediately. Its articles stay where they are and stay readable; nothing is copied.

A retired member empties by itself, in step with the rest of the ring. Each metabuf records its **ring horizon**: the newest article, in filing order, that its active members have overwritten. An article in a retired member becomes unavailable as soon as it was filed before the horizon, because the ring would have overwritten it by then had its buffer stayed in the rotation, or when its posting date passes the history window, whichever comes first. The wrap sweep applies the horizon every ten seconds. So a retired member is empty once the remaining members have gone round once.

To see what is left in a retired member, and each article's posting cutoff:

```sh
gonn storage buffer list --site /var/lib/gonn main1
```

gonn refuses to retire the last active member of a metabuf that a rule still names:

```text
gonn: redirect active storage rule "default" before retiring buffer "main1", the last active member of metabuf "main"
```

To replace the last member, add the new one first, sync, then retire the old one.

### Draining

If you need a retired member's space now, expire everything in it at once. Its articles become unavailable to readers immediately, and their references are cleared, so the buffer can be removed straight afterwards:

```console
$ gonn storage buffer drain --site /var/lib/gonn main1
Expire the 48211 articles in retired buffer main1 at once, so readers lose them? [y/N] y
expired 48211 article(s) in buffer main1
```

Drained articles stay in history, and are refused if offered again, until their posting cutoff.

**If a drain fails** or gonn is stopped meanwhile, some of the articles are gone and the others are still there. Drain the buffer again.

**`drain` does not check that the buffer is retired.** On an active member it makes every article in it unavailable at once. On a terminal it asks first and names the buffer's write state and article count, as `buffer list` shows them; read them before you answer `y`. From a script, or with `--yes`, it does not ask, so check the name there. `buffer remove` asks too. See [confirmations](../reference/cli.md#confirmations).

## Removing retired members

A retired buffer is **ready for removal** once no article refers to it: after it has emptied by itself, after a drain, or straight away if it never held articles. Three commands delete ready buffers and their files:

| Command | Effect |
|---|---|
| `gonn storage buffer remove <name>` | Delete one ready buffer. Refuses an active one (`retire buffer "main1" before removing it`) and one still in use (`buffer "main1" is not ready for removal: 120 article references remain`). |
| `gonn storage buffer remove --automatic <name>` | Delete it now if ready; otherwise mark it `auto-remove` and delete it as soon as it becomes ready. |
| `gonn storage buffer cleanup` | Delete every ready retired buffer, and report each one kept with its remaining references. |

The usual way is to mark a member for automatic removal when you retire it:

```console
$ gonn storage buffer retire --site /var/lib/gonn main1
retired buffer main1
$ gonn storage buffer remove --site /var/lib/gonn --automatic main1
buffer main1 will be removed when empty (48211 article references remain)
```

The mark is kept in `storage.yaml` and survives restarts. gonn checks after each wrap-sweep pass, each expiry run, and each drain, and logs the removal:

```text
INFO removed buffer marked for automatic removal buffer=main1
```

In the browser, **Change…** beside a buffer has all this: **Retire…**, **Drain…**, and **Delete…** or, while articles are left, a way to delete it when it is empty.

All removals are refused while a `storage sync` is in progress; automatic removal waits for the next check.

## Moving groups to another metabuf

To give groups a new home, for example a separate metabuf with longer retention:

1. **Create the new metabuf and redirect the rules:**

   ```sh
   gonn storage buffer add --site /var/lib/gonn archive --size 500GiB
   gonn storage rule set --site /var/lib/gonn archive --groups 'comp.*' --to archive
   gonn storage sync --site /var/lib/gonn
   ```

   New articles go to `archive`. Articles already stored stay readable where they are.

2. **If no active rule names the old metabuf any more**, after the sync in step 1, retire its members and mark them for automatic removal. With no active member left, the old metabuf's horizon stops moving, so its articles expire at their posting cutoff, at the latest after the history window. Drain them if you need the space sooner.

3. **Remove the empty metabuf** once its members are gone:

   ```sh
   gonn storage metabuf remove --site /var/lib/gonn old
   gonn storage sync --site /var/lib/gonn
   ```

   gonn refuses while it still has members (`metabuf "old" still has members old1; remove them first`) or a rule names it. A metabuf added again later under the same name starts afresh.

### Replacing the initial 1 GiB buffer

On a new site, grow the `default` metabuf and retire its first member. The `default` rule needs no change:

```sh
gonn storage buffer add --site /var/lib/gonn main1 --size 100GiB --metabuf default
gonn storage buffer add --site /var/lib/gonn main2 --size 100GiB --metabuf default
gonn storage sync --site /var/lib/gonn
gonn storage buffer retire --site /var/lib/gonn default
gonn storage buffer remove --site /var/lib/gonn --automatic default
```

## Storage in `gonn stats`

`gonn stats` has a storage section, grouped by metabuf in configuration order. For each metabuf:

| Line | Meaning |
|---|---|
| `storage metabuf <m> members` | Members in order |
| `storage metabuf <m> articles` | Sum of the members' article counts |
| `storage metabuf <m> oldest arrived`, `oldest posted`, `newest arrived`, `newest posted` | The oldest and newest article across its members |
| `storage metabuf <m> current member` | The member the next article goes to; `none` without an active member |
| `storage metabuf <m> horizon` | History ID of the newest article the ring has overwritten; `0` until it has overwritten one |
| `storage metabuf <m> horizon arrived` | That article's arrival time while its history entry exists, else `none` |

Then for each member:

| Line | Meaning |
|---|---|
| `storage <c> state` | `active` or `retired` |
| `storage <c> capacity bytes` | File size |
| `storage <c> fill` | Share of the data area holding articles; stays at 100% once it has wrapped |
| `storage <c> articles` | Article references to the buffer |
| `storage <c> oldest arrived` … `newest posted` | As for the metabuf |
| `storage <c> current` | `yes` for the metabuf's current member |
| `storage <c> auto-remove` | Marked for automatic removal |
| `storage <c> ready for removal` | Retired with no references left |

Times are RFC 3339 UTC, or `none` without articles. The figures are approximate. Article counts are refreshed in the background, once a minute (`GONN_STORAGE_METRICS_INTERVAL`), and read `pending` until the first count after start; a metabuf's count reads `pending` while any member's does. Counts include withdrawn articles until daily expiry and overwritten ones until the wrap sweep clears them.

## Durability

An accepted article lives in three stores: its body in a buffer, its history entry and group numbers in the article store, and a delivery entry for each downstream peer in that peer's queue, `queues/<peer>/`. gonn does not sync them to disk after every article. Once a second, one **sync round** writes all of them out together. This is the same trade-off INN makes, and it is what lets gonn accept tens of thousands of articles a second.

### The sync round

Each round syncs, in this order:

1. every buffer written to since the last round, active and retired,
2. the article store,
3. `metadata.sqlite`, which changes only with groups and control messages,
4. every peer queue with new articles since the last round.

A store without writes is skipped, so an idle site syncs nothing. A round runs every `GONN_SYNC_INTERVAL` (1 second), and early when one buffer has taken `GONN_SYNC_BYTES` (64 MiB) since its last sync; an early round syncs every store, not only that buffer. A clean shutdown ends with a final round.

Replies to peers (`235`, `239`) do not wait for a round. **Reader posts do.** A post starts a round at once, and gonn answers `240` only after that round has finished, so a confirmed post survives even a power loss. Posts that arrive during a round share the next one. If the round fails to sync a buffer, the article store or `metadata.sqlite`, the reader gets `441 Posting temporarily unavailable`; the post stays filed and may still reach the disk in a later round. A failed peer queue does not refuse the post: that peer gets it from another feed. All this holds for cancels and supersedes sent with `POST` too.

Some work goes on beside this:

- A round also copies the write-ahead log of `metadata.sqlite` into the database file (a checkpoint), so commits never wait for that. If rounds stall, a commit does it itself once the log reaches about 64 MiB.
- A round also saves which queued articles are done, without syncing that to the disk.
- The article store writes its tables in the background, apart from the rounds.
- Each buffer syncs itself whenever it reserves the next stretch to write to ([below](#what-a-crash-or-power-loss-costs)), before it writes there.

There is one short wait for everybody: while a round syncs the log of the article store, no new article is filed. That takes as long as the disk needs for one sync ([measurements](14-performance.md#what-the-sync-round-costs)).

`gonn stats` counts the rounds and times them (`sync rounds`, `sync round p50`, `p99`), shows the reader posts waiting for the next round (`sync round waiting`; one that stays above zero means rounds are slow or stuck), and each sync of the article store, `metadata.sqlite` and the queues (`database articles sync p50`, …); the buffers' syncs are the `spool <name> sync` lines. The [metrics reference](../reference/metrics.md#sync-rounds) has the details.

### What a crash or power loss costs

**A process crash loses nothing gonn has acknowledged.** When gonn itself dies, through `kill -9`, the OOM killer, or a panic, the kernel keeps running. Everything gonn wrote is in the kernel's page cache, synced or not, and reaches the disk as usual. After a restart, every article acknowledged with `235`, `239` or `240` is retrievable, with its group numbers, and is still queued for delivery. There are two small costs: the reserved stretch below, and that gonn offers a peer again what it answered since the last round. The peer refuses what it has.

**An OS crash or a power loss can cost the last moments.** It takes the page cache with it, so each store can lose what was written to it since the last round, at most about one `GONN_SYNC_INTERVAL`:

- **Articles accepted since the last round can be lost.** gonn has already told the sender it has them, so the sender will not resend. Usenet is redundant: readers and downstream peers get them from other feeds. If an article's history entry was lost too, a later offer of it is accepted again.
- **Articles queued for a peer since the last round can be missing in its queue.** The peer gets them from another feed. Others may be offered to it again, and it refuses them.
- **Reader posts answered with `240` are not lost.** Their round finished before the reply.
- **The stores may disagree about the last moments**, for example a body whose history entry was lost, or a history entry whose body was lost. gonn recovers from each case without a repair command. Chapter 13 lists them in [Crash recovery](13-backup-and-recovery.md#crash-recovery).

After either kind of crash:

- **A reserved stretch of each buffer is skipped.** gonn records each buffer's write position ahead of where it writes, by up to 64 MiB or a sixteenth of the buffer, whichever is smaller, and syncs that record before it writes beneath it. After an unclean stop, writing resumes at the recorded position, and the oldest articles in the skipped stretch become unavailable.
- **Articles written since the last round are checked before gonn serves them.** Until the ring overwrites them, gonn verifies each one's checksum, across any number of later restarts. Daily expiry clears the references to those that fail, and logs `cleared references to damaged buffer records`. A damaged article never counts as overwritten, so it does not shorten how long other members of its metabuf keep their articles.

A clean shutdown (`SIGTERM`, `systemctl stop`) runs a final round, records the exact positions, and loses nothing.

### The settings

Three runtime settings change these limits: `sync.interval`, `sync.bytes` and `sync.spool-reserve` in `site.yaml`, or the variables below, or the `serve` flags of the same names as the keys. Set one and restart:

| Variable | Default | Effect of a smaller value | Effect of a larger value |
|---|---|---|---|
| `GONN_SYNC_INTERVAL` | `1s` | Less to lose in a power loss, more syncs | Fewer syncs, more to lose |
| `GONN_SYNC_BYTES` | `64MiB` | Rounds start sooner on a busy buffer | Fewer, larger syncs |
| `GONN_SPOOL_RESERVE` | `64MiB` | Less skipped after an unclean stop, more position updates | Fewer position updates, more skipped |

The interval covers all stores alike. The defaults suit most sites. If the server has no battery-backed write cache and power failures are likely, consider `GONN_SYNC_INTERVAL=250ms`. Watch `sync round p99` in `gonn stats` after any change: if rounds take most of the interval, the disk cannot keep up. A shorter interval does not slow reader posts, which start their own rounds.

On Linux a sync is `fdatasync`. On macOS the buffers, the article store and the queues use `F_FULLFSYNC`, and the databases SQLite's `fullfsync` and `checkpoint_fullfsync`. These flush the drive's cache too and are much slower; macOS figures say little about Linux performance.

### Full and failing disks

When the disk runs full, or the article store or `metadata.sqlite` fails, gonn defers offers and refuses posts, so that peers and readers try again later. Readers, the delivery of queued articles and `gonn stats` go on.

The `admission:` line of `gonn stats` shows this as the **admission state**. `running` is normal. `low_space` and `disk_full` end by themselves when there is space again. `failed` ends only with a restart. The [metrics reference](../reference/metrics.md#admission-state) explains each state, and what each store does when it fails. Chapter 17, [Admission paused or stopped](17-troubleshooting.md#admission-paused-or-stopped), says what to do.

**A full disk loses no accepted article:** what was being written waits for space, and other articles are deferred. If a queue finds no space for an article gonn has accepted, that peer does not get it from gonn ([chapter 17](17-troubleshooting.md#a-queue-does-not-take-articles)).

`GONN_MIN_FREE` (default `1GiB`) is the free space below which gonn pauses. It takes a size like `GONN_SYNC_BYTES`, and `0` turns that check off; `disk_full` still guards the last 10 MB. The [environment reference](../reference/environment.md#free-space) says what gonn measures.

## Checklist

- [ ] Daily volume measured
- [ ] Metabufs sized for the retention target, plus headroom, split into members of a convenient size
- [ ] Storage directory on a filesystem with room for the buffers, the article store, and the next member, and less than 80 % full with all of them
- [ ] Rules ordered so the most important groups match first; final rule `*`
- [ ] `storage sync` run and `storage rule list` shows no pending changes
- [ ] The initial 1 GiB `default` buffer retired and marked for automatic removal once larger members have replaced it

## See also

- [Newsgroups and control messages](07-groups.md), for group patterns
- [`storage.yaml` reference](../reference/storage-yaml.md)
- [Environment variable reference](../reference/environment.md)
- [Configuration](05-configuration.md)
