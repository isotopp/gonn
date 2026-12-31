# 7. Newsgroups and control messages

A gonn site carries only the newsgroups in its **catalogue**. This chapter explains how the catalogue controls what the site accepts and shows, how to build and maintain it, what gonn does with the control messages that create and remove groups, how you decide on groups that it does not know, and the group pattern syntax that the rest of gonn uses.

## What the catalogue decides

The catalogue is the list of carried groups, each marked moderated or unmoderated and with an optional description. It is kept in `groups.yaml` in the site directory.

- **Transit.** An article offered by a peer is filed in your groups only if at least one of them is carried. One that names only unknown groups goes to [`junk`](#unknown-groups), or is rejected if that is off. A crosspost to one carried group and several uncarried ones is accepted; it gets article numbers, and appears to readers, only in the carried group. An article that was rejected or went to `junk` does not come into its group later, when you have added that ([chapter 9](09-subscriptions.md#your-catalogue-is-the-filter)).
- **The spam filter** comes last. It can drop an article that would otherwise be filed ([chapter 19](19-spam-filter.md)). At first it only reports. The page **Spam hits** of the [admin interface](20-admin-interface.md#spam-hits-is-the-filter-right) says what became of an article.
- **Readers.** Readers see only carried groups, and only those their account allows.
- **Posting.** Readers can post only to carried groups their account allows. Posts to moderated groups [go to the moderator](#moderated-groups) first.

**A new site carries no groups, so readers see no article.** What peers send goes to [`junk`](#unknown-groups), except [signed control messages](#control-messages) of the Big 8 and `de.*`, which create groups. Building the catalogue is one of the first things to do.

The catalogue does not decide what you send to downstream peers; their subscriptions do (chapter 9). But gonn relays only what it files in a carried group, so an article for unknown groups alone is never relayed.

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

See one group: how it is moderated, where its articles are stored, and which peers get it. For a moderated group it also has the moderator's address:

```console
$ gonn group show --site /var/lib/gonn comp.lang.go
comp.lang.go
description: The Go programming language
moderation: unmoderated
articles: by rule default to metabuf default
peers that get it: downstream.example.com, theirside.example.com
```

**In the browser,** the page **Groups** of the [admin interface](20-admin-interface.md) does all this. It finds a group by a part of its name, and the page of a group shows what `group show` prints.

Readers see the descriptions with `LIST NEWSGROUPS`, which adds ` (Moderated)` to the description of a moderated group and leaves out groups without one (chapter 10). A description is one line of at most 512 bytes, words separated by spaces or TABs, and may not contain `(Moderated)`; gonn refuses any other and names the group. The full rules, and how to set a description that is not UTF-8, are in the [CLI reference](../reference/cli.md#group-descriptions).

Each command takes effect at once. On a terminal, `remove` first says [what it does](#what-removing-a-group-does) and then asks (`Stop carrying group comp.lang.go? [y/N]`); answer `y`, or pass `--yes`. In the browser you type the name of the group instead. Group names follow the usual Netnews rules: dot-separated components of letters, digits, `+`, `-`, and `_`, with no empty components.

### What removing a group does

- New articles in the group go to [`junk`](#unknown-groups) or are rejected, unless they are also posted to another carried group. After a few of them, gonn proposes the group. To keep it away, put it on the [junk list](#the-junk-list).
- Readers no longer see the group or its articles.
- Articles already stored stay in their buffers until they are overwritten or expire. If you carry the group again before then, readers see them again.

## Building the catalogue

Adding groups one at a time is fine for a small site. To carry a large part of Usenet, start from a list your upstream provides. Most news servers can supply their `active` file, one group per line:

```text
comp.lang.go 0000012345 0000000001 y
comp.lang.c.moderated 0000000987 0000000001 m
```

The fourth field is the posting status: `y` for unmoderated, `m` for moderated. Other values (`n`, `x`, `j`, `=...`) mark groups that are closed, removed, junk, or aliases.

For a hierarchy that publishes a `checkgroups` message, a signed one adds the whole list [by itself](#signed-messages-take-effect-at-once), and for any other gonn makes a script that does ([`checkgroups`](#checkgroups)). From an `active` file, generate `groups.yaml`. This keeps the `y` and `m` groups and drops the rest:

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
- **Plain**. The post itself becomes the mail, but from your site, as a mailing list sends it: `From` is `"<poster> via <path-identity>" <mail.from>`, and the poster's `From` moves to `X-Original-From`. Lines that only mail needs are left out: `Bcc`, `Sender`, `Return-Path`, `Authentication-Results`, `DKIM-Signature` and all that begin with `Resent-`. All other lines and the body are the post's.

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

A `newgroup` or `rmgroup` control message asks every site to create or remove a group; a `checkgroups` lists every group of a hierarchy. Anyone can post one, with any sender. The administrations of many hierarchies therefore sign theirs with PGP, and gonn checks the signature:

- **A message with a good signature takes effect at once**, if you have the key, it is on, and it is good for the groups. gonn calls such a message **genuine**.
- **Any other waits for you** on the [review list](#the-review-list), if it could change your catalogue. An `rmgroup` or `checkgroups` whose article names no group you carry does not get there: it is treated like [any article for unknown groups](#unknown-groups).
- **A message with a bad signature** is forged or damaged. gonn logs it and does not list it.

This needs a key that is switched on ([chapter 5](05-configuration.md#signed-control-messages)). Without one, nothing is genuine.

### Signed messages take effect at once

**A new site has the keys of the Big 8 and of `de.*`, switched on.** Four more are there [switched off](#the-keys). The Big 8 are `comp.*`, `humanities.*`, `misc.*`, `news.*`, `rec.*`, `sci.*`, `soc.*` and `talk.*`. If you change nothing, this follows:

- A genuine `newgroup` creates the group, or changes its moderation and description. The article may name no group that you carry, since most hierarchies announce a group in that group alone.
- A genuine `rmgroup` removes the group.
- A genuine `checkgroups` brings your catalogue in line with its list: it adds the groups you lack, corrects moderation and descriptions, and **removes every group of the hierarchy that it does not list.**

**A small or empty site grows by the whole hierarchy.** The `checkgroups` of `de.*` of December 2026 gave an empty site 233 groups. Accounts whose pattern selects them see them, peers whose subscription selects them get them, and their articles need room in your buffers.

**Groups of your own inside such a hierarchy are removed.** On a site that carried `local.test`, `comp.lang.c`, `de.comp.lang.c` and its own `de.example.talk`, the same message did this:

```text
INFO genuine group control message applied command=checkgroups scope=de added=232 changed=de.comp.lang.c removed=de.example.talk message-id=<…> key=5BB05288BF55194F667DC2AE16262825
```

Add such a group again soon, and its articles [are back](#what-removing-a-group-does). To keep such groups for good, give them a hierarchy of their own, such as `example.*`, or [take them out of the key's pattern](#carry-only-a-part-of-a-hierarchy).

**Some things are never touched:** groups that the key's pattern does not select, in the example `local.test` and `comp.lang.c`; the [control groups](#the-control-groups); and the [form of the mail](#wrapped-or-plain-mail) of a group that stays moderated.

gonn logs one line for each message, as above. It is a warning if a `checkgroups` removes 10 groups or more, or more than half of those you carry in its scope.

#### Old messages and your own commands

**An old message that comes again changes nothing.** gonn remembers for each group and each scope when the last message applied was signed, and applies only newer ones, in whatever order they arrive ([the exact rules](../reference/cli.md#genuine-messages)).

**Your own commands count until the next, newer message.** If you remove `de.comp.lang.perl` with `gonn group remove`, an old message does not bring it back, but the next `checkgroups` for `de.*` does. The same holds for a group you add, or whose description or moderation you change. For a lasting exception, change the pattern of the key.

### Carry only a part of a hierarchy

Do this before you connect the first peer. Changing a key does not undo what a message has done already.

**To carry some groups of a hierarchy, narrow the pattern of its key.** `<key>` in these commands is the fingerprint, or at least eight digits from its start or end; `D3033C99` is the key of `de.*`:

```console
$ gonn group control key pattern --site /var/lib/gonn D3033C99 'de.comp.*' | cut -d' ' -f1,2
changed 5BB05288BF55194F667DC2AE16262825
```

A `newgroup` or `rmgroup` for `de.comp.*` still takes effect by itself. **A `checkgroups` for all of `de.*` now waits for review**, as `wrong hierarchy`, since it also speaks of groups the key is no longer good for. When one comes, print its [script](#the-checkgroups-script), and take out the `add` lines you do not want:

```sh
gonn group control checkgroups --site /var/lib/gonn '<cg-de@example.org>' > de.sh
sed -e '/^add de\.comp\./b' -e '/^add /d' de.sh > part.sh
```

Read `part.sh`, above all its `remove` lines, and run it with `sh part.sh`.

**To protect groups of your own,** exclude them, for example with the pattern `'de.*,!de.example.*'`. The `checkgroups` messages for the whole hierarchy then wait too, and their script has a `remove` line for each of your groups. Delete those lines.

**To decide on everything yourself, switch the key off:**

```sh
gonn group control key disable --site /var/lib/gonn 0C18C8B7
```

`0C18C8B7` is the key of the Big 8. A `newgroup` for a new group then waits on the review list, and `gonn group unknown list` [proposes the group](#from-the-list-to-the-decision). **An `rmgroup` or `checkgroups` reaches the list only if its article names a group you carry.** Those of `de.*` name `de.admin.news.announce`; carry that group if you want to see them.

### The keys

The keys come with gonn, or from you. gonn never takes a key from an article, and asks the network only when [you tell it to](#refresh-the-keys). List them, here on a new site:

```console
$ gonn group control key list --site /var/lib/gonn | cut -f1-5
45200BD5A121EA7CEFB2956C25754D27	off	nl.*	RSA 1024	1997-01-08
55A1EAA843E0E904FBE50572003A99CC	off	at.*	RSA 1024	1997-04-10
5BB05288BF55194F667DC2AE16262825	on	de.*	RSA 1024	1996-05-18
8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7	on	comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*	RSA 4096	2021-03-14
BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B	off	us.*	DSA 1024	2008-08-29
D5F369B297573622015354E7FA423E89970EB10B	off	fr.*	RSA 4096	2020-11-20
```

**To carry `at.*`, `fr.*`, `nl.*` or `us.*` as its administration says,** switch its key on. Its next `checkgroups` then [adds and removes groups](#signed-messages-take-effect-at-once), as for `de.*`. The keys of `at.*`, `nl.*` and `us.*` have only 1024 bits, which is [weak](15-security.md#control-messages).

The fields are the fingerprint, the state, the groups the key is good for, its type and its date. The sixth field, cut off here, has the user IDs. They prove nothing: whoever makes a key writes them. A seventh field says `revoked` or `expired`, and is there only for such a key.

**Compare the fingerprint** with the one the hierarchy publishes, and the type and size too: for a key as old as that of `de.*`, somebody can make another one with the same fingerprint, but of another size. INN's sample [`control.ctl`](https://github.com/InterNetNews/inn/blob/main/samples/control.ctl) has the fingerprints of many hierarchies, among them these, except for `at.*`.

**Import a key** for another hierarchy from a file you got from its administration. On a terminal, gonn shows the key and asks before it installs it. Here the key of the Big 8 is imported again after it was removed, for two hierarchies only:

```console
$ gonn group control key import --site /var/lib/gonn big8.asc --pattern 'comp.*,news.*'
Fingerprint: 8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7
Type:        RSA 4096, created 2021-03-14
User IDs:    news.announce.newgroups
Let this key sign control messages for comp.*,news.*? [y/N] y
imported 8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7 (news.announce.newgroups) for comp.*,news.*, on
```

The key is on from then on. The pattern `*`, for all groups, is refused: the owner of the key could change your local groups with it.

| To | Command |
|---|---|
| Change the groups a key is good for | `gonn group control key pattern <key> <patterns>` |
| Switch a key off, but keep it | `gonn group control key disable <key>` |
| Switch it on again | `gonn group control key enable <key>` |
| Remove a key | `gonn group control key remove <key>` |
| Install the keys that come with gonn where they are missing | `gonn group control key defaults` |
| Fetch the published keys again | [`gonn group control key refresh`](#refresh-the-keys) |

**In the browser,** the page **Control keys** does all this. It takes the key as a file or as text, shows what is in it, and imports that key only after you have compared it. It also says which keys are weak, revoked or expired.

Each takes effect with the next message. `defaults` brings back a key you removed, that of the Big 8 or of `de.*` switched on, so switch one off to do without it for good. It does not change a key that is there.

- **An unknown key** signed a message that waits as `unknown key`, with the ID of the key. It may be a forger's, or a hierarchy may have a new key. Ask its administration, not the message.
- **A key past its expiry date** still counts: what is in the set and on is used. gonn logs the warning `group control message signed with a key past its expiry date`. Look whether the hierarchy has published a new one.
- **A revoked key** does not count: its owner has withdrawn it, and gonn treats its messages like forged ones. That holds also if it is past its expiry date. gonn knows only of a revocation that is in its copy of the key. A [refresh](#refresh-the-keys) fetches a newer copy, for the keys that come with gonn. When you hear of a revocation of another one, switch the key off.

**When a hierarchy changes its key,** import the new one with the pattern of the old, check that a message signed with it takes effect, and switch the old one off. To replace a key by a newer copy with the same fingerprint, refresh the keys, or remove it first. Messages that came before you had the key do not come again, except those that wait on the review list; add their groups by hand, or wait for the next `checkgroups`.

The [site directory reference](../reference/site-directory.md#the-keys-of-control-messages) describes the files.

#### Refresh the keys

Each release of gonn has the keys as they were published then. Between releases, fetch them yourself, a few times a year or when a hierarchy announces a new key:

```sh
gonn group control key refresh --site /var/lib/gonn
```

In the browser, it is **Refresh the keys…** on the page **Control keys**. gonn does it only when you ask. It fetches the key of `de.*` from `www.dana.de`, and the others that come with gonn from `ftp.isc.org`, over HTTPS. A firewall has to let it out to port 443 there. A key that you got elsewhere stays as it is, also a new one that you accepted here, until a release of gonn knows it. gonn uses the proxy in `HTTPS_PROXY`, if that is set for the service.

- **What is new in a key that you have is added:** a revocation, a new date, or another name. gonn takes only what the key itself has signed. Its groups stay, and whether it is on. A revocation that gonn has seen stays, also if the published copy lacks it.
- **A new key is never installed by itself.** gonn shows its fingerprint and type beside those of the old one. Compare them with what the administration of the hierarchy says elsewhere, such as in its group. Then answer the question of the command, or name the key in a script with `--accept <fingerprint>`. The new key gets the groups of the old one, and is on. Switch the old one off when messages come that are signed with the new.
- **If the published key may be revoked,** but gonn cannot check that, it says so and leaves the key as it was, and on. That is so if another key has revoked it, or if the revocation uses a hash that gonn does not know. Ask the administration of the hierarchy, and [switch the key off](#carry-only-a-part-of-a-hierarchy) if they have withdrawn it. gonn does not do that by itself, since anybody who controls the server could then switch off your keys.
- **If a server does not answer, or sends something that is no use,** the keys stay as they were, and gonn says so.

[Chapter 15](15-security.md#control-messages) says whom you trust with it.

### The control groups

gonn files these messages in groups of their own, and not in the groups they name:

| Group | Has |
|---|---|
| `control.newgroup`, `control.rmgroup`, `control.checkgroups` | The group control messages |
| `control.cancel` | Cancels, from peers and from your readers |

- **Every site has the four groups.** They need no entry in the catalogue, `gonn group list` does not show them, and the `group` commands and control messages cannot add, change or remove them.
- **Readers see them if the account's pattern selects them**, as `*` does ([chapter 10](10-readers.md#group-access)). Nobody can post to them.
- **Peers get what they got before.** gonn chooses by the groups an article names, so a peer that takes `comp.*` gets the cancels and `newgroup` messages for `comp.*` ([chapter 9](09-subscriptions.md#control-messages)).
- **You can store them apart** with a [storage rule](06-storage.md#control-messages).

To give a control group a description of your own, enter it with a `description` in `groups.yaml` and run `gonn reload`. Such an entry also makes it a carried group: `gonn group list` shows it, and articles from peers that name it are accepted.

### The review list

Here are the messages that did not take effect and could change your catalogue. A `newgroup` for a group you already carry with the same moderation and description, or an `rmgroup` for a group you do not carry, is not listed. The list is kept in `metadata.sqlite`, not in `groups.yaml`. It holds at most one entry per command and group (`newgroup comp.lang.zig`), and one per scope for `checkgroups`. A newer message for the same group or scope replaces the older entry, so a feed that repeats itself does not grow the list. One with a worse signature does not, so a stranger cannot push out a signed message.

The list holds at most `GONN_MAX_PENDING_CONTROLS` entries, 10,000 by default. Anybody can send a `newgroup` for an invented group, or a `checkgroups` for an invented hierarchy, so when the list is full, gonn makes room at the cost of those:

- **There is always room for a message with a good signature, and for a `newgroup` or `rmgroup` about a group you carry.** A `checkgroups` without a good signature goes for it, or a `newgroup` without one for a group you do not carry. Those for hierarchies you do not carry go first, those for new groups in yours next, and a `checkgroups` for hierarchies you carry last. Of the same kind, the last that came goes.
- **A `newgroup` or `checkgroups` for new groups is listed only** if one can go that would go before it. Otherwise what waits stays. So a flood does not push out what came before it. It can keep later messages without a good signature off the list, until you have dismissed it: the log warns of a full list.
- If there is nothing that can go, no message for a new group or scope is listed.

A `newgroup` or `rmgroup` for a name of more than 497 bytes is never listed.

An article is treated the same, whether its message is listed or not. gonn logs at most one warning a minute:

```text
WARN pending control list full, control messages are not listed limit=10000 message-id=<flood@example.net> command=newgroup group=alt.flood
```

If you see it, look at the list for a flood from one sender. `gonn group junk add` with a pattern [dismisses all the `newgroup` messages](#the-junk-list) of a hierarchy at once; `ignore` dismisses a single one. The [environment reference](../reference/environment.md#control-messages) has the setting.

List what is waiting:

```console
$ gonn group control list --site /var/lib/gonn
pending: 2 of at most 10000
<newgroup-comp.lang.zig@example.org>	newgroup comp.lang.zig	unsigned	The Zig programming language.
<rmgroup-alt.old@example.org>	rmgroup alt.old	unsigned
```

The first line counts the entries; `--limit <n>` lists only the first `n`. The oldest are first, but `newgroup` and `checkgroups` messages without a good signature for groups you do not carry come after all others. Of a `checkgroups` for many hierarchies, the list has the first 20 and says how many more there are; `gonn group control show` has them all. The third field says why the message waits:

| State | Why it waits | What to do |
|---|---|---|
| `unsigned` | It has no signature. `newgroup` messages for `de.alt.*` often have none, since anyone may create groups there. | Check it by other means, as below |
| `unknown key` | You do not have the key | See [the keys](#the-keys) |
| `key switched off` | The signature is good, but you switched the key off | Approve or ignore it |
| `wrong hierarchy` | The signature is good, but the key's pattern does not select all the groups. For a `checkgroups` it must select the whole scope. | Usually the result of a [narrowed pattern](#carry-only-a-part-of-a-hierarchy) |
| `cannot be checked` | The check is switched off, gonn cannot use the kind of signature, or the signature leaves out `Message-ID` or `Date`. For a `newgroup` of a group that you do not carry, also: no key that is on is for the group. The reason follows. | See [chapter 17](17-troubleshooting.md#control-messages-do-not-do-what-you-expect) |
| `good signature: … but not applied` | The message is genuine, but gonn leaves it to you, for one of the reasons below | Approve or ignore it; for a `checkgroups`, run its script |
| `not checked` | It was listed by a gonn that did not check signatures | Check it by other means |

A genuine message waits

- if it was signed longer ago than `articles.history-window`, though its article has a newer date. The Big 8 do not sign the date by which gonn judges an article's age, so anybody could send their old messages again;
- if it was signed more than 24 hours ahead. It would hold back every other message until then;
- if `groups.yaml` has [changes that are not loaded](05-configuration.md#editing-files-by-hand), which stop the `group` commands too, or cannot be read or written. So load your edits soon;
- if it is a `checkgroups` without a single valid group, which would remove the whole hierarchy;
- if the signature leaves out `Content-Type` or `Content-Transfer-Encoding`, and the message says something else without that header. Somebody may have added or changed it on the way. Read the article before you approve it;
- if it is a `checkgroups` whose body has parts or is encoded, no signed header says so, and it would give other groups or another moderation when read as plain text. The header may have been lost or replaced on the way. The reason says what gonn found, and the review list has the list from the parts, or decoded, if gonn can read one. Compare it with the article or with another copy of the message. If the reason says that there is no list, do not run the script: ignore the message, and wait for the next one;
- if gonn cannot read in `metadata.sqlite` which `checkgroups` it applied last.

gonn does not try such a message again: it stays until you approve or ignore it, or a newer one takes effect.

Read a message before you decide. This shows who sent it, what approving it would change now, and below that the header and the text of the article:

```console
$ gonn group control show --site /var/lib/gonn '<cg-de.comp-2026121401@example.org>' | head -n 8
message: <cg-de.comp-2026121401@example.org>
command: checkgroups de.comp #2026121401
signature: unsigned
sender: de.admin <moderator@example.org>
date: 2026-12-14T06:00:00Z
received: 2026-12-14T06:00:12Z
lists: 4 groups, 2 lines skipped
its script: 2 to add, 1 to remove, 1 to re-moderate, 2 to describe
```

A `newgroup` or `rmgroup` has the line `approving it:` in place of the last two. Anybody can write any sender.

Apply a `newgroup` or `rmgroup` to your catalogue, by its exact Message-ID:

```sh
gonn group control approve --site /var/lib/gonn '<newgroup-comp.lang.zig@example.org>'
```

Or dismiss it without changing anything:

```sh
gonn group control ignore --site /var/lib/gonn '<rmgroup-alt.old@example.org>'
```

Quote the Message-ID: the angle brackets mean something to the shell.

A `newgroup` usually brings the group's description, which `LIST NEWSGROUPS` shows readers. gonn reads it as RFC 5537 asks: from the `application/news-groupinfo` part of the message, or else from the line after `For your newsgroups file:`. The list shows it after the group, and approving the `newgroup` sets it, also for a group you already carry. gonn uses it only when that line names the same group, agrees on ` (Moderated)`, and follows the [description rules](../reference/cli.md#group-descriptions). Otherwise it logs `newgroup description not used` with the reason, and approving the message creates the group without a description, or keeps the one it has.

Before approving a message without a good signature, check that it is genuine. For the Big-8 hierarchies, compare with the announcements in `news.announce.newgroups` and the hierarchy's official lists; for other hierarchies, with their maintainers' lists.

**In the browser,** the page **Control messages** has the same list, and each message a page with its text and what approving it would change. You can tick several and approve or ignore them together.

Review the list weekly ([chapter 12](12-maintenance.md#control-messages)).

### `checkgroups`

A `checkgroups` message (`Control: checkgroups de.comp #2026121401`) lists every group in its scope, here `de.comp` and the groups below it, with a serial number. If it waits for review, you do not approve it like a `newgroup`. gonn writes a shell script that brings your catalogue in line with the message inside the scope, which you read, edit and run, as with INN's `docheckgroups`. A genuine one makes the same changes without the script.

- The scope is the hierarchies the Control header names, or, without them, the top-level hierarchies of the listed groups. Groups outside the scope are never touched.
- One message waits for each scope. One with a higher serial takes its place.
- Once one has taken effect, by itself or by its script, gonn remembers its serial for that scope and lists no older one, so a replay cannot undo your change. If the serial was wrong, or the maintainer starts again at a smaller number, forget it with `gonn group control forget de.comp` ([applied serials](../reference/checkgroups.md#applied-serials)).
- **An alt-wide `checkgroups`, about 20,500 lines and 1.07 MB, is not listed, on purpose,** and nothing is logged. It exceeds both `GONN_CHECKGROUPS_MAX_BYTES` and `GONN_CHECKGROUPS_MAX_LINES` ([settings](../reference/environment.md#control-messages)). Raise both if you want to review one.
- One for more than 1,000 hierarchies is not listed either, and the log says so. A real one is for a few.

The [reference](../reference/checkgroups.md) has the exact rules: how gonn reads the message, which lines it skips, and which of two messages is the newer one.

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
<cg-de.comp-2026121401@example.org>	checkgroups de.comp #2026121401	unsigned
```

`approve` refuses a `checkgroups` and names the command that prints the script. The script changes the groups and then records the message as applied, with `approve --applied`.

When the site carries no group in a scope hierarchy, the line ends in `(new to this site: <hierarchy>)`.

#### A checkgroups in the browser

The [admin interface](20-admin-interface.md) does the same without a script. **Choose the changes** on the page of the message shows all of them. All are ticked but the removals, and a filter finds groups by name or description. gonn makes the ticked changes in one step and records the message as applied. What you left out stays as it is, and comes up again only with a newer `checkgroups`. If one of these groups changes while you choose, gonn changes nothing and shows the new comparison.

#### The checkgroups script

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
# Signature: unsigned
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

`SITE` is the daemon's site directory, and `GONN` the binary of the running daemon, both as absolute paths. Set `GONN_SITE` or `GONN` in the environment to use others.

**The header** says which message this is and what the script would do. `Sender` is the message's `Sender`, else its `From`, and `Serial` is `none` without one. If the site carries no group in a scope hierarchy, a line `# WARNING: this site carries no group in <hierarchies>` says that the script adds the whole hierarchy. Characters in the sender that a terminal would act on, or that change the direction of writing, are left out, and control characters in the other values are printed as `?`.

**The change lines** are one for each difference inside the scope. Groups outside it are never named.

| Line | For |
|---|---|
| `add` | A listed group that you do not carry, with its moderation and description. Its [mail](#wrapped-or-plain-mail) is wrapped if it is moderated |
| `remove` | Every group inside the scope that you carry and the message does not list, whether it has articles or not |
| `moderate` | A group whose moderation differs. One that stays moderated keeps the form of its mail |
| `describe` | A group for which the message gives another description. One without a description in the message keeps its own |

In the example, `de.rec.misc` and the invalid name are the two skipped lines. The two carried groups that the message lists have no description yet, so they get a `describe` line each. `de.comp.os.os2` is to be removed because the message no longer lists it.

`group apply` cannot take a description that is not UTF-8, or one that starts with `#`. One with characters that act without being seen, such as those that change the direction of writing, could deceive you when you read the script. The script leaves all of these out, and names the groups in a line `# Descriptions left out, not UTF-8, starting with #, or with characters that cannot be seen:`. The same goes for the browser, and for a genuine `checkgroups` that takes effect by itself. Set the ones that are not UTF-8 by hand in `groups.yaml`, and the others with `gonn group describe` ([descriptions](../reference/cli.md#group-descriptions)).

Edit the lines between `<<'EOF'` and `EOF`. A group whose line you delete stays as it is. To keep `de.comp.os.os2`, delete its `remove` line. **The script does not ask before it removes groups**, so read the `remove` lines before you run it. Then run it as the daemon user:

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

The last command of the script recorded the message as applied and took it off the list. The last line is what gonn remembers for the scope: the serial, and when the message was signed if it had a good signature.

The changes are applied together, with one write to `groups.yaml`. If any line is invalid, for example because the catalogue changed since the script was printed, nothing is applied, every failing line is named, and `set -e` stops the script before it dismisses the entry. Print the script again and start over. Every value in the script is quoted, and only names and descriptions that follow the rules get into it, so a hostile message cannot run commands. To drop a `checkgroups` without running its script, `ignore` it.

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

## Unknown groups

Peers send articles for groups that you do not carry, and new groups appear all the time. gonn keeps such articles for a while, counts them for each group, and proposes what to do. **You decide. gonn never creates a group because of articles.**

### The group `junk`

An article whose groups are all unknown goes into the group `junk`, if nothing else is wrong with it. The peer gets the same answer as for any article that was stored.

- **Readers do not see `junk`,** also not with the pattern `*`. An account sees it only if its pattern has the name itself, such as `'*,junk'`. That is meant for you, to look into it. Nobody can post there.
- **Nothing in `junk` is passed on** to other peers.
- **It has a buffer of its own,** of 256 MiB on a new site. When that is full, the oldest articles are overwritten. So strangers cannot push out the articles of your groups ([chapter 6](06-storage.md#the-buffer-for-junk)).

**On a new site `junk` is on. On a site that an older gonn made it is off** until you switch it on, which makes the buffer. No restart is needed:

```console
$ gonn group junk enable --site /var/lib/gonn
Make a buffer of 256 MiB on the disk for articles of unknown groups? [y/N] y
made buffer junk of 256 MiB
updated articles.junk
```

`gonn group junk disable` switches it off, and prints the commands that delete the buffer. gonn then rejects articles for unknown groups, as it did before there was `junk`. It counts them and proposes groups all the same.

The [spam filter](19-spam-filter.md) looks at these articles too, before they go to `junk`. What it drops goes to [`spam`](19-spam-filter.md#the-copies-in-spam), a group of the same kind, and does not count for the proposals below.

**Do not add a group called `junk` yourself.** The commands and `gonn reload` refuse it. But if you write it into `groups.yaml` and *restart* gonn, it is an ordinary group that you carry. Then `*` covers it, so readers see what is left in it, and articles for unknown groups are rejected. The log says at the start that the site carries a group `junk`. `gonn group remove junk` takes it out again, and `junk` works from then on.

### From the list to the decision

gonn proposes a group if a [`newgroup` for it waits](#the-review-list), or once 3 articles of 2 different authors have named it:

```console
$ gonn group unknown list --site /var/lib/gonn
proposals: 3
alt.fan.tea
  default: create, since the site carries groups in alt
  articles: 4, approved: 0, authors: 2
  first: 2026-12-29T21:50:46Z, last: 2026-12-29T21:50:46Z
  peers: up.example.com
  last article: <alt.fan.tea.625123@example.net> About alt.fan.tea
alt.recipes
  default: create, since a newgroup waits for review
  newgroup: <alt.recipes.54924@example.net> moderated, unsigned
  description: Recipes for all
odd.group
  default: junk all of odd, since the site carries no group in odd
  articles: 4, approved: 0, authors: 2
  first: 2026-12-29T21:50:46Z, last: 2026-12-29T21:50:46Z
  peers: up.example.com
  last article: <odd.group.742645@example.net> About odd.group
```

`--all` also shows the groups with fewer articles. The [reference](../reference/cli.md#unknown-groups) explains each line, and how gonn finds the default.

**Go through the list** on a terminal. gonn shows one group after the other and asks:

```console
$ gonn group unknown review --site /var/lib/gonn

1 of 3: alt.fan.tea
  default: create, since the site carries groups in alt
  articles: 4, approved: 0, authors: 2
  first: 2026-12-29T21:50:46Z, last: 2026-12-29T21:50:46Z
  peers: up.example.com
  last article: <alt.fan.tea.625123@example.net> About alt.fan.tea
c create, a create all like it, j junk, h junk all of alt, l later, q quit [c]:
created alt.fan.tea
```

Return takes the default, which is in brackets. Each answer takes effect at once.

| Answer | What happens | In a script |
|---|---|---|
| `c` | The group is created. If a `newgroup` waits for it, its moderation and description count, and it leaves the review list | `gonn group unknown create alt.fan.tea` |
| `a` | The same for all proposals in the hierarchy. gonn shows the names and asks once | `gonn group unknown create --like alt.fan.tea` |
| `j` | The group goes on the [junk list](#the-junk-list). A `newgroup` that waits for it is dismissed | `gonn group unknown junk odd.group` |
| `h` | The same for the whole hierarchy. If that is not the default, gonn first says how many proposals it covers, and asks | `gonn group unknown junk --hierarchy odd.group` |
| `l` | Nothing. The group comes up the next time | |

**In the browser,** the page **Unknown groups** asks the same, with the same letters as keys, and Enter for the default. Below the question is the list of all proposals, where you can take them in another order. It asks again before it creates or junks more than one group, and if a group may be moderated.

**Read a default before you take it.** Anybody can send articles and `newgroup` messages for an invented group, and two addresses are enough for a proposal. Look at the authors, the peers and the last article.

- **In a hierarchy with a key that is on**, such as `de.*` and the Big 8, the default is `j`. The signed list of the hierarchy says which groups exist, so another name is most likely an error or a forgery. `a` and `h` are not offered there.
- **If the name differs from a carried group only in case or in one letter**, the default is `j` too, and gonn names the other group.
- **If all articles of a group are approved** and no `newgroup` waits, the group may be moderated. gonn asks you. A script has to say it, with `--moderated` or `--moderated=false`.

**The articles from before stay where they are:**

- gonn never moves an article from `junk` into a new group.
- An article from the time before the group was created does not come again. gonn remembers its Message-ID and refuses it, from every peer.
- Readers see the new group at once. It is empty until the next article arrives.

So look at the list about once a week ([chapter 12](12-maintenance.md#unknown-groups)): the sooner you create a group, the fewer articles are missing from it. `gonn stats` has the number of proposals as `group proposals`.

### The junk list

The junk list has the groups that you decided against. gonn rejects articles for these groups alone, does not count them, and does not propose the groups again. A `newgroup` for them is not listed. The list never affects a group that you carry, and a [signed message](#signed-messages-take-effect-at-once) or `gonn group add` creates a group in spite of it.

The answers `j` and `h` above fill it. You can also give it [patterns](#group-patterns), and take them off again:

```console
$ gonn group junk add --site /var/lib/gonn 'alt.binaries.*'
added alt.binaries.*
$ gonn group junk list --site /var/lib/gonn
odd.*
odd
alt.binaries.*
$ gonn group junk remove --site /var/lib/gonn odd 'odd.*'
removed odd
removed odd.*
```

`odd.*` does not match a group that is called just `odd`, so `h` puts both on the list. A group that you take off can become a proposal again, with articles that arrive from then on. The list is in the file [`junk-groups.txt`](../reference/site-directory.md#the-junk-list). You can also edit it by hand and run `gonn reload`; that dismisses the `newgroup` messages that wait too.

**In the browser,** the page **Unknown groups** leads to **The junk list**. If a new pattern covers groups that wait for your decision, it names them and asks first.

**The junk list does not save the transfer.** Peers still send the articles. Only a change of the subscription at the peer does: [chapter 9](09-subscriptions.md#tell-the-upstream-what-you-do-not-want) says how. The page of the junk list has the exclusions to copy.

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
