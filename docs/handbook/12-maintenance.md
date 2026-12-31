# 12. Maintenance jobs

A gonn site needs little routine work: storage is circular, expiry runs by itself, and certificates reload by themselves. What remains is checking that those things happen, reviewing what needs a human decision, and planning ahead. This chapter gives a schedule and explains each job. If gonn runs in a container, the same jobs run on the host, with [slightly different commands](18-containers.md#the-other-chapters-in-a-container).

## Schedule

**Most of the weekly jobs can be done in the browser,** in one go: chapter 20 has [the weekly round](20-admin-interface.md#the-weekly-round). The page **Maintenance** has the expiry, the check of the stores and the header file for searches, and **Jobs** shows what runs.

| When | Job | How |
|---|---|---|
| Daily, automatic | Expiry | Runs at `articles.expire-at`, default 03:14 local time |
| Every 12 hours, automatic | Certificate check | gonn re-reads the certificate files |
| Daily | Look at the alerts or the daily report | Chapter 11; the report timer below |
| Weekly | Review control messages | `gonn group control list` |
| Weekly | [Decide on new groups](#unknown-groups) | `gonn group unknown review` |
| Weekly; daily after a change to `drop` | [Look through what the spam filter dropped](#the-spam-filter) | `gonn spam status`, `gonn spam list` |
| Weekly | Look for failed logins and lockouts | `journalctl -u gonn \| grep 'login '` |
| Weekly | Look for changes that nobody of you made | `gonn admin log --since 168h` ([the journal](20-admin-interface.md#the-journal)) |
| Weekly | Check peer queues and refusals | `gonn peer status`, `gonn stats` |
| Monthly | Check retention per metabuf; plan growth; clean up retired buffers | `gonn stats`, `gonn storage buffer list`, `gonn storage buffer cleanup` |
| Monthly | Review reader accounts and peer logins | `gonn reader list`, `gonn peer user list` |
| After each certificate renewal | Confirm the new certificate is served | `openssl s_client` |
| Quarterly | Rotate peer, management, admin, and metrics credentials | Chapters 8, 9, 19, 11 |
| Quarterly | Test a restore | Chapter 13 |
| On each release | Upgrade | Chapter 16 |
| Before planned downtime | Tell readers | `gonn motd set` (chapter 10) |

## Expiry

Expiry clears what is no longer needed from the article store and the peer queues:

- **Body references** for articles that have been overwritten in an active buffer, or, in a retired buffer, that were filed before its metabuf's ring horizon or are older than the history window. It also deletes retired buffers marked for automatic removal once they are empty.
- **Weeks of history.** gonn keeps history by the week in which articles arrived, and forgets a week in one step when all of it is older than `articles.history-window` (default 90 days). So it remembers a Message-ID for at least the window after the arrival, and at most eight days longer, and refuses the article if offered again. This holds for rejected articles too, whatever date they have. The entry of an article whose body is still in a buffer stays.
- **Queued deliveries** older than the peer's queue window, or whose article is gone. Expiry deletes a segment of a queue when this holds for all of it. In a segment that stays, gonn skips such entries when it comes to them; until then `waiting` [can include them](../reference/peer-files.md#the-queue).
- **Ownership records** older than `articles.owner-withdrawal-window`.

Expiry does not remove articles from active buffers; they stay readable until the ring overwrites them (chapter 6). Readers stop seeing overwritten articles within seconds of the wrap, without waiting for expiry. The wrap sweep that does this every ten seconds also empties retired buffers as the ring horizon moves, so they rarely wait for the daily run.

### When it runs

gonn runs expiry every day at `articles.expire-at`, in the server's local time zone. Move it away from your busiest hour and from backups:

```sh
gonn config set --site /var/lib/gonn articles.expire-at 04:30
```

The value is `HH:MM` with two digits each. On a day when that time does not exist because of a daylight-saving change, the run is skipped.

A run that ends well logs what it removed:

```text
INFO scheduled expiry finished result="cleared 3 body references, 1 weeks of history, 0 queued deliveries, and 0 ownership records"
```

If a run fails part-way, gonn logs `scheduled expiry incomplete` with the progress so far, and tries again the next day. The alert `GonnExpiryFailed` ([chapter 11](11-monitoring.md#alerts)) tells you, until a run ends well: the next daily one, or one by hand.

### Running it by hand

```console
$ gonn storage expire --site /var/lib/gonn
cleared 3 body references, 1 weeks of history, 0 queued deliveries, and 0 ownership records
```

Run it:

- after a scheduled run failed;
- after shortening `history-window` or a queue window, to apply it now.

In the browser, this is **Run expiry** on the page **Maintenance**. You can stop it there, and the next run goes on where it ended.

**The [journal](20-admin-interface.md#the-journal) has the daily run only if it failed.** The log has each. A run by hand is in both.

Only one expiry runs at a time; a second waits for the first. Expiry reads every body reference, so it takes longer as the site grows. Time a manual run to know how long the nightly one takes.

## Certificates

gonn checks its certificate files every 12 hours and on `gonn reload`. After a renewal, confirm the new certificate is in use (chapter 4):

```sh
openssl s_client -connect news.example.net:563 -servername news.example.net </dev/null 2>/dev/null |
    openssl x509 -noout -enddate
```

A replacement that cannot be loaded logs `TLS certificate refresh failed`, and the old certificate stays in use until it expires. The `GonnCertificateExpiring` alert (chapter 11) catches a renewal that never arrives.

## Unknown groups

gonn proposes groups that your peers' articles or `newgroup` messages name and that you do not carry. Go through them once a week, on a terminal:

```sh
gonn group unknown review --site /var/lib/gonn
```

The page **Unknown groups** in the browser asks the same. [Chapter 7](07-groups.md#from-the-list-to-the-decision) explains the answers. An article from before a group was created does not come into it, so do not wait too long with those that you want. If you have put groups on the junk list, [send your upstream the new exclusions](09-subscriptions.md#tell-the-upstream-what-you-do-not-want).

## The spam filter

Nobody but you learns of an article that the [spam filter](19-spam-filter.md) dropped by mistake. Once a week:

```sh
gonn spam status --site /var/lib/gonn
gonn spam list --site /var/lib/gonn
gonn spam rule list --site /var/lib/gonn
```

- Look for articles that are no spam. [Chapter 19](19-spam-filter.md#when-a-good-article-was-dropped) says what to do about one, and how to list only what was dropped.
- Remove rules that are `(over)`, or that have not hit for months.
- If all is in `report` and the hits have been right for a while, [switch a check to `drop`](19-spam-filter.md#switch-a-check-to-drop).

In the browser, these are the pages **Spam hits** and **Spam rules**, which are part of [the weekly round](20-admin-interface.md#the-weekly-round).

The list goes back 30 days and has at most 10,000 hits. The copies in `spam` can be gone much sooner.

## Control messages

Control messages with a good signature change your catalogue [by themselves](07-groups.md#signed-messages-take-effect-at-once). The others that could change it wait for you:

```sh
gonn group control list --site /var/lib/gonn
```

Review the list weekly ([chapter 7](07-groups.md#the-review-list) says why a message waits). Approve or ignore each `newgroup` and `rmgroup`. For a `checkgroups`, [choose its changes in the browser](07-groups.md#a-checkgroups-in-the-browser), or print its script with `gonn group control checkgroups`, read and edit it, and run it. Or ignore the entry. The first line of the list counts the entries against `GONN_MAX_PENDING_CONTROLS`; an empty list prints `pending: 0 of at most 10000`. Lines that start with `applied checkgroups` are what gonn remembers, not work for you. If the journal shows `pending control list full` or `pending checkgroups exceed their size cap`, new messages are not being listed: clear the list. Before you act on a message without a good signature, check that it comes from the hierarchy's usual administrator.

See what changed by itself since last week, and that the check works:

```sh
journalctl -u gonn --since '1 week ago' | grep 'genuine group control message'
gonn stats --site /var/lib/gonn | grep 'control message check'
```

Look twice at a line that says `it removed many groups`. Also look at the warning `signed with a key past its expiry date`: the hierarchy may have [a new key](07-groups.md#the-keys).

Also look for `login failed` and `login lockout started` lines in the journal (chapter 15). A steady stream from one address is someone guessing; fail2ban can block it.

## Peers

Weekly, for each peer:

```sh
gonn peer list --site /var/lib/gonn
gonn peer status --site /var/lib/gonn downstream.example.com
```

Look for:

- a `waiting` count that does not go down: the peer is not taking articles (chapter 8);
- a peer still `paused` that should not be;
- `inactive` peers that should be removed;
- a downstream whose `refused` count far exceeds `accepted`: it gets the same articles elsewhere, and you could narrow its subscription.

## Storage

Monthly, check each metabuf:

```sh
gonn stats --site /var/lib/gonn | grep -E '^storage metabuf .* (oldest arrived|horizon arrived|current member):'
gonn storage buffer list --site /var/lib/gonn
```

Once a metabuf has wrapped, its `oldest arrived` time is roughly the start of the retention it achieves today. If that is shorter than your target, the feed has grown: add a member to the metabuf (chapter 6, [Growing a metabuf](06-storage.md#growing-a-metabuf)). `buffer list` walks every buffer, so it takes a while on a large site.

Retired buffers should empty and go. Those marked `auto-remove` are deleted by themselves; for the rest, `gonn storage buffer cleanup` deletes every one that is ready and names those still in use.

Also watch:

- how full the storage filesystem is. Keep it below 80 %, buffers included, because the article store needs spare room to rewrite its files ([chapter 6](06-storage.md#disk-space)), and leave room for the next member you add;
- the size of the article store, which grows with the number of articles in history. Rejected articles count too, at one short entry each:

  ```console
  $ gonn stats --site /var/lib/gonn | grep '^article store'
  article store size bytes: 246836346
  article store log written bytes: 295768575
  article store flush written bytes: 112694539
  article store compaction written bytes: 135545412
  article store compaction debt bytes: 0
  ```

  The compaction debt is the work that the store has put off. It may go up and down, but should not grow for hours ([chapter 11](11-monitoring.md#the-article-store)).

gonn checks the article store and `metadata.sqlite` for damage at each start. On a site that runs for months, check them now and then as well. Filing goes on meanwhile. The command reads all of `metadata.sqlite` and every table of the article store, with pauses. It does not read the article store's log and manifest; gonn checks those at each start:

```console
$ gonn storage check --site /var/lib/gonn
metadata database ok, checked in 0s
article store ok, checked in 105ms
```

In the browser, this is **Check the stores** on the page **Maintenance**, where you can also stop it.

If it finds damage, gonn stops taking articles; see [A damaged article store](13-backup-and-recovery.md#a-damaged-article-store) and [A damaged metadata database](13-backup-and-recovery.md#a-damaged-metadata-database).

## The header file for searches

gonn keeps the subject and author of each stored article in a file of its own, for the [searches](10-readers.md#searching) of the web newsreader. It is `storage/headers/`, and gonn makes it from the stored articles. You need not look after it, but you can look at it:

```console
$ gonn search status --site /var/lib/gonn | head -n 14
search: on
state: following
complete: yes
rows: 505000
size bytes: 47448064
segments: 1
oldest arrived: 2026-12-29T19:19:41Z
newest arrived: 2026-12-29T19:19:56Z
behind articles: 0
lag: 0s
damaged blocks: 0
missing segments: 0
unreadable articles: 0
rebuild: none
```

`following` and `complete: yes` are normal. The [CLI reference](../reference/cli.md#gonn-search) explains each line, and [chapter 17](17-troubleshooting.md#searches-fail-or-find-too-little) what to do about the other states.

**What gonn repairs by itself.** After a crash it adds the rows that are missing. If the file is damaged, gone, or newer than the article store, gonn makes it again and logs a warning. For damage it does so at most once in 24 hours, so that a bad disk does not keep it busy. It also makes the file again when most of its rows are about articles that are gone.

**Make it again yourself** if `damaged blocks` or `missing segments` stay above 0:

```console
$ gonn search rebuild --site /var/lib/gonn
gonn makes the header file again; gonn search status shows how far it is
```

In the browser, this is **Make it again** on the page **Maintenance**. The job ends at once, since it only begins the work. The page shows how far that is, as `gonn search status` does.

Searches use the old file until the new one is complete. So for a while both are on the disk, and [there must be room for both](../reference/cli.md#a-second-header-file). A restart of gonn ends the rebuild; the old file stays, and you have to ask again.

**Do without it** if you need the space, or offer no web newsreader. This deletes the file at once:

```sh
gonn search disable --site /var/lib/gonn
```

The web newsreader can then search only one group at a time, and reads its articles, which is slower. `XPAT` does not change. `gonn search enable` makes the file again, beside other work. It needs [room above `GONN_MIN_FREE`](../reference/cli.md#room-for-the-first-file). Without that, gonn does not begin, and `gonn search status` says how much it needs.

## Accounts and logins

Monthly:

```sh
gonn reader list --site /var/lib/gonn
gonn peer list --site /var/lib/gonn
gonn peer user list --site /var/lib/gonn downstream.example.com
```

In the browser, these are the pages **Reader accounts** and **Peers**; the staff logins are among the settings of each peer.

Disable reader accounts nobody uses, and remove management logins and [admin accounts](20-admin-interface.md#who-gets-in) of people who have left (`gonn admin list`). Look at the peers marked `legacy`: do the addresses still belong to them, and can they still do no better ([chapter 8](08-peers.md#legacy-peers))? Quarterly, rotate:

- inbound peer passwords, agreed with each peer (`gonn peer inbound set`), since the change [ends its open sessions](08-peers.md#rotating-credentials);
- management logins (`gonn peer user rotate`);
- admin accounts (`gonn admin rotate`);
- the metrics token (replace the file; chapter 11).

## Message of the day

Before planned downtime or a change readers will notice, set the message of the day, which newsreaders get from `LIST MOTD`, and clear it afterwards:

```sh
echo "gonn restarts on Sunday at 06:00 UTC for an upgrade." | gonn motd set --site /var/lib/gonn
gonn motd clear --site /var/lib/gonn
```

In the browser, this is the page **Message of the day**. See [chapter 10](10-readers.md#message-of-the-day).

## The daily report

[`examples/systemd/gonn-report.service`](../examples/systemd/gonn-report.service) and [`gonn-report.timer`](../examples/systemd/gonn-report.timer) write a summary to the journal every morning: `gonn stats`, every peer's status, pending control messages, and the buffers. Install and enable them:

```sh
install -m 0644 gonn-report.service gonn-report.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now gonn-report.timer
journalctl -u gonn-report --since today
```

The service runs as the daemon user, so it can reach the control socket. Use the same pattern for other jobs, or a cron entry for the `gonn` user:

```text
# crontab -u gonn -e
0 7 * * 1  /usr/local/bin/gonn group control list --site /var/lib/gonn | grep -v -e '^pending: 0 ' -e '^applied '
```

Cron mails the output to the `gonn` user if mail is set up. The `grep` drops the count line of an empty list, so nothing is sent when nothing waits.

## Outside gonn

- **Logs.** Under systemd, the journal rotates them. Keep at least a week.
- **Disk.** Alert when the storage directory's filesystem is more than 80 % full (node exporter's `node_filesystem_avail_bytes`). `GonnDiskFilling` in the [example rules](11-monitoring.md#alerts) does that.
- **Operating system updates.** Restarting gonn is safe; a clean stop loses nothing (chapter 13). Schedule reboots outside the expiry time.
- **Clock.** Run NTP. Expiry, posting-age checks, and TLS all depend on the clock.

## See also

- [Monitoring](11-monitoring.md)
- [Setting up storage](06-storage.md)
- [Backup and recovery](13-backup-and-recovery.md)
- [Upgrading](16-upgrading.md)
