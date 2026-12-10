# `storage.yaml` reference

`storage.yaml` in the site directory lists the article buffers and the storage rules. gonn writes it on `gonn storage sync`, `storage buffer retire`, and `storage buffer remove`. Until the first of these, the file does not exist and gonn uses one buffer, `default`, and one rule sending everything to it.

Staged changes are kept in `storage-proposed.yaml`, in the same format, until `gonn storage sync` applies them. `gonn storage rule list` shows both.

The handbook chapter on [storage](../handbook/06-storage.md) explains how to use them.

## Example

```yaml
buffers:
    - name: default
      size: 1 GiB
      retired: true
    - name: local
      size: 10 GiB
    - name: main
      size: 500 GiB
rules:
    - name: local
      groups: local.*
      to: local
    - name: default
      groups: '*'
      to: main
```

## `buffers`

One entry per cycbuff, in the order they were added. Each buffer is the file `<name>.cycbuff` in the storage directory (`paths.storage`).

| Key | Type | Meaning |
|---|---|---|
| `name` | name | Buffer name. 1–128 characters: letters, digits, `.`, `_`, `-`, starting with a letter or digit. Not `trash`. |
| `size` | size | Capacity, allocated in full at creation. A number with `KiB`, `MiB`, or `GiB`; `K`, `KB`, `M`, `MB`, `G`, `GB` mean the same binary units. |
| `retired` | boolean | Closed to new writes. Its articles stay readable until expiry or a drain. Omitted when false. |

Buffers can only be changed with `gonn storage buffer` commands and `gonn storage sync`. A `reload` that finds the buffer list changed fails with `buffer changes require storage commands`.

## `rules`

Checked in order. An article goes to the first rule whose `groups` pattern matches at least one of its newsgroups.

| Key | Type | Meaning |
|---|---|---|
| `name` | name | Rule name, unique. Same syntax as buffer names. |
| `groups` | group pattern | See [Newsgroups](../handbook/07-groups.md#group-patterns). |
| `to` | buffer name or `trash` | Destination. Must be an existing buffer that is not retired, or `trash`. |

The last rule's `groups` must be exactly `*`.

Rules can be changed by editing this file and running `gonn reload`. Prefer `gonn storage rule set` and `gonn storage sync`, which check the change before saving it.

## Commands

| Command | Effect | Staged |
|---|---|---|
| `gonn storage buffer add <name> --size <size>` | Add a buffer | yes |
| `gonn storage buffer list [<name>]` | List buffers with retained article counts, or one buffer's articles with posting cutoffs | — |
| `gonn storage buffer retire <name>` | Close a buffer to new writes. Fails if an active rule points at it. | no |
| `gonn storage buffer drain <name>` | Make every article in the buffer unavailable | no |
| `gonn storage buffer remove <name>` | Delete a retired buffer and its file. Fails while history still refers to it; run `gonn operator expire` first. | no |
| `gonn storage rule set <name> --groups <pattern> --to <dest> [--before <rule>]` | Add or change a rule. New rules go before the final `*` rule unless `--before` says otherwise. | yes |
| `gonn storage rule remove <name>` | Remove a rule | yes |
| `gonn storage rule list` | Show active rules, and staged rules if different | — |
| `gonn storage sync` | Allocate new buffers and apply staged changes | — |
