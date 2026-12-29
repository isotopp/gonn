# Command reference

Every `gonn` command and flag. `gonn <command> --help` prints the same usage lines.

## Global

```text
gonn [command] [--site <dir>] [--output text|json]
```

| Flag | Default | Meaning |
|---|---|---|
| `--site <dir>` | `$GONN_SITE`, else `.` | The site directory. Every command takes it. |
| `--output text\|json` | `text` | The form of the output. `json` works for `stats`, `peer list`, `peer status`, `storage buffer list`, `search status`, `reader list`, `group list`, `group junk list`, `group unknown list`, `group control list` and `group control key list`; see [JSON output](#json-output). Every other command refuses it with exit 2 before it does anything. |

The site directory comes from `--site`, else the `GONN_SITE` environment variable, else the current directory. An empty `GONN_SITE` counts as unset.

Commands other than `init`, `serve` and `version` talk to the running daemon through its control socket. Run them as the daemon user. They fail with `find the running site in <dir> (<source>): ...`, or `connect to the running site in ...` after an unclean stop, if the daemon is not running, naming the directory and where it came from: `from --site`, `from GONN_SITE`, or `the default`.

### Exit codes

Every command exits with one of these codes:

| Code | Meaning |
|---|---|
| 0 | Success. `gonn <command> --help`, and a command that only holds others run on its own (`gonn group`), print help and exit 0. |
| 1 | The operation failed, or the daemon refused it: an unknown group, a setting that does not validate, a full disk. |
| 2 | Usage error: an unknown command or flag, a bad flag value, a missing required flag, or the wrong number of arguments. Nothing ran. |
| 3 | The daemon is not running or cannot be reached: no `.control-address`, no control socket, or a connection refused or timed out. Nothing ran. |

The error goes to standard error after `gonn: `. A script can retry on 3, and treat 2 as a bug in itself.

### Confirmations

Commands that delete or discard something ask first when standard input is a terminal: `peer purge`, `peer remove`, `peer inbound remove`, `peer outbound remove`, `peer legacy inbound remove`, `peer legacy outbound remove`, `storage buffer drain`, `storage buffer remove`, `search disable`, `reader remove`, `group remove`, `group control key remove`, and `group apply` when its lines remove a group. `group control key import` asks too, after it has shown the key, and `group junk enable` when it has to make a buffer. `group unknown create --like` shows the groups that it creates and asks. The question says what goes, and ends in `[y/N]`:

```console
$ gonn peer remove downstream.example.com
Remove peer downstream.example.com, discard its 12 waiting articles and 0 in transfer, and move peers/downstream.example.com/ to peers/.removed/? [y/N] n
gonn: not confirmed; nothing changed
```

`peer purge` and `peer remove` ask the daemon for the count first, as `peer status` shows it; `storage buffer drain` asks for the buffer's retained articles, as `storage buffer list` shows them, and `search disable` for the rows of the header file. `y` or `yes`, in any case, goes ahead; any other answer, an empty line or end of input changes nothing and exits 1.

- `--yes` skips the question.
- When standard input is not a terminal (a pipe, a file, `/dev/null`), the command goes ahead without asking, so scripts keep working.
- `group apply` reads its lines from standard input. It asks only when they are typed on a terminal, and then on that terminal, `/dev/tty`, after the last line. Lines from a pipe, a file or a heredoc, as in the [checkgroups script](#the-checkgroups-script), never ask. `group control key import -` does the same with the key.

### JSON output

With `--output json`, `stats`, `peer list`, `peer status`, `storage buffer list`, `search status`, `reader list`, `group list`, `group junk list`, `group unknown list`, `group control list` and `group control key list` print one JSON document, indented, on standard output. The daemon sends the same data for both forms and `gonn` prints the text or the JSON from it, so the two cannot disagree. Field names are in snake case. Counts and sizes are numbers (sizes in bytes), durations are numbers of seconds, and points in time are RFC 3339 strings. A value that could not be read is `null`, with the error in a string field of the same name ending in `_error`; that field is left out when there is no error. A `gonn` facing a daemon started from an older binary fails with exit 1 and `the running site sent no data for <command>; it runs an older gonn than this one, so restart it with this binary`.

`gonn peer list --output json`:

```json
{
  "peers": [
    {
      "name": "both",
      "legacy": false,
      "inbound": { "username": "both-in", "paused": true },
      "outbound": { "address": "news.example.net:563", "username": "both-out", "paused": false, "connections": 4 },
      "path_identities": ["news.example.net", "old.example.net"]
    },
    { "name": "idle", "legacy": false, "inbound": null, "outbound": null, "path_identities": ["idle"] },
    {
      "name": "inn",
      "legacy": true,
      "inbound": { "from": ["news.example.org", "192.0.2.0/28"], "paused": false },
      "outbound": { "address": "news.example.org:119", "paused": false, "connections": 4 },
      "path_identities": ["inn"]
    }
  ]
}
```

`peers` is sorted by name; a direction without an agreement is `null`. `legacy` is `true` for a peer whose feeds run without TLS and login; its directions have no `username`, and `inbound.from` lists the host names, addresses and networks it connects from. `path_identities` are the names gonn looks for in `Path` before it queues an article for the peer: those set with `--path-identity`, or else the peer's name. `connections` is the largest number of connections to open to the peer, the default included. No password or verifier appears.

`gonn peer status <peer> --output json` is one peer's entry of that list, plus its outbound work:

| Field | Meaning |
|---|---|
| `name`, `legacy`, `inbound`, `outbound`, `path_identities` | As in `peer list`. |
| `outbound_queue_waiting` | Articles waiting in the peer's queue. |
| `outbound_in_flight` | Articles being transferred to the peer now. |
| `outbound_open_connections` | Connections open to the peer now. `outbound.connections` is the most there may be. |

`gonn stats --output json` holds the same values as the text form ([metrics reference](metrics.md#gonn-stats)), in this shape. A *latency* is `{"count": <observations>, "p50_seconds": <number or null>, "p99_seconds": <number or null>}`, with `null` while nothing was observed; *by command* is an object with one latency each for `ihave`, `check` and `takethis`.

| Field | Meaning |
|---|---|
| `listeners` | `nntp_implicit_tls`, `nntp_starttls`, `management_https`, `metrics_http`: each listener's address, `""` when it is not configured. |
| `started`, `uptime_seconds` | When the daemon started, and for how many whole seconds it has run. |
| `admission` | `state` (`running`, `disk_full`, `low_space`, `failed`), `reason` (`""` while running), and `failed`: a list of `{"store", "error"}`. |
| `articles` | `accepted`, `accepted_bytes`, `refused`, `rejected`, `deferred`, and `junk`: the articles for [unknown groups](nntp-responses.md#articles-for-unknown-groups) that were kept. |
| `offers_deferred` | `in_transfer`, `admission_stopped`, `store_error`: [offers of peers put off](metrics.md#deferred-offers), by reason. |
| `transit_replies` | By command: the transit reply times. |
| `reader_posts` | Latency of reader posts. |
| `posts_over_limit` | `posts`, `moderated`: reader posts refused by each [post limit](site-yaml.md#post-limits). |
| `posts_forwarded` | Reader posts [mailed to a moderator](nntp-responses.md#posts-to-moderated-groups). |
| `posts_forward_failed` | Those that could not be mailed, by the step that failed: `prepare`, `wait`, `connect`, `tls`, `login`, `sender`, `recipient`, `message`. |
| `control_checks` | The [check of control messages](metrics.md#control-messages): `ready`, `gnupg_version` (`""` if not ready), `reason` why not (`""` if ready), `messages`, the number checked for each state, and `applied` and `older`, the [genuine messages](#genuine-messages) that took effect, and those that did not because a newer one had (a `checkgroups` with an [older serial](#applied-serials) is not checked, and counts nowhere), and `queue_full`, those that were not checked because too many others waited. |
| `group_proposals` | The number of [unknown groups](#unknown-groups) that gonn proposes, or `null` with `group_proposals_error`. |
| `web_reader` | The [web newsreader](metrics.md#web-reader-results): `requests` (`ok`, `refused`, `failed`, `aborted`), `running`, `over_limit` (`user`, `site`), `menu` (a latency), `sessions_active`, `databases_open`, and `calls`, a list of `{"call", "requests", "duration"}` with the same for each call; `duration` is a latency. |
| `filing` | `batches`, `items`, `busy_seconds`, and `batch`, the latency of a batch. |
| `spools` | A list of `{"name", "syncs", "sync_seconds", "sync"}` per buffer; `sync` is a latency. |
| `sync_rounds`, `sync_round_waiting`, `sync_round` | Finished sync rounds, the reader posts waiting for a round that has not started, and the latency of a round. |
| `databases` | A list of `{"database", "peer", "syncs", "sync"}`: `database` is `articles`, `metadata` or `queue`, and `peer` names a queue's peer and is left out for the others. |
| `article_store` | `size_bytes`, `log_written_bytes`, `flush_written_bytes`, `compaction_written_bytes` and `compaction_debt_bytes`, as in the [article store's series](metrics.md#article-store). `size_bytes` and `compaction_debt_bytes` can be `null`, with `size_bytes_error` or `compaction_debt_bytes_error`. |
| `legacy_peers` | A list per [legacy peer](#legacy-peers): `name`, `from`, where it connects from (`[]` if it does not feed you), and `outbound`, the address where gonn feeds it (`""` if it does not). |
| `outbound` | A list per peer with an outbound agreement: `name`, `accepted`, `refused`, `deferred`, `not_queued`, `waiting` (`null` with `waiting_error` when the queue cannot be read), `open_connections`, and `round_trips`, by command. |
| `storage.metabufs` | In configuration order: `name`, `members` (names), `articles` (`null` until the first count), `oldest` and `newest` (`{"arrived", "posted"}`, `null` when there is none), `current_member` (`null` when no member is active), `horizon` (history ID, 0 while nothing is overwritten), `horizon_arrived` (`null` when there is none). |
| `storage.buffers` | Each buffer once, in the order the text shows them: `name`, `metabuf` (`""` for none), `state` (`active` or `retired`), `capacity_bytes` (file size), `used_bytes` of `data_bytes` (the data area; the text's fill is their ratio), `articles`, `oldest`, `newest`, `current`, `auto_remove`, `ready_for_removal`. |

`gonn storage buffer list --output json` has the same rows as the text table:

```json
{
  "metabufs": [
    { "name": "default", "members": ["default", "old"] },
    { "name": "idle", "members": [] }
  ],
  "buffers": [
    { "name": "default", "metabuf": "default", "capacity_bytes": 1073741824, "state": "active", "auto_remove": false, "ready_for_removal": false, "retained_articles": 120 },
    { "name": "old", "metabuf": "default", "capacity_bytes": 1073741824, "state": "retired", "auto_remove": true, "ready_for_removal": false, "retained_articles": 3 }
  ]
}
```

`metabufs` is in configuration order with its members in order, an empty metabuf included. `buffers` holds each member once, in the same order. `capacity_bytes` is the buffer's size. `state` is `active` or `retired`; `auto_remove` and `ready_for_removal` are only `true` for a retired buffer, and make up the text's write state. `retained_articles` is the count of articles the buffer still holds.

`gonn storage buffer list <name> --output json` lists the articles the buffer retains:

```json
{
  "buffer": "default",
  "articles": [
    { "message_id": "<a1@example.net>", "posted": "2026-11-29T12:34:56Z", "posting_cutoff": "2027-02-27T12:34:56Z" }
  ]
}
```

`posting_cutoff` is the posting time plus `articles.history-window`.

`gonn search status --output json` has the values of the [text form](#gonn-search). A *latency* is that of `gonn stats`.

| Field | Meaning |
|---|---|
| `enabled` | Whether `search.enabled` is on. |
| `state`, `reason` | `off`, `rebuilding`, `following`, `paused` or `failed`, and why it is paused or failed, or why the last file was deleted and is made again, else `""`. |
| `complete` | Whether the file has all articles but the latest. |
| `rows`, `size_bytes`, `segments` | The size of the file. |
| `oldest_arrived`, `newest_arrived` | When the first and the last article in the file arrived, `null` in an empty file. |
| `behind_articles`, `lag_seconds` | How far the file is behind, `null` while search is off. If they cannot be read they are `null` too, with `behind_articles_error` and `lag_seconds_error`. |
| `damaged_blocks`, `missing_segments` | Parts of the file in which searches find nothing. |
| `unreadable_articles` | Articles the file lacks because the disk failed to read them. |
| `rebuild` | The new file while the file is made again, else `null`: `started`, `rows`, `size_bytes`, and `behind_articles`, the articles it has yet to look at. All other fields are about the file in use. |
| `searches`, `threads` | `ok`, `failed`, `aborted`, and `duration`, the latency of those with the result `ok`. |

`gonn reader list --output json`:

```json
{
  "readers": [
    { "username": "alice", "enabled": true, "groups": "", "moderates": "" },
    { "username": "bob", "enabled": false, "groups": "local.*,!local.review", "moderates": "", "posts_per_hour": 100, "moderated_posts_per_hour": 0 }
  ]
}
```

`readers` is sorted by username; `groups` is the account's group patterns and `moderates` those of the moderated groups it may approve posts for, as `nnrp/readers.yaml` has them. `posts_per_hour` and `moderated_posts_per_hour` are the account's own [post limits](site-yaml.md#post-limits), 0 for none; each is left out when the site's applies. No verifier, account ID or password appears.

`gonn group junk list --output json` is `{"patterns": [...]}` in the order of the file, and with `--as-subscription` it is `{"subscription": "..."}`.

`gonn group unknown list --output json`:

```json
{
  "proposal_count": 1,
  "groups": [
    {
      "name": "alt.example.new", "proposal": true,
      "articles": 4, "approved": 0, "authors": 3,
      "first": "2026-12-20T09:14:02Z", "last": "2026-12-28T17:40:11Z",
      "peers": ["upstream"], "message_id": "<a1@example.net>", "subject": "Hello",
      "newgroup": {
        "message_id": "<ng@example.org>", "received": "2026-12-21T10:00:00Z", "moderated": false,
        "description": "An example", "signature": { "state": "unsigned" }
      },
      "default": "create", "reason": "a newgroup waits for review", "hierarchy": "alt",
      "signed_hierarchy": false, "moderated": false, "maybe_moderated": false
    }
  ]
}
```

`groups` is sorted by name. `proposal_count` is the number of proposals, which are all in `groups`; with `--all`, `groups` has others too, with `proposal` `false`. A group without articles has no `first`, `last`, `message_id` and `subject`. `or_more_authors` is `true` if there may be more than `authors`, and else left out. `newgroup` is the message that waits, if there is one; its `signature` is that of `group control list`. `default` is `create`, `junk` (this group only) or `junk_hierarchy`. `hierarchy` is the first part of the name, or the pattern of the key if `signed_hierarchy` is `true`. `similar` is a carried group with nearly the same name, if there is one. `moderated` is what the `newgroup` says. `maybe_moderated` is `true` if all articles are approved and no `newgroup` waits.

`gonn group list --output json`:

```json
{
  "groups": [
    { "name": "local.review", "moderated": true, "submission": "wrapped", "description": "Reviewed posts" },
    { "name": "local.test", "moderated": false }
  ]
}
```

`groups` is sorted by name. `submission` is the [submission form](#submission-form) of a moderated group, `wrapped` or `plain`, and left out for an unmoderated one. `description` is left out for a group without one.

`gonn group control list --output json`:

```json
{
  "pending_count": 2,
  "pending_limit": 10000,
  "pending": [
    { "message_id": "<ng@example.org>", "command": "newgroup", "scope": "local.review", "moderated": true, "description": "Reviewed posts", "signature": { "state": "unsigned" } },
    { "message_id": "<cg@example.org>", "command": "checkgroups", "scope": "de.comp", "moderated": false, "serial": "2026121401", "new_hierarchies": ["de.comp"], "signature": { "state": "unknown key", "reason": "no key C25D3AD3B88DA9C1" } }
  ],
  "applied_checkgroups": [
    { "scope": "comp", "serial": "", "signed": "2026-12-01T20:00:02Z" },
    { "scope": "de.rec", "serial": "2026120101" }
  ]
}
```

`pending_count` counts every pending message, also those `--limit` leaves out of `pending`. `scope` is the group of a `newgroup` or `rmgroup`. `description`, `serial` and `new_hierarchies` are left out when the message has none. `signature` has the [state](#signatures), the fingerprint of the `key` if the signature is good, and a `reason` if there is more to say. Serials are strings, since they may have any number of digits. `applied_checkgroups` is sorted by scope and holds the last [applied](#applied-serials) `checkgroups` of each: its serial, `""` without one, and `signed`, when it was signed, left out if that is not known.

`gonn group control key list --output json`:

```json
{
  "keys": [
    { "fingerprint": "5BB05288BF55194F667DC2AE16262825", "key_id": "7536EAB5D3033C99", "type": "RSA 1024", "created": "1996-05-18T00:00:00Z", "user_ids": ["de.admin.news.announce"], "pattern": "de.*", "enabled": true }
  ]
}
```

`keys` is sorted by fingerprint. `pattern` is the list of group patterns the key is good for. In `user_ids`, characters that cannot be printed are replaced by `?`, and a long one is cut. `validity` is `"revoked"` or `"expired"`, and is left out for any other key. An expired key counts, a revoked one [does not](site-directory.md#the-keys-of-control-messages). It is what GnuPG last said, so it is also left out while GnuPG does not work.

Commands that read a password (`--password-file`) prompt without echo when the flag is absent and standard input is a terminal. With `--password-file <file>` they read the first line of the file; with `--password-file -`, the first line of standard input. Passwords are 1 to 1024 bytes of UTF-8 without NUL or line breaks.

Group patterns use the syntax in [chapter 7](../handbook/07-groups.md#group-patterns). Quote them in the shell.

## Site

| Command | Does |
|---|---|
| `gonn init [--storage <path>] [--tls-cert <file> --tls-key <file>]` | Create a site: `site.yaml`, a self-signed certificate for `localhost` (unless both `--tls` flags are given), the storage directory with a 1 GiB `default` buffer and a 256 MiB buffer for [`junk`](#the-group-junk), `storage.yaml`, the `peers` and `nnrp` directories, and the [keys](site-directory.md#the-keys-of-control-messages) of the Big 8 and of `de.*`. `--storage` gives the storage directory, and `paths.storage` gets its absolute path; a relative one counts from the current directory. It must be missing or empty, an empty one keeps its mode, and the directory above it must exist. Without the flag it is `storage` in the site directory. Refuses an existing site. If `init` fails, it removes what it made. |
| `gonn serve [--<key> <value>]...` | Run the daemon in the foreground. Prints `gonn ready` when listening; logs to standard error. Stops cleanly on SIGTERM or SIGINT. Every [`site.yaml`](site-yaml.md) key outside `paths` has a flag named like the key, such as `--sync.interval 500ms` or `--articles.max-bytes 1048576`, which beats its variable and `site.yaml`, also after `reload` ([environment variables](environment.md)). A boolean flag alone means `true`. On start it [migrates](site-yaml.md#version) an older `site.yaml` and keeps the original as `site.yaml.v1`, and it refuses to start while a variable of a removed key, such as `GONN_READER_IMPLICIT_TLS`, is set. |
| `gonn stats [--output json]` | Listener addresses and counters ([metrics reference](metrics.md)). |
| `gonn version` | Print the [version](../handbook/16-upgrading.md#version-numbers) (from the git tags when built with `make build`, else `devel`), the commit, and the Go version. Needs no site or running daemon. |
| `gonn reload` | Re-read `site.yaml`, `groups.yaml`, `nnrp/readers.yaml`, `nnrp/motd.txt`, `nnrp/moderators`, `control-keys.yaml`, `control-keys.gpg`, `junk-groups.txt`, `storage.yaml` rules, peer files, the certificate, and the `mail.password-file` and `mail.ca-file`; apply all or nothing. A `pending:` list in `groups.yaml` moves to `metadata.sqlite`, as at start. A [runtime setting](site-yaml.md#runtime-settings) that `site.yaml` changes keeps its running value; the output and one `WARN reload kept restart-only settings until the next start` log line name each such key. A changed `paths` key fails the reload. A key a serve flag or variable gives is not named, since that value stays in use. An older `site.yaml` is read as if it had been [migrated](site-yaml.md#version), and not written. |

## `gonn config`

| Command | Does |
|---|---|
| `config show` | Print the effective `site.yaml` settings, with the values serve flags and variables give. Optional keys that are not set are left out. |
| `config show --sources` | List every setting outside `paths`, one per line, with its value in use and its source: `flag`, `env`, `site.yaml` (the key is in the file, even at its default value) or `default` (no source sets it). After a `reload` the sources follow the reloaded `site.yaml`; the runtime settings keep those of the start. |
| `config set <setting> <value>` | Validate, apply, and save one setting ([`site.yaml` reference](site-yaml.md)), keeping the file's comments. `config set --help` lists the keys it takes; it refuses other keys and the restart-only ones, and a removed key such as `transit.starttls` with the key that replaced it, `nntp.starttls`. It [migrates](site-yaml.md#version) an older `site.yaml` before it saves, as `serve` does. An empty value turns off a listener address or clears `mail-complaints-to`, and `config set mail.server ''` turns mail off. When a serve flag or variable sets the key, the value is saved to `site.yaml` but the flag's or variable's stays in use, and the output names it. |

## `gonn group`

Carried groups and pending group control messages. See [chapter 7](../handbook/07-groups.md).

| Command | Does |
|---|---|
| `group add <name> [--moderated] [--submission <wrapped\|plain>] [--description <text>]` | Carry a group, with the description `LIST NEWSGROUPS` shows. This and the other `group` commands refuse a [control group](../handbook/07-groups.md#the-control-groups): `control.cancel is a control group, which every site has; it cannot be added, changed or removed`. A group called [`junk`](nntp-responses.md#articles-for-unknown-groups) cannot be added either; a site that has one from before can change and remove it. `--submission` sets the [submission form](#submission-form) of a moderated group; default `wrapped`. |
| `group describe <name> <text>` | Set a carried group's description; an empty text (`''`) clears it. |
| `group list [--output json]` | List carried groups: name, then `moderated (wrapped)`, `moderated (plain)` or `unmoderated`, then the description if it has one, separated by TABs. The word in parentheses is the [submission form](#submission-form). |
| `group moderate <name> <true\|false> [--submission <wrapped\|plain>]` | Change a group's moderation state, and with `--submission` the [submission form](#submission-form) of a moderated group. The description stays. |
| `group remove <name> [--yes]` | Stop carrying a group. Asks first on a terminal ([confirmations](#confirmations)). |
| `group apply [--yes]` | Apply many changes from stdin with one write to `groups.yaml`. One change per line: `add <name> [moderated\|moderated:plain\|moderated:wrapped\|unmoderated] [<description>]`, `remove <name>`, `moderate <name> true\|false`, `moderate <name> true plain\|wrapped` or `describe <name> [<description>]`; see [descriptions](#group-descriptions) and the [submission form](#submission-form). Blank lines and text from `#` to the end of a line are ignored, except inside a description and on a `describe` line, which takes no comment; each group may appear on one line only, or on one `moderate` and one `describe` line. Every line is checked against the catalogue first; if any fails, nothing changes and every failing line is named with its line number. Prints the number of changes by kind. A batch must fit one control request (8 MiB). A batch that removes a group asks first on the controlling terminal, naming the groups ([confirmations](#confirmations)). |
| `group control list [--limit <n>] [--output json]` | Print a count line, `pending: <n> of at most <limit>` (with `, listing the first <n>` when `--limit` cuts the list), then the pending proposals, oldest first, but [newgroups for groups that are not carried](#newgroups-for-new-groups) last, one per line: Message-ID, a tab, the command, the group, and `moderated` for a moderated `newgroup`, a tab, the state of its [signature](#signatures), then a tab and the description a `newgroup` brings, if it brings one ([from control messages](#descriptions-from-control-messages)). A `checkgroups` line has its scope in place of the group, then `#<serial>` if it has one, and `(new to this site: <hierarchies>)` when the site carries no group in one of its scope hierarchies. Then one line `applied checkgroups <scope> #<serial> signed <time>` per scope with an [applied](#applied-serials) `checkgroups`, without the serial or the time that is not known, whatever the `--limit`. At most one is pending per command and group, or per scope for `checkgroups`; a newer one replaces the older, unless that has a [better signature](#signatures). The limit is `GONN_MAX_PENDING_CONTROLS` ([environment](environment.md#control-messages)). |
| `group control approve [--applied] <message-id>` | Apply a `newgroup` or `rmgroup` proposal to the catalogue and dismiss it. An approved `newgroup` sets the group's moderation and, if it brings one, its description, also for a group already carried; without one, a carried group keeps its description. A group that stays moderated keeps its [submission form](#submission-form). A `checkgroups` is refused: its [script](#the-checkgroups-script) makes the changes. With `--applied`, which the script uses as its last command, record the serial of a `checkgroups` as [applied](#applied-serials) and dismiss it, **changing no group**. |
| `group control ignore <message-id>` | Dismiss a proposal. Records no serial for a `checkgroups`. |
| `group control checkgroups <message-id>` | Print the [checkgroups script](#the-checkgroups-script) for a pending `checkgroups` to stdout. Changes nothing. |
| `group control forget <scope>...` | Forget the [applied](#applied-serials) `checkgroups` of a scope, its serial and when it was signed, and print them. Changes no group. The scope is the one `group control list` shows, its hierarchies in any order; quote `'!de.alt'` in the shell. Fails if nothing is recorded for exactly that scope. |
| `group control key list [--output json]` | List the [keys](site-directory.md#the-keys-of-control-messages) that sign control messages, one per line, separated by tabs: fingerprint, `on` or `off`, group patterns, type, date and user IDs, and `revoked` or `expired` if the key is. |
| `group control key import <file> --pattern <patterns> [--yes]` | Add the public key in the file, or in standard input for `-`, for the groups in `<patterns>`, and switch it on. Shows the key and asks first on a terminal. Refuses a file with a secret key, no key or several keys, a key that is there already, and patterns that select nothing or are `*`. |
| `group control key pattern <key> <patterns>` | Change the groups a key is good for. In these commands, `<key>` is the fingerprint, or at least eight digits from its start or end. |
| `group control key enable <key>` | Switch a key on. |
| `group control key disable <key>` | Switch a key off, but keep it. |
| `group control key remove <key> [--yes]` | Remove a key. Asks first on a terminal. |
| `group control key defaults` | Install the keys of the Big 8 and of `de.*` that are not there, switched on, as `init` does. A key that is there keeps its patterns and state. |
| `group junk add <pattern>...` | Put group patterns on [the junk list](#the-junk-list). |
| `group junk remove <pattern>...` | Take patterns off the junk list. |
| `group junk list [--as-subscription] [--output json]` | List the patterns, one per line, or print them as [exclusions for a subscription](#the-junk-list). |
| `group unknown list [--all] [--output json]` | List the [unknown groups](#unknown-groups) that gonn proposes, with the default decision and its reason. With `--all`, list all that it knows of. |
| `group unknown review` | Go through the proposals on a terminal and [decide on each](#deciding-on-unknown-groups). Refuses without a terminal. |
| `group unknown create <group>... [--moderated] [--yes]` | Create unknown groups, all or none, with the moderation and description of the `newgroup` that waits. `--moderated` or `--moderated=false` says the moderation for all of them. Without it, and if no `newgroup` waits, asks on a terminal about a group with nothing but approved articles. |
| `group unknown create --like <group> [--yes]` | Create the group and all other proposals in its hierarchy, all or none. Shows them and asks first on a terminal. |
| `group unknown junk <group>... [--hierarchy]` | Put unknown groups, or with `--hierarchy` their whole hierarchies, on [the junk list](#the-junk-list), and dismiss the `newgroup` messages that wait for them. |
| `group junk enable [--size <size>] [--yes]` | Set `articles.junk` to `true`, and first make a buffer if [`junk`](#the-group-junk) has none. Says how much space that takes and asks first on a terminal. |
| `group junk disable` | Set `articles.junk` to `false`. Keeps the buffer, and prints the commands that delete it. |

### The group `junk`

With `junk` on, gonn keeps [articles for unknown groups](nntp-responses.md#articles-for-unknown-groups) instead of rejecting them. A new site has it on. A site from before has it off until you run `gonn group junk enable`:

```console
$ gonn group junk enable
Make a buffer of 256 MiB on the disk for articles of unknown groups? [y/N] y
made buffer junk of 256 MiB
updated articles.junk
```

`--size` gives the size of a new buffer; the default is 256 MiB. The buffer is made at once, without `storage sync`, in the metabuf `junk`. It is called `junk` too, or `junk-2` and so on while a retired buffer still has that name. If the metabuf has an active buffer already, `enable` uses it, asks nothing, and new articles overwrite what is in it. A `--size` other than the size that is there is then an error.

`enable` changes nothing, and says why, if

- the site carries a group called `junk`,
- a storage rule uses the metabuf `junk`,
- it has to make a buffer, and other storage changes are staged,
- it has to make a buffer, and the disk has too little room for it above [`disk.min-free`](site-yaml.md#runtime-settings),
- the setting cannot be saved. The new buffer is removed again.

`disable` takes effect at once, too:

```console
$ gonn group junk disable
updated articles.junk
kept buffer junk of 256 MiB; to delete it and its articles:
  gonn storage buffer retire junk
  gonn storage buffer drain junk
  gonn storage buffer remove junk
```

If a serve flag or variable sets `articles.junk`, both commands change only `site.yaml`, and the output names the flag or variable, as with `config set`. `enable` still makes the buffer.

### Unknown groups

gonn counts the articles that name no carried group, for each group that they name. `group unknown list` shows the groups that it proposes. A group is a proposal if a [`newgroup` for it waits](#newgroups-for-new-groups), or once 3 articles of 2 different authors named it. Nothing happens to a group until you decide.

```console
$ gonn group unknown list
proposals: 2
alt.example.new
  default: create, since a newgroup waits for review
  newgroup: <ng@example.org> unmoderated, unsigned
  description: An example
  articles: 4, approved: 0, authors: 3
  first: 2026-12-20T09:14:02Z, last: 2026-12-28T17:40:11Z
  peers: upstream
  last article: <a1@example.net> Hello
odd.group
  default: junk all of odd, since the site carries no group in odd
  articles: 3, approved: 3, authors: 2
  moderation: the group may be moderated, since all articles are approved
  first: 2026-12-27T08:00:00Z, last: 2026-12-28T09:30:00Z
  peers: upstream
  last article: <o3@example.net> Odd
```

`approved` counts the articles with an `Approved` header. gonn tells at most 16 authors apart, and then says `16 or more`. The default is that of the first row that fits:

| The group | Default |
|---|---|
| is in the pattern of a [key](site-directory.md#the-keys-of-control-messages) that is on | `junk`, this group only. The signed list of the hierarchy says which groups exist, so a `newgroup` without a good signature is likely forged |
| has the name of a carried group but for case or one letter | `junk`, this group only, since that is likely an error. A different digit does not count |
| has a `newgroup` that waits | `create` |
| is in a hierarchy in which the site carries a group | `create` |
| is in another hierarchy | `junk` for the whole hierarchy |

The hierarchy is the first part of the name. `--all` also lists the groups that are no proposals yet. A group that the site carries, however it came, and one on [the junk list](#the-junk-list) are not listed.

gonn counts at most 10,000 groups, of which at most 9,000 are proposals. When all places are taken, a new group takes the place of the one with the fewest articles, and of these the one that was quiet for longest: a group that is no proposal, or, for a new proposal, a proposal. So there is always room for a new group, and a name that is no proposal never pushes one out. A group without an article for 90 days goes too.

### Deciding on unknown groups

`group unknown review` shows each proposal as `group unknown list` does, and asks:

```console
$ gonn group unknown review

1 of 2: alt.example.new
  default: create, since a newgroup waits for review
  newgroup: <ng@example.org> unmoderated, unsigned
  description: An example
c create, a create all like it, j junk, h junk all of alt, l later, q quit [c]:
created alt.example.new
```

Return takes the default, in brackets. Each answer takes effect at once. `q`, Ctrl-D or Ctrl-C ends the review and keeps what was decided.

| Answer | Command | What happens |
|---|---|---|
| `c` | `group unknown create` | gonn creates the group with the moderation and description of the `newgroup` that waits, and takes that off the review list. Otherwise the group is unmoderated and has no description |
| `a` | `group unknown create --like` | The same for the group and all other proposals in its hierarchy. gonn shows the names and asks once. A group with nothing but approved articles is then moderated. Not in a hierarchy with a [key](site-directory.md#the-keys-of-control-messages) that is on |
| `j` | `group unknown junk` | The group goes on [the junk list](#the-junk-list). A `newgroup` that waits for it is dismissed |
| `h` | `group unknown junk --hierarchy` | The same for the whole hierarchy, such as `odd.*`, and for a group `odd` that the site does not carry. If that is not the default, the review says how many proposals it covers, and asks once more. It does not offer it in a hierarchy with a key that is on |
| `l` | | Nothing. The group comes up the next time |

If all articles of a group are approved and no `newgroup` waits, the group may be moderated. The review asks, and `create` does on a terminal. In a script, `create` then needs `--moderated` or `--moderated=false`.

Each decision looks at what is true at that moment:

- A group that the site carries meanwhile is named and left as it is.
- `create` and `junk` also take a group that is no proposal. `create` refuses one that gonn has never seen, and one on the junk list: use `group add` for these.
- If the groups or their `newgroup` messages have changed since the question, nothing is created. More articles are no change.

`create` changes all the groups or none. Readers see the new groups at once. Articles that arrive from then on go to the new group. Those in `junk` stay there.

### Newgroups for new groups

A `newgroup` for a group that the site does not carry goes on the review list, also if its article names no carried group, unless its signature is bad. `group control approve` and `group unknown create` create the group. `group control ignore` and `group unknown junk` dismiss the message. If the group comes to be carried in another way, the message goes by itself, unless it has a good signature.

Anybody can send such messages. So those without a good signature come after all others on the list. When the list is full, one of them goes for each new message about a carried group: first one for a hierarchy that the site does not carry, and of these the last that came. It also goes for a `newgroup` in a hierarchy that the site carries. Otherwise what waits stays, and the new message is not listed. So a flood of invented groups does not push out what came before it. A group that is not listed for that reason can still become a proposal by its articles.

### The junk list

The junk list has the unknown groups that you decided against, as [group patterns](../handbook/07-groups.md#group-patterns):

- An article whose groups are all on the list is rejected, as with `junk` off. gonn does not count it for its groups, and does not propose them.
- If an article also names an unknown group that is not on the list, it goes to `junk`, and counts for that group only.
- A `newgroup` for a group on the list is rejected, or, if the article also names a carried group, filed but not listed for review. A [genuine](#genuine-messages) one creates the group.
- The list never affects a group that the site carries. `group add` creates a group in spite of the list.

```console
$ gonn group junk add 'alt.example.*' sci.odd
added alt.example.*
added sci.odd
unknown groups no longer counted: 12
carried groups that match and stay as they are: 1, such as alt.example.good
```

`add` and `remove` take one or more patterns, also with commas between them, and do all or nothing. A pattern with `!` is an exception, such as `'!alt.example.fine'`. The pattern with the most components counts. `*` covers every group that the site does not carry. Articles that are in `junk` already stay there until the buffer wraps. `add` also dismisses each `newgroup` that waits for a group that the list now has.

`remove` takes the patterns as `list` shows them. Articles that arrive from then on count again for the groups.

The list does not save the transfer: the peer still sends the articles. Only its subscription does. `list --as-subscription` prints what to put at the end of that:

```console
$ gonn group junk list --as-subscription
!alt.example.*,!sci.odd,alt.example.good
```

The line works in `gonn peer subscription` at a peer that runs gonn, and in the `newsfeeds` file of INN. Carried groups that an exclusion covers are named at the end, or the peer would stop sending them. So are exceptions. Leave out those that you do not want from this peer.

The list is in [`junk-groups.txt`](site-directory.md#the-junk-list). If somebody changed the file since gonn read it, `add` and `remove` change nothing and ask for a `gonn reload`.

### Submission form

The submission form of a moderated group says how readers' posts are mailed to its moderator (RFC 5537 §3.5.1):

- `wrapped`, the default: a mail from `mail.from` with the whole post as its body, as `application/news-transmission; usage=moderate` in base64. Every byte of the post arrives as it was. The subject is `Post to <group>: <subject of the post>`.
- `plain`: the post itself becomes the mail, with its `Message-ID`, but from the site: `From` is `"<poster> via <path-identity>" <mail.from>`, and the post's `From` is in `X-Original-From`. The post's own `From`, `Reply-To` and `X-Original-From` are replaced; no other line is changed, and a `To` with the moderator's address is added if the post has none.

Both forms have `Reply-To` with the post's `Reply-To` if it is one field that parses, else its `From`. gonn writes these fields from the parsed addresses, quoted or encoded (RFC 2047) as needed, so nothing else of the post's header gets into them. `mail.from` is also the envelope sender.

In both forms the mail goes to the address from the [moderators list](#gonn-moderators) and nobody else. A `To`, `Cc`, `Bcc` or `Resent-To` in the post adds no recipient. [Posts to moderated groups](nntp-responses.md#posts-to-moderated-groups) has the rest.

| To | Use | In `group apply` |
|---|---|---|
| Add a group with plain mail | `group add <name> --moderated --submission plain` | `add <name> moderated:plain [<description>]` |
| Change a group to plain mail | `group moderate <name> true --submission plain` | `moderate <name> true plain` |
| Change it back | `group moderate <name> true --submission wrapped` | `moderate <name> true wrapped` |

`moderate <name> true` without a form keeps the one the group has, and so do `group describe`, an approved `newgroup` and a `checkgroups` script. A group that stops being moderated loses its form; moderated again, it starts as `wrapped`. A form for an unmoderated group is refused.

On an `add` line, `moderated` alone means wrapped. `moderated:wrapped` says the same. Any other word that starts with `moderated:` is refused; a description that starts so needs a flag before it.

### Group descriptions

A carried group may have a description, kept in `groups.yaml` and shown by `LIST NEWSGROUPS` with ` (Moderated)` added for a moderated group. A description follows RFC 5537 §4.2: words of visible characters and bytes from 127 to 255, separated by spaces or TABs, with no blank at either end, at most 512 bytes, and without `(Moderated)`. `group add`, `group describe`, `group apply` and `reload` refuse any other, naming the group, and change nothing.

On a `group apply` line, the description is the rest of the line after the name, and after the flag (`moderated`, `moderated:plain`, `moderated:wrapped` or `unmoderated`) on an `add` line, without the blanks around it. A `#` inside it is text (`add comp.lang.csharp The C# language`), so a comment cannot follow a description, and a description cannot start with `#`: on an `add` line such text is a comment, and a `describe` line with it is refused. `group add --description` and `group describe` take one. A description that starts with the word `moderated`, `moderated:plain` or `unmoderated` needs the flag before it: `add local.test unmoderated moderated by nobody`. One that starts with `plain` needs nothing special: `add local.test moderated plain text only` adds a group with wrapped submissions and the description `plain text only`.

The control request is JSON, so `group add --description`, `group describe` and `group apply` refuse a description that is not UTF-8. A YAML file is UTF-8 too, so gonn writes such a description, which a `newgroup` may bring, as `description: !!binary <base64>`; to set one by hand, write it that way in `groups.yaml` and run `reload`. gonn passes the bytes on unchanged (RFC 3977 §7.6.6).

### Descriptions from control messages

A `newgroup` takes its description from a newsgroups line (RFC 5537 §5.2.1 and §4.2): the group name, TABs or spaces, the description, and ` (Moderated)` at the end for a moderated group. The line comes from the `application/news-groupinfo` entity, the whole body or a part of a `multipart/mixed` body, after an optional `For your newsgroups file:` line. Without such an entity, it is the line after `For your newsgroups file:` anywhere in the body. If the MIME structure or the encoding cannot be read, gonn logs `newgroup MIME body not read` and looks for that line too. A `base64` or `quoted-printable` transfer encoding is undone; the charset is not converted, and the bytes are kept.

The description is used only when the line names the group of the Control header, its ` (Moderated)` flag agrees with the header's `moderated`, and it follows the rules above. Otherwise gonn logs `newgroup description not used` with the reason, and the `newgroup` is handled as one without a description. A `newgroup` for a group carried with the same moderation is listed only when it brings a description that differs from the group's.

A `checkgroups` line's description is used under the same rules. One that breaks them is dropped, the group stays listed, and gonn logs `checkgroups descriptions not used` with their count. The descriptions are stored with the pending entry and count towards `GONN_MAX_PENDING_CHECKGROUPS_BYTES`.

### Signatures

gonn checks the signature of a control message before it lists it. If the article names a carried group, it is accepted, filed and relayed whatever the check finds. If it names none, it is accepted only with a good signature, and otherwise [rejected or filed in `junk`](nntp-responses.md#control-messages-for-groups-not-carried); then only a `newgroup` for a group that is not carried is [listed](#newgroups-for-new-groups). A message with a good signature [takes effect at once](#genuine-messages). `group control list` shows one of these states for the others, with the reason or the key after a colon, and the [checkgroups script](#the-checkgroups-script) has it in its header:

| State | Meaning |
|---|---|
| `good signature` | Signed with a [key](site-directory.md#the-keys-of-control-messages) that is on, for groups that the key is good for. It [could not be applied](#genuine-messages), and the reason says why |
| `key switched off`, `wrong hierarchy` | A good signature, but the key is off, or is not for all the groups. For a `checkgroups` it must be good for the whole scope |
| `unknown key` | The site does not have the key |
| `cannot be checked` | The signature could not be judged; the reason says why |
| `unsigned` | No signature |
| `not checked` | Listed by a gonn that did not check signatures |

A message with a bad signature is not listed. gonn logs `group control message with a bad signature, not listed`, or, if the article names no carried group, a line with the level `DEBUG`.

At most one message waits for each command and group, or scope. A newer one takes the place only if its signature is as good or better, in the order of the table: `unknown key` and `cannot be checked` count the same, and so do `unsigned` and `not checked`. A better signature always takes the place, also from a `checkgroups` with a higher serial. So a stranger cannot push out a signed message. gonn logs `group control message not listed, one with a better signature waits`, with the level `DEBUG` if the article names no carried group.

### Genuine messages

A message with a good signature takes effect before the peer has its reply, as if you had approved it. A `newgroup` creates the group or changes its moderation and description, an `rmgroup` removes it, and a `checkgroups` makes the changes that [its script](#the-checkgroups-script) would make, **removals included**. `groups.yaml` is written once. New groups get the message's `Sender`, else its `From`, as their creator. gonn asks the keys once more right before the change, so a message has no effect if its key was switched off meanwhile.

gonn logs one line for each message, with up to 20 names in each list, and only their number if there are more. The line is a warning if a `checkgroups` removes 10 groups or more, or more than half of those carried in its scope:

```text
INFO genuine group control message applied command=newgroup group=de.comp.test added=de.comp.test message-id=<ng@example.org> key=5BB05288BF55194F667DC2AE16262825
WARN genuine group control message applied, it removed many groups command=checkgroups scope=de added=3 changed=de.test removed=41 message-id=<cg@example.org> key=5BB05288BF55194F667DC2AE16262825
```

If the key is past its expiry date, the message takes effect all the same, and gonn logs the warning `group control message signed with a key past its expiry date, which is used all the same`, with the key. Look then whether the hierarchy has published a new key.

**Older messages have no effect.** gonn remembers when the last message applied was signed, for each group and for each scope. The time is the one in the signature, not the `Date`. A message that changed nothing counts too, and so does a signed one that you approved.

| Message | Has no effect if |
|---|---|
| `newgroup`, `rmgroup` | another one for the group, or a `checkgroups` whose scope has the group, was signed at the same time or later |
| `checkgroups` | one for the same scope was signed at the same time or later, or has a higher [serial](#applied-serials), or has one while this has none |
| `checkgroups`, for single groups | a `newgroup`, an `rmgroup`, or a `checkgroups` of another scope with the group, was signed at the same time or later. The other groups are brought in line |

So the order in which messages arrive does not matter. gonn logs `genuine group control message not applied, a newer one was`. Your own `group` commands are not remembered: the next, newer message can undo them, but an old one that comes again cannot.

A message that takes effect also takes away the pending ones for the same group or scope that are older, and those that would change nothing any more. Its log line names them as `no-longer-pending`.

A genuine message is left for review, with the reason, if

- it was signed more than 24 hours ahead, as it would hold back all others until then;
- it was signed longer ago than `articles.history-window`, although its article has a newer date;
- it is a `checkgroups` that lists no group;
- `Content-Type` or `Content-Transfer-Encoding` is not signed, and without the unsigned ones the body gives another description or other groups, or can or cannot be read. The reason names the headers;
- the serial of the last applied `checkgroups` cannot be read from `metadata.sqlite`;
- `groups.yaml` cannot be written, or has changes that you have not loaded with `gonn reload` yet.

Groups outside the pattern of the key, the control groups and a group called `junk` are never changed.

### Pending `checkgroups`

A `checkgroups` control message (RFC 5537 §5.2.3, `Control: checkgroups [scope…] [#serial]`) from a feed is admitted like a `newgroup`: it must be in a carried group or have a [good signature](#signatures). It becomes pending for its scope:

- The scope is the hierarchies the Control header names, with `!<hierarchy>` excluding one. Without them, it is the top-level hierarchies of the listed groups. A group is inside the scope if its name equals a scope hierarchy or starts with it followed by a dot, and is not inside an excluded one. One entry is pending per scope; a header naming several hierarchies makes one entry for that set.
- Between messages with [signatures](#signatures) of the same worth, a higher serial replaces the pending entry for the scope; an equal or lower one is ignored. Serials may have any number of digits and are compared as numbers, leading zeros aside. One without a serial never replaces one with a serial (RFC 5537 §5.2.3). When the pending entry has no serial, a later `Date` replaces it and an equal or earlier one is ignored.
- A body over `GONN_CHECKGROUPS_MAX_BYTES` (1 MiB) or `GONN_CHECKGROUPS_MAX_LINES` (20,000) is not listed, nor is a Control header with an invalid scope or serial, nor one that leaves no scope.
- The body is the `application/news-checkgroups` entity (RFC 5537 §4.3), the whole body or a part of a `multipart/mixed` body, with its transfer encoding undone. A body without MIME structure, or of another type, is read whole. A `multipart/mixed` body without such a part is not listed. Malformed `Content-Type` parameters are ignored unless the type is multipart.
- A `checkgroups` that cannot be read, because of its MIME structure, transfer encoding, scope or serial, is not listed, and gonn logs `checkgroups not read, not listed` with its Message-ID and the reason. One over the limits is not logged.
- Each body line is a group name, blanks and a description. A line ending in ` (Moderated)` lists a moderated group. The description is stored ([from control messages](#descriptions-from-control-messages)). Lines whose name breaks the group-name rules, that repeat a group, or whose group is outside the scope are skipped and counted.
- It is listed even when it would change nothing; the script then holds no change lines.
- The stored group lists of all pending `checkgroups` are capped at `GONN_MAX_PENDING_CHECKGROUPS_BYTES` (64 MiB) together. Past it, a `checkgroups` is not listed, as with a full list ([environment](environment.md#control-messages)).

### Applied serials

When a `checkgroups` with a serial is recorded as applied (`group control approve --applied`, the last command of its script), gonn records the scope and the serial in `metadata.sqlite`, and when the message was signed if it had a good signature. It does the same when a [genuine](#genuine-messages) one takes effect. A later `checkgroups` for the same scope with a smaller serial, or without one, is not listed (RFC 5537 §5.2.3). gonn files and relays the article and logs, with `serial=none` for one without a serial:

```text
INFO checkgroups older than the applied one, not listed message-id=<cg-old@example.net> scope=de.comp serial=2026110101 applied-serial=2026120101
```

One with an equal or larger serial is listed under the rules above. The scope must be the same set of hierarchies and exclusions: a serial applied for `de` does not hold back a `checkgroups` for `de.comp`. `group control ignore` records nothing, and neither does `--applied` for a `checkgroups` without a serial and a good signature. `group control list` shows the recorded serials.

Applying a `checkgroups` with a larger serial replaces the recorded one. If you applied one with a wrong, too large serial, or a hierarchy's maintainer starts again at a smaller number, the hierarchy's messages are not listed any more, and the `INFO` line is the only sign. `group control forget` removes the serial:

```console
$ gonn group control forget --site /var/lib/gonn de.comp
forgot checkgroups de.comp #2026120101
```

From then on, any `checkgroups` for the scope is listed, replays of old ones too, until you apply one with a serial. Messages that arrived while the serial held them back are not listed afterwards: wait for the next one, or make the changes with `group apply`.

### The checkgroups script

`group control checkgroups <message-id>` prints a POSIX shell script. Review it, edit the change lines if you want, and run it with `sh`:

```sh
gonn --site /var/lib/gonn group control checkgroups '<cg-de.comp-2026120101@example.org>' > de.comp.sh
sh de.comp.sh
```

The script, for a site that carries `de.comp.lang.go` (with the description the message gives), `de.comp.lang.c` (unmoderated, without a description), `de.comp.os.os2` and `de.rec.misc`:

```sh
set -eu
SITE=${GONN_SITE:-'/var/lib/gonn'}
GONN=${GONN:-'/usr/local/bin/gonn'}

# gonn checkgroups script: brings the carried groups inside the scope in line
# with the message. Edit the change lines between <<'EOF' and EOF as needed,
# then run it with sh. The last command records the serial as applied
# and dismisses the pending entry.
#
# Scope: de.comp
# Serial: 2026120101
# Date: Tue, 01 Dec 2026 06:00:00 +0000
# Sender: de.admin <moderator@example.org>
# Signature: good signature: key 5BB05288BF55194F667DC2AE16262825
# Message-ID: <cg-de.comp-2026120101@example.org>
# Skipped lines: 1 (invalid group names, repeats, or groups outside the scope)
# Changes: 1 to add, 1 to remove, 1 to re-moderate, 1 to describe

"$GONN" group apply --site "$SITE" <<'EOF'
add de.comp.os.linux unmoderated Linux.
remove de.comp.os.os2
moderate de.comp.lang.c true
describe de.comp.lang.c Die Programmiersprache C.
EOF
"$GONN" group control approve --applied --site "$SITE" '<cg-de.comp-2026120101@example.org>'
```

- `SITE` is the daemon's site directory as an absolute path, and `GONN` the absolute path of the running daemon's binary. Set `GONN_SITE` or `GONN` in the environment to use others.
- The header gives the scope, the serial (`none` without one), the article's `Date`, the sender (`Sender`, else `From`), the Message-ID, the number of skipped lines, and the counts to add, remove, re-moderate and describe. When the site carries no group in a scope hierarchy, a `# WARNING: this site carries no group in <hierarchies>` line says that the script adds the whole hierarchy. Control characters in these values are printed as `?`.
- The heredoc holds one [`group apply`](#gonn-group) line per difference inside the scope: `add` for a listed group not carried, with its flag and description, `remove` for every carried group inside the scope the message does not list (whether it has articles or not), `moderate` where the moderation differs, and `describe` where the message gives a description that differs from the group's. A listed group without a description keeps its own. No line names a [submission form](#submission-form): a group that stays moderated keeps its own, and an added one is wrapped. Groups outside the scope are never named. Its delimiter is quoted, so nothing in it expands, and only names that pass the group-name rules and descriptions that pass the description rules enter it.
- `group apply` cannot take a description that is not UTF-8, or one that starts with `#`. Such a description is left out: the `add` line goes without it and the `describe` line is dropped, and a `# Descriptions left out, not UTF-8 or starting with #:` line names the groups. Set those by hand in `groups.yaml`, or the ones starting with `#` with `group describe` ([descriptions](#group-descriptions)).
- Every value on a command line is single-quoted. With `set -eu`, a failing `group apply` (for example because the catalogue changed since the script was printed) stops the script before the entry is dismissed, and nothing is applied.
- The last command records the serial, if there is one, as [applied](#applied-serials) and dismisses the pending entry. Removing a line from the heredoc leaves that group as it is.

## `gonn storage`

Changes to buffers, metabufs, and rules are staged in `storage-proposed.yaml` and take effect with `storage sync`. Retiring, draining, and removing buffers act at once. See [chapter 6](../handbook/06-storage.md).

| Command | Does |
|---|---|
| `storage metabuf add <name>` | Stage an empty metabuf. |
| `storage metabuf remove <name>` | Stage the removal of a metabuf that has no members and that no rule names. |
| `storage buffer add <name> --size <size> [--metabuf <m>]` | Stage a new buffer as a member of metabuf `<m>`, which must exist in the staged configuration. Without `--metabuf`, it joins the metabuf of its own name, staged too if needed. Size in `KiB`, `MiB`, or `GiB`. |
| `storage buffer list [--output json]` | List buffers grouped by metabuf: metabuf, member, capacity, write state, retained articles. |
| `storage buffer list <name> [--output json]` | List a buffer's retained articles: Message-ID, posting date, posting cutoff. |
| `storage buffer retire <name>` | Close a buffer to new writes and take it out of its metabuf's rotation. Refused for the last active member of a metabuf a rule names. |
| `storage buffer drain <name> [--yes]` | Make every article in the buffer unavailable at once, clear their references, and print how many. Works on active buffers too; on a terminal it asks first, naming the buffer's write state and retained articles. |
| `storage buffer remove <name> [--yes]` | Delete a retired buffer that no article refers to. Asks first on a terminal. |
| `storage buffer remove --automatic <name>` | As above if ready; otherwise mark it to be deleted as soon as it is. |
| `storage buffer cleanup` | Delete every ready retired buffer, and report those kept. |
| `storage rule set <name> --groups <patterns> --to <metabuf\|trash> [--before <rule>]` | Stage a new or changed rule. New rules go before the final catch-all unless `--before` is given. |
| `storage rule remove <name>` | Stage the removal of a rule. |
| `storage rule list` | Show active rules and staged changes. |
| `storage expire` | Run expiry now and print what it cleared: body references, whole weeks of history, queued deliveries and ownership records ([chapter 12](../handbook/12-maintenance.md)). |
| `storage check` | Check every page of `metadata.sqlite` (`PRAGMA quick_check`), then the checksum of every block in the tables of the article store (`articles.pebble`), and print the time each took. Damage is reported, and fails the store: admission stops until a restart. The log and the manifest of the article store are checked at every start, not here ([details](environment.md#checking-the-stores-at-start)). |
| `storage sync` | Create staged buffers, then activate the staged configuration. New members of a metabuf in use go after its current member and become current. |

## `gonn search`

gonn keeps a file of all subjects and authors, the [header file](site-directory.md#files), and searches read it. It is made from the stored articles, so it can be deleted and made again at any time. The setting is [`search.enabled`](site-yaml.md).

| Command | Does |
|---|---|
| `search status [--output json]` | Show the state of the header file, its size and lag, and the searches since the daemon started. |
| `search enable` | Set `search.enabled` to `true`, as `config set` does. gonn then makes the file beside its other work. |
| `search disable [--yes]` | Set `search.enabled` to `false`, as `config set` does. gonn then deletes the file. [Asks first](#confirmations) on a terminal. |
| `search rebuild` | Make the file again beside other work. Searches use the old file until the new one is complete and takes its place. Returns at once; `search status` shows how far the new file is. Fails if search is off or the disk has [no room for both](#a-second-header-file). It goes on even if the old file can no longer be written. The old file stays if it is complete and the new one lacks more articles that cannot be read. gonn makes a damaged file again by itself, but at most once a day. |

If a serve flag or variable sets `search.enabled`, `enable` and `disable` change only `site.yaml`, and the output names the flag or variable, as with `config set`.

```console
$ gonn search status
search: on
state: following
complete: yes
rows: 5000
size bytes: 262144
segments: 1
oldest arrived: 2026-12-29T18:44:27Z
newest arrived: 2026-12-29T18:44:27Z
behind articles: 0
lag: 0s
damaged blocks: 0
missing segments: 0
unreadable articles: 0
rebuild: none
searches ok: 0
searches failed: 0
searches aborted: 0
search p50: none
search p99: none
thread lookups ok: 0
thread lookups failed: 0
thread lookups aborted: 0
thread lookup p50: none
thread lookup p99: none
```

| Line | Meaning |
|---|---|
| `search` | `on` or `off`, the setting in use |
| `state` | `off`; `rebuilding`: there is no complete file yet, and older articles are still being added, the oldest first; `following`: the file has all but the latest articles; `paused`: the disk is too full, or has [no room for the file](#room-for-the-first-file); `failed`: the last try failed, and gonn tries again. After `paused` and `failed` follows `; reason: <reason>`, and after `rebuilding` if gonn deleted the last file, for instance because it was from another version. |
| `complete` | Whether the file has all articles but the latest. `no` also while new articles cannot be added to it. A file that is not complete is not used for searches. |
| `rows`, `size bytes`, `segments` | The size of the file. Articles that are cancelled or overwritten keep their rows for a while. The newest rows, about 2,000, are only in memory and not in the bytes. |
| `oldest arrived`, `newest arrived` | When the first and the last article in the file arrived |
| `behind articles` | Articles filed since the last one the file has. Rejected ones count too. |
| `lag` | How long ago the first of those arrived. A second or so is normal. In the state `rebuilding` it is the age of the article gonn has reached, which can be weeks. |
| `damaged blocks`, `missing segments` | Parts of the file in which searches find nothing. If they stay above 0, use `search rebuild`. |
| `unreadable articles` | Articles the file lacks because the disk failed to read them. gonn tries for a minute, then goes on without them. A rebuild tries them again. |
| `rebuild` | `running` while a new file is made beside the one in use, else `none`. All lines above are about the file in use. |
| `rebuild started`, `rebuild rows`, `rebuild size bytes` | When the new file was begun, and its size. Only while `rebuild` is `running`, as the next line. |
| `rebuild behind articles` | Articles the new file has yet to look at, rejected ones included. At 0 it takes the place of the old one. |
| `searches …`, `thread lookups …` | Questions to the file by [result](metrics.md#searches) |
| `search p50`, `p99`, `thread lookup p50`, `p99` | The time of those with the result `ok` |

`behind articles` and `lag` are `none` while search is off, and `unknown` with the error if the article store cannot be asked.

### Room for the first file

While there is no complete file, gonn asks before each step whether all that is missing fits above [`GONN_MIN_FREE`](environment.md#free-space). It reckons with 200 bytes for each missing article, more than most take, and the same again to stay free, at least 1 MiB and at most 128 MiB. Without that it does not go on, and `state` is `paused` with the numbers. It looks again every second.

If others fill the disk meanwhile, gonn deletes the unfinished file and waits an hour before it begins again; `search rebuild` begins at once. A file that lacks less than a tenth of its rows stays and waits.

### A second header file

While gonn makes the file again, the old and the new one are both on the disk. gonn begins only if the new one fits: as many bytes as the old one has and 128 MiB more must be free above [`GONN_MIN_FREE`](environment.md#free-space). If the space runs short later, gonn gives up the new file and keeps the old one, before it would have to stop taking articles. A restart ends a rebuild too.

Without room for both, `search disable` deletes the old file, and `search enable` then makes a new one. Until that is complete, searches do without it. When gonn makes the file again only to be smaller, it does this by itself, if the new file then fits.

## `gonn peer`

See [chapter 8](../handbook/08-peers.md) and [chapter 9](../handbook/09-subscriptions.md).

| Command | Does |
|---|---|
| `peer list [--output json]` | List peers: name, then `inbound`, `outbound`, `inbound,outbound`, or `inactive`. A legacy peer has `legacy,` before that and, if it feeds you, a third column with the hosts, addresses and networks it connects from. The JSON form also has each peer's Path identities. |
| `peer status <peer> [--output json]` | The peer's Path identities, each direction's state and login, or `legacy` and the addresses, the open outbound connections and the largest number of them, queue size, transfers in progress. |
| `peer inbound set <peer> <username> [--password-file <file>] [--path-identity <name>]…` | Create the inbound agreement, or replace its login. `--path-identity` as for `peer outbound set`. |
| `peer inbound remove <peer> [--yes]` | Remove the inbound agreement, and its pause. Asks first on a terminal. |
| `peer outbound set <peer> <host:port> <username> [--password-file <file>] [--tls-mode implicit\|starttls] [--tls-ca <file>] [--tls-name <name>] [--connections <n>] [--path-identity <name>]…` | Create the outbound agreement, or change it. With only the peer and at least one option, as in `peer outbound set <peer> --connections 8`, the address, username and password stay as they are. TLS options left out keep their values; an empty value clears one. `--connections` is the largest number of connections to open to the peer, 1 to 16; a new agreement has 4, and leaving it out keeps the number. `--tls-ca` is relative to the site directory unless absolute. `--path-identity`, repeatable, replaces the peer's Path identities, lowercased; an empty value clears them, and leaving it out keeps them. |
| `peer outbound remove <peer> [--yes]` | Remove the outbound agreement, and its pause. Asks first on a terminal. |
| `peer legacy inbound set <peer> <host\|address\|network>... [--path-identity <name>]…` | Make the peer [legacy](#legacy-peers) and set where it connects from, in place of what was set before. `--path-identity` as for `peer outbound set`. |
| `peer legacy inbound remove <peer> [--yes]` | Remove the legacy inbound feed, and its pause. Asks first on a terminal. |
| `peer legacy outbound set <peer> <host[:port]> [--connections <n>] [--path-identity <name>]…` | Make the peer legacy and set where to feed it, on port 119 if none is given. With only the peer and at least one option, the host and port stay as they are. The options are as for `peer outbound set`. |
| `peer legacy outbound remove <peer> [--yes]` | Remove the legacy outbound feed, and its pause. The queue is kept. Asks first on a terminal. |
| `peer pause <peer> [inbound\|outbound\|all]` | Pause one direction, or both (the default), until `peer resume` or until the agreement is removed. Changing the agreement keeps the pause. An error for a direction without an agreement. |
| `peer resume <peer> [inbound\|outbound\|all]` | Resume. |
| `peer purge <peer> [--yes]` | Discard every article waiting for the peer, and keep the peer. Asks first on a terminal, with the count. |
| `peer remove <peer> [--yes]` | Remove the peer: drop it from the registry, end its sessions and transfers at once, delete its queue, and move `peers/<peer>/` to `peers/.removed/<peer>-<UTC time>/` as a backup. Asks first on a terminal, with the counts `peer status` shows; prints how many waiting articles it discarded. If the queue cannot be deleted, the peer is removed all the same, and the error names the file. The name can be used again, with an empty queue. |
| `peer subscription limit <peer> <patterns>` | Set the groups you allow the peer. |
| `peer subscription request <peer> <patterns>` | Set the groups the peer wants. |
| `peer subscription show <peer>` | Show limit, request, and the effective patterns. |
| `peer user add <peer> <username> [--password-file <file>]` | Create a management login for the peer's subscription. |
| `peer user list <peer>` | List the peer's management logins. |
| `peer user rotate <peer> <username> [--password-file <file>]` | Replace a management login's password. |
| `peer user remove <peer> <username>` | Delete a management login. |

Peer names: 1 to 128 lowercase letters, digits, `.`, `-`, `_`, starting with a letter or digit. A peer's Path identities are the names it puts in `Path`, such as INN's `pathhost`; without any, its name is its only one. gonn does not queue an article for a peer whose identity is in the article's `Path`, compared without case, except in the tail entry or after `.POSTED` (RFC 5537 section 3.6). Usernames: 1 to 255 printable ASCII characters without spaces or `:`, unique across all peers' inbound and management logins.

### Legacy peers

The feeds of a legacy peer run without TLS and without a login, in both directions. gonn knows the peer by its address. Anyone on the way can read and change such a feed, so use a login and TLS where the peer can. [Chapter 8](../handbook/08-peers.md#legacy-peers) has the steps, also for INN.

- The peer connects from host names, addresses or networks. A network is at most a /24 for IPv4 and a /64 for IPv6, and is written with its first address. Loopback, unspecified, multicast, link-local and broadcast addresses and `localhost` are refused.
- From these addresses, a session on a STARTTLS listener may feed at once. It may not read or log in without TLS. See [what it may do](nntp-responses.md#legacy-peers).
- An address belongs to one peer. An entry that overlaps one of another legacy peer is refused. If the DNS gives a name an address that is set for another peer, as an address or in a network, it stays with that peer. If it gives one address to names of two peers, it lets in neither. gonn logs a warning for both.
- A DNS answer with more than 32 addresses counts as a failed lookup.
- A peer has either logins for its feeds or legacy feeds. The commands refuse to mix them, and name the command that removes what is in the way. `peer inbound remove` and `peer outbound remove` do not remove a legacy feed. Without legacy feeds, a peer is no longer legacy.
- gonn never sends a login to a legacy peer, and ignores an offer of `STARTTLS`. If the peer asks for a login (`480`) or TLS (`483`), or takes no feed from your address (`502`), gonn logs `outbound connection failed` with that reason, keeps the articles in the queue and tries again.
- gonn logs `legacy peer: its feeds run without TLS and login` for each of them at start. [`gonn stats`](metrics.md#gonn-stats) and the series `gonn_legacy_peer` list them.
- A legacy peer can have management logins (`peer user`). They need HTTPS and a password as for any peer, and cannot feed.

## `gonn reader`

Reader accounts. See [chapter 10](../handbook/10-readers.md). These commands print nothing on success.

| Command | Does |
|---|---|
| `reader add <username> [--groups <patterns>] [--moderates <patterns>] [--password-file <file>]` | Create an account. Without `--groups`, it sees no groups; without `--moderates`, it moderates none. |
| `reader list [--output json]` | List accounts: name, `enabled` or `disabled`, patterns, then `moderates=<patterns>` for a moderator, and `posts-per-hour=<n>` and `moderated-posts-per-hour=<n>` for an account with its own [post limits](site-yaml.md#post-limits). |
| `reader groups <username> <patterns>` | Replace an account's patterns. |
| `reader moderates <username> <patterns>` | Replace the patterns of the moderated groups the account may post approved articles to; `''` clears them. They have the syntax of `reader groups` and apply at once. The account also needs access to the groups. See [`Approved` in posts](nntp-responses.md#approved-in-posts). |
| `reader limit <username> [--posts <n>] [--moderated-posts <n>]` | Set the account's own [post limits](site-yaml.md#post-limits): posts in an hour, and posts forwarded to moderators in an hour. `0` is no limit. A limit that is not given stays as it is. Applies at once, also to open sessions. |
| `reader limit <username> --reset` | Go back to the site's limits, `reader.posts-per-hour` and `reader.moderated-posts-per-hour`. |
| `reader rotate <username> [--password-file <file>]` | Replace the password. |
| `reader disable <username>` | Block logins, and end all sessions for good, also those on the web. An open session gets `480` at its next command that reads or posts, and closes. |
| `reader enable <username>` | Allow logins again. |
| `reader remove <username> [--yes]` | Delete the account, its post ownership and its [web reader database](site-directory.md#the-readers-databases). Asks first on a terminal. |

## `gonn moderators`

The moderators list says to which address a post to a moderated group goes. It is kept in the file [`nnrp/moderators`](site-directory.md#the-moderators-list) in the site directory, which describes its format; readers get it from `LIST MODERATORS` (RFC 6048 §2.4). A new site has none.

| Command | Does |
|---|---|
| `moderators show` | Print the list with its comments, or `no moderators list is set`. |
| `moderators set` | Replace the list with standard input, save it and apply it at once. An empty input sets an empty list. Refuses a list with an invalid line, with the line's number and the reason, and keeps the running one. Prints nothing on success. |
| `moderators clear` | Remove the list and its file; `LIST MODERATORS` then answers `503`. Prints nothing; clearing no list is no error. |
| `moderators address <group>` | Print the address the running list gives for a group. The group need not be carried or moderated, so you can check the list first. Fails if there is no list, if no line matches, or if the group's name makes the address too long. |

## `gonn motd`

The message of the day, which readers get from `LIST MOTD` (RFC 6048 §2.5). It is kept in [`nnrp/motd.txt`](site-directory.md#the-message-of-the-day) in the site directory. See [chapter 10](../handbook/10-readers.md#message-of-the-day).

| Command | Does |
|---|---|
| `motd show` | Print the message, or `no message of the day is set`. |
| `motd set [--file <file>]` | Replace the message with the contents of the file, or of standard input without `--file`. Saves `nnrp/motd.txt` and applies it at once; new reader sessions see it. An empty input sets an empty message. Refuses, with the reason and line, a message that is not UTF-8, has a control character other than TAB and line ends, or is over 64 KiB, and keeps the running one. Prints nothing on success. |
| `motd clear` | Remove the message and `nnrp/motd.txt`; `LIST MOTD` then answers `503`. Prints nothing; clearing no message is no error. |

## `gonn mail`

The mail server gonn submits to, set with the [`mail` keys](site-yaml.md#mail) of `site.yaml`.

| Command | Does |
|---|---|
| `mail check [--to <address>]` | Connect to `mail.server`, start TLS, verify the certificate and its name, and log in, with the settings in use. Without `--to` it sends nothing. With `--to` it also sends a short test message from `mail.from` to the address, and succeeds once the server has taken it. It may take as long as `mail.timeout`. |

```console
$ gonn mail check
logged in to mail.example.net:587 as gonn over verified TLS; nothing was sent
$ gonn mail check --to operator@example.net
logged in to mail.example.net:587 as gonn over verified TLS; the server took a test message to operator@example.net
```

A failure exits 1 and starts with the step that failed:

| The error starts with | Meaning |
|---|---|
| `mail is off` | `mail.server` is not set. |
| `wait for a free place to submit:` | Four other submissions ran for the whole of `mail.timeout`. |
| `connect to the mail server:` | No connection, no greeting, or the first `EHLO` refused. |
| `start TLS with the mail server:` | The server does not offer `STARTTLS`, or its certificate is not valid for the name in `mail.server`. Nothing was sent, not even the password. |
| `log in to the mail server:` | Login refused, or the server does not offer `AUTH PLAIN`. Of the server's reply only the codes are shown, such as `535 5.7.8`, since some servers repeat the password. |
| `name the sender to the mail server:` | The server does not let this login send as `mail.from`. |
| `name the recipient to the mail server:` | The server refused the address given with `--to`. |
| `hand the message to the mail server:` | The server refused the message, or the connection ended. If it ended after the whole message was sent, the error adds `the server may have taken the message`. |

`out of time` after the step means that `mail.timeout` ran out there. A server that expects TLS from the first byte, as on port 465, gives `connect to the mail server: out of time`.

## Not provided

There is no command to import readers, to cancel a reader's post, to back up a site, or to set a log level. The [documentation index](../README.md#what-gonn-does-not-have) lists what else is missing, with what to do instead.

## See also

- [`site.yaml` reference](site-yaml.md)
- [Environment variable reference](environment.md)
- [Site directory reference](site-directory.md)
