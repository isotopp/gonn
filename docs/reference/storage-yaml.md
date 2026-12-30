# `storage.yaml` reference

`storage.yaml` in the site directory lists the buffers, the metabufs that group them, and the storage rules. `gonn init` writes it, with a buffer `default` of 1 GiB, a buffer `junk` of 256 MiB for [articles for unknown groups](nntp-responses.md#articles-for-unknown-groups), a buffer `spam` of 64 MiB for [dropped articles](nntp-responses.md#the-group-spam), a metabuf for each, and one rule that sends every carried group to `default`. gonn writes it again on `gonn storage sync`, `storage buffer retire`, and `group junk enable`, `spam mode` or `spam rule` when they make a buffer, and whenever a buffer is removed or marked for removal (`storage buffer remove`, `cleanup`, or on its own with `auto-remove`). A site from an older gonn may lack the file. gonn then uses one buffer `default`, in a metabuf `default`, and one rule sending everything to it.

Staged changes are kept in `storage-proposed.yaml`, in the same format, until `gonn storage sync` applies them or `gonn storage discard` drops them. `gonn storage rule list` shows both rule sets.

The handbook chapter on [storage](../handbook/06-storage.md) explains how to use them.

## Example

```yaml
buffers:
  - name: default
    size: 1 GiB
    retired: true
    auto-remove: true
  - name: local
    size: 10 GiB
  - name: main1
    size: 100 GiB
  - name: main2
    size: 100 GiB
metabufs:
  - name: default
    members:
      - default
  - name: local
    members:
      - local
  - name: main
    members:
      - main1
      - main2
rules:
  - name: local
    groups: local.*
    to: local
  - name: default
    groups: '*'
    to: main
```

## `buffers`

One entry per buffer, in the order they were added. Each is the file `<name>.cycbuff` in the storage directory (`paths.storage`).

| Key | Type | Meaning |
|---|---|---|
| `name` | name | Buffer name. 1–128 characters: letters, digits, `.`, `_`, `-`, starting with a letter or digit. Not `trash`. |
| `size` | size | Capacity, allocated in full at creation. A number with `KiB`, `MiB`, or `GiB`; `K`, `KB`, `M`, `MB`, `G`, `GB` mean the same binary units. At most 64 bytes long. |
| `retired` | boolean | Closed to new writes and out of its metabuf's rotation. Its articles stay readable until the ring horizon passes them, their posting cutoff, or a drain. Omitted when false. |
| `auto-remove` | boolean | Delete the buffer as soon as no article refers to it. Set by `storage buffer remove --automatic`. Omitted when false. |

Buffers can only be changed with `gonn storage buffer` commands and `gonn storage sync`. A `reload` that finds the list changed fails with `buffer changes require storage commands`.

## `metabufs`

One entry per metabuf, in configuration order. Each buffer belongs to exactly one metabuf.

| Key | Type | Meaning |
|---|---|---|
| `name` | name | Metabuf name, same syntax as buffer names. Metabuf and buffer names are separate, so a metabuf may share its name with a member. |
| `members` | list of buffer names | Members in writing order. The first member follows the last. Retired members stay listed until they are removed. A metabuf may have no members. |

`storage sync` changes the order when it adds a member to a metabuf in use: the new member goes directly after the current one. Membership can only be changed with `gonn storage` commands; a `reload` that finds it changed fails with `metabuf changes require storage sync`.

A file without a `metabufs` section, as written by releases before metabufs, loads as one metabuf per buffer with the buffer's name. gonn writes the section the next time it saves the file.

## `rules`

Checked in order. An article goes to the first rule whose `groups` pattern matches at least one of its newsgroups. For a cancel, `newgroup`, `rmgroup` or `checkgroups`, a pattern that names its [control group](../handbook/07-groups.md#the-control-groups), such as `control.cancel` or `control.*` but not `*`, goes by that group instead. If no rule matches that way, the newsgroups alone decide.

| Key | Type | Meaning |
|---|---|---|
| `name` | name | Rule name, unique. Same syntax as buffer names. |
| `groups` | group pattern | See [Newsgroups](../handbook/07-groups.md#group-patterns). |
| `to` | metabuf name or `trash` | Destination. Must be a metabuf with at least one active member, or `trash`. A buffer name is refused: `storage rule "default" names buffer "main1"; rules name a metabuf or trash`. |

The last rule's `groups` must be exactly `*`.

Rules can be changed by editing this file and running `gonn reload`. Prefer `gonn storage rule set` and `gonn storage sync`, which check the change before saving it.

## Commands

| Command | Effect | Staged |
|---|---|---|
| `gonn storage metabuf add <name>` | Add an empty metabuf | yes |
| `gonn storage metabuf remove <name>` | Remove a metabuf without members that no rule names | yes |
| `gonn storage buffer add <name> --size <size> [--metabuf <m>]` | Add a buffer to metabuf `<m>`, or to the metabuf of its own name, which is created if needed | yes |
| `gonn storage buffer list [<name>]` | List buffers by metabuf with retained article counts, or one buffer's articles with posting cutoffs | — |
| `gonn storage buffer retire <name>` | Close a buffer to new writes and take it out of the rotation. Refused for the last active member of a metabuf a rule names. | no |
| `gonn storage buffer drain <name>` | Make every article in the buffer unavailable and clear their references | no |
| `gonn storage buffer remove [--automatic] <name>` | Delete a retired buffer nothing refers to; with `--automatic`, mark it to be deleted once that is so | no |
| `gonn storage buffer cleanup` | Delete every retired buffer nothing refers to | no |
| `gonn storage rule set <name> --groups <pattern> --to <dest> [--before <rule>]` | Add or change a rule. New rules go before the final `*` rule unless `--before` says otherwise. | yes |
| `gonn storage rule remove <name>` | Remove a rule | yes |
| `gonn storage rule list` | Show active rules, and staged rules if different | — |
| `gonn storage sync` | Allocate new buffers and apply staged changes. Refused if the new buffers do not leave `disk.min-free` on the disk. | — |
| `gonn storage discard` | Drop the staged changes | — |
