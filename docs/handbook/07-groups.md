# 7. Newsgroups and control messages

A gonn site carries only the newsgroups in its **catalogue**. This chapter explains how the catalogue controls what the site accepts and shows, how to build and maintain it, how gonn handles `newgroup` and `rmgroup` control messages, and the group pattern syntax that the rest of gonn uses.

## What the catalogue decides

The catalogue is the list of carried groups, each marked moderated or unmoderated and with an optional description. It is kept in `groups.yaml` in the site directory.

- **Transit.** An article offered by a peer is accepted only if at least one of its newsgroups is carried. A crosspost to one carried group and several uncarried ones is accepted; it gets article numbers, and appears to readers, only in the carried group. An article gonn has rejected is not accepted later, when you have added its group ([chapter 9](09-subscriptions.md#your-catalogue-is-the-filter)).
- **Readers.** Readers see only carried groups, and only those their account allows.
- **Posting.** Readers can post only to carried groups their account allows. Posts to moderated groups [go to the moderator](#moderated-groups) first.

**A new site carries no groups and refuses every article.** Building the catalogue is one of the first things to do.

The catalogue does not decide what you send to downstream peers; their subscriptions do (chapter 9). But since gonn only relays what it accepts, a group you do not carry is never relayed.

## Managing groups

Add a group:

```sh
gonn group add --site /var/lib/gonn comp.lang.go
gonn group add --site /var/lib/gonn comp.lang.c.moderated --moderated --description 'The C programming language'
```

Set, change or clear a group's description:

```sh
gonn group describe --site /var/lib/gonn comp.lang.go 'The Go programming language'
gonn group describe --site /var/lib/gonn comp.lang.go ''
```

List the catalogue. A description, if the group has one, is the third field:

```console
$ gonn group list --site /var/lib/gonn
comp.lang.c.moderated	moderated (wrapped)	The C programming language
comp.lang.go	unmoderated
```

Change whether a group is moderated:

```sh
gonn group moderate --site /var/lib/gonn comp.lang.go true
```

Stop carrying a group:

```sh
gonn group remove --site /var/lib/gonn comp.lang.go
```

Readers see the descriptions with `LIST NEWSGROUPS`, which adds ` (Moderated)` to the description of a moderated group and leaves out groups without one (chapter 10). A description is one line of at most 512 bytes, words separated by spaces or TABs, and may not contain `(Moderated)`; gonn refuses any other and names the group. The full rules, and how to set a description that is not UTF-8, are in the [CLI reference](../reference/cli.md#group-descriptions).

Each command takes effect at once. On a terminal, `remove` asks first (`Stop carrying group comp.lang.go? [y/N]`); answer `y`, or pass `--yes`. Group names follow the usual Netnews rules: dot-separated components of letters, digits, `+`, `-`, and `_`, with no empty components.

### What removing a group does

- New articles in the group are rejected, unless they are also posted to another carried group.
- Readers no longer see the group or its articles.
- Articles already stored stay in their buffers until they are overwritten or expire. If you carry the group again before then, readers see them again.

## Building the catalogue

Adding groups one at a time is fine for a small site. To carry a large part of Usenet, start from a list your upstream provides. Most news servers can supply their `active` file, one group per line:

```text
comp.lang.go 0000012345 0000000001 y
comp.lang.c.moderated 0000000987 0000000001 m
```

The fourth field is the posting status: `y` for unmoderated, `m` for moderated. Other values (`n`, `x`, `j`, `=...`) mark groups that are closed, removed, junk, or aliases.

For a hierarchy that publishes a `checkgroups` message, the script gonn makes from it adds the whole list ([`checkgroups`](#checkgroups)). From an `active` file, generate `groups.yaml`. This keeps the `y` and `m` groups and drops the rest:

```sh
awk 'BEGIN { print "groups:" }
     $4 == "y" || $4 == "m" {
         printf "    - name: %s\n      moderated: %s\n", $1, ($4 == "m" ? "true" : "false")
     }' active > groups.yaml.new
```

To carry only some hierarchies, filter first, for example with `grep -E '^(comp|sci|de)\.' active | awk ...`.

Then install it and reload:

```sh
install -m 0600 -o gonn -g gonn groups.yaml.new /var/lib/gonn/groups.yaml
gonn reload --site /var/lib/gonn
gonn group list --site /var/lib/gonn | wc -l
```

This replaces the whole catalogue, with its descriptions and the [form of the mail](#wrapped-or-plain-mail) to moderators: an `active` file has neither, so the new groups have no description and use wrapped mail. The control messages waiting for review are kept in `metadata.sqlite`, so they stay pending.

Check that `reload` succeeds before relying on the new catalogue: an invalid name in the file makes it fail, and the daemon keeps the old catalogue.

## Moderated groups

In a moderated group, a moderator approves each article before it appears. An approved article has an `Approved` header with the moderator's mail address.

Mark a group moderated when the wider Usenet treats it so; the `m` flag in an upstream's `active` file is the usual source. Articles that are already stored stay when you mark a group.

This section explains how gonn treats moderated groups. [Chapter 10](10-readers.md#set-up-moderated-groups) sets them up, step by step.

### The way of a post

1. A reader posts to the group, without an `Approved` header. gonn checks the post like any other, and adds a `Message-ID` and a `Date` if it has none.
2. gonn mails the post to the moderator's address, which comes from the [moderators list](../reference/site-directory.md#the-moderators-list). Once the mail server has taken the mail, the reader gets `240 Article sent to the moderator for approval`. The post is now in the mail and nowhere else: gonn does not store it, number it or send it to peers.
3. The moderator reads the mail and decides. gonn has no part in this and does not learn of a refusal.
4. The moderator posts the approved article, with an `Approved` header and the original `Message-ID`. They use a reader account here that [moderates the group](10-readers.md#accounts-that-moderate), or another news server.
5. gonn gets the article from the moderator's account or from a peer, files it, and relays it like any other.

If gonn cannot mail the post, the reader gets `441` with the reason, and can post again ([chapter 17](17-troubleshooting.md#posts-to-moderated-groups-fail)).

A crosspost goes to one moderator only, the one of the leftmost moderated group in `Newsgroups`, and appears in none of its groups before it is approved. If it names several moderated groups, the moderators have to agree between themselves. A cancel or a `Supersedes` in a moderated group goes to the moderator too.

**Articles from peers** need an `Approved` header if they name a moderated group you carry; otherwise gonn refuses them, also when they are crossposted to unmoderated groups. The header is plain text, and gonn cannot tell whether an approval is genuine ([chapter 15](15-security.md#moderated-groups)).

**Newsreaders** see status `m` for a moderated group if gonn can mail posts to its moderator, and `n` (no posting) if mail is off or the group has no address.

### Wrapped or plain mail

gonn can write the mail to the moderator in two forms. Each moderated group has its own setting, shown by `gonn group list`:

- **Wrapped**, the default. The mail comes from your site's address, and its body is the whole post, encoded in base64. The post arrives byte for byte as the reader wrote it.
- **Plain**. The post itself becomes the mail, but from your site, as a mailing list sends it: `From` is `"<poster> via <path-identity>" <mail.from>`, and the poster's `From` moves to `X-Original-From`. All other lines and the body are the post's.

Both forms have `Reply-To` with the poster's address, the post's own `Reply-To` if it has one, so the moderator's Reply answers the poster. Both come from `mail.from`, so they pass the DMARC checks of the moderator's mail server whatever the poster's domain asks, as long as your mail server signs mail for that address ([ADR 0002](../../developer/done/2026-12-19-moderator-mail-headers/adr/0002-plain-submissions-from-the-site.md) has the reasons). INN sends plain mail with the poster's own `From`, which mail servers increasingly refuse.

Stay with wrapped if the moderator can read it: the post arrives byte for byte. **Plain mail needs one more step from the moderator:** before publishing the post, the moderator, or the moderator's software, must put `X-Original-From` back as `From`. Otherwise the approved article shows your site's address as its author. The [handout for moderators](../handouts/moderators/approving.md) says how.

Use plain mail if the moderator cannot read the wrapped form. Many moderators use software that expects plain mail. **gonn does not notice when a moderator cannot read a mail:** the reader got `240`, and the post never appears. So ask the moderators of the groups your readers post to, and look out for posts that do not appear. The [handout for moderators](../handouts/moderators/approving.md) shows what a wrapped mail looks like and how to read it.

Set the form when you add a group, or later:

```sh
gonn group add --site /var/lib/gonn comp.lang.c.moderated --moderated --submission plain
gonn group moderate --site /var/lib/gonn comp.lang.c.moderated true --submission wrapped
```

A change applies to the next post. To switch all moderated groups of a hierarchy to plain mail:

```sh
gonn group list --site /var/lib/gonn |
    awk -F'\t' '$1 ~ /^comp\./ && $2 == "moderated (wrapped)" { print "moderate", $1, "true plain" }' |
    gonn group apply --site /var/lib/gonn
```

A `newgroup` or `checkgroups` you apply leaves the form of a group that stays moderated alone; a new group starts as wrapped. The [CLI reference](../reference/cli.md#submission-form) has the details.

### Descriptions

`LIST NEWSGROUPS` adds ` (Moderated)` to the description of a moderated group. Do not write it yourself: a description that contains it is refused. A moderated group without a description is left out of that list, so give it one if you want readers to see the mark there.

## Local groups

Groups that exist only at your site, such as `local.*` or `example.*`, work like any other: add them to the catalogue and give readers access. Two things keep them local:

- **Do not relay them.** Exclude the hierarchy in every downstream peer's subscription limit, for example `*,!local.*` (chapter 9). Without that, a downstream that asks for `*` receives them.
- **Give them a buffer of their own** if you want to keep them longer than the main feed (chapter 6).

## Control messages

A `newgroup` or `rmgroup` control message asks every site to create or remove a group; a `checkgroups` lists every group of a hierarchy. gonn does not act on any of them by itself. It accepts and relays the control article under the ordinary rules, so it must be posted to a carried group, and puts it on a review list if it could change your catalogue. A `newgroup` for a group you already carry with the same moderation and description, or an `rmgroup` for a group you do not carry, is not listed.

### The review list

The list is kept in `metadata.sqlite`, not in `groups.yaml`; feeds never write your catalogue file. It holds at most one entry per command and group (`newgroup comp.lang.zig`), and one per scope for `checkgroups`. A newer message for the same key replaces the older entry, so a feed that repeats itself does not grow the list.

The list holds at most `GONN_MAX_PENDING_CONTROLS` entries, 10,000 by default. Once it is full, a message for a new key is not listed, although the article is still filed and relayed, and gonn logs at most one warning a minute:

```text
WARN pending control list full, control messages are not listed limit=10000 message-id=<flood@example.net> command=newgroup group=alt.flood
```

If you see it, look at the list for a flood from one sender, and ignore what you do not want. The [environment reference](../reference/environment.md#control-messages) has the setting.

List what is waiting:

```console
$ gonn group control list --site /var/lib/gonn
pending: 2 of at most 10000
<newgroup-comp.lang.zig@example.org>	newgroup comp.lang.zig	The Zig programming language.
<rmgroup-alt.old@example.org>	rmgroup alt.old
```

The first line counts the entries; `--limit <n>` lists only the oldest `n`. Apply a `newgroup` or `rmgroup` to your catalogue, by its exact Message-ID:

```sh
gonn group control approve --site /var/lib/gonn '<newgroup-comp.lang.zig@example.org>'
```

Or dismiss it without changing anything:

```sh
gonn group control ignore --site /var/lib/gonn '<rmgroup-alt.old@example.org>'
```

Quote the Message-ID: the angle brackets mean something to the shell.

A `newgroup` usually brings the group's description, which `LIST NEWSGROUPS` shows readers. gonn reads it as RFC 5537 asks: from the `application/news-groupinfo` part of the message, or else from the line after `For your newsgroups file:`. The list shows it after the group, and approving the `newgroup` sets it, also for a group you already carry. gonn uses it only when that line names the same group, agrees on ` (Moderated)`, and follows the [description rules](../reference/cli.md#group-descriptions). Otherwise it logs `newgroup description not used` with the reason, and approving the message creates the group without a description, or keeps the one it has.

Before approving, check that the message is genuine. Anyone can post a control message. For the Big-8 hierarchies, compare with the announcements in `news.announce.newgroups` and the hierarchy's official lists; for other hierarchies, with their maintainers' lists. gonn does not verify PGP signatures on control messages.

Review the list weekly (chapter 12).

### `checkgroups`

A `checkgroups` message (`Control: checkgroups de.comp #2026121401`) lists every group in its scope, here `de.comp` and the groups below it, with a serial number. gonn does not apply it by itself when you approve it. It writes a shell script that brings your catalogue in line with the message inside the scope, which you read, edit and run, as with INN's `docheckgroups`.

- The scope is the hierarchies the Control header names, or, without them, the top-level hierarchies of the listed groups. Groups outside the scope are never touched.
- A higher serial for the same scope replaces the pending entry; a lower or equal one is ignored. Serials of any length compare as numbers. A message without a serial never replaces one with a serial. Between messages without serials, the later `Date` wins.
- Once you have applied one by running its script, gonn remembers its serial for that scope. A later message for the same scope with a smaller serial, or with none, is not listed, so a replay cannot undo your change; gonn logs `checkgroups older than the applied one, not listed`. Ignoring a message records nothing. If the serial was wrong, or the maintainer starts again at a smaller number, forget it with `gonn group control forget de.comp` ([applied serials](../reference/cli.md#applied-serials)).
- A line ending in ` (Moderated)` lists a moderated group. The rest of the line after the name is the group's description; one that breaks the description rules is dropped and logged, and the group stays listed. Lines with an invalid group name, a repeated group or a group outside the scope are skipped and counted in the script.
- A MIME body is read as RFC 5537 says: the `application/news-checkgroups` part of a `multipart/mixed` body, or the whole body.
- A body over `GONN_CHECKGROUPS_MAX_BYTES` (1 MiB) or `GONN_CHECKGROUPS_MAX_LINES` (20,000) is not listed, and nothing is logged. **An alt-wide `checkgroups`, about 20,500 lines and 1.07 MB, exceeds both on purpose.** Raise both settings if you want to review one. All pending group lists together are capped at `GONN_MAX_PENDING_CHECKGROUPS_BYTES` (64 MiB); past it, a `checkgroups` is not listed and gonn warns once a minute.

An example. The site carries `de.comp.lang.c` and `de.comp.lang.go` (both unmoderated), `de.comp.os.os2`, and `de.rec.misc`, and gets this message in `de.admin.news.announce`:

```text
Control: checkgroups de.comp #2026121401
Message-ID: <cg-de.comp-2026121401@example.org>

de.comp.lang.c		Die Programmiersprache C. (Moderated)
de.comp.lang.go		Die Programmiersprache Go.
de.comp.os.linux	Linux.
de.comp.os.unix		Unix.
de.rec.misc		Outside the scope.
de.comp..broken		An invalid name.
```

It is listed with its scope and serial:

```console
$ gonn group control list --site /var/lib/gonn
pending: 1 of at most 10000
<cg-de.comp-2026121401@example.org>	checkgroups de.comp #2026121401
```

`approve` refuses a `checkgroups` and names this command. The script changes the groups and then records the message as applied, with `approve --applied`.

When the site carries no group in a scope hierarchy, the line ends in `(new to this site: <hierarchy>)`, and the script warns that it adds the whole hierarchy.

Print the script to a file. This changes nothing:

```console
$ gonn group control checkgroups --site /var/lib/gonn '<cg-de.comp-2026121401@example.org>' > de.comp.sh
$ cat de.comp.sh
set -eu
SITE=${GONN_SITE:-'/var/lib/gonn'}
GONN=${GONN:-'/usr/local/bin/gonn'}

# gonn checkgroups script: brings the carried groups inside the scope in line
# with the message. Edit the change lines between <<'EOF' and EOF as needed,
# then run it with sh. The last command records the serial as applied
# and dismisses the pending entry.
#
# Scope: de.comp
# Serial: 2026121401
# Date: Mon, 14 Dec 2026 06:00:00 +0000
# Sender: de.admin <moderator@example.org>
# Message-ID: <cg-de.comp-2026121401@example.org>
# Skipped lines: 2 (invalid group names, repeats, or groups outside the scope)
# Changes: 2 to add, 1 to remove, 1 to re-moderate, 2 to describe

"$GONN" group apply --site "$SITE" <<'EOF'
add de.comp.os.linux unmoderated Linux.
add de.comp.os.unix unmoderated Unix.
remove de.comp.os.os2
moderate de.comp.lang.c true
describe de.comp.lang.c Die Programmiersprache C.
describe de.comp.lang.go Die Programmiersprache Go.
EOF
"$GONN" group control approve --applied --site "$SITE" '<cg-de.comp-2026121401@example.org>'
```

`de.rec.misc` and the invalid name are the two skipped lines. The new groups get the message's descriptions, and the two carried groups, which have none yet, get a `describe` line each; a group whose description already matches gets none. `de.comp.os.os2` is to be removed because the message no longer lists it; a script removes every carried group inside the scope that the message does not list, whether it has articles or not.

Edit the lines between `<<'EOF'` and `EOF`. To keep `de.comp.os.os2`, delete its `remove` line. **The script does not ask before it removes groups**, so read the `remove` lines before you run it. Then run it as the daemon user:

```console
$ sed -i '/^remove de\.comp\.os\.os2$/d' de.comp.sh
$ sh de.comp.sh
applied 5 changes: 2 added, 0 removed, 1 moderation set, 2 descriptions set
<cg-de.comp-2026121401@example.org>
$ gonn group list --site /var/lib/gonn
de.admin.news.announce	unmoderated
de.comp.lang.c	moderated (wrapped)	Die Programmiersprache C.
de.comp.lang.go	unmoderated	Die Programmiersprache Go.
de.comp.os.linux	unmoderated	Linux.
de.comp.os.os2	unmoderated
de.comp.os.unix	unmoderated	Unix.
de.rec.misc	unmoderated
$ gonn group control list --site /var/lib/gonn
pending: 0 of at most 10000
applied checkgroups de.comp #2026121401
```

The last line is the serial gonn remembers for the scope.

The changes are applied together, with one write to `groups.yaml`. If any line is invalid, for example because the catalogue changed since the script was printed, nothing is applied, every failing line is named, and `set -e` stops the script before it dismisses the entry. Print the script again and start over. Every value in the script is quoted, so a hostile group name or Message-ID cannot run commands. To drop a `checkgroups` without running its script, `ignore` it.

### Many changes at once

`gonn group apply` is the command the script uses, and you can use it yourself. It reads one change per line from standard input, `add <name> [moderated|unmoderated] [<description>]`, `remove <name>`, `moderate <name> true|false`, `moderate <name> true plain|wrapped` or `describe <name> [<description>]`, checks them all against the catalogue, and applies them with one write, or none of them:

```console
$ printf 'add de.comp.misc\nremove de.comp.os.os2\n' | gonn group apply --site /var/lib/gonn
applied 2 changes: 1 added, 1 removed, 0 moderation set, 0 descriptions set
```

Lines from a pipe, a file or a heredoc, as in the checkgroups script, are applied without a question. If you type the lines on a terminal and end them with Ctrl-D, `group apply` asks before it removes groups, and names them; `--yes` skips the question:

```text
Apply these changes and remove 1 group: de.comp.os.os2? [y/N]
```

Blank lines and text after `#` are ignored, and each group may appear on one line only, or on one `moderate` and one `describe` line. A description is the rest of its line, so a `#` in it is part of it, but it cannot start with one: after `add <name>` that is a comment, and a `describe` line with it is refused. `describe` without a description clears it:

```sh
gonn group apply --site /var/lib/gonn <<'EOF'
add microsoft.public.dotnet.languages.csharp The C# language
add de.admin.infos moderated Ankuendigungen
describe comp.lang.go The Go programming language
EOF
```

A batch with an invalid line changes nothing:

```console
$ printf 'add de.comp.misc\nmoderate de.rec.misc maybe\n' | gonn group apply --site /var/lib/gonn
gonn: 2 invalid lines, nothing applied:
line 1: group "de.comp.misc" is already carried
line 2: want moderate <name> true|false, or moderate <name> true plain|wrapped
```

## Group patterns

Group patterns select groups throughout gonn: storage rules, peer subscriptions and limits, reader access, and the [moderators list](../reference/site-directory.md#the-moderators-list). They all use this syntax.

A pattern is a comma-separated list of terms:

| Term | Matches |
|---|---|
| `comp.lang.go` | Exactly that group |
| `comp.lang.*` | Every group below `comp.lang`, but not `comp.lang` itself |
| `*` | Every group |
| `!term` | Excludes what `term` matches |

Spaces around commas are ignored. No other wildcards exist: `comp*`, `*.binaries.*`, and `comp.lang.?` are errors.

When several terms match a group, the **most specific** wins. Specificity is the number of name components in the term: `*` has none, `comp.*` has one, `comp.lang.*` and `comp.lang` have two, `comp.lang.go` has three. If an including and an excluding term are equally specific, **the exclusion wins**. The order of terms does not matter.

| Pattern | `comp.lang.go` | `comp.test` | `comp` | `sci.math` |
|---|---|---|---|---|
| `comp.*` | yes | yes | no | no |
| `comp,comp.*` | yes | yes | yes | no |
| `comp.*,!comp.test` | yes | no | no | no |
| `*,!comp.*` | no | no | yes | yes |
| `!comp.*,comp.lang.*` | yes | no | no | no |
| `comp.*,!comp.*` | no | no | no | no |
| *(empty)* | no | no | no | no |

**An empty pattern selects nothing.** A reader account or subscription with no pattern sees or receives no groups.

Patterns match names; they do not require the groups to be carried. A pattern for `comp.*` keeps working as you add groups below `comp`.

For storage rules, a rule applies to a crosspost if its pattern matches **any** of the article's groups. For peer subscriptions, the same holds: one matching group is enough to send the whole article.

## See also

- [Setting up storage](06-storage.md), for storage rules
- [Reader accounts](10-readers.md#set-up-moderated-groups), for mail to moderators and accounts that moderate
- [Configuration](05-configuration.md), for editing files by hand
- [Glossary](../reference/glossary.md)
