# 6. Setting up storage

gonn keeps article bodies in **cycbuffs** and everything it knows about articles in a **metadata database**. This chapter explains how both work, how to size buffers for the retention you want, how to send different groups to different buffers, and how to grow, shrink, and retire storage on a running site.

## How cycbuffs work

A cycbuff is a single file of fixed size, allocated in full when it is created. gonn writes each new article after the previous one. When it reaches the end, it starts again at the beginning and overwrites the oldest articles.

So a buffer always holds the most recent articles that fit, and retention is a matter of size and volume:

```text
retention (days) = buffer size / bytes stored per day
```

There is no age limit on active buffers. An article stays readable until new articles overwrite it.

When a buffer wraps, gonn notices within about 10 seconds and removes the overwritten articles from group counts and listings. A few filed out of order can stay listed until daily expiry. Their history entries stay for the full history window, so the articles are still refused if offered again.

A new site has one buffer, `default`, of 1 GiB, in `storage/default.cycbuff`. That is enough to try gonn out but will wrap within hours on a real feed.

## The metadata database

`storage/metadata.sqlite` holds:

- **history**: every accepted Message-ID, kept for the history window (90 days by default);
- **overview**: the per-group article summaries readers browse;
- **article numbers** for each carried group;
- **ownership records** for reader posts, which allow cancel and supersede.

Its size grows with the number of articles in the history window and with the overview kept for retained articles, not with article bodies. Watch the file's size during the first weeks and leave room for it to grow until the history window is full. The database lives in the same directory as the buffers. Put that directory on fast storage: SSD or NVMe makes a large difference to the database, much less to the buffers.

## Sizing storage

### Measure your volume

The only reliable figure is your own feed. Run for a day or two, then read the accepted bytes counter:

```sh
gonn stats --site /var/lib/gonn | grep 'articles accepted'
```

Divide `articles accepted bytes` by the uptime to get bytes per day. With Prometheus, `increase(gonn_accepted_bytes_total[1d])` gives the same figure directly (chapter 11). Count separately what each storage rule receives if you plan several buffers: run with one rule per class for a while, then compare the buffers' retained article counts.

### Work out the size

```text
buffer size = bytes per day × retention days × 1.2
```

The extra 20% absorbs growth and busy days. For example, a text-only feed of 3 GiB a day, kept for 60 days:

```text
3 GiB × 60 × 1.2 = 216 GiB
```

Round to a convenient size. Buffers cannot be resized later, but you can always add another and move rules to it.

### Disk space

Buffers are allocated in full when created: a 216 GiB buffer takes 216 GiB at once. On Linux, gonn reserves the space with `fallocate`, so creation is fast and the disk cannot run out later. Leave room for:

- the metadata database and its write-ahead log,
- outbound queues under `peers/`,
- a new buffer of the same size while you migrate (see [Replacing a buffer](#replacing-a-buffer)).

All buffers live in the storage directory (`paths.storage`, default `storage` in the site directory). To spread storage across disks, mount a volume, RAID set, or LVM volume at that directory. **(gap: gonn cannot place individual buffers on different filesystems.)**

## Storage rules

A **storage rule** sends articles to a buffer by group. Each rule has a name, a group pattern, and a destination. gonn checks the rules in order and uses the **first** rule whose pattern matches **any** of the article's groups. The whole article, with all its groups, goes to that one destination.

The last rule must match everything, with the pattern `*`. A new site has a single rule:

```text
default	*	default
```

Group patterns use the same syntax everywhere in gonn: exact names, `hierarchy.*`, `*`, and `!` to exclude. Chapter 7 explains them in full.

Because the first match wins and any group can match, order matters for crossposts. An article posted to both `local.test` and `comp.lang.go` goes wherever the first matching rule says. Put the rules for the groups you care most about first.

### Trash

The destination `trash` accepts an article and records its Message-ID in history, but discards the body. The article is not stored, not shown to readers, and **not relayed** to downstream peers: gonn only queues articles it keeps. A reader post that would go to trash is rejected.

Use trash for articles a peer sends you that you have no use for, when you would rather accept and forget them than have the peer offer them again. History makes sure the same article is refused next time.

To refuse groups entirely, do not carry them (chapter 7). That saves the transfer as well. If you relay a hierarchy to downstream peers, you must store it, at least in a small buffer.

### An example layout

A site that keeps its own groups for a long time, relays binaries with short retention, and keeps everything else as long as space allows:

| Rule | Groups | Destination |
|---|---|---|
| `local` | `local.*` | `local` (10 GiB: years of a small hierarchy) |
| `binaries` | `alt.binaries.*` | `bin` (sized for a day or two) |
| `default` | `*` | `main` (500 GiB) |

Binaries need `articles.max-bytes` raised well above the 128 KiB default (chapter 5). An article larger than its buffer can hold is rejected.

## Changing storage

Buffer and rule changes are made in two steps. You **stage** changes, then **sync** them. Staged changes are kept in `storage-proposed.yaml` and survive a restart. Nothing changes for incoming articles until you sync.

### Look at the current layout

```console
$ gonn storage buffer list --site /var/lib/gonn
Name	Capacity	Write state	Retained articles
default	1 GiB	active	48211

$ gonn storage rule list --site /var/lib/gonn
active
default	*	default
```

`Retained articles` counts the articles still readable in each buffer. Listing a large buffer takes a while, because gonn checks each article.

### Add a buffer

```sh
gonn storage buffer add --site /var/lib/gonn main --size 500GiB
```

Names start with a letter or digit and may contain letters, digits, `.`, `_`, and `-`. Sizes take `KiB`, `MiB`, or `GiB`; `KB`, `MB`, and `GB` mean the same binary units. The buffer is created as `storage/main.cycbuff` when you sync.

### Add or change a rule

```sh
gonn storage rule set --site /var/lib/gonn local --groups 'local.*' --to local
gonn storage rule set --site /var/lib/gonn binaries --groups 'alt.binaries.*' --to bin
```

A new rule goes just before the final catch-all, unless you place it with `--before <rule>`. Setting an existing rule changes its pattern or destination in place; with `--before`, it also moves. To change the catch-all's destination, set the rule named `default` again:

```sh
gonn storage rule set --site /var/lib/gonn default --groups '*' --to main
```

Remove a rule with:

```sh
gonn storage rule remove --site /var/lib/gonn binaries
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

Sync allocates any new buffers first, which can take some time for large ones on filesystems without fast preallocation, then switches to the new rules in one step. Articles keep arriving and are filed under the old rules until the switch. If sync fails, for example because the disk is full, nothing changes; the staged changes remain for you to fix and sync again.

Sync writes the result to `storage.yaml`. You can also edit the rules in `storage.yaml` by hand and run `gonn reload`, but buffers can only be changed with the commands.

## Replacing a buffer

Buffers have a fixed size. To grow storage, or move it to a new buffer, add a new buffer, point the rules at it, and retire the old one. Retiring keeps the old articles readable until they age out.

1. **Add the new buffer and redirect the rules:**

   ```sh
   gonn storage buffer add --site /var/lib/gonn main2 --size 1000GiB
   gonn storage rule set --site /var/lib/gonn default --groups '*' --to main2
   gonn storage sync --site /var/lib/gonn
   ```

2. **Retire the old buffer.** This closes it to new writes and keeps its articles readable. It fails if any active rule still points at it:

   ```sh
   gonn storage buffer retire --site /var/lib/gonn main
   ```

   Retirement takes effect at once; it is not staged.

3. **Wait for the old articles to expire.** A retired buffer's articles expire when their posting date falls outside the history window, at the daily expiry run. To see what is left and when each article goes:

   ```sh
   gonn storage buffer list --site /var/lib/gonn main
   ```

   This lists each retained article's Message-ID, posting date, and posting cutoff.

   If you need the space now, expire everything in the buffer at once. Its articles become unavailable to readers immediately:

   ```sh
   gonn storage buffer drain --site /var/lib/gonn main
   ```

   **`drain` does not check that the buffer is retired.** On an active buffer it makes every article in it unavailable at once, without asking. Check the name before you run it.

4. **Remove the buffer** once nothing refers to it any more. Run expiry first if you drained it:

   ```sh
   gonn operator expire --site /var/lib/gonn
   gonn storage buffer remove --site /var/lib/gonn main
   ```

   Removal deletes `main.cycbuff`. It fails while the metadata database still refers to articles in the buffer; run expiry and try again.

## Durability

gonn does not flush a buffer to disk after every article. A background flush makes stored articles durable every second, or after 64 MiB written to a buffer, whichever comes first. This is the same trade-off INN makes, and it is what lets gonn accept more than ten thousand articles a second.

What a crash or power loss costs:

- **Articles accepted since the last flush can be lost.** gonn has already told the sender it has them, so the sender will not resend. Their Message-IDs may also be missing from history, in which case a later offer of the same article is accepted again.
- **A reserved stretch of each buffer is skipped.** gonn records each buffer's write position ahead of where it actually writes, by up to 64 MiB or a sixteenth of the buffer, whichever is smaller. After a crash, writing resumes at the recorded position, and the oldest articles in the skipped stretch become unavailable.

A clean shutdown (`SIGTERM`, `systemctl stop`) records the exact positions and loses nothing.

Three environment variables change these limits. Set them for `gonn serve` and restart:

| Variable | Default | Effect of a smaller value | Effect of a larger value |
|---|---|---|---|
| `GONN_SYNC_INTERVAL` | `1s` | Less to lose in a crash, more flushes | Fewer flushes, more to lose |
| `GONN_SYNC_BYTES` | `64MiB` | Flushes sooner on a busy buffer | Fewer, larger flushes |
| `GONN_SPOOL_RESERVE` | `64MiB` | Less skipped after a crash, more position updates | Fewer position updates, more skipped |

The defaults suit most sites. If the server has no battery-backed write cache and power failures are likely, consider `GONN_SYNC_INTERVAL=250ms`. Watch the flush time in `gonn stats` (`spool <name> sync time`) after any change: if flushes take most of the interval, the disk cannot keep up.

On Linux a flush is `fdatasync`. On macOS it is `F_FULLFSYNC`, which is much slower; macOS figures say little about Linux performance.

## Checklist

- [ ] Daily volume measured
- [ ] Buffers sized for the retention target, plus headroom
- [ ] Storage directory on a filesystem with room for the buffers, the database, and one migration
- [ ] Rules ordered so the most important groups match first; final rule `*`
- [ ] `storage sync` run and `storage rule list` shows no pending changes
- [ ] The default 1 GiB buffer retired and removed once a larger buffer has replaced it

## See also

- [Newsgroups and control messages](07-groups.md), for group patterns
- [`storage.yaml` reference](../reference/storage-yaml.md)
- [Environment variable reference](../reference/environment.md)
- [Configuration](05-configuration.md)
