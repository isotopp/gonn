# Changelog

What changed in each release of gonn, newest first, for the people who run a site and the people who use one.

## Unreleased

### Features

- **Posts from the newsreader in the browser say that they come from gonn.** They have `User-Agent: gonn (https://github.com/isotopp/gonn)`, so statistics of newsreaders can count them. The version is not in it. Posts from other newsreaders [keep what their program wrote](docs/reader/03-writing.md#what-a-post-shows).

### Good to know

- Nothing changes in the configuration or in the files of the site. Install the new version and restart gonn.

## v0.13.0 (2027-01-02)

gonn installs with one command, and failed logins are easier to explain.

### ⚠️ Action required

- **If you use fail2ban, replace the filter before you upgrade.** The old one no longer finds the failed logins, and says nothing. See [the note on this upgrade](docs/handbook/16-upgrading.md#the-port-in-the-log-of-failed-logins-2027-01-02).

### Features

- **gonn can be installed with `go install`,** without a checkout: `CGO_ENABLED=0 go install github.com/isotopp/gonn/cmd/gonn@latest`. Releases up to v0.12.3 cannot be installed this way. See [chapter 3](docs/handbook/03-installing.md#without-a-checkout). Thanks to [RefurioAnachro](https://github.com/RefurioAnachro), who reported it ([#3](https://github.com/isotopp/gonn/issues/3)).
- **The log says which port a failed login used.** `login failed` has it after the address of the client, as in `addr=192.0.2.7:563`. See [the log lines](docs/handbook/15-security.md#the-log-lines).
- **gonn asks newsreaders for `MODE READER` after `STARTTLS` too.** `CAPABILITIES` lists `MODE-READER` [until the login](docs/reference/nntp-responses.md#capabilities). RFC 4642 forbids that after `STARTTLS`, but a newsreader that had not switched by then got `481` for the right password. A newsreader that never sends `MODE READER`, such as Clean Express 1.0.6, still cannot log in.

### Good to know

- Nothing changes in the configuration or in the files of the site. Install the new version and restart gonn.

## v0.12.3 (2027-01-02)

The button to go on in the web newsreader stays in its place.

### Fixes

- **The green button to go on stays at the right in the web newsreader.** On a tablet, or a phone held sideways, it jumped to the left whenever the buttons at the bottom needed a second line.

### Good to know

- Nothing changes in the configuration or in the files of the site. Install the new version and restart gonn.

## v0.12.2 (2027-01-01)

A thread can be read in its tree, and long quotations stay readable.

### Features

- **Quotations end at eight levels.** More than eight `>` at the start of a line help nobody.
  - gonn refuses a post of your readers that has them, over NNTP and in the browser, and [asks for the old quotations to be taken out](docs/handbook/17-troubleshooting.md#posts-are-rejected). Articles from peers are taken as before.
  - An answer in the web newsreader leaves deeper quotations out, with `>>>>>>>> […]` in their place.
  - In articles from other sites, the web newsreader [folds deeper quotations](docs/reader/browser/03-reading.md#what-the-text-shows), and the admin pages and `gonn group control show` write eight marks at most. Before, an article could fill the screen with `>`.
- **The buttons above an article in the web newsreader look like buttons.** **Answer** and **Thread tree** are beside the subject with their keys, and a menu, `⋯`, [has the rest](docs/reader/browser/03-reading.md#the-article) with theirs. A setting shows them as a row of icons instead, without keys, and on a phone they are always icons.
- **The thread tree of the web newsreader [stays open](docs/reader/browser/03-reading.md#the-tree-of-a-thread)** when you choose an article in it or go on, until you close it. An unread article that you choose there is marked read. Before, the tree closed, and the article stayed unread.
  - Space and `=` lead back in one step to where you were, however many articles you read in the tree.
  - Each article with answers has a square at the left that folds them, and the whole line right of it chooses the article. Before, only branches could be folded, and only the name could be clicked.
- **The web newsreader folds only the older levels of a long quotation.** The [first level](docs/reader/browser/03-reading.md#what-the-text-shows), which the author answers to, always stays visible. Before, a quotation of more than eight lines was folded whole, and the answer below it made no sense.

### Good to know

- **Some buttons above an article moved.** If you wrote a guide for your readers, note that **Mail**, **Make a rule**, **Source** and the character set are in the menu `⋯` now. Their keys are the same.
- Nothing changes in the configuration or in the files of the site. Install the new version and restart gonn.

## v0.12.1 (2027-01-01)

The web newsreader shows who answers whom, and its keys are easier to remember.

### Features

- **The web newsreader shows a thread as a tree.** `o` in an article, or **Thread tree**, shows [who answers whom](docs/reader/browser/03-reading.md#the-tree-of-a-thread), with the article you read in its place and the unread ones marked. Branches can be folded. Before, `o` listed only the older articles.
- **The keys of the web newsreader for searching, finding groups, answering and rules have one meaning each,** whatever the screen. See [Keys](docs/reader/browser/11-keys.md).
  - `/` searches all groups, everywhere. The button is called **Search all groups**, and the search begins with all of them, also from within a group. **Only** with the name of the group narrows it.
  - `Shift+F` only answers, and no longer searches.
  - `Shift+T` finds unread threads in the menu of a group, in place of `/`. The button is called **Find unread threads**.
  - `v` shows the source of an article, in place of `s`.
- **Rules can be made and changed without a keyboard, and from more places.** See [Rules](docs/reader/browser/05-rules.md).
  - **My rules** is a button below your groups and in the menu of a group, and `Shift+E` on every screen. `=` or Esc leads back to where you were.
  - **New rule** in that list makes a rule for an address or a subject that you type.
  - **Make a rule** is a button while reading, and in the menu `⋯` of each row: also in search results, whole threads and what you kept for later.
- **Keys** at the top right of the web newsreader is called **More** now, on every device.
- On a tablet, the bars of the web newsreader take a second line when they need it, so that the title and the main button stay readable.
- **gonn compiles on NetBSD/amd64,** as a best effort: we have no NetBSD machine and have not run it there. [Chapter 3](docs/handbook/03-installing.md#netbsd) says what differs from Linux. Thanks to [0-wiz-0](https://github.com/0-wiz-0), who reported the failed build ([#4](https://github.com/isotopp/gonn/issues/4)).

### Good to know

- **Some keys of the web newsreader changed.** If you wrote a guide for your readers that names keys, compare it with the [page of keys](docs/reader/browser/11-keys.md).
- Nothing changes in the configuration or in the files of the site. Install the new version and restart gonn.

## v0.12.0 (2026-12-31)

gonn tells you more: when articles are lost, why a peer gets nothing, who logged in, and who changed what.

### Security

Thanks to [go-while](https://github.com/go-while), who reported several of these.

- **A search with `XPAT` over very long headers no longer fills the memory.** gonn stops reading while 64 KiB of results wait to be sent.
- **`LISTGROUP` over more than 1,000 articles takes turns** with the other large requests, and no longer slows the feeds.
- **You can see who logged in, and from where.** The [journal](docs/handbook/20-admin-interface.md#logins) has the logins of admins, readers and peers on the web, and sessions that somebody ended. Failed logins of all services are summed up by hour and address, so nobody can fill the journal with them. [Chapter 20](docs/handbook/20-admin-interface.md#after-a-break-in) says how to use this after a break-in.
- **You are told when somebody guesses passwords:** `gonn_logins_total` counts logins by service and result, and two alerts look at it.
- **The spam filter finds more.** `body` counts long articles that begin with an attachment, styles or blank lines. `binary` knows base64 with short lines, or with blanks at their end. Rules see the address behind a very long name in `From`, and all of a long `Injection-Info`. A rule that takes too much work no longer keeps those behind it from their turn; if an `accept` rule was left out for that, rules with `drop` only report. [Chapter 19](docs/handbook/19-spam-filter.md) says what the filter does not see.
- **A signature with MD5 counts only from keys of version 3,** as `de.*` has one. A revocation by another key is seen also if it gives only the fingerprint of that key.
- **A refresh of the [control keys](docs/handbook/07-groups.md#refresh-the-keys) says when a key may be revoked,** and what to do then.
- **gonn warns of a metrics token with fewer than 32 characters.** `/metrics` on the web port logs wrong tokens, and a token file that cannot be used, at most once a minute with their number. It reads the file only for requests with a token. The log line `metrics token unavailable` has `count` in place of `file`.
- All answers of the JSON interfaces have the headers `Content-Security-Policy` and `Cross-Origin-Resource-Policy`, and pages have `Referrer-Policy: same-origin`.
- [Plain mail](docs/handbook/07-groups.md#wrapped-or-plain-mail) to moderators leaves out the lines of a post that only mail needs, such as `Bcc` and `DKIM-Signature`. An address with quotation marks is written with them.
- If an article has several `Cancel-Lock` headers, a broken one no longer hides the others.

### ⚠️ Action required

- **Back up `metadata.sqlite` before the upgrade.** It gets schema version 22 at the first start, and an older gonn refuses it ([Going back](docs/handbook/16-upgrading.md#going-back)).
- **If you use the example alerts, copy [`alerts.yml`](docs/examples/prometheus/alerts.yml) again.** An old copy goes on working, but lacks the new alerts.
- **Tell your readers that gonn keeps their logins on the web,** for 90 days, and the address for 30 days. The [handout](docs/handouts/readers/getting-started.md#what-the-operator-can-see) and the [handbook for readers](docs/reader/03-writing.md#what-the-operator-can-see) say so now.
- **If an admin account is called `gonn`, replace it** by one with another name. In the journal, `gonn` stands for gonn itself.
- **Scripts that count the lines of `gonn stats` or `gonn peer status`** have to be changed: both have more lines ([all notes](docs/handbook/16-upgrading.md#more-alerts-and-logins-in-the-journal-2026-12-31)).

### Features

- **Faults that lose articles page you.** gonn could run on with a failed buffer, a disk that hangs or free space around the limit, and no alert fired. The [example alerts](docs/handbook/11-monitoring.md#alerts) have 12 new rules, and the overview of the admin interface shows the same.
- **You see why a peer gets nothing.** `gonn peer status`, the page of the peer and the log say at which step the connection failed, also if the peer takes the login and then hangs. Articles that a peer lost from its queue are counted, with the reason.
- **The journal says what was there before.** An entry has the old and the new value of a setting, a reader, a peer, a group or a rule, but never a password. It also has who ran a command, as `sudo` says, what a peer changed in its own subscription, and what gonn did by itself. Each [kind of entry](docs/reference/cli.md#the-kinds-of-entries) has its own limit, and `gonn admin log --kind` shows one.
- **[More numbers](docs/reference/metrics.md#prometheus-series):** sessions and refused connections, open files, memory and processor time, the end of the certificate, commands of newsreaders, requests to the admin interface and the peers' app, and the time for mail to moderators. Free space and the certificate need no other exporter any more.
- **The handbook begins with your questions.** [Chapter 11](docs/handbook/11-monitoring.md#what-to-watch) says what to watch, and [chapter 17](docs/handbook/17-troubleshooting.md#an-alert-fired) what to do for each alert.
- **You can see what an article hides.** `gonn spam show`, `gonn spam list` and `gonn spam rule try` write characters that act without being seen as `[U+202E]`, as the browser does.
- **The newsreader in the browser takes the same addresses as gonn.** `joe@intranet` works now, `a..b@example.org` is refused, and the message says why. The same holds for answers by mail.

### Good to know

- After a full disk, gonn takes articles again only when there is [a margin](docs/reference/environment.md#free-space) above `disk.min-free`: 5 % of it, or 100 MiB if that is more. Before, it could stop and start all the time.
- If the journal cannot be written because the disk failed, gonn takes no more articles until a restart, as after every such failure of `metadata.sqlite`.
- gonn no longer takes over control messages from a `groups.yaml` of before v0.1.0. If the file has the key `pending:`, gonn refuses it, and says [what to do](docs/handbook/16-upgrading.md#an-old-list-in-groupsyaml-2026-12-30).

### Infrastructure and cleanup

- The actions of the daemon stand in one table, the desk of the spam filter in a package of its own, and the three JSON interfaces share how they read and send.
- Tests open buffers, articles and queues that v0.10.0 has written, so that no change of these formats goes unseen.
- `developer/testing.md` has the rules for tests, and `make mutate PKG=...` finds changes to a package that its tests miss.

Epics: [refactoring](developer/done/2026-12-30-refactoring-review/) ([demo](developer/done/2026-12-30-refactoring-review/demo.md)), [monitoring and the journal](developer/done/2026-12-30-monitoring-review/) ([demo](developer/done/2026-12-30-monitoring-review/demo.md)), [tests](developer/done/2026-12-30-test-review/).

## v0.11.0 (2026-12-31)

gonn stands up better to strangers, peers and readers who mean harm: to what they send, to how often they ask, and to how many connections they open.

### Security

Thanks to [go-while](https://github.com/go-while), who examined v0.10.0 and reported several of these.

- **A signed `checkgroups` that was changed on its way waits for you.** The headers that say how its text is encoded are often not signed. Without them, or with others, gonn could read another list, and remove groups or their moderation. Now such a message goes to the [review list](docs/handbook/07-groups.md#the-review-list), with the reason and the list of its author. All 2,976 signed messages from the archive of the ISC that we tried still take effect by themselves.
- **A very long size cannot end gonn.** An admin with full access could stop it with a size of a million digits.
- **Open web connections cannot stop gonn any more.** They could use up the files that gonn may open, and then the next `gonn` command ended the daemon. Now gonn goes on in any case, and [web connections are limited](docs/handbook/15-security.md#web-connections): in all to at most a quarter of these files, and to 100 from one address.
- **Guessing passwords is harder for somebody with an account.** A login now clears only the [failures of its own name](docs/handbook/15-security.md#failed-logins-and-the-lockout). Of the failures of one name, 5 count towards the lockout of an address (of an admin, all count), so one device with an old password no longer locks out the others behind it. A reader, a peer and an admin with the same name are counted apart.
- **Many logins at once no longer hold up others.** Those who wait for a password check are served in turn by network, on the web and over NNTP.
- **Nobody can take all NNTP sessions.** A peer has at most a quarter of `GONN_MAX_SESSIONS`, all readers together three quarters, and one reader account 16 ([`reader.max-sessions-per-account`](docs/reference/site-yaml.md)). A network that connects and never logs in no longer keeps others out ([chapter 15](docs/handbook/15-security.md)).
- **Long header requests of readers slow the feeds much less.** `HDR`, `XHDR`, `OVER` and `XOVER` over more than 1,000 articles, and a long `NEWNEWS`, take turns. If the first turn does not come within 10 seconds, the command gets `403`.
- **What follows an article with an unclear end is not run as commands.** If a bare line feed comes just before the final dot, gonn rejects the article and closes the connection.
- **An article that is too large blocks its Message-ID only if its header has that ID.**
- **The log stays short.** Values from articles are cut to 200 bytes. Logins refused by a lockout have one line a minute with their number, `login lockout refused attempts`, and no longer a line each.
- **Large articles no longer hold up your peers.** An article with very many groups, or a `checkgroups` for very many hierarchies, could take seconds to file. A `checkgroups` for more than 1,000 hierarchies is not read now, and the log says so. The same holds for posts to moderators and for answers in the newsreader.
- **A peer that asks for very many groups one by one no longer slows the feeds.** However many patterns its request has, an article costs about the same.
- **One peer can take much less memory.** A session holds about 1 MiB of articles that are not filed yet, or two articles if they are larger. Before, it was 64 articles, and with a high `articles.max-bytes` the sessions of one peer could take gigabytes. Articles that come with `IHAVE` now count towards [`GONN_INGEST_WORKERS`](docs/reference/environment.md) too.
- **A post with very many quotation marks no longer takes much memory.**
- **The review list opens quickly, whatever strangers send.** It shows the first 20 hierarchies of a `checkgroups` and how many more there are; `gonn group control show` has all. When the list is full, there is [always room](docs/handbook/07-groups.md#the-review-list) for messages with a good signature and for those about single groups that you carry.
- **A full review list no longer slows gonn down.** With thousands of long `checkgroups` waiting, each further one took tens of milliseconds, and articles could wait meanwhile. Now a message costs about the same however many wait.
- **The script of a `checkgroups` shows no hidden characters.** Descriptions with characters that cannot be seen are left out.
- **The newsreader in the browser goes through long articles much faster.** Very long runs of brackets, blanks or empty lines, or a very long `From`, could stop the page for seconds or minutes. In a quotation, a text of more than 4,000 characters without a blank is cut, and ends with `[…]`: Safari stood still with it. The article itself is shown whole.
- **A new name or password for a peer's feed ends its [open sessions](docs/handbook/08-peers.md#rotating-credentials).** They finish the transfers in progress and close. Before, they went on with the old login.
- **Commands send nothing to the gonn of another user.** Without `--site` and `GONN_SITE`, a command looks in the current directory, which can be somebody else's.
- **The hooks for the certificate no longer write as root** in a directory that can belong to gonn.
- **The journal leaves out the value of a setting that gonn does not know,** since it can be a password, and an address with a password in it.
- **gonn warns at the start if others can write to the site directory.**
- **The example for the container forbids rights of root,** with two more lines in its unit. gonn ran as an ordinary user there before, and these lines see that nothing in the container gets more. You can [add them](docs/handbook/16-upgrading.md#the-hooks-for-the-certificate-and-the-containers-unit-2026-12-30) to your unit.
- The example for Apache sends `Strict-Transport-Security`.

### ⚠️ Action required

- **Back up `metadata.sqlite` before the upgrade.** It gets schema version 21 at the first start, and an older gonn refuses it ([Going back](docs/handbook/16-upgrading.md#going-back)).
- **If a reverse proxy on another host serves the web port, name it in [`web.trusted-proxies`](docs/handbook/05-configuration.md#behind-a-reverse-proxy).** Otherwise all its users together have 100 connections. If many readers share one address, as behind the NAT of a school, raise `web.max-connections-per-address`.
- **If a hook of certbot or Apache copies your certificate to gonn, replace it,** and give `/etc/gonn/tls` to `gonn` once ([chapter 4](docs/handbook/04-tls.md#who-owns-the-directory), for containers [chapter 18](docs/handbook/18-containers.md#the-certificate)).
- **If you use fail2ban, keep `maxretry` below `login.lockout-after`,** which is 20 by default. The logins that a lockout refuses no longer have a line that the filter reads.
- **If a reader account or a peer needs more connections than its share,** raise `reader.max-sessions-per-account` or `GONN_MAX_SESSIONS`. A peer that has only a few sessions on a small site is the likely case: with 16 in all, it gets 4.

### Features

- **The newsreader in the browser has signatures.** Readers enter one under **Settings**, with up to 4 lines of 80 characters. It then stands below each text they begin, where they can change it or take it out ([handbook](docs/reader/browser/08-writing.md#your-signature)).
- **The lines of a signature stay whole.** gonn folded those with more than 72 characters, so some newsreaders showed one line as two. This holds for all programs that post through `/readers/api/v1/`.
- **You can keep others from cancelling articles without a lock:** set [`articles.strict-cancels`](docs/handbook/15-security.md#strict-cancels) to `true`. It is off by default, as before.

### Good to know

- gonn waits up to a minute for a peer to answer its login, and no longer 10 seconds. A peer that runs gonn can take that long after failed logins.
- The check `body` of the spam filter compares whole texts, with the signature. Very short posts such as "Thanks!" were too short to count. With the same signature below them they can be, and then count as the same text.

### Infrastructure and cleanup

- The release publishes only the two images that it has built and tried, and the workflows name their actions by commit.
- `make control-keys` adds what is new in a published key, and takes nothing away.

Epics: [security](developer/done/2026-12-30-security-review/), [security advisories](developer/done/2026-12-30-advisories-review/), whose second half is in v0.12.0.

## v0.10.0 (2026-12-30)

Epic: [control messages without GnuPG](developer/done/2026-12-30-drop-gnupg/) ([demo](developer/done/2026-12-30-drop-gnupg/demo.md)).

gonn checks the signatures of control messages itself, and can fetch the keys of the hierarchies again.

### Security

- **No outside program sees what strangers send.** gonn read signatures with GnuPG 1.4, which is old and written in C. Now it does that itself, for the kinds of signature that Usenet uses. The rules are the same: a revoked key does not count, and an expired one does, with a warning. Compared with GnuPG on 12,000 real messages, gonn accepted nothing that GnuPG refused.
- **An article with a very long header can no longer stall gonn.** In v0.9.1, a control message of one megabyte could take seconds.
- **RSA and DSA keys below 1024 bits are refused.** Messages signed with one, as in `hun.*`, wait for you.
- **The log has every login of an admin,** also those that succeed, as [`login succeeded`](docs/reference/log-messages.md#logins-and-connections) with the name, the access and the address. So you can see when somebody got in, and from where, without the log of a proxy.

### ⚠️ Action required

Before you upgrade:

1. **Remove `GONN_CONTROLS_GPG`** from the environment of the service or container: gonn does not start with it. If it was `off`, set `GONN_CONTROLS_CHECK_SIGNATURES=false`.
2. **If gonn had no GnuPG until now, look at `gonn group control key list`.** Signed messages take effect from now on, and the first `checkgroups` of a hierarchy whose key is on adds and removes groups. [Narrow or switch off](docs/handbook/07-groups.md#carry-only-a-part-of-a-hierarchy) what you do not want.

If it concerns you:

3. `site.yaml` goes to version 3 at the first start: `controls.gpg` becomes `controls.check-signatures`. The original stays as `site.yaml.v2`, which [going back](docs/handbook/16-upgrading.md#going-back) needs.
4. **Scripts and dashboards:** the metric `gonn_control_messages_queue_full_total` is gone, and so are its line in `gonn stats` and the fields `gnupg_version` and `queue_full` in the JSON output.
5. You can uninstall GnuPG 1.4, if nothing else needs it.

### Features

- **[`gonn group control key refresh`](docs/handbook/07-groups.md#refresh-the-keys)**, and a button on the page **Control keys**, fetch the published keys again. A revocation is added at once. A new key is shown beside the old one, and you decide.
- **Four more keys come with gonn,** switched off: those of `at.*`, `fr.*`, `nl.*` and `us.*`. A new site has them, and `gonn group control key defaults` adds them to yours. For `at.*`, only the collection of the ISC vouches for the key, so compare it before you switch it on.
- **The check of signatures can be switched in the browser,** on the page **Settings**.

### Infrastructure and cleanup

- The container image has no GnuPG.
- `make control-keys` downloads the keys for a release.

## v0.9.1 (2026-12-30)

Epics: [web admin interface](developer/done/2026-12-30-web-admin/) ([demo](developer/done/2026-12-30-web-admin/demo.md)), [its daily work](developer/done/2026-12-30-web-admin-daily/) ([demo](developer/done/2026-12-30-web-admin-daily/demo.md)), [the spam filter in the browser](developer/done/2026-12-30-web-admin-spam/) ([demo](developer/done/2026-12-30-web-admin-spam/demo.md)), [its upkeep of the site](developer/done/2026-12-30-web-admin-upkeep/) ([demo](developer/done/2026-12-30-web-admin-upkeep/demo.md)).

gonn can be run in the browser. There is no release v0.9.0: its checks failed on GitHub, so nothing was published under that number.

### Security

- **The admin interface is a new way to your site, and is off until you switch `web.admin` on.** Its accounts are apart from those of readers and peers. Whoever has the password of one with full access can change the site, so limit `/admin/` to your own addresses if you can. The [example for Apache](docs/examples/proxy/apache.conf) has the lines for that, and [chapter 20](docs/handbook/20-admin-interface.md) says what else to do.
- **Admins with full access can read every stored article in the browser,** and see which readers had a post that the spam filter hit. Articles are shown as text only: nothing in them runs, loads or leads anywhere, and hidden characters are marked.
- **A burst of guesses on the web ends at the lockout.** Those that were already waiting for their turn were still checked before. This holds for readers and peers too.
- **A stranger who guesses at the name of a reader no longer keeps that reader out of the web newsreader.** After many failed logins gonn makes one wait for up to 30 seconds, and the browser gave up just then.
- **The browser cannot change everything.** Settings that name files or programs, the mail server and its login, `web.trusted-proxies` and the admin accounts themselves need a command. [Chapter 15](docs/handbook/15-security.md#what-an-admin-session-cannot-do) has the list.
- **Names cannot act on your terminal.** The address and TLS name of a peer take only visible ASCII characters, and the patterns of storage rules no control characters.

### ⚠️ Action required

Before you upgrade:

1. **Take a backup.** `metadata.sqlite` goes to schema 20, which an older gonn refuses. An older gonn also refuses a `site.yaml` that has `web.admin`, and gonn writes that with the next setting you change.
2. **Have 50 MB free** in the storage directory if `web.enabled` is on. gonn keeps a [history of its metrics](docs/reference/metrics.md#the-history-of-metrics) there.

After the upgrade, if you use the admin interface:

3. Take the new [filter for fail2ban](docs/handbook/15-security.md#fail2ban), which knows the lines with `service=admin`.
4. Add `admins.yaml` to your backup if that names files one by one.

If it concerns you:

5. **Commands refuse to save over a file that you edited and did not load,** such as `groups.yaml` or `nnrp/readers.yaml`. Before, they overwrote your edit. Run `gonn reload` first, or undo the edit.
6. `gonn peer outbound set --paused=false` now fails and names `gonn peer resume`. Before, it did nothing and reported success.
7. **`gonn storage sync` refuses new buffers that would leave less than `disk.min-free`.** Before, gonn made them and then took no more articles.
8. **`gonn spam status` can print more lines:** hits that dropped an article, floods that run now, rules past their last day, and a warning if gonn drops articles and keeps no copies. Scripts that read it may have to change, or use `--output json`.

### Features

- **[A web interface for the people who run the site](docs/handbook/20-admin-interface.md),** at `/admin/` on the port of the other web interfaces. The overview says what needs your attention, by the rules of the example alerts, so also without Prometheus. Charts show the feed, peers, storage, readers and searches over an hour, a day, a week or 90 days.
- **The daily work in the browser:** [control messages, `checkgroups`](docs/handbook/07-groups.md), groups, unknown groups and the junk list; [peers](docs/handbook/08-peers.md) with their subscriptions, limits, logins and feeds; and [reader accounts](docs/handbook/10-readers.md). A page shows what a change does before you make it, and refuses to overwrite what somebody else has changed meanwhile. [Chapter 20](docs/handbook/20-admin-interface.md) has a weekly round.
- **[The spam filter in the browser](docs/handbook/20-admin-interface.md#spam-filter-what-does-it-find).** The admin interface shows floods that run now and charts of the hits by check, peer and rule. You can go through the hits, read the articles behind them, and look up what became of an article when a peer asks for its Message-ID. Before you change a limit, the page says how many of the known hits would be left. Before a check goes to `drop`, it shows the latest hits. [Chapter 19](docs/handbook/19-spam-filter.md) has the way in the browser beside each command.
- **[Spam rules](docs/handbook/19-spam-filter.md#rules-of-your-own) can be written and tried in the browser.** The form shows an error in a pattern while you type, tries the rule on the stored articles or on a single one, and can be filled in from an article. It asks before a rule that was not tried drops articles or lets them through.
- **Jobs:** what takes long goes on in the background if you close the page, and can be stopped.
- **gonn tells you if the filter drops articles and keeps no copies,** as after an edit by hand: in `gonn spam status` and on the overview of the admin interface, which can make the missing buffer.
- A new [example alert](docs/handbook/11-monitoring.md#alerts), `GonnSpamFilterFailing`, for a spam filter that fails.
- **The upkeep in the browser:** [settings](docs/handbook/05-configuration.md), with whom a change cuts off; [storage](docs/handbook/06-storage.md), from the plan to the empty buffer, with an estimate of how long each metabuf keeps its articles; the [keys for control messages](docs/handbook/07-groups.md#the-keys), moderators, mail and the message of the day; and expiry and checks that you can watch and stop.
- **`gonn admin`** makes and manages the accounts. An account can do everything, or with `--read-only` only see the statistics.
- **[A journal](docs/reference/cli.md#gonn-admin) has every change of the site,** with who made it, when, and whether it worked. That holds for the commands too. `gonn admin log` prints it, and the log has each as `site changed`.
- **Peers see how their feed does** when they log in at `/peers/`, beside some sums of the whole site. That needs no setting. To keep it from them, switch `web.peers` off.
- The welcome page has the web interfaces at the top and the documentation below.
- `gonn group show` and `gonn group control show` print all about one group or one control message. `gonn group remove` says what it will do before it asks.
- `--paused` for `gonn peer outbound set` and `gonn peer legacy outbound set` sets up a feed that does not start yet.
- More [JSON output](docs/reference/cli.md): the limits of the site in the list of readers, and the settings of peers.
- The log has every group that a script or a `checkgroups` in the browser removed, as [`groups removed`](docs/reference/log-messages.md).
- `gonn stats` and the metrics have the free space of the storage directory, as `gonn_storage_free_bytes`. The metrics also have the [size of each metabuf and what was written to it](docs/reference/metrics.md).
- **`gonn storage discard`** drops staged storage changes.
- **A listener can move to another address and keep its port** with a reload, such as from `127.0.0.1:8443` to `0.0.0.0:8443`. On Linux this failed before.
- JSON output for `config show`, `moderators show`, `motd show` and `storage rule list`.
- The web newsreader works with the Tab key again in Firefox after the message of the day.
- A disk that fails at the last step of saving `storage.yaml` no longer keeps gonn from starting.

## v0.8.0 (2026-12-30)

Epic: [spam filter](developer/done/2026-12-29-spam-filter/) ([demo](developer/done/2026-12-29-spam-filter/demo.md)).

gonn has a spam filter of its own. It begins by telling you what it would drop, and drops nothing until you say so. Two keys of the web newsreader have changed.

### Security

- **The spam filter finds floods, binaries in text groups and mass crossposts.** It is on after the upgrade, and only reports. See [chapter 19 of the handbook](docs/handbook/19-spam-filter.md).
- **It keeps what it finds for up to 30 days,** with the names of your readers' accounts where a post of theirs was a hit. If you tell your readers what you store, add that. See [chapter 15](docs/handbook/15-security.md#the-spam-filter).

### ⚠️ Action required

1. **Take a backup before you upgrade.** `metadata.sqlite` goes to schema 18, which an older gonn refuses. `site.yaml` stays at version 2.
2. **Allow for about 80 MB more memory** at the peak of a fast feed, and 30 MB at rest.
3. **Look at `gonn spam status` and `gonn spam list` after a week or two,** and decide for each check whether to switch it to `drop`. Do that with `gonn spam mode <check> drop`: on a site that you have already, the first such command makes a buffer of 64 MiB for copies of what is dropped, and asks first. See [Read the reports](docs/handbook/19-spam-filter.md#read-the-reports).
4. **Add `spam-rules.yaml` to your backup** once you have rules of your own, if you name the files one by one.
5. Scripts that read `gonn peer status` or `gonn stats` find new lines in them, and `gonn_articles_total` has the new decision `spam`. See [the upgrade note](docs/handbook/16-upgrading.md#the-spam-filter-2026-12-30).

### Features

- **Five checks,** each `off`, `report` or `drop`: the same text again and again (`body`), the same sender and subject (`sender`), many articles of one author (`host`), too many groups (`crosspost`), and binaries in groups for text (`binary`). The [limits](docs/reference/site-yaml.md#spam) can be changed while gonn runs.
- **Rules of your own** for the sender, the subject, the text, the addresses in it, the posting host and the path. A rule reports, drops, or lets through what the checks would drop, for all groups or some, and can have a last day. **`gonn spam rule try`** shows which stored articles a rule would have hit, before you use it. See [Rules of your own](docs/handbook/19-spam-filter.md#rules-of-your-own).
- **A dropped article vanishes silently.** The peer gets the reply of an accepted article. gonn remembers the Message-ID, and keeps a copy for a while in the group `spam`, which only accounts that name it can read.
- **`gonn spam list` and `gonn spam show`** say what was found, why, and what became of an article. `gonn spam test` says what the filter would do with one now.
- **Posts of your readers go through the text and binary checks and your rules too.** They are told: `441` with a reason, and the text is not lost. A cancel is not checked.
- **Moderated groups are exempt,** since a moderator has read the articles. A crosspost to a moderated and an ordinary group is checked. `spam.exempt-moderated` ends the exemption.
- **`gonn peer spam <peer> report`** never drops the articles of a peer that you trust.
- **The log tells when a flood begins and ends,** with one line each. The [metrics](docs/reference/metrics.md) and `gonn stats` count what each check and rule found.
- **Two keys of the web newsreader changed.** `Shift+S` now finds groups to subscribe to, beside `Shift+U`, which unsubscribes. It works on every screen, takes the place of `Shift+A`, and Esc leads back to where you were. The search over all groups moved from `Shift+S` to `Shift+F` and `/`. While reading, only `/` searches, since `Shift+F` still answers. In the menu of a group, only `Shift+F` does, since `/` still finds a thread there. See [Keys](docs/reader/browser/11-keys.md).

### Infrastructure and cleanup

- New sites have a third buffer, `spam`, with 64 MiB.
- The load test can send real texts and add rules (`make load TEXT=1 RULES=100`), and measure a try beside the feed (`TRIES=1`).

## v0.7.0 (2026-12-29)

Epics: [header search](developer/done/2026-12-29-header-search/) ([demo](developer/done/2026-12-29-header-search/demo.md)), [signed control messages](developer/done/2026-12-29-signed-control-messages/) ([demo](developer/done/2026-12-29-signed-control-messages/demo.md)), [unknown groups](developer/done/2026-12-29-unknown-groups/) ([demo](developer/done/2026-12-29-unknown-groups/demo.md)), [legacy feeds](developer/done/2026-12-29-legacy-feeds/) ([demo](developer/done/2026-12-29-legacy-feeds/demo.md)), [loose ends](developer/done/2026-12-29-loose-ends/) ([demo](developer/done/2026-12-29-loose-ends/demo.md)).

Readers can search. Signed control messages keep your groups up to date. gonn tells you which groups you are missing, and feeds with INN servers that have neither TLS nor logins.

### Security

- **The signatures of `newgroup`, `rmgroup` and `checkgroups` are checked.** gonn logs forged messages and does not list them.
- **Whoever holds a key that is on can add and remove the groups of its pattern on your site.** gonn comes with the keys of the Big 8 and of `de.*`. The one of `de.*` is weak by today's standards (RSA 1024 with MD5), and there is no other. See [The keys](docs/handbook/07-groups.md#the-keys).
- The check needs GnuPG 1.4, which its authors no longer maintain. The container image has 1.4.23 with a correction for CVE-2025-68973. gonn passes it only a single signature of the right form. With `controls.gpg` set to `off`, gonn never runs it.
- **A peer can feed you, or be fed, without TLS and without a login, if you mark it as legacy.** No peer is one unless you say so. Anybody on the way can read and change the articles of such a feed, and whoever has the peer's address can feed you. Read [what it costs](docs/handbook/08-peers.md#what-a-legacy-peer-costs) first. For INN, stunnel is still the better way. Nothing else goes by address: readers, the web and every password need TLS as before.

### ⚠️ Action required

Before you upgrade:

1. **Take a backup.** `metadata.sqlite` goes to schema 17, which an older gonn refuses.
2. **Check the free space.** At the first start, gonn makes a [header file](docs/handbook/12-maintenance.md#the-header-file-for-searches) for searches from all stored articles, in `storage/headers/`. It takes about 130 MB for each million articles, and twice that while gonn makes it again. gonn begins only if there is room for all of it above `GONN_MIN_FREE`, and takes articles meanwhile. If you do not want the file, set `GONN_SEARCH_ENABLED=false` first.
3. **Replace old command paths in scripts, cron jobs and units.** `gonn operator …` and `gonn user …`, deprecated since v0.1.0, are gone and end with exit code 2. Use `gonn group` for `operator group`, `gonn group control` for `operator controlmsg`, `gonn storage expire` for `operator expire`, `gonn config` for `operator config`, and `gonn reader` for `user`. `gonn peer user` stays. If you kept a `checkgroups` script that uses the old paths, print it again with `gonn group control checkgroups`.

After the upgrade, on a site that you have already:

4. **To check signatures,** install GnuPG 1.4 (the image has it) and run `gonn group control key defaults`. If you carry only a part of the Big 8 or of `de.*`, or have groups of your own there, narrow the patterns first: the first genuine `checkgroups` adds and removes groups. See [Carry only a part of a hierarchy](docs/handbook/07-groups.md#carry-only-a-part-of-a-hierarchy). New sites have the keys on.
5. **To keep articles for groups that you do not carry,** run `gonn group junk enable`. It makes a buffer of 256 MiB, and needs no restart. Without it, gonn goes on rejecting them. New sites have `junk` on. See [what changes on an existing site](docs/handbook/16-upgrading.md#unknown-groups-2026-12-29).
6. **Look at the [review list](docs/handbook/07-groups.md#the-review-list) and the proposals about once a week.** An unsigned `newgroup` for a group that you do not carry now waits there, also with `junk` off. Before, gonn rejected it.

If it concerns you:

7. Programs that fetch cancels with `NEWNEWS` must ask for `control.*` too.
8. A storage rule with `trash` that sends `control.cancel` there also ends the relay of cancels.
9. Scripts that read `gonn group control list` find the state of the signature in the new third field, and the description in the fourth.
10. If you use the alert rules, take the new [`alerts.yml`](docs/examples/prometheus/alerts.yml), which has `GonnControlChecksOff` and `GonnSearchBehind`. Leave the first out if you do not check signatures.
11. If your reverse proxy logs requests to `/readers/`, its log now has the words that readers search for. The [example for Apache](docs/examples/proxy/apache.conf) leaves them out.
12. If you carry `de.*`, add `de.*:%s@moderators.dana.de` to the moderators list above the line for `*`, as in [Set up moderated groups](docs/handbook/10-readers.md#set-up-moderated-groups). `gonn init` writes it for new sites.

### Features

Search:

- **Readers can search all their groups by subject and author** in the web newsreader, with `Shift+S` or **Search**. Words are found inside other words, whatever their case and accents, and can be limited to groups and days. A hit opens the article, and from there the whole thread. The text of articles is not searched. See [Finding](docs/reader/browser/06-finding.md).
- **Newsreaders can search on the server** with `XPAT`, one group at a time. See [Searching](docs/handbook/10-readers.md#searching).
- **`gonn search status`, `enable`, `disable` and `rebuild`** look after the header file. gonn repairs it by itself, and it needs no backup. Without it, the web newsreader searches one group at a time. See [`gonn search`](docs/reference/cli.md#gonn-search).
- An account can run one search at a time. The site runs four from the web and four with `XPAT`. New metrics are `gonn_search_…` and `gonn_searches_total`. See [Searches](docs/reference/metrics.md#searches).
- The [reader API](docs/reference/reader-api.md) stays at `v1`. It gains `GET /search`, `GET /groups/{group}/articles/{number}/thread` and the error `group_needed`.

Groups and control messages:

- **Genuine control messages take effect at once,** also for groups that you do not carry yet. An old one that comes again does nothing. All others wait on the [review list](docs/handbook/07-groups.md#the-review-list), which shows what is known of the signature. **`gonn group control key`** lists, imports, limits, switches and removes keys.
- **Cancels and group control messages have groups of their own:** `control.cancel`, `control.newgroup`, `control.rmgroup` and `control.checkgroups`. They no longer appear in the groups they name, and you can [store them apart](docs/handbook/06-storage.md#control-messages). Peers get what they got before. Accounts that may read `*` see the four groups.
- **gonn tells you which groups you are missing.** It counts the articles for groups that you do not carry, and proposes to create a group or to decide against it, with the reason. `gonn group unknown list` shows the proposals, and `gonn group unknown review` goes through them. gonn creates nothing by itself. See [Unknown groups](docs/handbook/07-groups.md#unknown-groups).
- **Articles for unknown groups go to the group `junk`,** with a buffer of its own. Readers do not see it, and nothing in it is passed on. An article is never moved from there into a group that you create later.
- **The junk list** has the groups that you decided against. gonn rejects articles for them alone and proposes them no more. `gonn group junk list --as-subscription` prints it for your peers, so that they do not send these articles.

Peers:

- **`gonn peer legacy`** sets up a feed with an INN that has nothing but `incoming.conf`, `newsfeeds` and `innfeed.conf`, in one direction or both. The other side is known by host names, addresses or small networks. See [Legacy peers](docs/handbook/08-peers.md#legacy-peers), the [handout for the INN administrator](docs/handouts/peers/inn-legacy-peer.md) and the [example files](docs/examples/inn/). `gonn peer list`, `gonn peer status`, `gonn stats` and the metric `gonn_legacy_peer` show which feeds are legacy, and gonn warns of each at the start.
- **A pause ends with its agreement.** A peer that you pause, remove and set up again gets and sends articles at once, without `gonn peer resume`. Purge its queue before you remove the agreement, or what still waits goes out then. Changing an agreement keeps the pause, and pausing a direction that has no agreement is an error. See [Removing a peer](docs/handbook/08-peers.md#removing-a-peer).

Articles and monitoring:

- **gonn no longer rejects articles for the character set of a name.** Until now it refused every article and post with a name in `From` that was encoded in another character set than UTF-8, ISO-8859-1 and US-ASCII, such as ISO-8859-15 or Windows-1252. The same held for `Approved` in moderated groups. Peers' articles with such names in raw bytes are now taken too. What was rejected is remembered and does not come again. See [Malformed headers](docs/reference/nntp-responses.md#malformed-headers).
- **The welcome page of the web listener shows the version of gonn.** The page needs no login, so everybody who reaches it can read the version. To hide it, set `web.show-version` to `false`, or use `GONN_WEB_SHOW_VERSION` or `--web.show-version`. See [the web service](docs/reference/site-yaml.md#web-service).
- **Every log message is explained,** with what to do about it, on [a page of its own](docs/reference/log-messages.md).
- `gonn stats` and the [metrics](docs/reference/metrics.md) also have the checks of signatures, the articles in `junk` and the number of proposals. Articles that are too large or badly framed count as `rejected`. Offers that gonn puts off are counted by reason, as `gonn_offers_deferred_total`; the reason `store error` should stay at zero.
- At a question of gonn, `y` counts only with Return after it.

### Infrastructure and cleanup

- The docs explain each thing in one place. The command reference is split: the JSON output is on [its own page](docs/reference/json-output.md), and so are the rules for [`checkgroups`](docs/reference/checkgroups.md).
- Tests compare the pages with the log messages, the metrics and the NNTP replies with the code.
- Chapter 16 no longer explains upgrades from releases before v0.6.0, except the change to one NNTP listener pair.

## v0.6.0 (2026-12-20)

Epics: [one NNTP listener pair](developer/done/2026-12-20-one-nntp-listener/) ([demo](developer/done/2026-12-20-one-nntp-listener/demo.md)), [moderator mail headers](developer/done/2026-12-19-moderator-mail-headers/) ([demo](developer/done/2026-12-19-moderator-mail-headers/demo.md)).

### ⚠️ Action required

1. **Check your NNTP addresses before you upgrade.** Peers and readers now share one listener for implicit TLS and one for STARTTLS. On the first start, gonn migrates `site.yaml` to version 2 and keeps the old file as `site.yaml.v1`. Where transit and reader used different addresses, the reader's address wins. If your peers used the transit ports, or a different host such as a LAN address while readers were on `127.0.0.1`, set `nntp.implicit-tls` and `nntp.starttls` to an address both can reach, and tell your peers their new port. See [the upgrade note](docs/handbook/16-upgrading.md#one-nntp-listener-pair-2026-12-20).
2. **Change the unit or the container's environment.** `gonn serve` refuses to start while `GONN_TRANSIT_ENABLED`, `GONN_TRANSIT_IMPLICIT_TLS`, `GONN_TRANSIT_STARTTLS`, `GONN_READER_IMPLICIT_TLS` or `GONN_READER_STARTTLS` is set. Use `GONN_NNTP_ENABLED`, `GONN_NNTP_IMPLICIT_TLS` and `GONN_NNTP_STARTTLS`. The [Quadlet example](docs/examples/quadlet/gonn.container) publishes two NNTP ports now. If you set `GONN_MAX_SESSIONS`, double it: it now counts peers and readers together.
3. **Tell your readers that their newsreader must send `MODE READER`.** Thunderbird, slrn, tin and Pan do so on their own. A newsreader that doesn't gets `481` for a correct password. See [Newsreaders must send `MODE READER`](docs/handbook/10-readers.md#newsreaders-must-send-mode-reader).
4. Moderators who get plain mail must make `X-Original-From` the `From` again before they publish a post, or approved posts name your site as their author. Send them the updated [handout](docs/handouts/moderators/approving.md). Wrapped mail, the default, needs nothing.

### Features

- **One pair of NNTP ports for peers and readers,** `nntp.implicit-tls` and `nntp.starttls`, by default `127.0.0.1:1563` and `127.0.0.1:1119`. Every session starts in transit mode, and `MODE READER` switches it to reader mode, as on INN. `reader.enabled` now decides whether `MODE READER` switches. See [chapter 5](docs/handbook/05-configuration.md) and [chapter 10](docs/handbook/10-readers.md).
- **`site.yaml` has a version.** A file without one is version 1, and gonn migrates it on start, keeping your comments. A version gonn doesn't know is refused. See [`version`](docs/reference/site-yaml.md#version).
- Peers and readers share one pool of sessions, `concurrency.max-sessions`, now 256 by default, and one limit of sessions per address that haven't logged in. NNTP logins share four password checks at a time.
- `gonn stats` shows the two NNTP addresses, and its JSON has `nntp_implicit_tls` and `nntp_starttls` instead of the four old fields.
- Mail to a moderator has `Reply-To` with the poster's address, so the moderator's Reply answers the poster, in both forms.
- Plain mail to a moderator comes from `mail.from` as `"<poster> via <your path identity>"`, the way a mailing list sends it, so it passes DMARC whatever the poster's domain asks. See [Wrapped or plain mail](docs/handbook/07-groups.md#wrapped-or-plain-mail).
- The moderators' posting script in the [handout](docs/handouts/moderators/approving.md) sends `MODE READER`.

## v0.5.1 (2026-12-19)

### Features

- `gonn init` writes the lines of INN's sample moderators list, so a new site knows where to send posts for the usual moderated groups. See [Set up moderated groups](docs/handbook/10-readers.md#set-up-moderated-groups).
- [Adding peers](docs/handbook/08-peers.md) is now a set of step-by-step recipes, for a gonn peer and for an INN peer.
- A new [handout for INN peers](docs/handouts/peers/inn-peer.md) gives the administrator of an INN site what they need to set up a feed with you.

## v0.5.0 (2026-12-18)

Epics: [peer handbook](developer/done/2026-12-17-peer-handbook/) ([demo](developer/done/2026-12-17-peer-handbook/demo.md)), [reader handbook](developer/done/2026-12-17-reader-handbook/) ([demo](developer/done/2026-12-17-reader-handbook/demo.md)).

### Features

- A [handbook for peers](docs/peer/README.md) at `/handbooks/peer/`: how to choose groups in the app, what to do when something does not work, and how to use `/peers/api/v1/` from a program, with an example client to start from.
- The peers' app says what is wrong when a request fails, and links to the handbook.
- A [handbook for readers](docs/reader/README.md) at `/handbooks/reader/`: what news is, how to read with a program or in the browser, and what a post shows to others.
- The handouts for peers and readers are short. They keep only what differs from site to site, and link to the handbooks for the rest.

## v0.4.0 (2026-12-17)

Epic: [web newsreader](developer/done/2026-12-16-web-newsreader/) ([demo](developer/done/2026-12-16-web-newsreader/demo.md)).

### Features

- A newsreader in the browser, at `/readers/`. A reader chooses from a page of subjects with single keys, then reads only what they chose. It works with keyboard, mouse and touch, keeps what was read on every device, and has rules, keeping for later, search, catching up after a holiday, and writing. See [The web interface](docs/handbook/10-readers.md#the-web-interface-for-readers).

## v0.3.0 (2026-12-17)

Epic: [append queue](developer/done/2026-12-17-append-queue/) ([demo](developer/done/2026-12-17-append-queue/demo.md)).

### Features

- The queue of each peer is a set of append-only files in `storage/queues/<peer>/` instead of an SQLite database. Fresh news is offered first, queues survive crashes, and space comes back by the segment once it is delivered. See [the queue](docs/reference/peer-files.md#the-queue).
- A damaged article or file no longer holds up a queue. gonn reports crashes and disk faults of a queue in its status and metrics.

## v0.2.0 (2026-12-17)

Epic: [data out of `/etc`](developer/done/2026-12-17-data-out-of-etc/) ([demo](developer/done/2026-12-17-data-out-of-etc/demo.md)).

### Features

- All data lives in the storage directory: the peers' queues in `storage/queues/`, and the web readers' databases in `storage/users/`. The site directory holds only settings, so `/etc` needs no room for data, and one snapshot of the storage directory covers all of it. See [the site directory](docs/reference/site-directory.md).
- `gonn init --storage <path>` creates the storage directory where it belongs, so it no longer has to be moved by hand.
- The container, the handbook and the [backup chapter](docs/handbook/13-backup-and-recovery.md) follow the new layout.

## v0.1.0 (2026-12-17)

The first release. gonn is a Usenet news server in the INN tradition, in one executable. It exchanges articles with peers over NNTP with TLS, stores them in cyclic buffers, serves them to newsreaders, and accepts their posts. Peers manage their own feeds over HTTPS, and every site serves its handbooks as web pages. It runs on Linux and macOS, and as a container image in rootless Podman. Start with the [quick start](README.md#quick-start) and the [operators' handbook](docs/handbook/README.md).

Epics: [gonn](developer/done/2026-11-29-gonn/), [posting identity and withdrawal](developer/done/2026-11-30-posting-identity-and-withdrawal/), [cycbuff metabufs](developer/done/2026-12-10-cycbuff-metabufs/), [package split](developer/done/2026-12-11-package-split/), [durability](developer/done/2026-12-13-durability/), [latency percentiles](developer/done/2026-12-13-latency-percentiles/), [operator interface](developer/done/2026-12-13-operator-interface/), [protocol conformance](developer/done/2026-12-13-protocol-conformance/), [security review](developer/done/2026-12-13-security-review/), [test review](developer/done/2026-12-13-test-review/), [moderated groups](developer/done/2026-12-15-moderated-groups/), [closeout](developer/done/2026-12-16-closeout/), [article store](developer/done/2026-12-16-article-store/), [reader interface](developer/done/2026-12-16-reader-interface/), [web versions and handbooks](developer/done/2026-12-17-web-versions-and-handbooks/), [container image](developer/done/2026-12-17-container-image/).

### Security

- Logins reveal nothing and resist guessing: a login takes as long whether or not the name exists, a few connections cannot lock others out, and repeated failures are slowed, blocked and logged in lines fail2ban can act on. See [Logins](docs/handbook/15-security.md#logins).
- Control messages from feeds stay cheap and bounded, and are kept out of `groups.yaml`. `checkgroups` produces a script that the operator edits and runs.
- Secret files have strict modes, and the TLS settings, header handling and dependencies are checked by tests and scans. See [Security](docs/handbook/15-security.md).

### Features

- **Relay:** articles flow to and from peers with streaming or `IHAVE`, over TLS, with several connections per peer. Peers choose their groups in a web app or over `/peers/api/v1/`.
- **Reading and posting:** newsreaders such as tin, slrn and Thunderbird read and post over NNRP. Posters can cancel or supersede their own articles, and posts carry the posting host, as INN does.
- **Conformance with INN and the RFCs:** every command that the capabilities promise works, including `NEWNEWS`, `HDR`, `LIST NEWSGROUPS`, `LIST COUNTS` and a message of the day. Every difference from INN was tested against a real INN, and is fixed or [documented](docs/reference/nntp-responses.md).
- **Moderated groups:** unapproved articles from peers are refused, moderators post approved articles, and readers' posts go to the moderator by mail. Each account has a post limit. See [Set up moderated groups](docs/handbook/10-readers.md#set-up-moderated-groups).
- **Storage:** article bodies are stored once, in cyclic buffers grouped into metabufs that grow and shrink without touching rules or restarting. Article metadata lives in a Pebble store, so filing speed does not depend on how much history the site keeps. See [Setting up storage](docs/handbook/06-storage.md).
- **Durability:** the stores are written out together about once a second, and a reader's post is on disk before gonn confirms it. A crash of the process loses nothing acknowledged. After a power loss, gonn brings its stores back into agreement by itself. A full disk defers articles, and a failing one stops writes and says so.
- **Operation:** every setting has a `site.yaml` key, an environment variable and a flag, and `gonn config show --sources` says where each value came from. `reload` says what it did not apply, destructive commands ask first, and list commands have JSON output. See the [command reference](docs/reference/cli.md).
- **Monitoring:** Prometheus metrics for relay, storage, sync and posting latency, and the admission state. See [Monitoring](docs/handbook/11-monitoring.md).
- **The web listener:** the reader interface `/readers/api/v1/` for web apps, versioned paths for the apps, the handbooks as web pages without a login, and a welcome page at `/`. The JSON interfaces keep their promises to the authors of clients within a version.
- **Releases:** gonn has version numbers, CI checks every change on Linux, and each tag publishes an image at `ghcr.io/isotopp/gonn`. See [Running in a container](docs/handbook/18-containers.md).
