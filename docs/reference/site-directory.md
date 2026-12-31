# Site directory reference

By default everything a gonn site needs is in one directory, given to every command with `--site` or `GONN_SITE`. It holds the settings, and `storage/` in it holds all data. Paths below are relative to it. The locations under `paths` in `site.yaml` can be moved; the defaults are shown.

```text
/var/lib/gonn/                       0700  daemon user
├── site.yaml                        0600  site settings
├── groups.yaml                      0600  carried groups
├── admins.yaml                      0600  admin accounts (verifiers), once added
├── control-keys.gpg                 0600  keys that sign control messages
├── control-keys.yaml                0600  the groups of each key, and whether it is on
├── junk-groups.txt                  0600  the junk list, once set
├── spam-rules.yaml                  0600  your rules of the spam filter, once added
├── storage.yaml                     0600  buffers, metabufs, and rules
├── storage-proposed.yaml            0600  staged storage changes
├── tls/                             0700
│   ├── cert.pem                     0644  certificate chain
│   └── key.pem                      0600  private key
├── storage/                         0700  paths.storage
│   ├── default.cycbuff              0600  article storage, one file per buffer
│   ├── junk.cycbuff                 0600  the buffer for articles for unknown groups
│   ├── spam.cycbuff                 0600  the buffer for copies of dropped articles
│   ├── articles.pebble/             0700  article store: history, numbering, ownership, storage references
│   │   ├── *.log                    0600  write-ahead log
│   │   ├── *.sst                    0600  tables
│   │   └── …                              its list of tables, options and lock
│   ├── headers/                     0700  header file: the subject, author and date of each article, for searches
│   │   ├── <number>.headers.v1      0600  a part of it, at most 64 MiB
│   │   ├── unreadable               0600  how many articles it lacks because they could not be read
│   │   ├── renewed                  0600  when gonn last made it again to give space back
│   │   └── repaired                 0600  when gonn last made it again because it was damaged
│   ├── headers.new/                 0700  the next header file, while gonn makes it again
│   ├── metadata.sqlite              0600  pending and applied controls, creation times of groups, counts of unknown groups and of the spam filter, its list of hits, its hits of the last week, hits of spam rules, journal of changes
│   ├── metadata.sqlite-wal          0600  SQLite write-ahead log
│   ├── metadata.sqlite-shm          0600  SQLite shared memory
│   ├── metrics-history.sqlite       0600  the metrics of the last 90 days, for the charts of the web interfaces
│   ├── metrics-history.sqlite-wal   0600  SQLite write-ahead log, while open
│   ├── metrics-history.sqlite-shm   0600  SQLite shared memory, while open
│   ├── queues/                      0700  queues of the peers, once needed
│   │   └── <peer>/                  0700  one for each peer, created on first use
│   │       ├── <start>.segment      0600  queued articles, one on a line
│   │       └── <start>.progress     0600  which of them are done
│   └── users/                       0700  web readers' databases, once needed
│       ├── <account-id>.sqlite      0600  one for each reader
│       ├── <account-id>.sqlite-wal  0600  SQLite write-ahead log, while open
│       └── <account-id>.sqlite-shm  0600  SQLite shared memory, while open
├── peers/                           0700  paths.peers
│   └── <peer>/                      0700  one per peer
│       ├── identity.yaml            0600
│       ├── allowed.yaml             0600
│       ├── requested.yaml           0600
│       └── effective.yaml           0600
├── nnrp/                            0700  paths.nnrp
│   ├── readers.yaml                 0600  reader accounts (verifiers), once added
│   ├── motd.txt                     0600  message of the day, once set
│   └── moderators                   0600  addresses of moderated groups, once set
├── run/                             0700  directory of paths.control-socket
│   ├── control.sock                 0600  control socket
│   └── control.sock.lock            0600
├── .control-address                 0600  where the control socket is
└── .serve.lock                      0600  held while gonn serve runs
```

## Files

| File | Created by | Written by | Edit by hand? |
|---|---|---|---|
| `site.yaml` | `init` | `config set` | Yes, then `reload`. Comments survive the next save. See [`site.yaml` reference](site-yaml.md). |
| `site.yaml.v1` | `serve` or `config set`, when they migrate a version 1 `site.yaml` | Never; an existing one is kept | The original of a migrated `site.yaml`, for [going back](../handbook/16-upgrading.md#going-back). Delete it when you no longer need it. |
| `groups.yaml` | First `group` change | `group`, `group control approve` | Yes, then `reload`. Each entry under `groups:` has `name`, `moderated`, for a moderated group an optional `submission: plain` ([submission form](cli.md#submission-form); without it, submissions are wrapped), and an optional `description` ([rules](cli.md#group-descriptions)). gonn refuses the file, at start and on `reload`, if a description breaks the rules, a form is unknown, or an unmoderated group has one. It refuses a file with a [`pending:` list](../handbook/16-upgrading.md#an-old-list-in-groupsyaml-2026-12-30) too, and leaves it as it is. |
| `control-keys.yaml` | `init`; `group control key defaults` or `import` | `group control key` commands | Yes, then `reload`. See [the keys of control messages](#the-keys-of-control-messages). |
| `control-keys.gpg` | With `control-keys.yaml` | `group control key` commands | No; use the commands. |
| `junk-groups.txt` | First `group junk add` | `group junk add`, `group junk remove` | Yes, then `reload`. See [the junk list](#the-junk-list). |
| `admins.yaml` | First `admin add` | `admin` commands | Possible, but use the commands. Then `reload`. Each entry under `admins:` has `name`, `verifier`, `access` (`full` or `read-only`), and the optional keys `disabled` and `mark`. `mark` changes with each `admin rotate` and `admin disable`, and so ends the sessions from before; if you set `disabled` by hand, change it too. A name may not be `command`. Verifiers must be Argon2id. |
| `spam-rules.yaml` | First `spam rule add` | `spam rule add`, `set` and `remove` | Yes, then `reload`. See [the spam rules](#the-spam-rules). |
| `nnrp/readers.yaml` | First `reader add` | `reader` commands; the daemon when an account has no `account-id` | Possible, but use the commands. Each entry under `users:` has `username`, `account-id`, `verifier` and the optional keys `groups`, `moderates`, `disabled`, `login-mark`, `posts-per-hour` and `moderated-posts-per-hour`. `account-id` ties an account to its posts and its [database](#the-readers-databases), so leave it as it is; gonn adds a missing one. `login-mark` changes with each `reader disable` and so ends the sessions from before; if you set `disabled` by hand, change it too. Verifiers must be Argon2id. `moderates` holds the patterns of the moderated groups an account may approve posts for, in the syntax of `groups`; absent means none. `posts-per-hour` and `moderated-posts-per-hour` are an account's own [post limits](site-yaml.md#post-limits), absent when the site's apply. |
| `nnrp/motd.txt` | `motd set` | `motd set`; `motd clear` removes it | Yes, then `reload`. See [the message of the day](#the-message-of-the-day). |
| `nnrp/moderators` | `moderators set` | `moderators set`; `moderators clear` removes it | Yes, then `reload`. See [the moderators list](#the-moderators-list). |
| `storage.yaml` | `init`; on an older site the first change of the storage | Storage commands, `group junk enable`, `spam mode`, `spam rule` | Rules only, then `reload`. See [`storage.yaml` reference](storage-yaml.md). Without it, gonn uses one `default` buffer and a `*` rule. |
| `storage-proposed.yaml` | First staged storage change | Storage commands; `storage sync` and `storage discard` delete it | No. |
| `tls/cert.pem`, `tls/key.pem` | `init`, unless `--tls-cert` and `--tls-key` point elsewhere | You or your ACME hook | Replace, then `reload`. |
| `storage/*.cycbuff` | `init` (`default`, `junk` and `spam`; `--storage` puts the directory elsewhere), `storage sync`, `group junk enable`, `spam mode`, `spam rule` | The daemon | Never. |
| `storage/articles.pebble/` | First `serve` | The daemon | Never, and delete no file in it. Copy the whole directory, and only while gonn is stopped or from a snapshot ([chapter 13](../handbook/13-backup-and-recovery.md#the-article-store-after-a-brief-stop)). Without it, every stored article is lost to readers. |
| `storage/headers/` | The first `serve` with [`search.enabled`](site-yaml.md#search) on | The daemon, from the stored articles; deleted when `search.enabled` is off | Never. gonn makes it again if it is missing or damaged, so it needs no backup. A new file is made in `headers.new/` and then renamed; for a moment the old one is `headers.old/`, and what gonn is deleting is `headers.removing/`. The next start cleans up after a crash. It shows who wrote what and when, as the buffers do. |
| `storage/metadata.sqlite*` | First `serve` | The daemon | Never. Back up with `sqlite3 .backup` (chapter 13). One from an older gonn [stops the start](#a-metadata-database-from-an-older-gonn). |
| `storage/metrics-history.sqlite*` | `serve`, once `web.enabled` is on with `web.peers` or `web.admin` | The daemon | Never, but you may delete it while gonn is stopped. It needs no backup. See [the history of metrics](#the-history-of-metrics). |
| `storage/queues/<peer>/` | The first article queued for the peer | The daemon; deleted by `peer remove` | Never while gonn runs. You may read the files. See [the queue](peer-files.md#the-queue). |
| `storage/users/<account-id>.sqlite*` | The reader's first web login | The daemon; deleted [with the account](#the-readers-databases) | Never. Back up with `sqlite3 .backup` (chapter 13). |
| `peers/<peer>/*` | `peer inbound set`, `peer outbound set`, `peer legacy inbound set`, `peer legacy outbound set` | Peer commands, the management API | See the [peer files reference](peer-files.md). |
| `peers/.removed/<peer>-<UTC time>/` | `peer remove` | | Removed peers' identity and subscription files. Move one back to `peers/<peer>/` and reload to restore the peer. Delete them by hand when sure. |
| `run/control.sock` | `serve` | | No. |
| `.control-address`, `.serve.lock` | `serve` | | No. `.control-address` is removed on a clean stop. |

`init` creates `nnrp/` with the [moderators list](#the-moderators-list) of INN's sample. If the directory is missing, the site has no reader accounts, no message of the day and no moderators list, as with a missing `peers/` it has no peers. The first command that saves one of these files creates the directory again. If you move it with `paths.nnrp`, check that the new path is right: gonn does not report a missing directory.

gonn writes every YAML file with two-space indentation and keeps the comments and key order of the files an operator edits (every file here, and the peer files except `effective.yaml`); see the handbook chapter on [configuration](../handbook/05-configuration.md#editing-files-by-hand). It never saves over edits by hand that are not loaded. It saves a file by writing and syncing a temporary `.<name>.tmp-*` file in the same directory, renaming it, and syncing the directory, so readers never see half a file and a power loss does not bring the old file back. New buffers are created as `.<name>.cycbuff.pending` and linked into place by `storage sync` or `group junk enable`. A buffer being removed is first renamed to `.<name>.cycbuff.removing`; after a crash, the next start finishes the removal, or undoes it if `storage.yaml` still lists the buffer. A leftover temporary file after a crash is harmless; delete it while gonn is stopped.

## A metadata database from an older gonn

Until schema version 14, `metadata.sqlite` also held the history, numbers and owners of the articles. They are in `articles.pebble` now, and gonn cannot convert them. It refuses to start on such a file, changes nothing, and lists what to delete:

```text
gonn: metadata database "/var/lib/gonn/storage/metadata.sqlite" is from an older gonn: it has schema version 14, and this gonn needs at least 15
The history, articles and article numbers in it cannot be used. gonn did not start, and nothing was changed.
To start with an empty history, delete these files and start gonn again:
  /var/lib/gonn/storage/metadata.sqlite
Leave the buffers (*.cycbuff). New articles overwrite the old ones, which can no longer be read.
Article numbers begin at 1 again. Posts waiting for peers and control messages waiting for review are lost.
```

It lists the files that exist, with `-wal` and `-shm` files after a kill. Groups, accounts, peers, subscriptions and settings stay. Peers may offer old articles again, and gonn takes those within the history window as new. Newsreaders must forget what they have read of the site, as the numbers begin again. Readers cannot cancel posts they made before. To keep the old articles, go on with the older gonn. Otherwise let it run until `waiting` in `gonn stats` is 0 for every peer, and review the pending control messages, before you stop it and delete the files. Move them away instead if you may want to go back.

## The message of the day

`nnrp/motd.txt` holds the message readers get from `LIST MOTD` (RFC 6048 §2.5), as plain text with lines ending in LF; `LIST MOTD` sends them with CRLF and dot-stuffed. gonn reads it at start and on `reload`. Without the file there is no message and `LIST MOTD` answers `503`; an empty file is an empty message. The file must be:

- UTF-8;
- without control characters other than TAB and line ends (a CRLF counts as one line end; a lone CR, NUL, ESC, DEL and the C1 controls are refused);
- at most 64 KiB (65,536 bytes).

A file that breaks a rule fails the start, or the `reload`, which then changes nothing and keeps the running message; the error names the file, the line and the reason. `motd set` writes the file with LF line ends and a final line end.

## The moderators list

`nnrp/moderators` says to which address a post to a moderated group goes, in the format of INN's `moderators` file (RFC 6048 §2.4). `init` writes the lines of INN's sample list, and the one that the administration of `de.*` recommends, with comments that explain them:

```text
de.*:%s@moderators.dana.de
fido7.*:%s@fido7.org
fj.*:%s@moderators.fj-news.org
medlux.*:%s@news.medlux.ru
nl.*:%s@nl.news-admin.org
perl.*:news-moderator-%s@perl.org
relcom.*:%s@moderators.relcom.ru
si.*:%s@arnes.si
*:%s@moderators.isc.org
```

`moderators.isc.org` forwards posts to the public moderated groups; the lines above it are hierarchies it does not serve well. The last line matches local groups too, so put their lines above it.

Each line is `<patterns>:<address>`. Blank lines, and lines that start with `#`, are ignored; a comment cannot follow an address. Blanks around a line are ignored too.

- **Address.** `%s` becomes the group's name with dots changed to dashes, and may appear once. `%%` becomes a percent sign; no other use of `%` is allowed. The result must be a plain mail address in ASCII, such as `news@example.net`: a host name as the domain, and no display name, comments, blanks, quotes or address literal such as `[192.0.2.1]`. Anything else is refused, for example `local.*:%s` without a domain, or `%s` in the domain, where not every group name is valid. The part before the `@` may have 64 characters; a group whose name makes it longer has no address.
- **Order.** The first matching line counts, so put a specific pattern above a general one.
- **Patterns.** They are gonn's [group patterns](../handbook/07-groups.md#group-patterns): names, `hierarchy.*`, `*`, and `!` to exclude, separated by commas. Other wildcards, such as `comp.*.moderated`, `comp*`, `?` or `[ab]`, are refused, so write such a line of an INN file as a list of names and hierarchies. A line that only excludes is refused as well.

In a line with exclusions, gonn lets the most specific term decide, while a wildmat (RFC 3977 section 4.2) lets the last one decide. `comp.lang.*,!comp.*` selects `comp.lang.go` in gonn but nothing as a wildmat, so check such lines when you copy a list from another server. Lines that go from general to specific, such as `*,!comp.*,comp.lang.*`, mean the same in both. `LIST MODERATORS` gives the terms in that order, so newsreaders read the list as gonn does.

The file is UTF-8 without control characters other than TAB and line ends, at most 64 KiB. gonn reads it at start and on `reload`. A file with an invalid line fails the start, or the `reload`, which then changes nothing; the error names the file, the line and the reason. `gonn moderators address <group>` shows the result for a group.

Without the file, as after `gonn moderators clear`, there is no list, and `LIST MODERATORS` answers `503`; a file without entries is an empty list.

## The keys of control messages

`control-keys.gpg` holds the public keys that sign `newgroup`, `rmgroup` and `checkgroups` messages, one after the other, in the binary form of OpenPGP. `control-keys.yaml` says for each fingerprint which groups the key is good for, and whether it is on:

```yaml
keys:
  # de.admin.news.announce
  5BB05288BF55194F667DC2AE16262825:
    pattern: de.*
    enabled: true
```

`pattern` is a list of [group patterns](../handbook/07-groups.md#group-patterns) that selects at least one group; `*` alone, for all groups, is refused. Both keys are required. The comment has the user IDs in the key, which gonn does not read back.

A message signed with a key that is on changes the groups in `pattern` [without asking](cli.md#genuine-messages). The age of a key does not matter, nor does an expiry date in it: a key counts until you switch it off or remove it. gonn logs a warning for each message signed with a key past its expiry date. Only a key that its owner has revoked does not count, past its expiry date or not, once the revocation is in the key you import. The same goes for a revoked subkey. `gonn group control key list` [names both](cli.md#gonn-group).

A key in `control-keys.gpg` without an entry does not count, and goes with the next change. An entry without its key, or a file that gonn cannot read, fails the start, or the `reload`, which then changes nothing. Without `control-keys.yaml` the site has no keys, as with a site from an older gonn: run `gonn group control key defaults`.

## The junk list

`junk-groups.txt` holds the unknown groups that you [decided against](cli.md#the-junk-list), one [group pattern](../handbook/07-groups.md#group-patterns) per line:

```text
# only binaries
alt.example.*
!alt.example.fine
```

Blank lines and lines that start with `#` are ignored, and the commands keep them. A comment behind a pattern is not allowed. The file is UTF-8, at most 1 MiB, with at most 10,000 patterns of at most 497 bytes. A pattern that is there both with and without `!` is an error.

gonn reads the file at start and on `reload`. A file with an invalid line fails the start, or the `reload`, which then changes nothing; the error names the line. A `newgroup` that waits for a group on the list is dismissed then. Without the file, the list is empty.

## The spam rules

`spam-rules.yaml` holds [your own rules](cli.md#spam-rules) of the [spam filter](nntp-responses.md#the-spam-filter):

```yaml
rules:
  # since October
  - name: casino
    field: subject
    pattern: casino|roulette
    action: drop
  - name: our-bot
    field: from
    pattern: bot@example\.net
    action: accept
    groups: local.*
    until: 2027-12-31
```

| Key | Value |
|---|---|
| `name` | Letters of ASCII, digits, `-`, `_` and `.`, at most 64 characters. No two rules have the same. |
| `field` | What the rule looks at, see below. |
| `pattern` | A regular expression in the syntax of Go (RE2). The rule hits if it fits any part of the field. |
| `action` | `report`, `drop` or `accept`. Absent: `report`. |
| `groups` | [Group pattern](../handbook/07-groups.md#group-patterns). The rule is only for articles that name at least one of these groups, carried or not. Absent: for all articles. |
| `comment` | A note for yourself, one line of at most 500 bytes. |
| `until` | The last day on which the rule works, in the time zone of gonn. Absent: no end. The rule stays in the file after it. |

| `field` | Text |
|---|---|
| `from`, `subject` | The header field, decoded, at most the first 4 KiB of it. `from` has the name and the address. If a longer `From` has the address behind the 4 KiB, it follows them. |
| `path` | The `Path` of the article as the peer sent it, at most the first 4 KiB. For a post of a reader, it is the one that gonn makes. |
| `host` | What the injecting site says of the author in `Injection-Info`: `posting-account` and `posting-host`, one on a line, at most the first 4 KiB of each. Without either, `NNTP-Posting-Host`. For a post of a reader, it is the name and the address of the client, also if the post goes to a moderator. |
| `body` | The texts in the first 64 KiB of the body, decoded, as a reader sees them. HTML is turned into text. Of a text in several forms, the plain one comes first and the others, such as HTML, after it. Files that are attached are left out. |
| `url` | The addresses in the texts of `body`, one on a line, also those behind links in HTML: what begins with `http://`, `https://` or `www.`. |

- **Case makes no difference.** `(?-i)` at the beginning of a pattern makes it count.
- **`^` and `$`** are the beginning and the end of a line. `(?-m)` makes them those of the whole text. A dot does not fit the end of a line, unless the pattern begins with `(?s)`.
- **An article without the field** fits no rule for it. A pattern that fits an empty text, such as `(casino)?`, is refused, since it would fit every article. Use `.` for any text.
- **Limits:** 1,000 rules, a pattern of 2,000 bytes and 1,000 instructions once compiled, and 4 MiB for the file. Go's regular expressions take a time that grows only with the length of the text, so they have no back-references and no lookahead.

gonn reads the file at start and on `reload`. A file with an error fails the start, or the `reload`, which then changes nothing and keeps the running rules; the error names the rule and the reason. The commands keep your comments, but those of a removed rule go with it. Without the file there are no rules.

## The readers' databases

`storage/users/` holds one SQLite database for each web reader, with their groups, read and marked articles, rules, the Message-IDs of their newest 2,000 posts, settings (at most 64 KiB), sessions, and a note of each post over the web for 30 days (its Message-ID and a hash of what was sent, not the text). Its name is the account's `account-id`, so a new account with an old name starts empty. Only the daemon uses the files. It opens one when its reader needs it, closes it after ten minutes without use, and keeps at most 64 open.

gonn deletes a database with its account:

- at once on `reader remove`;
- on `reload`, for an account you took out of `nnrp/readers.yaml`, or whose `account-id` you changed;
- at the start, for every database whose account is not in `nnrp/readers.yaml`.

`reader disable` and `reader rotate` keep it. At the start gonn deletes only files named exactly `<account-id>.sqlite`, or that name with `-wal`, `-shm` or `-journal`, with an ID of 32 lowercase hexadecimal digits. Other files in the directory stay.

Without `nnrp/readers.yaml`, gonn deletes none. If you lose that file, restore it before you add a reader or start gonn with a new one: the databases of accounts missing in the new file are deleted.

The databases are not part of the [sync round](../handbook/06-storage.md#durability). A power loss can cost a reader the last changes but does not damage the file. For a file that is damaged in another way, see [the backup chapter](../handbook/13-backup-and-recovery.md#a-damaged-user-database).

## The history of metrics

`storage/metrics-history.sqlite` holds what [gonn keeps of its metrics](metrics.md#the-history-of-metrics): a value for each minute of the last 48 hours, and for each hour of the last 90 days. It has the names of outbound peers and buffers, and no names of readers or groups. Only the daemon uses it.

- **It is a convenience.** A crash or a power loss can cost its last minutes. An error while writing it goes to the log and holds up nothing else.
- **A damaged file** is renamed to `metrics-history.sqlite.damaged`, over an earlier one, and gonn begins a new one. The same happens to a file from a gonn with another format. Delete the renamed file when you like.
- **When you switch `web.enabled` off, or both `web.peers` and `web.admin`,** gonn closes the file and leaves it there. Switched on again, the history goes on after a gap.

## Ownership and modes

Everything belongs to the daemon user. gonn creates directories `0700` and files `0600`, and refuses to use some of them otherwise:

| Path | Requirement |
|---|---|
| The site directory | `serve` warns if group or others can write to it |
| `.control-address` | Owned by whoever runs a command, by root, or, for a command of root, by the owner of `site.yaml`; or the command refuses to use it |
| Directory of the control socket | Owned by the daemon user, mode without group or other bits, or `serve` refuses to start |
| `peers/<peer>/` | Private, or peer commands refuse to write |
| `peers/<peer>/identity.yaml` | Private regular file, or it is not loaded |
| `admins.yaml` | Private regular file, or it is not loaded |
| `nnrp/readers.yaml` | Private regular file, or it is not loaded |
| `tls.key`, `metrics.token-file`, `mail.password-file` | Private regular files ([secret files](site-yaml.md#secret-files)) |

The certificate from `init` is world-readable (`0644`); it is public anyway. If you point `tls.certificate` and `tls.key` outside the site directory, the daemon user must be able to read them, and the key must have no permission bits for group or others, or gonn refuses it.

## Size

| Item | Size |
|---|---|
| Each buffer | Its configured capacity, allocated up front |
| `articles.pebble` | About 42 MB for each million articles of which only history is left, and up to 100 MB for each million whose bodies are in the buffers ([measurements](../handbook/14-performance.md#size-of-the-article-store)). Rejected articles count too. Its logs and the tables it is rewriting take some hundred MB more at times |
| `storage/headers/` | About 130 MB for each million articles. Space comes back by the 64 MiB, as the oldest articles are overwritten. An old article in a buffer that never wraps keeps all that came after it. So if the file has more than twice as many rows as there are articles, and at least 500,000 too many, gonn makes it again, at most once in 24 hours. While the file is made again there are two; [gonn needs room for both](cli.md#a-second-header-file). If it lacks that and makes the file again only to be smaller, it deletes the old one first, provided that the new one then fits |
| `metadata.sqlite` | Grows with the groups, the pending control messages, at most 10,000 unknown groups, the [journal](cli.md#the-kinds-of-entries) with at most 50,000 entries, and what the spam filter counts and finds; small, but for up to about 30 MB of counts of the spam filter on a busy site |
| `storage/queues/<peer>/` | Grows with the waiting articles; space comes back by the [segment](peer-files.md#the-queue), when all of it is done |
| `metrics-history.sqlite` | About 10 MB after 90 days with 200 series, which is some 15 outbound peers; at most about 50 MB. Its log takes some MB more |
| `storage/users/*.sqlite` | Usually well below a megabyte for each web reader |
| Everything else | Kilobytes |

## See also

- [Backup and recovery](../handbook/13-backup-and-recovery.md)
- [Security](../handbook/15-security.md)
- [Peer files reference](peer-files.md)
