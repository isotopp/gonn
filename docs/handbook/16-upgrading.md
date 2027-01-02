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

`make build` sets the version from the git tags ([below](#version-numbers)); `go install` knows the release, but not the commit; a binary built with plain `go build` says `devel`. A commit followed by `(modified)` means the build had uncommitted changes. The Go toolchain reads the same build information:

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

- **Refuse a store it cannot use.** If gonn sees that it cannot use a buffer, the article store or `metadata.sqlite`, it does not start, changes nothing, and says why. [Not every store](#which-stores-hold-a-version) says which version its format has. For a `metadata.sqlite` of schema version 14 or older, it also lists [what to delete](../reference/site-directory.md#a-metadata-database-from-an-older-gonn).
- **Migrate `site.yaml`.** The file has a format version in its top-level key `version`; a file without one is version 1. The version describes the file's format, not gonn's release, and changes only when keys move. On start, `gonn serve` brings an older file to the current version step by step, writes the result, and keeps the original next to it as `site.yaml.v1` or `site.yaml.v2`, by its version. If that copy is already there, gonn never overwrites it. Your comments and the order of the keys stay; a removed key's comments move to the key that replaces it. The journal has one `site.yaml migrated` line per change, key by key, and one that names the copy. `gonn config set` does the same if it finds an older file; `gonn reload` reads one as if it had been migrated and writes nothing. If a step can't decide something, gonn does not start, changes nothing, and says what you have to choose. A file with a version this gonn doesn't know, such as one a newer gonn wrote, is refused with the version in the message.
- **Rewrite `nnrp/readers.yaml`** to add account identities to accounts that lack them.
- **Drop retired settings.** For example, gonn ignores the old `withdrawal` section of `site.yaml` and leaves it out the next time it saves the file.

Read the commit log for anything else.

### Which stores hold a version

| Store | Version of its format | If gonn does not know the version |
|---|---|---|
| `storage/*.cycbuff` | At the beginning of the file, of its positions and of each article | gonn does not start. If only that of an article is unknown, the article counts as overwritten |
| `storage/metadata.sqlite` | Its schema version | gonn updates versions from 15 on to its own, and does not start with any other |
| `storage/users/*.sqlite` | Its schema version | gonn starts, but the reader cannot use the web newsreader |
| `storage/metrics-history.sqlite` | Its schema version | gonn sets the file aside and begins a new one |
| `storage/headers/` | In the names of its files | gonn makes the header file again |
| `site.yaml` | The key `version` | gonn updates an older file, and does not start with a newer one |
| `storage/articles.pebble/` | Only that of Pebble, the database it is made with. gonn's own entries in it have none | gonn does not start with a newer version of Pebble's format. It would not notice other entries |
| `storage/queues/` | None | gonn skips the lines that it cannot read, with a warning |

The other files, such as `groups.yaml`, `storage.yaml` and those of the peers and accounts, hold no version.

The formats of the article store's entries and of the queues are still those of v0.10.0. A test reads files made by that release, so that a change is noticed before a release. The first change will give them a version, and a store without one then counts as the first.

## Notes for particular upgrades

### The port in the log of failed logins (2027-01-02)

**If you have the fail2ban filter for gonn, replace it before you upgrade** with the one in [chapter 15](15-security.md#fail2ban), and reload fail2ban. The lines `login failed` now have a port after the address, as in `addr=192.0.2.7:563`. The old filter finds nothing in them, without an error, and bans nobody. The new one reads the old lines too. Other programs that read `addr` from these lines need the same change; IPv6 addresses are in brackets there.

### More alerts, and logins in the journal (2026-12-31)

gonn has numbers and alerts for faults that it kept to itself before. Its [journal](20-admin-interface.md#the-journal) has logins, old values, and who ran a command.

**Before you upgrade:**

- **Back up `metadata.sqlite`.** It gets schema version 22 at the first start, for the new kinds of entries, and an older gonn refuses it ([Going back](#going-back)). Nothing in it is lost on the way up.
- **If an admin account is called `gonn`, make one with another name** and remove the old one. In the journal, `gonn` now stands for what gonn does by itself. The old account goes on working, but you cannot tell its entries from those. `gonn admin add` refuses the name.

**After the upgrade:**

- **Copy [`alerts.yml`](../examples/prometheus/alerts.yml) again** if you use it with Prometheus, and make your own changes in it once more. Your old copy goes on working, but it says nothing of a failed buffer, a disk that hangs, a failed expiry, articles that a peer lost, or somebody who guesses passwords. [Chapter 11](11-monitoring.md#what-to-watch) has the overview, and [chapter 17](17-troubleshooting.md#an-alert-fired) what to do for each alert.
- **Tell your readers that gonn keeps their logins on the web:** for 90 days, with the address for 30 days. It also keeps failed logins, those with a newsreader too. Send them the [handout](../handouts/readers/getting-started.md#what-the-operator-can-see) again, or the new lines from it. [Chapter 15](15-security.md#what-you-can-see-of-a-reader) has the whole list. You cannot switch this off.
- **Let your administrators use `sudo`,** so that the journal has [their names](20-admin-interface.md#the-journal).
- **`gonn stats` has more lines,** for example for sessions, logins, the certificate, and why a peer gets nothing. `gonn peer status` has the latest failure. Scripts that count lines have to be changed. In the [JSON output](../reference/json-output.md), only fields were added.
- **Programs that read your log** find the field `step` before `error` in `outbound connection failed`, and `by="command (alice)"` in `site changed`. The fail2ban filter needs no change.
- **After a full disk, gonn needs a little more space to go on:** [`disk.min-free`](../reference/environment.md#free-space) and 5 % of it, or 100 MiB if that is more. Before, it could stop and start all the time.
- **If the journal cannot be written because the disk failed, gonn takes no more articles** until a restart, as after every such failure of `metadata.sqlite`.

### The totals of the review list (2026-12-30)

**Going back needs your backup.** `metadata.sqlite` gets schema version 21 at the first start, or a later one with a later gonn, and an older gonn refuses it ([Going back](#going-back)). gonn now keeps the number and the size of the messages on the [review list](07-groups.md#the-review-list) there, so that a long list takes no longer than a short one. There is nothing to do, and nothing is lost on the way up.

### An old list in groups.yaml (2026-12-30)

Before v0.1.0, gonn kept the control messages that waited for review in `groups.yaml`, under `pending:`. Later versions moved them to `metadata.sqlite` when they started. This one does not: it does not start with such a file, refuses it on `gonn reload` and for the `group` commands that change something, and leaves the file as it is. A site that has run v0.1.0 or later has no such list.

If yours has one, start gonn v0.10.0 once *before* you upgrade, which moves the messages to the [review list](07-groups.md#the-review-list). If you do not need them, delete `pending:` and the lines under it.

### New keys in site.yaml (2026-12-30)

gonn writes `articles.strict-cancels` into `site.yaml` with the next setting that you change. An older gonn refuses a file with this key. To [go back](#going-back), take the file from your backup or delete the line.

### The hooks for the certificate and the container's unit (2026-12-30)

- **If a hook of certbot or Apache copies the certificate to gonn, replace it** with the one of this version, and give its directory to `gonn` once. [Chapter 4](04-tls.md#who-owns-the-directory) has the commands, and [chapter 18](18-containers.md#the-certificate) what differs in a container. The old hook goes on working, but as root it must not write to a directory that belongs to `gonn`.
- **In a container, you can add two lines** to the section `[Container]` of `gonn.container`: `NoNewPrivileges=true` and `DropCapability=all`. gonn runs there as an ordinary user already, and without Podman's root on the host. The lines are a second barrier: nothing in the container can get rights that gonn does not have.

### gonn checks signatures itself (2026-12-30)

gonn needs no GnuPG any more to check [control messages](07-groups.md#control-messages). The rules are the same as before: a revoked key does not count, and an expired one does, with a warning.

- **`site.yaml` becomes version 3** on the first start. `controls.gpg: off` becomes `controls.check-signatures: false`. The name of a program goes, and the check is on. The original stays as `site.yaml.v2`.
- **Remove the variable `GONN_CONTROLS_GPG`** from the unit or the container's environment before the restart: gonn does not start while it is set. If it was `off`, set `GONN_CONTROLS_CHECK_SIGNATURES=false` instead.
- **If gonn found no GnuPG before,** signed messages took no effect. Now they do, for each key that is on. **The first genuine `checkgroups` then adds every group of its hierarchy, and removes yours that are not on its list.** Look at `gonn group control key list` before the upgrade, and [narrow or switch off](07-groups.md#carry-only-a-part-of-a-hierarchy) what you do not want.
- **You can uninstall GnuPG 1.4** if nothing else uses it. The container image no longer has it.
- **RSA and DSA keys of fewer than 1024 bits** are refused, since they can be broken. Messages of `hun.*`, `relcom.*` or `opennews.*` signed with such keys wait for review.
- **Scripts and dashboards:** `gonn stats` says only `control message check: ready`, without a version. The line `control messages not checked, queue full`, the metric `gonn_control_messages_queue_full_total`, and `gnupg_version` and `queue_full` in the JSON output are gone, as is the log line `signatures of control messages cannot be checked at the moment`.

### The admin interface, the journal and the history of metrics (2026-12-30)

gonn has web pages for operators, a journal of who changed what, and a short past of its metrics.

**Before you upgrade:**

- **Back up `metadata.sqlite`.** It gets schema version 20, or a later one with a later gonn, at the first start, for the [journal](20-admin-interface.md#the-journal) and for what the spam filter dropped, and an older gonn refuses it ([Going back](#going-back)). Nothing in it is lost on the way up.
- **If the web port is open, have up to 50 MB to spare** in the storage directory. gonn begins to keep the [history of its metrics](../reference/metrics.md#the-history-of-metrics) while `web.enabled` is on with `web.peers`, which is on by default. With 15 peers the file has about 10 MB after 90 days.

**After the upgrade:**

- **The admin interface is off** until you [switch it on](20-admin-interface.md#switch-it-on).
- **If you have the fail2ban filter for gonn, replace it** with the one in [chapter 15](15-security.md#fail2ban), and reload fail2ban. The old filter does not know `service=admin`, so it would not ban somebody who guesses the passwords of admins. Do it before you switch the interface on.
- **If Apache stands before gonn,** take over the lines for `/admin` from the new [example](../examples/proxy/apache.conf), if you want to limit it to some addresses.
- **Peers see how their feed is doing** in the app where they choose their groups. They also see sums of the whole site: how many articles come in, their size, and how fast you answer. Other peers are not named, but with one or two upstreams the sums [tell something about these](../reference/management-api.md#get-peersapiv1peerstatistics). If you do not want that, the only way is `web.peers` off, which also takes the choice of the groups away.
- **Each change now has a line `site changed` in the log.** Look whether a program that reads your log trips over it.
- **The page Storage estimates how long each metabuf keeps its articles** only after a whole day. Until then it says "Not known yet".
- **`gonn storage sync` refuses new buffers** that would leave less than `disk.min-free` on the disk. Before, it made them, and gonn then stopped taking articles. Look at scripts that add buffers.
- **`gonn stats` has a new line,** `storage free bytes`, after `admission`. Scripts that count lines have to be changed.
- **Back up `admins.yaml` too,** once you have accounts, if you name the files one by one ([chapter 13](13-backup-and-recovery.md#configuration-only-while-running)). `storage/metrics-history.sqlite` needs no backup.

### The spam filter (2026-12-30)

gonn has a [spam filter](19-spam-filter.md). **After the upgrade it runs, and only reports:** it drops nothing, and peers and readers see no difference.

- **Going back needs your backup.** `metadata.sqlite` gets schema version 18 at the first start, and an older gonn refuses it ([Going back](#going-back)). An older gonn also refuses `spam` in `site.yaml`, which appears there when gonn saves the file, and `spam-report-only` in a peer's `identity.yaml`, which `gonn peer spam <peer> report` writes.
- **No space is taken** until you set something to `drop`. The first such command asks, and makes a buffer of 64 MiB in `storage/spam.cycbuff`. Use the command and not an editor ([chapter 19](19-spam-filter.md#switch-a-check-to-drop)).
- **About 30 MB more memory** are needed from the start, and about 80 MB more at the peak of a fast feed.
- **The log has new warnings,** `a spam flood begins`, also while the filter only reports.
- **Back up `spam-rules.yaml` too,** once you have rules, if you name the files one by one ([chapter 13](13-backup-and-recovery.md#configuration-only-while-running)).
- **Scripts that read `gonn peer status`** find a new line, `spam filter: check`, below the Path identities. `gonn stats` has new lines after `articles junk`, and `gonn_articles_total` has the new decision `spam`.
- **If you carry a group called `spam`,** it stays an ordinary group, and gonn keeps no copies of dropped articles.

Look at `gonn spam status` after a week, and go on with [chapter 19](19-spam-filter.md#read-the-reports).

### Unknown groups (2026-12-29)

gonn counts articles for groups that you do not carry, and [proposes these groups to you](07-groups.md#unknown-groups). It can also keep the articles, in the group `junk`.

**What you find on an existing site after the upgrade:**

- **`junk` is off, and no space is taken.** gonn rejects articles for unknown groups as before.
- **gonn counts from the first start on,** in `metadata.sqlite`. `gonn group unknown list` shows the first proposals after some time, and `gonn stats` their number.
- **A `newgroup` for a group you do not carry now waits for review,** also if its article names none of your groups. Before, gonn rejected it. So the review list grows faster ([chapter 7](07-groups.md#the-review-list)).

**To switch `junk` on,** run this once. It makes `storage/junk.cycbuff` with 256 MiB (`--size` takes another size) and sets `articles.junk` to `true`. No restart is needed:

```sh
gonn group junk enable --site /var/lib/gonn
```

A site with a storage rule to a metabuf `junk`, or with a group of that name, is told so and has to change that first. `gonn group junk disable` switches it off again.

**With `junk` on, peers see a difference:** they get `235` or `239` for an article for unknown groups, where they got `437` or `439`. In `gonn stats` such articles move from `articles rejected` to `articles junk`.

**Going back needs your backup,** since `metadata.sqlite` gets schema version 17, or a later one with a later gonn ([Going back](#going-back)). An older gonn also refuses `junk` below `articles` in `site.yaml`, which appears there when gonn saves the file.

**Back up `junk-groups.txt` too,** if you name the files one by one ([chapter 13](13-backup-and-recovery.md#configuration-only-while-running)). It has your decisions against groups.

### Signed control messages (2026-12-29)

gonn now checks the signatures of `newgroup`, `rmgroup` and `checkgroups`, and genuine ones take effect without a review ([chapter 7](07-groups.md#control-messages)). **On an existing site this is off until you install the keys.** Until then all messages wait for review as before.

To switch it on:

1. Decide what you want from the Big 8 and `de.*`. **The first genuine `checkgroups` adds every group of its hierarchy, and removes yours that are not on its list.** If you carry only a part, or have groups of your own there, you need [another pattern](07-groups.md#carry-only-a-part-of-a-hierarchy).
2. Install the keys, and change them at once if you decided so in step 1:

   ```sh
   gonn group control key defaults --site /var/lib/gonn
   gonn group control key pattern --site /var/lib/gonn D3033C99 'de.comp.*'
   ```

3. Check that `gonn stats` says `control message check: ready`.

If you leave it off, the log has the warning `signatures of control messages are not checked` at each start. With `gonn config set controls.check-signatures false` it is only an `INFO` line.

**These things change for every site:**

- **Going back needs your backup.** `metadata.sqlite` gets schema version 17 at the first start, or a later one with a later gonn, and an older gonn refuses it (see [Going back](#going-back)). Nothing in it is lost on the way up, from version 0.2.0 on.
- **Cancels and group control messages are filed in [control groups](07-groups.md#the-control-groups)**, no longer in the groups they name. Those already filed stay where they are. Accounts that may see every group (`*`) see the four new groups; add `!control.*` to hide them.
- **Programs that fetch articles with `NEWNEWS`** need `control.*` to get cancels ([chapter 10](10-readers.md#fetching-new-articles-with-a-program)). Peers need no change.
- **Scripts that read `gonn group control list`:** the third field is now the state, and the description is the fourth. Lines of applied `checkgroups` can end in `signed <time>`. Messages that waited before the upgrade are `not checked`.
- **Alerts.** `examples/prometheus/alerts.yml` has a new rule, `GonnControlChecksOff`. Leave it out if you do not want the check.

### The header file for searches (2026-12-29)

At the first start, gonn makes the new [header file](12-maintenance.md#the-header-file-for-searches) from all stored articles, beside its other work. Look at two things before you upgrade:

- **Space:** about 130 MB for each million articles in the buffers. To be careful, gonn asks for 200 MB, and up to 128 MiB more, above [`GONN_MIN_FREE`](../reference/environment.md#free-space). Without that it does not begin, and goes on taking articles. `gonn search status` then shows `state: paused` and how much it needs. gonn begins by itself when you have freed the space.
- **Time:** one to two minutes for 5 million articles if the disk is fast, longer if not ([measurements](14-performance.md#the-header-file-for-searches)). gonn takes articles and serves readers meanwhile. `gonn search status` shows how far it is.

If you do not want the file, set `GONN_SEARCH_ENABLED=false` in the unit or the container's environment before you start the new version. Or run `gonn search disable` afterwards.

`examples/prometheus/alerts.yml` has a new rule, `GonnSearchBehind`.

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

## Going back

An older binary refuses a database that a newer one has made or upgraded:

```text
gonn: open metadata database "/var/lib/gonn/storage/metadata.sqlite": unsupported metadata schema version 22
```

To go back after a schema upgrade:

1. Stop gonn.
2. Move `storage/articles.pebble`, `storage/metadata.sqlite`, and the `metadata.sqlite-wal` and `metadata.sqlite-shm` files next to it out of the site. Restore `articles.pebble` and `metadata.sqlite` (and the peers' queues in `storage/queues/`, if you backed them up) from the copy taken before the upgrade.
3. Put the old binary back: `mv /usr/local/bin/gonn.old /usr/local/bin/gonn`.
4. Start gonn.

Articles accepted while the new version ran are still in the buffers, but the restored stores do not know them. Readers cannot see them, and peers may offer them again; they are accepted as new. Reader posts made since the backup lose their ownership.

**`site.yaml` goes back too.** An older binary refuses a key it doesn't know, `version` included (and `admin` below `web`, and `spam`, before 2026-12-30; `gpg` below `controls`, `junk` below `articles`, `search`, and `show-version` below `web`, before 2026-12-29), so a site whose file was migrated needs the original: after step 1, for example, `mv /var/lib/gonn/site.yaml.v2 /var/lib/gonn/site.yaml`, with the version that the older gonn knows. Changes made since the upgrade, such as with `gonn config set`, are lost with it; make them again in the restored file. If you replaced variables in the environment, put the old ones back in place of the new. **A gonn from before v0.10.0 needs GnuPG 1.4 to check control messages:** install it again if you removed it, and set `GONN_CONTROLS_GPG` in place of `GONN_CONTROLS_CHECK_SIGNATURES` if you used that. Without the copy, remove `version` and write the old keys back by hand, with the table of the upgrade's note read from right to left.

If the upgrade did not change the schema, the old binary starts on the same stores, and step 2 is not needed. Try starting the old binary first; it refuses cleanly if it cannot use one of them. It cannot notice a changed format in the article store's entries or the queues, which [hold no version](#which-stores-hold-a-version): if the notes of an upgrade name such a change, do step 2.

## Version numbers

A release is a git tag on `main` with the form `vMAJOR.MINOR.PATCH`, such as `v0.1.0`. The tag is the only place that holds the number. `gonn version` shows how a binary relates to the releases:

| It prints | The binary is |
|---|---|
| `v0.1.0` | that release |
| `v0.1.0-14-ga7d503b` | built 14 commits after it, at commit `a7d503b` |
| `a7d503b` | built before the first release |
| one of these with `-dirty` | built with uncommitted changes |
| `devel` | built with plain `go build`, or without the repository |

While the major version is 0:

- **A new patch version** (`v0.1.0` to `v0.1.1`) needs nothing but the new binary and a restart.
- **A new minor version** (`v0.1.1` to `v0.2.0`) needs something from you besides. Read what changed first.

### Making a release

For whoever maintains gonn. On an up-to-date `main` with no uncommitted changes:

1. Fetch the keys for control messages that come with gonn, from where they are published. This needs network access:

   ```sh
   make control-keys
   git diff --stat internal/controlkeys/keys
   ```

   The command adds to each key what its published copy has beside it, such as a revocation or a user ID. It takes nothing away, so an old copy does no harm. For each key, it says what is new, and whether the published copy lacks something that gonn's has. Commit what has changed. **If a key has another fingerprint, type or size, or is gone, the command stops and changes no file.** Then ask the administration of the hierarchy, by a way other than the file with the key. If the new key is right, enter its fingerprint, type and size in `internal/keysource/keysource.go`, and start again. A line `Look at this` names a key that is revoked, or a second key beside the known one: the hierarchy may be about to change its key.

2. Run the checks. GitHub runs the first only on Linux, so do this on a Mac if you can. The second needs network access:

   ```sh
   make check
   make vulncheck
   ```

3. See what is new since the last release, and choose the number by the rule above:

   ```sh
   git log --oneline "$(git describe --tags --match 'v[0-9]*' --abbrev=0)"..
   ```

4. Give the release its section in [`CHANGELOG.md`](../../CHANGELOG.md), headed `## v0.2.0 (<date>)`, and commit it on `main`. An epic writes its own entry when it closes; rename that heading to the version. Write one for changes without an epic. The release page shows the section, with its links pinned to the tag, and the release is refused without it.

   The examples for the container name the image by its number. Set the new one in the same commit, or `make check` fails:

   ```sh
   perl -pi -e 's|(ghcr\.io/isotopp/gonn):[0-9.]+|$1:0.2.0|g' \
       docs/handbook/18-containers.md docs/examples/quadlet/gonn.container
   go test ./docs
   ```

5. Tag the commit and push the tag:

   ```sh
   git tag -a v0.2.0 -m 'gonn v0.2.0'
   git push origin v0.2.0
   ```

   GitHub then runs the checks again, builds the container image for `linux/amd64` and `linux/arm64`, and tries both. If all of that passes, it publishes the image as `ghcr.io/isotopp/gonn` with the tags `0.2.0`, `0.2` and `latest`, and makes a release page with the section of `CHANGELOG.md`. It publishes only the two images that it has tried, and compares their digests first. If a check fails, it publishes nothing. If the publishing itself breaks off, part of the release may be out; a second try then refuses, and you make the next patch version. A tag of another form, or one that is not on `main`, is refused.

6. Watch it finish, and try the image:

   ```sh
   gh run watch "$(gh run list --workflow release --limit 1 --json databaseId --jq '.[0].databaseId')"
   podman run --rm --pull always ghcr.io/isotopp/gonn:latest version
   ```

To try all this without publishing, start the workflow by hand on a branch: `gh workflow run release --ref <branch>`.

Never move or reuse a tag that was pushed: two different binaries would claim the same version. If a release is bad, make the next patch version.

## See also

- [Installing a server](03-installing.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Troubleshooting](17-troubleshooting.md)
