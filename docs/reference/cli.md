# Command reference

Every `gonn` command and flag. `gonn <command> --help` prints the same usage lines.

## Global

```text
gonn [command] [--site <dir>] [--output text|json]
```

| Flag | Default | Meaning |
|---|---|---|
| `--site <dir>` | `$GONN_SITE`, else `.` | The site directory. Every command takes it. |
| `--output text\|json` | `text` | The form of the output. `json` works for `stats`, `peer list`, `peer status`, `storage buffer list`, `storage rule list`, `search status`, `spam status`, `spam list`, `spam show`, `spam test`, `spam rule list`, `spam rule try`, `reader list`, `group list`, `group show`, `group junk list`, `group unknown list`, `group control list`, `group control show`, `group control key list`, `group control key refresh`, `moderators show`, `motd show`, `admin list` and `admin log`; see [JSON output](json-output.md). Every other command refuses it with exit 2 before it does anything. |

The site directory comes from `--site`, else the `GONN_SITE` environment variable, else the current directory. An empty `GONN_SITE` counts as unset.

Commands other than `init`, `serve` and `version` talk to the running daemon through its control socket. Run them as the daemon user. They fail with `find the running site in <dir> (<source>): ...`, or `connect to the running site in ...` after an unclean stop, if the daemon is not running, naming the directory and where it came from: `from --site`, `from GONN_SITE`, or `the default`. They fail in the same way, without sending anything, if `.control-address` or the gonn at the socket belongs neither to you nor to root ([chapter 15](../handbook/15-security.md#the-control-socket)).

### Exit codes

Every command exits with one of these codes:

| Code | Meaning |
|---|---|
| 0 | Success. `gonn <command> --help`, and a command that only holds others run on its own (`gonn group`), print help and exit 0. |
| 1 | The operation failed, or the daemon refused it: an unknown group, a setting that does not validate, a full disk. |
| 2 | Usage error: an unknown command or flag, a bad flag value, a missing required flag, or the wrong number of arguments. Nothing ran. |
| 3 | The daemon is not running or cannot be reached: no `.control-address`, no control socket, a connection refused or timed out, or a daemon of another user. Nothing ran. |

The error goes to standard error after `gonn: `. A script can retry on 3, and treat 2 as a bug in itself.

### Confirmations

Commands that delete or discard something ask first when standard input is a terminal: `peer purge`, `peer remove`, `peer inbound remove`, `peer outbound remove`, `peer legacy inbound remove`, `peer legacy outbound remove`, `storage buffer drain`, `storage buffer remove`, `search disable`, `reader remove`, `group remove`, `group control key remove`, and `group apply` when its lines remove a group. `group control key import` asks too, after it has shown the key, `group control key refresh` asks about each new key, and `group junk enable`, `spam mode`, `spam rule add` and `spam rule set` when they have to make a buffer. `group unknown create --like` shows the groups that it creates and asks. The question says what goes, and ends in `[y/N]`:

```console
$ gonn peer remove downstream.example.com
Remove peer downstream.example.com, discard its 12 waiting articles and 0 in transfer, and move peers/downstream.example.com/ to peers/.removed/? [y/N] n
gonn: not confirmed; nothing changed
```

`peer purge` and `peer remove` ask the daemon for the count first, as `peer status` shows it; `storage buffer drain` asks for the buffer's retained articles, as `storage buffer list` shows them, and `search disable` for the rows of the header file. `group remove` asks it what removing the group does. `y` or `yes`, in any case, goes ahead; any other answer, an empty line or end of input changes nothing and exits 1.

- `--yes` skips the question.
- When standard input is not a terminal (a pipe, a file, `/dev/null`), the command goes ahead without asking, so scripts keep working.
- `group apply` reads its lines from standard input. It asks only when they are typed on a terminal, and then on that terminal, `/dev/tty`, after the last line. Lines from a pipe, a file or a heredoc, as in the [checkgroups script](../handbook/07-groups.md#the-checkgroups-script), never ask. `group control key import -` does the same with the key.

### Passwords and group patterns

Commands that read a password (`--password-file`) prompt without echo when the flag is absent and standard input is a terminal. With `--password-file <file>` they read the first line of the file; with `--password-file -`, the first line of standard input. Passwords are 1 to 1024 bytes of UTF-8 without NUL or line breaks.

Group patterns use the syntax in [chapter 7](../handbook/07-groups.md#group-patterns). Quote them in the shell.

## Site

| Command | Does |
|---|---|
| `gonn init [--storage <path>] [--tls-cert <file> --tls-key <file>]` | Create a site: `site.yaml`, a self-signed certificate for `localhost` (unless both `--tls` flags are given), the storage directory with a 1 GiB `default` buffer, a 256 MiB buffer for [`junk`](#the-group-junk) and a 64 MiB buffer for [`spam`](#the-group-spam), `storage.yaml`, the `peers` and `nnrp` directories, and the [keys](site-directory.md#the-keys-of-control-messages) that come with gonn, as `group control key defaults` installs them. `--storage` gives the storage directory, and `paths.storage` gets its absolute path; a relative one counts from the current directory. It must be missing or empty, an empty one keeps its mode, and the directory above it must exist. Without the flag it is `storage` in the site directory. Refuses an existing site. If `init` fails, it removes what it made. |
| `gonn serve [--<key> <value>]...` | Run the daemon in the foreground. Prints `gonn ready` when listening; logs to standard error. Stops cleanly on SIGTERM or SIGINT. Every [`site.yaml`](site-yaml.md) key outside `paths` has a flag named like the key, such as `--sync.interval 500ms` or `--articles.max-bytes 1048576`, which beats its variable and `site.yaml`, also after `reload` ([environment variables](environment.md)). A boolean flag alone means `true`. On start it [migrates](site-yaml.md#version) an older `site.yaml` and keeps the original as `site.yaml.v1`, and it refuses to start while a variable of a removed key, such as `GONN_READER_IMPLICIT_TLS`, is set. |
| `gonn stats [--output json]` | Listener addresses and counters ([metrics reference](metrics.md)). |
| `gonn version` | Print the [version](../handbook/16-upgrading.md#version-numbers) (from the git tags when built with `make build`, the release when installed with `go install`, else `devel`), the commit, and the Go version. Needs no site or running daemon. |
| `gonn reload` | Re-read `site.yaml`, `groups.yaml`, `admins.yaml`, `nnrp/readers.yaml`, `nnrp/motd.txt`, `nnrp/moderators`, `control-keys.yaml`, `control-keys.gpg`, `junk-groups.txt`, `spam-rules.yaml`, `storage.yaml` rules, peer files, the certificate, and the `mail.password-file` and `mail.ca-file`; apply all or nothing. A `pending:` list in `groups.yaml` moves to `metadata.sqlite`, as at start. A [runtime setting](site-yaml.md#runtime-settings) that `site.yaml` changes keeps its running value; the output and one `WARN reload kept restart-only settings until the next start` log line name each such key. A changed `paths` key fails the reload. A key a serve flag or variable gives is not named, since that value stays in use. An older `site.yaml` is read as if it had been [migrated](site-yaml.md#version), and not written. |

## `gonn config`

| Command | Does |
|---|---|
| `config show` | Print the effective `site.yaml` settings, with the values serve flags and variables give. Optional keys that are not set are left out. |
| `config show --sources [--output json]` | List every setting outside `paths`, one per line, with its value in use and its source: `flag`, `env`, `site.yaml` (the key is in the file, even at its default value) or `default` (no source sets it). After a `reload` the sources follow the reloaded `site.yaml`; the runtime settings keep those of the start. [As JSON](json-output.md#gonn-config-show) each setting also has its kind, default and description, how a change takes effect, and a value in `site.yaml` that is not in use, and the keys below `paths` are there too. `--output json` needs `--sources`. |
| `config set <setting> <value>` | Validate, apply, and save one setting ([`site.yaml` reference](site-yaml.md)), keeping the file's comments. `config set --help` lists the keys it takes; it refuses other keys and the restart-only ones, and a removed key such as `transit.starttls` with the key that replaced it, `nntp.starttls`. It [migrates](site-yaml.md#version) an older `site.yaml` before it saves, as `serve` does. An empty value turns off a listener address or clears `mail-complaints-to`, and `config set mail.server ''` turns mail off. When a serve flag or variable sets the key, the value is saved to `site.yaml` but the flag's or variable's stays in use, and the output names it. |

## `gonn group`

Carried groups and pending group control messages. See [chapter 7](../handbook/07-groups.md).

| Command | Does |
|---|---|
| `group add <name> [--moderated] [--submission <wrapped\|plain>] [--description <text>]` | Carry a group, with the description `LIST NEWSGROUPS` shows. This and the other `group` commands refuse a [control group](../handbook/07-groups.md#the-control-groups): `control.cancel is a control group, which every site has; it cannot be added, changed or removed`. A group called [`junk`](nntp-responses.md#articles-for-unknown-groups) or [`spam`](nntp-responses.md#the-group-spam) cannot be added either; a site that has one from before can change and remove it. `--submission` sets the [submission form](#submission-form) of a moderated group; default `wrapped`. |
| `group describe <name> <text>` | Set a carried group's description; an empty text (`''`) clears it. |
| `group list [--output json]` | List carried groups: name, then `moderated (wrapped)`, `moderated (plain)` or `unmoderated`, then the description if it has one, separated by TABs. The word in parentheses is the [submission form](#submission-form). |
| `group moderate <name> <true\|false> [--submission <wrapped\|plain>]` | Change a group's moderation state, and with `--submission` the [submission form](#submission-form) of a moderated group. The description stays. |
| `group show <name> [--output json]` | Show a carried group: its description, moderation, where its articles are stored, for a moderated group the address from the [moderators list](#gonn-moderators), and the peers that get it. The storage rule is the one for an article in this group alone; a crosspost goes by the first [rule](storage-yaml.md) that takes any of its groups. The peers are those with an outbound feed whose [effective subscription](../handbook/09-subscriptions.md) has the group. |
| `group remove <name> [--yes]` | Stop carrying a group. On a terminal, says first what that does, and asks ([confirmations](#confirmations)). |
| `group apply [--yes]` | Apply many changes from stdin with one write to `groups.yaml`. One change per line: `add <name> [moderated\|moderated:plain\|moderated:wrapped\|unmoderated] [<description>]`, `remove <name>`, `moderate <name> true\|false`, `moderate <name> true plain\|wrapped` or `describe <name> [<description>]`; see [descriptions](#group-descriptions) and the [submission form](#submission-form). Blank lines and text from `#` to the end of a line are ignored, except inside a description and on a `describe` line, which takes no comment; each group may appear on one line only, or on one `moderate` and one `describe` line. Every line is checked against the catalogue first; if any fails, nothing changes and every failing line is named with its line number. Prints the number of changes by kind. A batch must fit one control request (8 MiB). A batch that removes a group asks first on the controlling terminal, naming the groups ([confirmations](#confirmations)). |
| `group control list [--limit <n>] [--output json]` | Print a count line, `pending: <n> of at most <limit>` (with `, listing the first <n>` when `--limit` cuts the list), then the pending proposals, oldest first, but [those for groups that are not carried](#newgroups-for-new-groups) last, one per line: Message-ID, a tab, the command, the group, and `moderated` for a moderated `newgroup`, a tab, the state of its [signature](#signatures), then a tab and the description a `newgroup` brings, if it brings one ([from control messages](#descriptions-from-control-messages)). A `checkgroups` line has its scope in place of the group, then `#<serial>` if it has one, and `(new to this site: <hierarchies>)` when the site carries no group in one of its scope hierarchies. Of a long scope it has at most the first 20 hierarchies and `and <n> more`, and `show` has all. Then one line `applied checkgroups <scope> #<serial> signed <time>` per scope with an [applied](checkgroups.md#applied-serials) `checkgroups`, without the serial or the time that is not known, whatever the `--limit`. At most one is pending per command and group, or per scope for `checkgroups`; a newer one replaces the older, unless that has a [better signature](#signatures). The limit is `GONN_MAX_PENDING_CONTROLS` ([environment](environment.md#control-messages)). |
| `group control show <message-id> [--output json]` | Show one pending proposal: the command, the [signature](#signatures), the sender, the dates, what approving it would change now, and the header and the text of its article, decoded. Of a `checkgroups`, count the groups that it lists and the changes of its [script](../handbook/07-groups.md#the-checkgroups-script). A stranger wrote all of it, so characters that act without being seen are written as `[U+202E]`, and lines are cut after 1,000 characters. If gonn does not have the article, the last line says why. |
| `group control approve [--applied] <message-id>` | Apply a `newgroup` or `rmgroup` proposal to the catalogue and dismiss it. An approved `newgroup` sets the group's moderation and, if it brings one, its description, also for a group already carried; without one, a carried group keeps its description. A group that stays moderated keeps its [submission form](#submission-form). A `checkgroups` is refused: its [script](../handbook/07-groups.md#the-checkgroups-script) makes the changes. With `--applied`, which the script uses as its last command, record the serial of a `checkgroups` as [applied](checkgroups.md#applied-serials) and dismiss it, **changing no group**. |
| `group control ignore <message-id>` | Dismiss a proposal. Records no serial for a `checkgroups`. |
| `group control checkgroups <message-id>` | Print the [checkgroups script](../handbook/07-groups.md#the-checkgroups-script) for a pending `checkgroups` to stdout. Changes nothing. |
| `group control forget <scope>...` | Forget the [applied](checkgroups.md#applied-serials) `checkgroups` of a scope, its serial and when it was signed, and print them. Changes no group. The scope is the one `group control list` shows, its hierarchies in any order; quote `'!de.alt'` in the shell. Fails if nothing is recorded for exactly that scope. |
| `group control key list [--output json]` | List the [keys](site-directory.md#the-keys-of-control-messages) that sign control messages, one per line, separated by tabs: fingerprint, `on` or `off`, group patterns, type, date and user IDs, and `revoked` or `expired` if the key is. |
| `group control key import <file> --pattern <patterns> [--yes]` | Add the public key in the file, or in standard input for `-`, for the groups in `<patterns>`, and switch it on. Shows the key and asks first on a terminal. Refuses a file with a secret key, no key or several keys, a key that is there already, and patterns that select nothing or are `*`. |
| `group control key pattern <key> <patterns>` | Change the groups a key is good for. In these commands, `<key>` is the fingerprint, or at least eight digits from its start or end. |
| `group control key enable <key>` | Switch a key on. |
| `group control key disable <key>` | Switch a key off, but keep it. |
| `group control key remove <key> [--yes]` | Remove a key. Asks first on a terminal. |
| `group control key defaults` | Install the keys that come with gonn and are not there, as `init` does: those of the Big 8 and of `de.*` switched on, and those of `at.*`, `fr.*`, `nl.*` and `us.*` switched off. A key that is there keeps its patterns and state. |
| `group control key refresh [--accept <fingerprint>] [--output json]` | Fetch the published copies of the keys that come with gonn, over HTTPS from `ftp.isc.org`, and for `de.*` from `www.dana.de`, and add what is new in them, such as a revocation. Keeps the patterns and states, and all that the site knows of a key. Says for each key whether it is `unchanged` or `updated`, was `not found`, `may be revoked`, or failed; these leave it as it was. A new key of a hierarchy is shown and not installed. On a terminal, the command asks about each; in a script, `--accept` installs the one with this fingerprint, with the patterns of the old key. Any other key is `left as it is`. It can take half a minute. The exit status is 0 also if a server did not answer. |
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

Anybody can send such messages. So those without a good signature come after all others on the list, and so does each `checkgroups` without one. When the list is full, one of them goes for each new message with a good signature, and for each `newgroup` or `rmgroup` about a carried group: first one for a hierarchy that the site does not carry, then one for new groups in a hierarchy that it carries, and last a `checkgroups` for a hierarchy that it carries. Of the same kind, the last that came goes. One of them also goes for another that comes later in this order. Otherwise what waits stays, and the new message is not listed. So a flood of invented groups does not push out what came before it. A group that is not listed for that reason can still become a proposal by its articles.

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

The list is in [`junk-groups.txt`](site-directory.md#the-junk-list). It takes [edits by hand](../handbook/05-configuration.md#editing-files-by-hand) too.

### Submission form

The submission form of a moderated group says how readers' posts are mailed to its moderator (RFC 5537 §3.5.1):

- `wrapped`, the default: a mail from `mail.from` with the whole post as its body, as `application/news-transmission; usage=moderate` in base64. Every byte of the post arrives as it was. The subject is `Post to <group>: <subject of the post>`.
- `plain`: the post itself becomes the mail, with its `Message-ID`, but from the site: `From` is `"<poster> via <path-identity>" <mail.from>`, and the post's `From` is in `X-Original-From`. The post's own `From`, `Reply-To` and `X-Original-From` are replaced; `Bcc`, `Sender`, `Return-Path`, `Authentication-Results`, `DKIM-Signature` and all that begin with `Resent-` are left out; no other line is changed, and a `To` with the moderator's address is added if the post has none.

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

The descriptions in a `checkgroups` follow the [same rules](checkgroups.md#pending-checkgroups).

### Signatures

gonn checks the signature of a control message before it lists it. If the article names a carried group, it is accepted, filed and relayed whatever the check finds. If it names none, it is accepted only with a good signature, and otherwise [rejected or filed in `junk`](nntp-responses.md#control-messages-for-groups-not-carried); then only a `newgroup` for a group that is not carried is [listed](#newgroups-for-new-groups). A message with a good signature [takes effect at once](#genuine-messages). `group control list` shows one of these states for the others, with the reason or the key after a colon, and the [checkgroups script](../handbook/07-groups.md#the-checkgroups-script) has it in its header:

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

A message with a good signature takes effect before the peer has its reply, as if you had approved it. A `newgroup` creates the group or changes its moderation and description, an `rmgroup` removes it, and a `checkgroups` makes the changes that [its script](../handbook/07-groups.md#the-checkgroups-script) would make, **removals included**. `groups.yaml` is written once. New groups get the message's `Sender`, else its `From`, as their creator. gonn asks the keys once more right before the change, so a message has no effect if its key was switched off meanwhile.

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
| `checkgroups` | one for the same scope was signed at the same time or later, or has a higher [serial](checkgroups.md#applied-serials), or has one while this has none |
| `checkgroups`, for single groups | a `newgroup`, an `rmgroup`, or a `checkgroups` of another scope with the group, was signed at the same time or later. The other groups are brought in line |

So the order in which messages arrive does not matter. gonn logs `genuine group control message not applied, a newer one was`. Your own `group` commands are not remembered: the next, newer message can undo them, but an old one that comes again cannot.

A message that takes effect also takes away the pending ones for the same group or scope that are older, and those that would change nothing any more. Its log line names them as `no-longer-pending`.

A genuine message is left for review, with the reason, if

- it was signed more than 24 hours ahead, as it would hold back all others until then;
- it was signed longer ago than `articles.history-window`, although its article has a newer date;
- it is a `checkgroups` that lists no group;
- `Content-Type` or `Content-Transfer-Encoding` is not signed, and without the unsigned ones the body gives another description or other groups, or can or cannot be read. The reason names the headers;
- it is a `checkgroups` that shows [another list](checkgroups.md#lists-that-no-header-announces) than its headers announce;
- the serial of the last applied `checkgroups` cannot be read from `metadata.sqlite`;
- `groups.yaml` cannot be written, or has changes that you have not loaded with `gonn reload` yet.

Groups outside the pattern of the key, the control groups and a group called `junk` are never changed.

## `gonn storage`

Changes to buffers, metabufs, and rules are staged in `storage-proposed.yaml` and take effect with `storage sync`; `storage discard` drops them. Retiring, draining, and removing buffers act at once. See [chapter 6](../handbook/06-storage.md).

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
| `storage rule list [--output json]` | Show the active rules, and the staged ones if anything is staged. The JSON form has the metabufs and buffers of both too. |
| `storage expire` | Run expiry now and print what it cleared: body references, whole weeks of history, queued deliveries and ownership records ([chapter 12](../handbook/12-maintenance.md)). |
| `storage check` | Check every page of `metadata.sqlite` (`PRAGMA quick_check`), then the checksum of every block in the tables of the article store (`articles.pebble`), and print the time each took. Damage is reported, and fails the store: admission stops until a restart. The log and the manifest of the article store are checked at every start, not here ([details](environment.md#checking-the-stores-at-start)). |
| `storage sync` | Create staged buffers, then activate the staged configuration. New members of a metabuf in use go after its current member and become current. The new buffers have to leave [`disk.min-free`](site-yaml.md) on the disk (at least 10 MiB). Otherwise it refuses, nothing changes, and the changes stay staged. |
| `storage discard` | Drop everything that is staged, also if `storage-proposed.yaml` cannot be read, and delete what a `storage sync` that was cut short has made of new buffers. The active configuration stays. |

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

## `gonn spam`

The [spam filter](nntp-responses.md#the-spam-filter) looks at the articles of peers, and partly at the [posts of readers](nntp-responses.md#posts-and-the-spam-filter). Its settings are in [`site.yaml`](site-yaml.md#spam).

| Command | Does |
|---|---|
| `spam mode <check> <off\|report\|drop> [--yes]` | Set `spam.<check>`, as `config set` does. The checks are `crosspost`, `binary`, `body`, `sender` and `host`. With `drop`, first make a buffer if [`spam`](#the-group-spam) has none. Says how much space that takes and asks first on a terminal. |
| `spam status [--output json]` | Show the mode and the limits of each check, how many articles and posts it hit in the last day and the last week, and which groups are left out. It also shows how many hits dropped the article, floods that run now, and how many rules are past their last day, if there are any. If gonn drops articles [without copies](#the-group-spam), it says so. |
| `spam list [--check <check>] [--rule <name>] [--peer <peer>] [--account <username>] [--limit <n>] [--output json]` | List [what the filter found](#the-list-of-hits), the latest first: 50 hits, or `--limit`, with 0 for all. The other options leave out all other hits. `--check rule` lists those of all your rules. |
| `spam show <message-id> [--full] [--output json]` | Show what became of an article, its hits, and the article itself, if it is still here. A long one is cut unless `--full` is set. |
| `spam test <file\|message-id> [--output json]` | Say what the filter would do with an article if a peer sent it now, and [count nothing](#the-list-of-hits). `-` reads standard input. |
| `spam rule add <name> --field <field> --pattern <pattern> [--action <action>] [--groups <pattern>] [--comment <text>] [--until <day>] [--yes]` | Add [a rule of your own](#spam-rules). Without `--action` it only reports. With `--action drop`, first make a buffer if [`spam`](#the-group-spam) has none, as `spam mode` does. |
| `spam rule set <name> [--field <field>] [--pattern <pattern>] [--action <action>] [--groups <pattern>] [--comment <text>] [--until <day>] [--yes]` | Change what the flags name, and keep the rest. An empty value takes `--groups`, `--comment` or `--until` away. `--action drop` makes the buffer, as with `add`. |
| `spam rule remove <name>...` | Remove rules, all or none. |
| `spam rule list [--output json]` | List the rules in the order of the file, with how often and when each last hit. |
| `spam rule try [<name>] [--field <field>] [--pattern <pattern>] [--groups <pattern>] [--days <n>] [--limit <n>] [--output json]` | List the stored articles that a rule [would hit](#trying-a-rule), the latest first, and say how many articles gonn looked at. Name a rule, or describe one with `--field`, `--pattern` and, if wanted, `--groups`. Looks at the articles of the last 7 days, or `--days`, and stops after 50 hits, or `--limit`, with 0 for no limit. |

```console
$ gonn spam mode crosspost drop
Make a buffer of 64 MiB on the disk for copies of dropped articles? [y/N] y
made buffer spam of 64 MiB
updated spam.crosspost
$ gonn spam status
CHECK      MODE    LAST DAY  LAST WEEK  LIMITS
crosspost  drop    3         41         spam.crosspost-limit 14
binary     report  0         2          none
body       report  120       310        spam.body-limit 5, spam.body-followup-limit 10
sender     report  95        95         spam.sender-limit 20
host       report  0         0          spam.host-limit 20
hits of your rules: 1 in the last day, 7 in the last week
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
```

### The group `spam`

gonn keeps copies of dropped articles in [the group `spam`](nntp-responses.md#the-group-spam). A new site has the buffer for it. A site from before gets it with the first command that sets a check or a rule to `drop`: `spam mode`, `spam rule add` or `spam rule set`. The buffer has 64 MiB. It is made at once, without `storage sync`, in the metabuf `spam`. It is called `spam` too, or `spam-2` and so on while a retired buffer still has that name.

If the metabuf has an active buffer already, the command uses it and asks nothing. `config set` makes no buffer: without one, it refuses `drop` and names the command that does.

A command that sets `drop` changes nothing, and says why, if

- a storage rule uses the metabuf `spam`,
- it has to make a buffer, and other storage changes are staged,
- it has to make a buffer, and the disk has too little room for it above [`disk.min-free`](site-yaml.md#runtime-settings),
- it has to make a buffer of another size than it asked about, or found one when it asked that is gone now. `--yes` agrees to any size,
- the setting or the rule cannot be saved. The new buffer is removed again.

A site that carries an ordinary group `spam` keeps it and gets no buffer. gonn then drops articles without keeping copies, and the command says so.

An edit of `site.yaml` or `spam-rules.yaml` by hand makes no buffer. gonn then drops articles without copies. `gonn spam status` says so, and so do the admin interface, which can make the buffer too, and the log at each start. `gonn reload` takes the edit and prints a warning with the command that makes the buffer:

```console
$ gonn reload
reloaded site configuration
warning: gonn keeps no copies of dropped articles: article storage has no metabuf spam with an active buffer; use gonn spam mode binary drop, which makes the buffer
```

The reload and each start also [log it](log-messages.md#spam-filter).

### The list of hits

A hit is what a check or a rule found in an article. gonn remembers the last 10,000 hits, for 30 days at most:

```console
$ gonn spam list --limit 3
TIME                 CHECK        COUNT    ACTION  ARTICLE   FROM           MESSAGE-ID          SENDER                 SUBJECT
2026-12-30 09:14:07  rule casino  -        drop    dropped   peer upstream  <c7@example.net>    Joe <joe@example.net>  Our casino
2026-12-30 09:14:07  body         31 > 5   report  dropped   peer upstream  <c7@example.net>    Joe <joe@example.net>  Our casino
2026-12-30 08:02:51  crosspost    16 > 14  report  accepted  peer upstream  <many@example.org>  (gone)                 (gone)
212 more hits; --limit 0 lists all
$ gonn spam test article.txt
would pass, and be reported
CHECK      COUNT    ACTION
crosspost  16 > 14  report
```

- **`ACTION`** is what the check or rule says, and **`ARTICLE`** what became of the article: `accepted`, `dropped`, `junk` for [the group `junk`](#the-group-junk), or `rejected` if it was turned down after the filter had seen it. A post of your own readers can also be `refused`, of which no copy is kept, or `forwarded` to the moderator. One that could not be mailed there has no hits in the list.
- **`COUNT`** is the count and the limit. `binary` and the rules have none.
- **The sender and the subject** come from the article, so they are `(gone)` when it is. They are `(unreadable)` if the disk does not give the article; `gonn spam test '<id>'` says why.
- **Of a flood** the list keeps the latest 100 hits of each kind. Hits are of the same kind if they have the same rule, the same text for `body`, the same sender, subject and length for `sender`, or the same author and length for `host`. For `crosspost` and `binary` they are of the same kind if they come from the same peer or account. A line below the oldest of them says how many came before.
- **An article that an `accept` rule let through** has no hits. `spam rule list` counts it, and `spam test` names the rule.
- The list survives a restart; a crash loses the hits of the last minute.

`spam show` also answers a peer who asks where an article went. It shows the text decoded, and without the control characters that a terminal would obey. As in `spam list` and in the browser, characters that act without being seen are written as `[U+202E]`. Once the hits of a dropped article have left the list, and its copy is overwritten, gonn knows only the Message-ID. It then says that the article was dropped, rejected or withdrawn, or is gone.

`spam test` changes no count and no list. An article that the site has got is in the counts already, so the test counts one more. The test does not look at the [reasons to reject an article](nntp-responses.md#rejected-articles), at [`peer spam`](#gonn-peer), nor at the signature of a control message.

### Spam rules

A rule names what you do not want, or what you want in any case:

```console
$ gonn spam rule add casino --field subject --pattern 'casino|roulette' --comment 'since October'
added rule casino: report
$ gonn spam rule add our-bot --field from --pattern 'bot@example\.net' --groups 'local.*' --action accept --until 2027-12-31
added rule our-bot: accept
$ gonn spam rule set casino --action drop
changed rule casino: drop
$ gonn spam rule list
NAME     ACTION  HITS  LAST HIT          UNTIL       GROUPS   FIELD    PATTERN           COMMENT
casino   drop    12    2026-12-30 09:14  -           -        subject  casino|roulette   since October
our-bot  accept  3     2026-12-30 06:00  2027-12-31  local.*  from     bot@example\.net
```

The commands take effect at once. The rules are in [`spam-rules.yaml`](site-directory.md#the-spam-rules), which also says what each part of a rule means. If somebody changed the file since gonn read it, `add`, `set` and `remove` change nothing and ask for a `gonn reload`.

- **`LAST HIT`** is in the time of the machine on which the command runs. `(over)` behind a day means that the rule does nothing any more.
- **The hits** of a rule survive a restart; a crash loses those of the last minute. If you change its field, pattern or groups, they begin at zero. Of several `accept` rules that an article fits, only the first one counts it.
- **A pattern without fixed text** of three letters or more, such as `\d{10}`, has to be tried on every article. `add` and `set` say so if it is for `body` or `url`. A few such rules do no harm. A hundred of them can slow the feed down.
- **An article that takes too much work** is not tried against all rules. `accept` rules come first, then the others in the order of the file. A rule that would take more than the work that is left is passed over, and those behind it that take less are still tried. A pattern that is only fixed text always is. If an `accept` rule was passed over and no other one fits, rules with `drop` only report the article, since the `accept` rule might have let it through. If it names thousands of groups, it may be rules with `groups` that are left out, also `accept` rules, and then the others still drop. A last line of `list` counts such articles since the start. Without one, there were none.

#### Trying a rule

`spam rule try` shows what a rule would hit before you use it, or before you set it to `drop`:

```console
$ gonn spam rule try --field subject --pattern 'casino|roulette' --limit 2
TIME                 SENDER                          SUBJECT                                             GROUPS                          MESSAGE-ID
2026-12-30 09:14:07  Joe <joe@example.net>           Our casino                                          local.test                      <c7@example.net>
2026-12-29 21:40:12  Ann <ann@example.org>           Re: The casino in Monte Carlo                       local.test,rec.travel.europe    <mc3@example.org>
hits: 2; looked at 48211 articles that arrived since 2026-12-29 21:40:12
stopped there; the try was to go back to 2026-12-23 10:02:55
```

- **It changes nothing:** no hit is counted, and no article is touched.
- **It matches as the filter does,** and leaves out what the filter leaves out: with `spam.exempt-moderated`, a line says how many articles cannot be hit for that reason.
- **It is about this rule alone.** Its action and its last day make no difference, nor do the checks and the other rules, so an article that an `accept` rule would let through is in the list too.
- **Articles in the groups `junk` and `spam` are left out,** since your readers do not see them there. So the list has what you would lose. `spam list` shows what was dropped.
- **It gives way to the feed.** The more articles arrive, the longer it rests in between. Hits show as they are found. Ctrl-C ends it; the command then says how far it came, and exits 1. With `--output json`, everything comes at the end.
- **An article that nobody can read any more,** since its place was written over, does not count.

## `gonn peer`

See [chapter 8](../handbook/08-peers.md) and [chapter 9](../handbook/09-subscriptions.md).

| Command | Does |
|---|---|
| `peer list [--output json]` | List peers: name, then `inbound`, `outbound`, `inbound,outbound`, or `inactive`. A legacy peer has `legacy,` before that and, if it feeds you, a third column with the hosts, addresses and networks it connects from. The JSON form also has each peer's other settings, but no password. |
| `peer status <peer> [--output json]` | The peer's Path identities, what the spam filter does with its articles (`check` or `report`), each direction's state and login, or `legacy` and the addresses, the open outbound connections and the largest number of them, queue size, transfers in progress, and the latest connection that failed since gonn started, with its time and the reason. |
| `peer inbound set <peer> <username> [--password-file <file>] [--path-identity <name>]…` | Create the inbound agreement, or replace its login, which ends the [open sessions of the old one](../handbook/08-peers.md#rotating-credentials). `--path-identity` as for `peer outbound set`. |
| `peer inbound remove <peer> [--yes]` | Remove the inbound agreement, and its pause. Asks first on a terminal. |
| `peer outbound set <peer> <host:port> <username> [--password-file <file>] [--tls-mode implicit\|starttls] [--tls-ca <file>] [--tls-name <name>] [--connections <n>] [--paused] [--path-identity <name>]…` | Create the outbound agreement, or change it. With only the peer and at least one option, as in `peer outbound set <peer> --connections 8`, the address, username and password stay as they are. TLS options left out keep their values; an empty value clears one. `--connections` is the largest number of connections to open to the peer, 1 to 16; a new agreement has 4, and leaving it out keeps the number. `--paused` pauses the feed with the same change, so a new one sends nothing before `peer resume`. `--tls-ca` is relative to the site directory unless absolute. `--path-identity`, repeatable, replaces the peer's Path identities, lowercased; an empty value clears them, and leaving it out keeps them. |
| `peer outbound remove <peer> [--yes]` | Remove the outbound agreement, and its pause. Asks first on a terminal. |
| `peer legacy inbound set <peer> <host\|address\|network>... [--path-identity <name>]…` | Make the peer [legacy](#legacy-peers) and set where it connects from, in place of what was set before. `--path-identity` as for `peer outbound set`. |
| `peer legacy inbound remove <peer> [--yes]` | Remove the legacy inbound feed, and its pause. Asks first on a terminal. |
| `peer legacy outbound set <peer> <host[:port]> [--connections <n>] [--paused] [--path-identity <name>]…` | Make the peer legacy and set where to feed it, on port 119 if none is given. With only the peer and at least one option, the host and port stay as they are. The options are as for `peer outbound set`. |
| `peer legacy outbound remove <peer> [--yes]` | Remove the legacy outbound feed, and its pause. The queue is kept. Asks first on a terminal. |
| `peer pause <peer> [inbound\|outbound\|all]` | Pause one direction, or both (the default), until `peer resume` or until the agreement is removed. Changing the agreement keeps the pause. An error for a direction without an agreement. |
| `peer resume <peer> [inbound\|outbound\|all]` | Resume. |
| `peer spam <peer> <report\|check>` | With `report`, [the spam filter](nntp-responses.md#the-spam-filter) drops no article of the peer. With `check`, the default, the modes of the checks hold. |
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
| `moderators show [--output json]` | Print the list with its comments, or `no moderators list is set`. |
| `moderators set` | Replace the list with standard input, save it and apply it at once. An empty input sets an empty list. Refuses a list with an invalid line, with the line's number and the reason, and keeps the running one. Prints nothing on success. |
| `moderators clear` | Remove the list and its file; `LIST MODERATORS` then answers `503`. Prints nothing; clearing no list is no error. |
| `moderators address <group>` | Print the address the running list gives for a group. The group need not be carried or moderated, so you can check the list first. Fails if there is no list, if no line matches, or if the group's name makes the address too long. |

## `gonn motd`

The message of the day, which readers get from `LIST MOTD` (RFC 6048 §2.5). It is kept in [`nnrp/motd.txt`](site-directory.md#the-message-of-the-day) in the site directory. See [chapter 10](../handbook/10-readers.md#message-of-the-day).

| Command | Does |
|---|---|
| `motd show [--output json]` | Print the message, or `no message of the day is set`. |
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

## `gonn admin`

The accounts of the web admin interface, and the journal of changes: who changed what on the site, and when. [Chapter 20](../handbook/20-admin-interface.md) of the handbook says how to use both.

### Admin accounts

Admin accounts are for the [web admin interface](management-api.md#the-admin-interface), which [`web.admin`](site-yaml.md#web-service) switches on. They are apart from the logins of readers and peers, and are kept in [`admins.yaml`](site-directory.md#files). Passwords are read and stored as those of [readers](../handbook/10-readers.md). But for `admin list`, these commands print nothing on success. Each change applies at once.

| Command | Does |
|---|---|
| `admin add <name> [--read-only] [--password-file <file>]` | Make an account. It has full access. With `--read-only`, it sees the statistics and nothing else. The names `command` and `gonn` are refused, since they stand for the `gonn` commands and for gonn itself in the journal. |
| `admin list [--output json]` | List the accounts: name, `enabled` or `disabled`, and `full` or `read-only`, separated by tabs. |
| `admin access <name> <full\|read-only>` | Change what the account may do. Its sessions go on with the new access. |
| `admin rotate <name> [--password-file <file>]` | Replace the password, and end all sessions of the account. |
| `admin disable <name>` | Block logins, and end all sessions of the account for good. |
| `admin enable <name>` | Allow logins again. |
| `admin remove <name> [--yes]` | Delete the account, and end its sessions. A new account of that name does not take them over. Asks first on a terminal. |

### The journal of changes

| Command | Does |
|---|---|
| `admin log [--kind <kind>] [--by <name>] [--about <thing>] [--action <action>] [--since <time>] [--until <time>] [--before <id>] [--limit <n>] [--output json]` | List the changes, the latest first, one per line. `--kind` lists only entries of one [kind](#the-kinds-of-entries), or all with `all`. `--by` lists only those of one name. `--about` lists only those of one thing, such as a group, peer, reader, admin, buffer or setting, by its exact name. `--action` lists only those of one action, such as `group.add`. `--since` lists those at or after a time, and `--until` those before one. `--before` lists those that come after the entry with this `id` in the list. `--limit` is `50` if not given. Prints `no entries` if there are none. |

```console
$ gonn admin log --limit 3
2026-12-30T14:05:12Z	command	user.rotate	alice	-	done
2026-12-30T14:03:05Z	command	group.apply	local.a, local.b	changes=2	done
2026-12-30T14:01:40Z	command	config.set	web.colour	-	failed: "web.colour" is not a setting; gonn config set --help lists them
```

The columns are separated by tabs: the time in UTC, who, the action, what it is about, details, and whether it worked: `done`, `failed:` with the reason, or `stopped by` with who stopped it in the browser. `-` stands for nothing. `command` means that somebody ran a `gonn` command, and `command (alice)` that it was alice. Text with a line break or another control character is in quotes.

- **Times:** `--since` and `--until` take a time as in the output, such as `2026-12-30T14:00:00Z`; a date, such as `2026-12-30`, which is its midnight in the time zone of the command; or a duration, such as `24h`, which is so long before now.
- **Who ran a command:** the user who called `sudo`, as `SUDO_USER` has it. Without `sudo`, it is the user of the command, if that is not the one of the daemon, such as `root`. If neither is known, there is only `command`. **The command says the name, and gonn cannot check it:** whoever may run commands can give any. `--by command` lists the changes of all commands, and `--by 'command (alice)'` those of one user.
- **More than one page:** the [JSON output](json-output.md#gonn-admin-log) has the `id` of each entry. Give that of the last one to `--before`, with the same filters, for the next page. Entries that arrive meanwhile do not move it.
- **What is entered:** each action that can change the site, after it ran, also if it failed. `storage check` and `mail check` are entered too, which change nothing, so that you can see when they last went well. For `storage check` and `storage expire`, the details are what they said at their end. Commands that only show something are not entered, nor are changes that you make in the files: you see the `reload`. The names of the actions are close to the commands, but `user` is a reader, `controlmsg` is `group control`, and `operator.expire` is `storage expire`.
- **What gonn does by itself** is entered as by `gonn`, under the name of the action with which somebody else does the same: a signed control message that took effect (`controlmsg.approve` or `controlmsg.apply-checkgroups`), a retired buffer that was removed since it was marked for that (`storage.buffer.remove`), and a daily expiry that failed (`operator.expire`). A message that changed nothing and an expiry that went well are only in the log. What `gonn group control key refresh` changed in the keys is in the entry of who ran it.
- **What peers do:** a change of what a peer asks for, as `peer.subscription.request` by `peer` and its name, with the login in the details. Of each peer, at most 20 in a day (in UTC) are entered. The log has all.
- **Old and new values:** for a change of a setting, an admin account, a reader, a peer, a group, a spam rule, a storage rule or the key of a control sender, the details end with `old=` and `new=`: what the change replaced, and with what. Only what differs is there, so a change that changed nothing has neither. Of a list with more than 100 characters, they say what was `removed` and `added`. Of a password, only `new="password=changed"`. Each is cut to 500 characters. A new thing has no `old`, since the entry says what it was made with. For a group, a storage rule, or a removed peer, another change at the same moment can be in the values too.
- **What is left out:** passwords, always. An error that quotes one is replaced by a sentence that says so, and `config set` shows no value if the name of the setting has `password`, `secret` or `token` in it. Of a message of the day and a moderators list, only the size is kept. `group apply` gives the number of changes. At most 20 names are kept, with the number of the others, and each text is cut to 1 KiB. Of the groups of `group apply`, and of a `checkgroups` applied in the browser, the removed ones come first. If there are more, `--about` does not find the rest: the log has all removed groups, as [`groups removed`](log-messages.md#changes-of-the-site).
- **How much:** [as many as each kind may have](#the-kinds-of-entries), in `metadata.sqlite`. They survive a restart.
- **The log has each entry too**, as [`site changed` or `site checked`](log-messages.md#changes-of-the-site). If the journal cannot be written, the change still happens, and gonn logs that. If the disk failed, gonn takes no more articles then until a restart, as after [every failed write to `metadata.sqlite`](../handbook/17-troubleshooting.md#admission-paused-or-stopped).

#### The kinds of entries

| `--kind` | Lists | Kept |
|---|---|---|
| `change` | What somebody changed or checked | The last 10,000 |
| `own` | What gonn changed by itself, and an expiry that failed | The last 10,000 |
| `login` | Logins | 90 days, at most 20,000 |
| `failed-login` | Failed logins | 90 days, at most 10,000 |
| `all` | All of these | |

Without `--kind`, the list has `change` and `own`: a stranger who tries passwords cannot fill it. Only with `--action` and an [action of logins](#logins-in-the-journal), it has the entries of that action. Each kind drops only its own oldest entries. The daily expiry deletes those that are older than 90 days.

#### Logins in the journal

The logins have these actions. `service` is as in the [log](log-messages.md): `admin` for the admin interface, `web-reader` for the web newsreader, `management` for the peers' app and API, and `reader` and `transit` for the two modes of NNTP.

| Action | By | What happened |
|---|---|---|
| `login` | The admin, `reader` or `peer` with the name | Somebody logged in on the web. `session` is how long that lasts at most, for a reader without use. A peer sends its password with each request, so there is only the first use in a day (in UTC) of each login from each address, with `first-of-the-day=yes`. |
| `logout` | The same | Somebody logged out. A session that ended by its time has no entry. |
| `session.end` | Who did it | A new password, or an account that was disabled or removed, ended `count` sessions. |
| `login.limit` | The admin, `reader` or `peer` with the name | More logins and logouts of this account came today (in UTC) than are entered, which is `limit`. The address is that of the first one left out. |
| `login.failed` | Nobody | The name or the password was wrong. One entry is for a service, an address and an hour, with `count` tries and the time of the last one in `until`. |

- **Not entered:** good logins over NNTP, and tries from an address that is locked out, which gonn does not check.
- **Failed logins** are collected in memory, and written once a minute and when gonn stops. An IPv6 address counts as its network of 64 bits. Each service has at most 20 addresses in an hour. The others together have one entry, with `other addresses` as the address and their number as `addresses`. `lockout=yes` says that the address was locked out. After a restart, new entries begin in the same hour.
- **Names:** an entry of a failed login names only accounts of that service. How many tries had another name is in `unknown-names`, but not which: people type their password there by mistake.
- **Readers:** the daily expiry deletes the addresses of the services `web-reader` and `reader` when they are 30 days old. For failed logins of `transit`, it does the same if no peer is named: a newsreader that does not send `MODE READER` fails there. When you remove a reader, the logins go too, and from failed logins the name and the address. If the account goes while gonn is stopped, the next start does that, unless `readers.yaml` is missing.
- **At most 200** logins and logouts of an admin are entered in a day (in UTC), and at most 50 of a reader or peer, so that nobody can drive out those of others. Then one entry `login.limit` says that there were more. The log has each login of an admin, as [`login succeeded`](log-messages.md); those of readers and peers are nowhere else. A restart counts from the beginning.

## Not provided

There is no command to import readers, to cancel a reader's post, to back up a site, or to set a log level. The [documentation index](../README.md#what-gonn-does-not-have) lists what else is missing, with what to do instead.

## See also

- [JSON output](json-output.md)
- [`checkgroups` messages](checkgroups.md)
- [`site.yaml` reference](site-yaml.md)
- [Environment variable reference](environment.md)
- [Site directory reference](site-directory.md)
