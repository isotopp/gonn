# 7. Newsgroups and control messages

A gonn site carries only the newsgroups in its **catalogue**. This chapter explains how the catalogue controls what the site accepts and shows, how to build and maintain it, how gonn handles `newgroup` and `rmgroup` control messages, and the group pattern syntax that the rest of gonn uses.

## What the catalogue decides

The catalogue is the list of carried groups, each marked moderated or unmoderated. It is kept in `groups.yaml` in the site directory.

- **Transit.** An article offered by a peer is accepted only if at least one of its newsgroups is carried. A crosspost to one carried group and several uncarried ones is accepted; it gets article numbers, and appears to readers, only in the carried group.
- **Readers.** Readers see only carried groups, and only those their account allows.
- **Posting.** Readers can post only to carried, unmoderated groups their account allows.

**A new site carries no groups and refuses every article.** Building the catalogue is one of the first things to do.

The catalogue does not decide what you send to downstream peers; their subscriptions do (chapter 9). But since gonn only relays what it accepts, a group you do not carry is never relayed.

## Managing groups

Add a group:

```sh
gonn operator group add --site /var/lib/gonn comp.lang.go
gonn operator group add --site /var/lib/gonn comp.lang.c.moderated --moderated
```

List the catalogue:

```console
$ gonn operator group list --site /var/lib/gonn
comp.lang.c.moderated	moderated
comp.lang.go	unmoderated
```

Change whether a group is moderated:

```sh
gonn operator group moderate --site /var/lib/gonn comp.lang.go true
```

Stop carrying a group:

```sh
gonn operator group remove --site /var/lib/gonn comp.lang.go
```

Each command takes effect at once. Group names follow the usual Netnews rules: dot-separated components of letters, digits, `+`, `-`, and `_`, with no empty components.

### What removing a group does

- New offers for the group are refused, unless the article is also posted to another carried group.
- Readers no longer see the group or its articles.
- Articles already stored stay in their buffers until they are overwritten or expire. If you carry the group again before then, readers see them again.

## Building the catalogue

Adding groups one at a time is fine for a small site. To carry a large part of Usenet, start from a list your upstream provides. Most news servers can supply their `active` file, one group per line:

```text
comp.lang.go 0000012345 0000000001 y
comp.lang.c.moderated 0000000987 0000000001 m
```

The fourth field is the posting status: `y` for unmoderated, `m` for moderated. Other values (`n`, `x`, `j`, `=...`) mark groups that are closed, removed, junk, or aliases.

**(gap: gonn has no command to import an `active` file.)** Generate `groups.yaml` from it instead. This keeps the `y` and `m` groups and drops the rest:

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
gonn operator group list --site /var/lib/gonn | wc -l
```

This replaces the whole catalogue, including the list of control messages waiting for review. Review those first (`gonn operator controlmsg list`), or copy the `pending:` section from the old file into the new one.

Check that `reload` succeeds before relying on the new catalogue: an invalid name in the file makes it fail, and the daemon keeps the old catalogue.

## Moderated groups

In a moderated group, posts must be approved by the group's moderator before they appear. gonn treats moderation as follows:

- **From peers:** articles for moderated groups are accepted like any other. They have already been approved upstream.
- **From readers:** a post to a moderated group is refused, including a crosspost that names one. **(gap: gonn cannot forward submissions to a moderator.)** Tell readers to email the moderator.
- **To readers:** `LIST ACTIVE` shows the group with status `n` (posting not allowed here), so newsreaders can warn before posting.

Mark a group moderated when the wider Usenet treats it so; the `m` flag in an upstream's `active` file is the usual source.

## Local groups

Groups that exist only at your site, such as `local.*` or `example.*`, work like any other: add them to the catalogue and give readers access. Two things keep them local:

- **Do not relay them.** Exclude the hierarchy in every downstream peer's subscription limit, for example `*,!local.*` (chapter 9). Without that, a downstream that asks for `*` receives them.
- **Give them a buffer of their own** if you want to keep them longer than the main feed (chapter 6).

## Control messages

A `newgroup` or `rmgroup` control message asks every site to create or remove a group. gonn does not act on them automatically. It accepts and relays the control article under the ordinary rules, so it must be posted to a carried group, and adds it to a review list if it would change your catalogue. A `newgroup` for a group you already carry with the same moderation, or an `rmgroup` for a group you do not carry, is not listed.

List what is waiting:

```console
$ gonn operator controlmsg list --site /var/lib/gonn
<newgroup-comp.lang.zig@example.org>	newgroup comp.lang.zig
<rmgroup-alt.old@example.org>	rmgroup alt.old
```

Apply one to your catalogue, by its exact Message-ID:

```sh
gonn operator controlmsg approve --site /var/lib/gonn '<newgroup-comp.lang.zig@example.org>'
```

Or dismiss it without changing anything:

```sh
gonn operator controlmsg ignore --site /var/lib/gonn '<rmgroup-alt.old@example.org>'
```

Quote the Message-ID: the angle brackets mean something to the shell.

Before approving, check that the message is genuine. Anyone can post a control message. For the Big-8 hierarchies, compare with the announcements in `news.announce.newgroups` and the hierarchy's official lists; for other hierarchies, with their maintainers' lists. gonn does not verify PGP signatures on control messages.

Review the list weekly (chapter 12). It lives in `groups.yaml` alongside the catalogue.

## Group patterns

Group patterns select groups throughout gonn: storage rules, peer subscriptions and limits, and reader access. They all use this syntax.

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
- [Configuration](05-configuration.md), for editing files by hand
- [Glossary](../reference/glossary.md)
